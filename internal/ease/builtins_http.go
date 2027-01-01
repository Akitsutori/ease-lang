package ease

import (
	"context"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/unicode/norm"
)

func (ev *Evaluator) builtinHTTPCall(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "http_call takes 1 argument (http_request)", "")
	}
	reqRec, ok := args[0].(*RecordValue)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("http_call requires an http_request record, got %s", TypeName(args[0])), "")
	}
	return ev.execHTTPCall(reqRec, line, col)
}

func (ev *Evaluator) newHTTPResponseRecord(status float64, headers *MapValue, body, errMsg string) *RecordValue {
	if headers == nil {
		headers = NewMap("text", "text")
	}
	return &RecordValue{
		TypeName: "http_response",
		Fields: map[string]Value{
			"status":  status,
			"headers": headers,
			"body":    body,
			"error":   errMsg,
		},
		Order: []string{"status", "headers", "body", "error"},
	}
}

func validateHTTPHeader(name, value string) error {
	if name == "" {
		return fmt.Errorf("HTTP header name cannot be empty")
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("HTTP header name %q is not valid UTF-8", name)
	}
	for _, r := range name {
		if r <= 0x20 || r >= 0x7f || r == ':' {
			return fmt.Errorf("invalid HTTP header name %q", name)
		}
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf("HTTP header %q value is not valid UTF-8", name)
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("HTTP header %q value contains forbidden control characters", name)
	}
	return nil
}

func applyRequestHeaders(httpReq *http.Request, headersVal Value, line, col int, src string) ([]string, error) {
	headersMap, ok := headersVal.(*MapValue)
	if !ok || headersMap == nil {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			src,
			"http_call requires http_request.headers to be a map of text by text",
			"Set 'headers = map of text by text' or populate key -> value entries.",
		)
	}
	if headersMap.Len() == 0 {
		return nil, nil
	}
	customNames := make([]string, 0, headersMap.Len())
	var headerErr error
	headersMap.ForEachSorted(func(kVal, vVal Value) bool {
		kStr, kOk := kVal.(string)
		vStr, vOk := vVal.(string)
		if !kOk || !vOk {
			headerErr = newError(
				"RuntimeError",
				line,
				col,
				src,
				"http_call requires http_request.headers to be a map of text by text",
				"Use text keys and text values in http_request.headers.",
			)
			return false
		}
		if err := validateHTTPHeader(kStr, vStr); err != nil {
			headerErr = newError(
				"RuntimeError",
				line,
				col,
				src,
				err.Error(),
				"Use valid HTTP header names (ASCII token without ':' or whitespace) and values without CR, LF, or NUL.",
			)
			return false
		}
		httpReq.Header.Set(kStr, vStr)
		customNames = append(customNames, kStr)
		if strings.EqualFold(kStr, "Host") {
			httpReq.Host = vStr
		}
		return true
	})
	return customNames, headerErr
}

func resolveTextEncoding(name string) (encoding.Encoding, bool, bool) {
	normName := strings.ToLower(strings.TrimSpace(name))
	switch normName {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return nil, true, true
	}
	if enc, err := htmlindex.Get(normName); err == nil && enc != nil {
		if enc == unicode.UTF8 {
			return nil, true, true
		}
		return enc, false, true
	}
	if enc, err := ianaindex.IANA.Encoding(normName); err == nil && enc != nil {
		if enc == unicode.UTF8 {
			return nil, true, true
		}
		return enc, false, true
	}
	return nil, false, false
}

func charsetFromContentType(contentType string) string {
	if strings.TrimSpace(contentType) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(params["charset"])
}

func decodeHTTPBody(rawBody []byte, mode string, explicitEnc encoding.Encoding, explicitStrictUTF8 bool, contentType string) (string, string) {
	var enc encoding.Encoding
	var strictUTF8 bool
	label := mode

	switch mode {
	case "utf-8":
		strictUTF8 = true
	case "auto":
		charset := charsetFromContentType(contentType)
		if charset == "" {
			strictUTF8 = true
		} else {
			var ok bool
			enc, strictUTF8, ok = resolveTextEncoding(charset)
			if !ok {
				return "", fmt.Sprintf("HTTP response uses unsupported charset %q", charset)
			}
			label = charset
		}
	default:
		enc = explicitEnc
		strictUTF8 = explicitStrictUTF8
	}

	if strictUTF8 {
		if !utf8.Valid(rawBody) {
			return "", "HTTP response body contains invalid UTF-8 bytes"
		}
		return norm.NFC.String(string(rawBody)), ""
	}
	decoded, err := enc.NewDecoder().Bytes(rawBody)
	if err != nil {
		return "", fmt.Sprintf("HTTP response body could not be decoded as %s: %v", label, err)
	}
	return norm.NFC.String(string(decoded)), ""
}

func (ev *Evaluator) execHTTPCall(reqRec *RecordValue, line, col int) (*RecordValue, error) {
	method := "GET"
	if v, ok := reqRec.Fields["method"].(string); ok && v != "" {
		method = strings.ToUpper(v)
	}
	targetURL, _ := reqRec.Fields["url"].(string)
	parsedURL, parseErr := url.Parse(strings.TrimSpace(targetURL))
	if parseErr != nil || !isAllowedHTTPScheme(parsedURL.Scheme) || parsedURL.Host == "" {
		return ev.newHTTPResponseRecord(0, nil, "", "HTTP request URL must use http:// or https:// with a valid host"), nil
	}
	if hostErr := ev.policy.CheckNetHost(parsedURL.Hostname()); hostErr != nil {
		return ev.newHTTPResponseRecord(0, nil, "", hostErr.Error()), nil
	}
	bodyText, _ := reqRec.Fields["body"].(string)
	timeoutSec := 5.0
	if t, ok := reqRec.Fields["timeout"].(float64); ok {
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return ev.newHTTPResponseRecord(0, nil, "", "HTTP request timeout must be a finite number"), nil
		}
		if t > 0 {
			timeoutSec = min(t, maxHTTPTimeoutSec)
		}
	}
	rawMode, _ := reqRec.Fields["encoding"].(string)
	mode := strings.ToLower(strings.TrimSpace(rawMode))
	if mode == "" {
		mode = "utf-8"
	}
	var explicitEnc encoding.Encoding
	var explicitStrictUTF8 bool
	if mode != "utf-8" && mode != "auto" {
		var ok bool
		explicitEnc, explicitStrictUTF8, ok = resolveTextEncoding(mode)
		if !ok {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Unknown HTTP response encoding %q", rawMode),
				`Use "utf-8", "auto", or a valid WHATWG/IANA encoding name (e.g. "iso-8859-1", "windows-1251", "shift_jis").`,
			)
		}
	}

	var bodyReader io.Reader
	if bodyText != "" {
		bodyReader = strings.NewReader(bodyText)
	}
	ctx, cancel := context.WithTimeout(ev.ctx(), time.Duration(timeoutSec*float64(time.Second)))
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return ev.newHTTPResponseRecord(0, nil, "", err.Error()), nil
	}
	if bodyText != "" && (method == "POST" || method == "PUT" || method == "PATCH") {
		trimmed := strings.TrimSpace(bodyText)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			httpReq.Header.Set("Content-Type", "application/json")
		} else {
			httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}
	customHeaders, hdrErr := applyRequestHeaders(httpReq, reqRec.Fields["headers"], line, col, ev.source)
	if hdrErr != nil {
		return nil, hdrErr
	}
	if len(customHeaders) > 0 {
		httpReq = httpReq.WithContext(context.WithValue(httpReq.Context(), httpCustomHeadersCtxKey{}, customHeaders))
	}
	if ev.policy.Enforce {
		httpReq = httpReq.WithContext(context.WithValue(httpReq.Context(), httpPolicyCtxKey{}, ev.policy))
	}

	client := ev.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return ev.newHTTPResponseRecord(0, nil, "", err.Error()), nil
	}
	defer func() { _ = resp.Body.Close() }()
	respHeaders := httpHeadersToEaseMap(resp.Header)

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
	if err != nil {
		return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, "", err.Error()), nil
	}
	if len(rawBody) > maxHTTPBodyBytes {
		return ev.newHTTPResponseRecord(
			float64(resp.StatusCode),
			respHeaders,
			"",
			fmt.Sprintf("HTTP response body exceeds %d MB limit", maxHTTPBodyBytes/(1024*1024)),
		), nil
	}
	decodedBody, decodeErr := decodeHTTPBody(rawBody, mode, explicitEnc, explicitStrictUTF8, resp.Header.Get("Content-Type"))
	if decodeErr != "" {
		return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, "", decodeErr), nil
	}
	return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, decodedBody, ""), nil
}
