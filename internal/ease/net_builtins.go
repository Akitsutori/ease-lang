package ease

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxNetReadBytes   = maxHTTPBodyBytes
	maxNetLineBytes   = 1024 * 1024
	maxNetConns       = 128
	netReadTimeout    = 10 * time.Second
	netWriteTimeout   = 10 * time.Second
	netTCPIdleTimeout = 5 * time.Minute
)

type httpCustomHeadersCtxKey struct{}
type httpPolicyCtxKey struct{}

func newHardenedHTTPClient() *http.Client {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.ResponseHeaderTimeout = 30 * time.Second
	tr.IdleConnTimeout = 90 * time.Second
	return &http.Client{
		Transport:     tr,
		CheckRedirect: checkHTTPRedirect,
	}
}

func isAllowedHTTPScheme(scheme string) bool {
	return strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")
}

func effectiveHTTPPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func sameHTTPOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectiveHTTPPort(a) == effectiveHTTPPort(b)
}

func isNonPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified()
}

func isNonPublicHost(host string, failClosed bool) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return isNonPublicAddr(addr)
	}
	ips, err := net.LookupIP(h)
	if err != nil {
		return failClosed
	}
	for _, ip := range ips {
		if addr, ok := netip.AddrFromSlice(ip); ok && isNonPublicAddr(addr) {
			return true
		}
	}
	return false
}

func checkHTTPRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) == 0 {
		return nil
	}
	prev := via[len(via)-1]
	origin := via[0]

	if !isAllowedHTTPScheme(req.URL.Scheme) {
		return fmt.Errorf("refusing redirect to unsupported scheme %q", req.URL.Scheme)
	}
	if (strings.EqualFold(prev.URL.Scheme, "https") || strings.EqualFold(origin.URL.Scheme, "https")) &&
		strings.EqualFold(req.URL.Scheme, "http") {
		return errors.New("refusing HTTPS to HTTP redirect downgrade")
	}
	if !isNonPublicHost(origin.URL.Hostname(), false) && isNonPublicHost(req.URL.Hostname(), true) {
		return fmt.Errorf("refusing redirect from public host to non-public target %q", req.URL.Hostname())
	}
	if policy, ok := req.Context().Value(httpPolicyCtxKey{}).(CapabilityPolicy); ok && policy.Enforce {
		if err := policy.CheckNetHost(req.URL.Hostname()); err != nil {
			return err
		}
	}
	if !sameHTTPOrigin(origin.URL, req.URL) {
		for _, hdr := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Cookie2"} {
			req.Header.Del(hdr)
		}
		if customHeaders, ok := req.Context().Value(httpCustomHeadersCtxKey{}).([]string); ok {
			for _, hdr := range customHeaders {
				req.Header.Del(hdr)
			}
		}
	}
	return nil
}

func httpHeadersToEaseMap(h http.Header) *MapValue {
	m := NewMap("text", "text")
	if len(h) == 0 {
		return m
	}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !utf8.ValidString(k) {
			continue
		}
		joined := strings.Join(h[k], ", ")
		if !utf8.ValidString(joined) {
			continue
		}
		lk := norm.NFC.String(strings.ToLower(k))
		nv := norm.NFC.String(joined)
		if m.Contains(lk) {
			m, _ = m.Update(lk, nv)
			continue
		}
		m, _ = m.Insert(lk, nv)
	}
	return m
}

func newServerHTTPRequestRecord(id, method, urlStr, path, body, remote string, headers *MapValue) *RecordValue {
	if headers == nil {
		headers = NewMap("text", "text")
	}
	return &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"id":       id,
			"method":   method,
			"url":      urlStr,
			"path":     path,
			"body":     body,
			"remote":   remote,
			"token":    "",
			"timeout":  float64(5),
			"encoding": "utf-8",
			"headers":  headers,
		},
		Order: []string{"id", "method", "url", "path", "body", "remote", "token", "timeout", "encoding", "headers"},
	}
}

func newTCPClientRecord(id, remote string, lines *InboxValue) *RecordValue {
	return &RecordValue{
		TypeName: "tcp_client",
		Fields: map[string]Value{
			"id":     id,
			"remote": remote,
			"lines":  lines,
		},
		Order: []string{"id", "remote", "lines"},
	}
}

func parsePortNumber(v Value, allowZero bool, fnName string, line, col int, src string) (int, error) {
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return 0, newError("RuntimeError", line, col, src,
			fmt.Sprintf("%s requires an integer port number, got %s", fnName, TypeName(v)), "")
	}
	port := int(n)
	minPort := 1
	if allowZero {
		minPort = 0
	}
	if port < minPort || port > 65535 {
		return 0, newError("RuntimeError", line, col, src,
			fmt.Sprintf("%s port %d out of range (%d..65535)", fnName, port, minPort), "")
	}
	return port, nil
}

func (ev *Evaluator) execNetServeHTTP(args []Value, line, col int) (Value, error) {
	port, err := parsePortNumber(args[0], true, "net_serve_http", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	requests, ok := args[1].(*InboxValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source,
			fmt.Sprintf("net_serve_http requires an inbox as second argument, got %s", TypeName(args[1])),
			"Create an inbox with 'requests = inbox of network.http_request' first.")
	}
	if ev.headlessNet || requests.IsClosed() || ev.rt.isAborted() {
		return float64(0), nil
	}
	if capErr := ev.policy.CheckNetHost("127.0.0.1"); capErr != nil {
		return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-net=127.0.0.1' or '--allow-net' to permit local listeners.")
	}
	port = ev.rt.applyPortOverride(port)

	lc := net.ListenConfig{}
	ln, err := lc.Listen(ev.rt.ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("network:serve_http failed on 127.0.0.1:%d: %v", port, err),
			"Check that the port is not already in use.")
	}
	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	lh := ev.rt.registerListener(ln, "http")
	if lh == nil {
		return float64(0), nil
	}
	requests.AddOnClose(func() {
		ev.rt.closeListener(lh.id)
	})

	sem := make(chan struct{}, maxNetConns)
	ev.rt.wg.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				ev.rt.recordError(fmt.Errorf("network http accept panic: %v", r))
			}
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if lh.isClosed() || requests.IsClosed() || ev.rt.isAborted() {
				_ = conn.Close()
				return
			}
			select {
			case sem <- struct{}{}:
			default:
				_ = conn.Close()
				continue
			}
			ev.rt.wg.Add(1)
			go ev.serveHTTPConn(conn, sem, requests, line, col)
		}
	})

	return float64(actualPort), nil
}

func (ev *Evaluator) serveHTTPConn(c net.Conn, sem chan struct{}, requests *InboxValue, line, col int) {
	defer ev.rt.wg.Done()
	defer func() { <-sem }()

	ch := ev.rt.registerConn(c)
	if ch == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			ev.rt.closeConn(ch.id)
			ev.rt.recordError(fmt.Errorf("network http handler panic: %v", r))
		}
	}()
	_ = c.SetReadDeadline(time.Now().Add(netReadTimeout))
	br := bufio.NewReader(io.LimitReader(c, maxNetReadBytes))
	httpReq, err := http.ReadRequest(br)
	if err != nil {
		ev.rt.closeConn(ch.id)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(httpReq.Body, maxNetReadBytes+1))
	_ = httpReq.Body.Close()
	if err != nil || len(rawBody) > maxNetReadBytes || !utf8.Valid(rawBody) {
		_ = c.SetWriteDeadline(time.Now().Add(netWriteTimeout))
		_, _ = io.WriteString(c, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		_ = c.SetWriteDeadline(time.Time{})
		ev.rt.closeConn(ch.id)
		return
	}
	_ = c.SetReadDeadline(time.Time{})

	remote := ""
	if c.RemoteAddr() != nil {
		remote = c.RemoteAddr().String()
	}
	hdrMap := httpHeadersToEaseMap(httpReq.Header)
	if httpReq.Host != "" && !hdrMap.Contains("host") && utf8.ValidString(httpReq.Host) {
		hdrMap, _ = hdrMap.Insert("host", norm.NFC.String(httpReq.Host))
	}
	rec := newServerHTTPRequestRecord(
		ch.id,
		strings.ToUpper(httpReq.Method),
		httpReq.RequestURI,
		httpReq.URL.Path,
		norm.NFC.String(string(rawBody)),
		remote,
		hdrMap,
	)
	if err := requests.Put(ev.rt.ctx, rec, line, col, ev.source); err != nil {
		ev.rt.closeConn(ch.id)
	}
}

func (ev *Evaluator) execNetReplyCommon(reqVal, statusVal Value, contentType, body string, line, col int) (Value, error) {
	reqRec, ok := reqVal.(*RecordValue)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("reply requires an http_request record, got %s", TypeName(reqVal)), "")
	}
	statusNum, ok := statusVal.(float64)
	if !ok || math.IsNaN(statusNum) || math.IsInf(statusNum, 0) || math.Trunc(statusNum) != statusNum {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("reply requires an integer HTTP status code, got %s", TypeName(statusVal)), "")
	}
	status := int(statusNum)
	if status < 100 || status > 599 {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("HTTP status code %d out of range (100..599)", status), "")
	}

	id, _ := reqRec.Fields["id"].(string)
	if id == "" {
		return nil, nil
	}
	ch, ok := ev.rt.getConn(id)
	if !ok || ch.isClosed() || ev.rt.isAborted() {
		return nil, nil
	}

	statusText := http.StatusText(status)
	if statusText == "" {
		statusText = "Status"
	}
	payload := fmt.Sprintf(
		"HTTP/1.1 %d %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		status, statusText, contentType, len(body), body,
	)

	ch.writeMu.Lock()
	writeErr := writeAllBytes(ch.conn, []byte(payload))
	ch.writeMu.Unlock()
	ev.rt.closeConn(id)

	if writeErr != nil {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("failed to write HTTP reply: %v", writeErr), "")
	}
	return nil, nil
}

func (ev *Evaluator) execNetReplyText(args []Value, line, col int) (Value, error) {
	body, ok := args[2].(string)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("net_reply_text requires a text body, got %s", TypeName(args[2])), "")
	}
	return ev.execNetReplyCommon(args[0], args[1], "text/plain; charset=utf-8", body, line, col)
}

func (ev *Evaluator) execNetReplyHTML(args []Value, line, col int) (Value, error) {
	body, ok := args[2].(string)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("net_reply_html requires a text body, got %s", TypeName(args[2])), "")
	}
	return ev.execNetReplyCommon(args[0], args[1], "text/html; charset=utf-8", body, line, col)
}

func (ev *Evaluator) execNetReplyJSON(args []Value, line, col int) (Value, error) {
	if err := validateJSONEncodable(args[2]); err != nil {
		return nil, newError("TypeError", line, col, ev.source, err.Error(),
			"Conditions and union definitions cannot be encoded as JSON.")
	}
	b, err := json.Marshal(easeValueToJSON(args[2]))
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("Cannot encode %s to JSON: %v", TypeName(args[2]), err), "")
	}
	return ev.execNetReplyCommon(args[0], args[1], "application/json; charset=utf-8", string(b), line, col)
}

func (ev *Evaluator) execNetServeTCP(args []Value, line, col int) (Value, error) {
	port, err := parsePortNumber(args[0], true, "net_serve_tcp", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	clients, ok := args[1].(*InboxValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source,
			fmt.Sprintf("net_serve_tcp requires an inbox as second argument, got %s", TypeName(args[1])),
			"Create an inbox with 'clients = inbox of network.tcp_client' first.")
	}
	if ev.headlessNet || clients.IsClosed() || ev.rt.isAborted() {
		return float64(0), nil
	}
	if capErr := ev.policy.CheckNetHost("127.0.0.1"); capErr != nil {
		return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-net=127.0.0.1' or '--allow-net' to permit local listeners.")
	}
	port = ev.rt.applyPortOverride(port)

	lc := net.ListenConfig{}
	ln, err := lc.Listen(ev.rt.ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("network:serve_tcp failed on 127.0.0.1:%d: %v", port, err),
			"Check that the port is not already in use.")
	}
	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	lh := ev.rt.registerListener(ln, "tcp")
	if lh == nil {
		return float64(0), nil
	}
	clients.AddOnClose(func() {
		ev.rt.closeListener(lh.id)
	})

	sem := make(chan struct{}, maxNetConns)
	ev.rt.wg.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				ev.rt.recordError(fmt.Errorf("network tcp accept panic: %v", r))
			}
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if lh.isClosed() || clients.IsClosed() || ev.rt.isAborted() {
				_ = conn.Close()
				return
			}
			select {
			case sem <- struct{}{}:
			default:
				_ = conn.Close()
				continue
			}
			ch := ev.rt.registerConn(conn)
			if ch == nil {
				<-sem
				continue
			}
			lines := newInboxValue("text")
			ev.rt.registerInbox(lines)
			lines.AddOnClose(func() {
				ev.rt.closeConn(ch.id)
				ev.rt.unregisterInbox(lines)
			})
			remote := ""
			if conn.RemoteAddr() != nil {
				remote = conn.RemoteAddr().String()
			}
			clientRec := newTCPClientRecord(ch.id, remote, lines)
			if err := clients.Put(ev.rt.ctx, clientRec, line, col, ev.source); err != nil {
				lines.Close()
				<-sem
				continue
			}

			ev.rt.wg.Add(1)
			go ev.serveTCPConn(ch, lines, sem, line, col)
		}
	})

	return float64(actualPort), nil
}

func (ev *Evaluator) serveTCPConn(cHandle *netConnHandle, lineInbox *InboxValue, sem chan struct{}, line, col int) {
	defer ev.rt.wg.Done()
	defer func() { <-sem }()
	defer lineInbox.Close()
	defer func() {
		if r := recover(); r != nil {
			ev.rt.recordError(fmt.Errorf("network tcp handler panic: %v", r))
		}
	}()
	for {
		textLine, ok := readNetLineFromConn(cHandle, ev.rt)
		if !ok {
			return
		}
		if err := lineInbox.Put(ev.rt.ctx, textLine, line, col, ev.source); err != nil {
			return
		}
	}
}

func readNetLineFromConn(ch *netConnHandle, rt *runtimeLifecycle) (string, bool) {
	ch.readMu.Lock()
	defer ch.readMu.Unlock()

	_ = ch.conn.SetReadDeadline(time.Now().Add(netTCPIdleTimeout))
	var lineBuf []byte
	for {
		frag, err := ch.reader.ReadSlice('\n')
		if len(lineBuf)+len(frag) > maxNetLineBytes {
			return "", false
		}
		lineBuf = append(lineBuf, frag...)
		if err == nil {
			break
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if errors.Is(err, io.EOF) || ch.isClosed() || rt.isAborted() || errors.Is(err, net.ErrClosed) {
			if len(lineBuf) == 0 {
				return "", false
			}
			break
		}
		return "", false
	}

	if len(lineBuf) > 0 && lineBuf[len(lineBuf)-1] == '\n' {
		lineBuf = lineBuf[:len(lineBuf)-1]
	}
	if len(lineBuf) > 0 && lineBuf[len(lineBuf)-1] == '\r' {
		lineBuf = lineBuf[:len(lineBuf)-1]
	}
	if !utf8.Valid(lineBuf) {
		return "", false
	}
	return norm.NFC.String(string(lineBuf)), true
}

func (ev *Evaluator) execNetSend(args []Value, line, col int) error {
	clientRec, ok := args[0].(*RecordValue)
	if !ok {
		return newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("net_send requires a tcp_client record, got %s", TypeName(args[0])), "")
	}
	msg, ok := args[1].(string)
	if !ok {
		return newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("net_send requires a text message, got %s", TypeName(args[1])), "")
	}
	id, _ := clientRec.Fields["id"].(string)
	if id == "" {
		return newError("RuntimeError", line, col, ev.source,
			"cannot send to closed tcp_client", "")
	}
	ch, ok := ev.rt.getConn(id)
	if !ok || ch.isClosed() || ev.rt.isAborted() {
		return newError("RuntimeError", line, col, ev.source,
			"cannot send to closed tcp_client", "")
	}

	ch.writeMu.Lock()
	err := writeAllBytes(ch.conn, []byte(msg))
	ch.writeMu.Unlock()
	if err != nil {
		return newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("network:tcp_send failed: %v", err), "")
	}
	return nil
}

func writeAllBytes(conn net.Conn, payload []byte) error {
	_ = conn.SetWriteDeadline(time.Now().Add(netWriteTimeout))
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	written := 0
	for written < len(payload) {
		n, err := conn.Write(payload[written:])
		written += n
		if err != nil {
			return err
		}
	}
	return nil
}
