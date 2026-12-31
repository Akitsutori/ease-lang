package ease

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStandaloneBundleRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	hostPath := filepath.Join(tmpDir, "host.exe")
	outPath := filepath.Join(tmpDir, "app.exe")
	if err := os.WriteFile(hostPath, []byte("MZ_FAKE_EXE_HEADER"), 0o755); err != nil {
		t.Fatal(err)
	}

	programSrc := "to greet who returns text\n  -> \"Hi \" + who\nend\ntest\n  expect greet \"Ease\" is \"Hi Ease\"\nend\nsay greet \"Go\"\n"
	if err := BuildStandaloneExeFromFile(hostPath, programSrc, "", outPath); err != nil {
		t.Fatalf("BuildStandaloneExeFromFile failed: %v", err)
	}

	b, ok, err := ReadEmbeddedBundle(outPath)
	if err != nil || !ok {
		t.Fatalf("ReadEmbeddedBundle failed: ok=%v err=%v", ok, err)
	}
	if extracted := b.Files[b.Entry]; extracted != programSrc {
		t.Fatalf("extracted source mismatch:\ngot:  %q\nwant: %q", extracted, programSrc)
	}

	// Re-bundling from an already bundled binary must strip the old trailer cleanly.
	outPath2 := filepath.Join(tmpDir, "app2.exe")
	if err := BuildStandaloneExeFromFile(outPath, "say 42\n", "", outPath2); err != nil {
		t.Fatalf("second BuildStandaloneExeFromFile failed: %v", err)
	}
	b2, ok2, err2 := ReadEmbeddedBundle(outPath2)
	if err2 != nil || !ok2 || b2.Files[b2.Entry] != "say 42\n" {
		t.Fatalf("second bundle extraction failed: ok=%v err=%v bundle=%+v", ok2, err2, b2)
	}
}

func TestAskInput(t *testing.T) {
	src := `
to start
    name = ask "Wie heißt du?"
    city = ask "Wo wohnst du?"
    say "Hallo {name} aus {city}!"
end
start
`
	var out bytes.Buffer
	in := strings.NewReader("Ada\nBerlin\n")
	if _, err := EvalProgramWithInput(src, in, &out); err != nil {
		t.Fatalf("EvalProgramWithInput failed: %v", err)
	}
	want := "Wie heißt du? Wo wohnst du? Hallo Ada aus Berlin!\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
	}
}

func TestUTF8ValidationNFCAndTextBuiltins(t *testing.T) {
	// 1. Happy paths: split, join, trim, replace, NFC normalization (NFD vs NFC), contains in where/check/test.
	happySrc := "def user\n" +
		"    email = \"\"\n" +
		"end\n\n" +
		"to classify_msg s returns text\n" +
		"    if contains s \"ok\" -> \"accepted\"\n" +
		"    -> \"rejected\"\n" +
		"end\n\n" +
		"test \"UTF-8, NFC, and text built-ins\"\n" +
		"    expect split \"äöü👍\" \"\" is sequence \"ä\", \"ö\", \"ü\", \"👍\"\n" +
		"    expect split \"a,b,c\" \",\" is sequence \"a\", \"b\", \"c\"\n" +
		"    expect join (sequence \"a\", \"b\") \"-\" is \"a-b\"\n" +
		"    expect trim \"  hi \\t\\n\" is \"hi\"\n" +
		"    expect replace \"foo bar foo\" \"foo\" \"baz\" is \"baz bar baz\"\n\n" +
		"    # NFD vs NFC canonical equivalence\n" +
		"    nfd = \"a\u0308\"\n" +
		"    nfc = \"ä\"\n" +
		"    expect nfd is nfc\n" +
		"    expect size nfd is 1\n" +
		"    expect first nfd is \"ä\"\n\n" +
		"    # contains as condition in if and where\n" +
		"    expect classify_msg \"status: ok\" is \"accepted\"\n" +
		"    expect classify_msg \"status: fail\" is \"rejected\"\n" +
		"    expect contains \"hello world\" \"world\"\n\n" +
		"    users = sequence of user with\n" +
		"        email = \"ada@example.com\"\n" +
		"        email = \"bob@other.org\"\n" +
		"    end\n" +
		"    matched = filter users where contains it.email \"@example.com\"\n" +
		"    expect size matched is 1\n" +
		"    expect (first matched).email is \"ada@example.com\"\n" +
		"end\n"

	report, err := RunChecks(happySrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 13 {
		t.Fatalf("expected 13 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}
	for _, badCode := range []string{
		`to start` + "\n" + `  if contains 123 "a"` + "\n" + `    say "x"` + "\n" + `  end` + "\n" + `end` + "\n" + `start` + "\n",
		`say (replace "abc" "" "x")` + "\n",
		`say (join (sequence 1, 2) ",")` + "\n",
	} {
		if _, bErr := EvalProgram(badCode, &bytes.Buffer{}); bErr == nil {
			t.Fatalf("expected error for %q, got nil", badCode)
		}
	}

	// 2. Invalid UTF-8 in source code (lexer).
	badSrc := "x = \"\xff\xfe\"\n"
	if _, pErr := ParseProgram(badSrc); pErr == nil || !strings.Contains(pErr.Error(), "Invalid UTF-8 byte sequence (0xFF)") {
		t.Fatalf("expected Invalid UTF-8 syntax error from lexer, got: %v", pErr)
	}

	// 3. Invalid UTF-8 from stdin (`ask`).
	if _, askErr := EvalProgramWithInput("to start\n    x = ask \"\"\n    say x\nend\nstart\n", bytes.NewReader([]byte{0xff, '\n'}), &bytes.Buffer{}); askErr == nil || !strings.Contains(askErr.Error(), "Input from stdin contains invalid UTF-8 bytes") {
		t.Fatalf("expected RuntimeError on invalid UTF-8 from ask, got: %v", askErr)
	}

	// 4. Valid NFD over stdin (`ask`) is normalized to NFC.
	var nfdOut bytes.Buffer
	if _, err := EvalProgramWithInput("to start\n    res = ask \"\"\n    say res\nend\nstart\n", strings.NewReader("a\u0308\n"), &nfdOut); err != nil {
		t.Fatalf("ask NFD failed: %v", err)
	}
	if strings.TrimSpace(nfdOut.String()) != "ä" {
		t.Fatalf("expected NFC %q from ask, got %q", "ä", nfdOut.String())
	}

	// 5. Invalid UTF-8 and NFC normalization in `http_call`.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte{0xff, 0xfe})
		case "/nfd":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("a\u0308"))
		}
	}))
	defer srv.Close()

	badHTTPSrc := fmt.Sprintf("import network\nstep \"s\"\n    n = network.network with url = %q\n    res = network:fetch n \"/bad\"\n    req = network.http_request with method = \"GET\", url = \"%s/bad\", timeout = 5\nend\n", srv.URL, srv.URL)
	badProg, pErr := ParseProgram(badHTTPSrc)
	if pErr != nil {
		t.Fatalf("ParseProgram(badHTTPSrc) failed: %v", pErr)
	}
	badEv := NewEvaluator("", badProg, &bytes.Buffer{})
	defer badEv.Close()
	if _, execErr := badEv.ExecStatements(badProg.Body, badEv.global); execErr != nil {
		t.Fatalf("expected invalid UTF-8 HTTP body in network:fetch to return empty string cleanly, got: %v", execErr)
	}
	resVal, _ := badEv.global.Lookup("res")
	if resVal != "" {
		t.Fatalf("expected empty string from network:fetch on /bad, got %q", FormatValue(resVal))
	}
	reqBadVal, ok := badEv.global.Lookup("req")
	if !ok {
		t.Fatalf("expected req in global scope")
	}
	respRec, callErr := badEv.execHTTPCall(reqBadVal.(*RecordValue), 1, 1)
	if callErr != nil {
		t.Fatalf("execHTTPCall(/bad) failed: %v", callErr)
	}
	if respRec.Fields["status"] != float64(200) {
		t.Fatalf("expected status 200 on /bad, got %v", respRec.Fields["status"])
	}
	if respRec.Fields["body"] != "" {
		t.Fatalf("expected empty body on /bad, got %q", FormatValue(respRec.Fields["body"]))
	}
	if !strings.Contains(FormatValue(respRec.Fields["error"]), "HTTP response body contains invalid UTF-8 bytes") {
		t.Fatalf("expected invalid UTF-8 error in http_response.error, got %q", respRec.Fields["error"])
	}

	nfdHTTPSrc := fmt.Sprintf("import network\nto start\n    n = network.network with url = %q\n    say (network:fetch n \"/nfd\")\nend\nstart\n", srv.URL)
	var httpOut bytes.Buffer
	if _, err := EvalProgram(nfdHTTPSrc, &httpOut); err != nil {
		t.Fatalf("expected valid NFD HTTP body to succeed, got: %v", err)
	}
	if httpOut.String() != "ä\n" {
		t.Fatalf("expected NFC HTTP body %q, got %q", "ä\n", httpOut.String())
	}

	// 6. Storing or printing `contains` is forbidden (condition guardrail).
	for _, badCondSrc := range []string{
		"to start\n  ok = contains \"abc\" \"a\"\nend\n",
		"say contains \"abc\" \"a\"\n",
	} {
		if _, err := ParseProgram(badCondSrc); err == nil || !strings.Contains(err.Error(), "Conditions cannot be stored or printed") {
			t.Fatalf("expected condition storage/print TypeError for %q, got: %v", badCondSrc, err)
		}
	}
}

func TestHTTPInvalidUTF8RunbookStepFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>Copyright \xa9 Example</html>"))
	}))
	defer srv.Close()

	src := fmt.Sprintf(`import network

step "fetch latin1 page"
    n = network.network with url = %q, timeout = 5
    html = network:fetch n "/"
    if html is ""
        say "fallback: unreadable bytes"
    else
        say html
    end
end
`, srv.URL)

	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("expected runbook step to handle invalid UTF-8 cleanly without RuntimeError, got: %v", err)
	}
	if !strings.Contains(out.String(), "fallback: unreadable bytes") || !strings.Contains(out.String(), "fetch latin1 page ... ok") {
		t.Fatalf("expected fallback output and ok step status, got %q", out.String())
	}
}

func TestHTTPResponseEncoding(t *testing.T) {
	// Pre-encode non-UTF-8 test payloads using x/text encoders so test data is exact.
	latin1Bytes := []byte{0xA9, ' ', 0xE4, 0xF6, 0xFC, 0xDF}                        // "© äöüß" in ISO-8859-1
	win1251Bytes := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}                      // "Привет" in windows-1251
	sjisBytes := []byte{0x82, 0xB1, 0x82, 0xF1, 0x82, 0xC9, 0x82, 0xBF, 0x82, 0xCD} // "こんにちは" in Shift_JIS

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nfd":
			w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("a\u0308"))
		case "/latin1-no-hdr":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(latin1Bytes)
		case "/win1251-no-hdr":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(win1251Bytes)
		case "/sjis-no-hdr":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(sjisBytes)
		case "/auto-latin1":
			w.Header().Set("Content-Type", "text/html; charset=ISO-8859-1")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(latin1Bytes)
		case "/auto-win1251":
			w.Header().Set("Content-Type", "text/plain; charset=windows-1251")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(win1251Bytes)
		case "/auto-sjis":
			w.Header().Set("Content-Type", "text/plain; charset=shift_jis")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(sjisBytes)
		case "/auto-utf8":
			w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("a\u0308"))
		case "/auto-no-ct":
			w.Header().Del("Content-Type")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("plain-utf8"))
		case "/auto-no-charset":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("no-charset-utf8"))
		case "/auto-bad-charset":
			w.Header().Set("Content-Type", "text/plain; charset=bogus-charset-999")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("hello"))
		case "/auto-bad-utf8":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte{0xff, 0xfe})
		}
	}))
	defer srv.Close()

	// 1. Positive cases: default UTF-8/NFD, explicit iso-8859-1/windows-1251/shift_jis,
	// auto detection across charsets and fallbacks, fetch + send, and serve_http req.encoding.
	posSrc := fmt.Sprintf(`import network

to handle_one req
    if req.encoding is "utf-8"
        network:reply_text req 200 "srv:{req.encoding}"
    else
        network:reply_text req 500 "bad-enc"
    end
end

to serve_loop reqs
    loop
        req = take reqs
        spawn handle_one req
    end
end

test "http response encoding positive cases"
    c_def = network.network with url = %q
    expect (network:fetch c_def "/nfd") is "ä"

    c_l1 = network.network with url = %q, encoding = "iso-8859-1"
    expect (network:fetch c_l1 "/latin1-no-hdr") is "© äöüß"
    expect (network:send c_l1 "/latin1-no-hdr" "ping") is "© äöüß"

    c_w1251 = network.network with url = %q, encoding = "windows-1251"
    expect (network:fetch c_w1251 "/win1251-no-hdr") is "Привет"

    c_sjis = network.network with url = %q, encoding = "shift_jis"
    expect (network:fetch c_sjis "/sjis-no-hdr") is "こんにちは"

    c_auto = network.network with url = %q, encoding = "auto"
    expect (network:fetch c_auto "/auto-latin1") is "© äöüß"
    expect (network:fetch c_auto "/auto-win1251") is "Привет"
    expect (network:fetch c_auto "/auto-sjis") is "こんにちは"
    expect (network:fetch c_auto "/auto-utf8") is "ä"
    expect (network:fetch c_auto "/auto-no-ct") is "plain-utf8"
    expect (network:fetch c_auto "/auto-no-charset") is "no-charset-utf8"
    expect (network:send c_auto "/auto-latin1" "ping") is "© äöüß"

    reqs = inbox of network.http_request
    port = network:serve_http 0 reqs
    spawn serve_loop reqs
    c_srv = network.network with url = "http://127.0.0.1:{port}"
    expect (network:fetch c_srv "/check") is "srv:utf-8"
    close reqs
end
`, srv.URL, srv.URL, srv.URL, srv.URL, srv.URL)

	rep, err := RunChecks(posSrc)
	if err != nil {
		t.Fatalf("RunChecks(posSrc) failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 13 {
		t.Fatalf("expected 13 passed / 0 failed checks, got %d passed / %d failed:\n%+v", rep.Passed, rep.Failed, rep.Results)
	}

	// 2. Negative case: static TypeError on non-text encoding.
	badTypeSrc := "import network\nto start\n  n = network.network with url = \"http://127.0.0.1:1\", encoding = 42\n  say n\nend\n"
	if _, pErr := ParseProgram(badTypeSrc); pErr == nil || !strings.Contains(pErr.Error(), "encoding") {
		t.Fatalf("expected static TypeError for encoding = 42, got: %v", pErr)
	}

	// 3. Negative case: RuntimeError on unknown explicit encoding.
	badEncSrc := fmt.Sprintf("import network\nto start\n  n = network.network with url = %q, encoding = \"bogus-charset-999\"\n  say (network:fetch n \"/nfd\")\nend\nstart\n", srv.URL)
	if _, rErr := EvalProgram(badEncSrc, &bytes.Buffer{}); rErr == nil || !strings.Contains(rErr.Error(), `Unknown HTTP response encoding "bogus-charset-999"`) {
		t.Fatalf("expected RuntimeError for unknown explicit encoding, got: %v", rErr)
	}

	// 4. Negative cases: auto mode server errors -> http_response.error (fetch returns "").
	autoErrSrc := fmt.Sprintf(`import network
step "auto errors"
    c_auto = network.network with url = %q, encoding = "auto"
    r_bad_cs = network:fetch c_auto "/auto-bad-charset"
    r_bad_u8 = network:fetch c_auto "/auto-bad-utf8"
    req_bad_cs = network.http_request with method = "GET", url = "%s/auto-bad-charset", encoding = "auto"
    req_bad_u8 = network.http_request with method = "GET", url = "%s/auto-bad-utf8", encoding = "auto"
end
`, srv.URL, srv.URL, srv.URL)
	autoProg, pErr := ParseProgram(autoErrSrc)
	if pErr != nil {
		t.Fatalf("ParseProgram(autoErrSrc) failed: %v", pErr)
	}
	autoEv := NewEvaluator("", autoProg, &bytes.Buffer{})
	defer autoEv.Close()
	if _, execErr := autoEv.ExecStatements(autoProg.Body, autoEv.global); execErr != nil {
		t.Fatalf("expected auto error cases to return empty string cleanly, got: %v", execErr)
	}
	if v, _ := autoEv.global.Lookup("r_bad_cs"); v != "" {
		t.Fatalf("expected empty string for unsupported server charset, got %q", FormatValue(v))
	}
	if v, _ := autoEv.global.Lookup("r_bad_u8"); v != "" {
		t.Fatalf("expected empty string for invalid UTF-8 in auto mode, got %q", FormatValue(v))
	}
	reqBadCS, _ := autoEv.global.Lookup("req_bad_cs")
	respCS, csErr := autoEv.execHTTPCall(reqBadCS.(*RecordValue), 1, 1)
	if csErr != nil {
		t.Fatalf("execHTTPCall(/auto-bad-charset) failed: %v", csErr)
	}
	if respCS.Fields["body"] != "" || !strings.Contains(FormatValue(respCS.Fields["error"]), `unsupported charset "bogus-charset-999"`) {
		t.Fatalf("expected unsupported charset error in http_response, got body=%q error=%q", respCS.Fields["body"], respCS.Fields["error"])
	}
	reqBadU8, _ := autoEv.global.Lookup("req_bad_u8")
	respU8, u8Err := autoEv.execHTTPCall(reqBadU8.(*RecordValue), 1, 1)
	if u8Err != nil {
		t.Fatalf("execHTTPCall(/auto-bad-utf8) failed: %v", u8Err)
	}
	if respU8.Fields["body"] != "" || !strings.Contains(FormatValue(respU8.Fields["error"]), "invalid UTF-8 bytes") {
		t.Fatalf("expected invalid UTF-8 error in http_response, got body=%q error=%q", respU8.Fields["body"], respU8.Fields["error"])
	}
}

func TestHTTPHeadersClientServerAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo":
			w.Header().Set("ETag", `"v1-abc"`)
			w.Header().Add("X-Custom-Id", "one")
			w.Header().Add("X-Custom-Id", "two")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "ua=%s|key=%s|accept=%s|auth=%s|ct=%s|host=%s",
				r.Header.Get("User-Agent"),
				r.Header.Get("X-API-Key"),
				r.Header.Get("Accept"),
				r.Header.Get("Authorization"),
				r.Header.Get("Content-Type"),
				r.Host,
			)
		case "/no-ua":
			_, hasUA := r.Header["User-Agent"]
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "has_ua=%v", hasUA)
		case "/blocked":
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("blocked"))
		}
	}))
	defer srv.Close()

	// 1. Positive client fetch/send, overrides (User-Agent="", Content-Type, Authorization, Host),
	//    default empty headers, and serve_http req.headers symmetry.
	posSrc := fmt.Sprintf(`import network

to handle_req req
    cid = get req.headers "x-client-id" or ""
    h = get req.headers "host" or ""
    if req.path is "/html"
        network:reply_html req 200 "<h1>ok</h1>"
        -> end
    end
    if cid is "" or h is ""
        network:reply_text req 400 "missing"
    else
        network:reply_text req 200 "{cid}|{h}"
    end
end

to serve_loop reqs
    loop
        req = take reqs
        spawn handle_req req
    end
end

test "http headers client and server symmetry"
    c_def = network.network with url = %q
    expect size c_def.headers is 0
    expect (network:fetch c_def "/no-ua") is "has_ua=true"

    c_custom = network.network with
        url     = %q
        headers = map of text by text with
            "User-Agent"    -> "ease-tool/1.0"
            "X-API-Key"     -> "secret-99"
            "Accept"        -> "application/json"
            "authorization" -> "Bearer override-token"
            "Content-Type"  -> "application/x-www-form-urlencoded"
            "Host"          -> "override.example.test"
        end
    end
    expect (network:fetch c_custom "/echo") is "ua=ease-tool/1.0|key=secret-99|accept=application/json|auth=Bearer override-token|ct=application/x-www-form-urlencoded|host=override.example.test"
    expect (network:send c_custom "/echo" '{"a":1}') is "ua=ease-tool/1.0|key=secret-99|accept=application/json|auth=Bearer override-token|ct=application/x-www-form-urlencoded|host=override.example.test"

    c_noua = network.network with
        url     = %q
        headers = map of text by text with
            "User-Agent" -> ""
        end
    end
    expect (network:fetch c_noua "/no-ua") is "has_ua=false"

    reqs = inbox of network.http_request
    port = network:serve_http 0 reqs
    spawn serve_loop reqs
    c_srv = network.network with
        url     = "http://127.0.0.1:{port}"
        headers = map of text by text with
            "X-Client-Id" -> "cli-42"
        end
    end
    expect (network:fetch c_srv "/html") is "<h1>ok</h1>"
    html_res = network:request c_srv (network.http_request with method = "GET", path = "/html")
    expect (get html_res.headers "content-type" or "") is "text/html; charset=utf-8"
    expect (network:fetch c_srv "/ping") is "cli-42|127.0.0.1:{port}"
    close reqs
end
`, srv.URL, srv.URL, srv.URL)

	rep, err := RunChecks(posSrc)
	if err != nil {
		t.Fatalf("RunChecks(posSrc) failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 8 {
		t.Fatalf("expected 8 passed / 0 failed checks, got %d passed / %d failed:\n%+v", rep.Passed, rep.Failed, rep.Results)
	}

	// 2. Response headers (lowercase keys, multi-value join, >=400 status, transport error empty map).
	respSrc := fmt.Sprintf(`import network
step "resp"
    req_ok = network.http_request with method = "GET", url = "%s/echo"
    req_403 = network.http_request with method = "GET", url = "%s/blocked"
    req_err = network.http_request with method = "GET", url = "http://127.0.0.1:1/unreachable", timeout = 0.2
end
`, srv.URL, srv.URL)
	respProg, pErr := ParseProgram(respSrc)
	if pErr != nil {
		t.Fatalf("ParseProgram(respSrc) failed: %v", pErr)
	}
	respEv := NewEvaluator("", respProg, &bytes.Buffer{})
	defer respEv.Close()
	if _, execErr := respEv.ExecStatements(respProg.Body, respEv.global); execErr != nil {
		t.Fatalf("ExecStatements(respSrc) failed: %v", execErr)
	}

	rOKVal, _ := respEv.global.Lookup("req_ok")
	respOK, err := respEv.execHTTPCall(rOKVal.(*RecordValue), 1, 1)
	if err != nil {
		t.Fatalf("execHTTPCall(/echo) failed: %v", err)
	}
	okHdrs, ok := respOK.Fields["headers"].(*MapValue)
	if !ok {
		t.Fatalf("expected *MapValue in http_response.headers, got %T", respOK.Fields["headers"])
	}
	if v, found := okHdrs.Get("etag"); !found || v != `"v1-abc"` {
		t.Fatalf("expected lowercase etag header '\"v1-abc\"', got %v (found=%v)", v, found)
	}
	if v, found := okHdrs.Get("x-custom-id"); !found || v != "one, two" {
		t.Fatalf("expected multi-value x-custom-id 'one, two', got %v (found=%v)", v, found)
	}

	r403Val, _ := respEv.global.Lookup("req_403")
	resp403, err := respEv.execHTTPCall(r403Val.(*RecordValue), 1, 1)
	if err != nil {
		t.Fatalf("execHTTPCall(/blocked) failed: %v", err)
	}
	if resp403.Fields["status"] != float64(403) {
		t.Fatalf("expected status 403, got %v", resp403.Fields["status"])
	}
	hdrs403 := resp403.Fields["headers"].(*MapValue)
	if v, found := hdrs403.Get("cf-mitigated"); !found || v != "challenge" {
		t.Fatalf("expected cf-mitigated='challenge' on 403 response, got %v (found=%v)", v, found)
	}

	rErrVal, _ := respEv.global.Lookup("req_err")
	respTransportErr, err := respEv.execHTTPCall(rErrVal.(*RecordValue), 1, 1)
	if err != nil {
		t.Fatalf("execHTTPCall(unreachable) failed: %v", err)
	}
	if respTransportErr.Fields["error"] == "" {
		t.Fatalf("expected non-empty error on unreachable host")
	}
	errHdrs, ok := respTransportErr.Fields["headers"].(*MapValue)
	if !ok || errHdrs.Len() != 0 {
		t.Fatalf("expected empty headers map on transport error, got %v", respTransportErr.Fields["headers"])
	}

	// 3. Negative cases: static TypeError for invalid headers field type.
	badTypeCases := []string{
		"import network\nto start\n  n = network.network with url = \"http://127.0.0.1:1\", headers = 42\n  say n\nend\n",
		"import network\nto start\n  m = map of number by text\n  n = network.network with url = \"http://127.0.0.1:1\", headers = m\n  say n\nend\n",
	}
	for _, src := range badTypeCases {
		if _, err := ParseProgram(src); err == nil || !strings.Contains(err.Error(), "headers") {
			t.Fatalf("expected static TypeError mentioning 'headers' for %q, got: %v", src, err)
		}
	}

	// 4. Negative cases: RuntimeError on invalid header names or CRLF/NUL values.
	badHeaderCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "empty header name",
			src:  fmt.Sprintf("import network\nto start\n  n = network.network with\n    url = %q\n    headers = map of text by text with\n      \"\" -> \"v\"\n    end\n  end\n  say (network:fetch n \"/echo\")\nend\nstart\n", srv.URL),
			want: "HTTP header name cannot be empty",
		},
		{
			name: "colon in header name",
			src:  fmt.Sprintf("import network\nto start\n  n = network.network with\n    url = %q\n    headers = map of text by text with\n      \"Bad:Name\" -> \"v\"\n    end\n  end\n  say (network:fetch n \"/echo\")\nend\nstart\n", srv.URL),
			want: "invalid HTTP header name",
		},
		{
			name: "crlf in header name",
			src:  fmt.Sprintf("import network\nto start\n  n = network.network with\n    url = %q\n    headers = map of text by text with\n      \"Bad\\r\\nName\" -> \"v\"\n    end\n  end\n  say (network:fetch n \"/echo\")\nend\nstart\n", srv.URL),
			want: "invalid HTTP header name",
		},
		{
			name: "crlf in header value",
			src:  fmt.Sprintf("import network\nto start\n  n = network.network with\n    url = %q\n    headers = map of text by text with\n      \"X-Test\" -> \"val\\r\\ninjected\"\n    end\n  end\n  say (network:fetch n \"/echo\")\nend\nstart\n", srv.URL),
			want: "forbidden control characters",
		},
	}
	for _, tc := range badHeaderCases {
		if _, err := EvalProgram(tc.src, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected RuntimeError containing %q, got: %v", tc.name, tc.want, err)
		}
	}
}

func TestNetworkRequestAndURLNormalization(t *testing.T) {
	latin1Bytes := []byte{0xA9, ' ', 0xE4, 0xF6, 0xFC, 0xDF} // "© äöüß" in ISO-8859-1

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/ok":
			w.Header().Set("X-Trace", "ok-1")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "method=%s|auth=%s|shared=%s",
				r.Method, r.Header.Get("Authorization"), r.Header.Get("X-Shared"))
		case r.URL.Path == "/v1/403":
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("denied"))
		case r.URL.Path == "/v1/429":
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("slow down"))
		case r.URL.Path == "/v1/patch" && r.Method == "PATCH":
			b, _ := io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "ct=%s|body=%s", r.Header.Get("Content-Type"), string(b))
		case r.URL.Path == "/v1/head" && r.Method == "HEAD":
			w.Header().Set("ETag", `"head-v1"`)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1/latin1":
			w.Header().Set("Content-Type", "text/plain; charset=ISO-8859-1")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(latin1Bytes)
		case r.URL.Path == "/v1/override":
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "override-auth=%s", r.Header.Get("Authorization"))
		case r.URL.Path == "/api":
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "uri=%s", r.RequestURI)
		case r.URL.Path == "/":
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "root=%s", r.RequestURI)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, "not-found=%s", r.RequestURI)
		}
	}))
	defer srv.Close()

	src := fmt.Sprintf(`import network

test "network:request full http_response, merge, PATCH/HEAD, and URL normalization"
    c = network.network with
        url      = "%s/"
        timeout  = 10
        encoding = "auto"
        headers  = map of text by text with
            "authorization" -> "Bearer old"
            "X-Shared"      -> "base"
        end
    end

    # 1. 200 OK + case-insensitive header override without mutating client
    req_ok = network.http_request with
        method  = "GET"
        path    = "/v1/ok"
        headers = map of text by text with
            "Authorization" -> "Bearer new"
        end
    end
    res_ok = network:request c req_ok
    expect res_ok.status is 200
    expect res_ok.error is ""
    expect res_ok.body is "method=GET|auth=Bearer new|shared=base"
    expect (get res_ok.headers "x-trace" or "") is "ok-1"
    expect (get c.headers "authorization" or "") is "Bearer old"

    # 2. 403 & 429 preserve status, body, and lowercase response headers
    res_403 = network:request c (network.http_request with method = "GET", path = "v1/403")
    expect res_403.status is 403
    expect res_403.body is "denied"
    expect res_403.error is ""
    expect (get res_403.headers "cf-mitigated" or "") is "challenge"

    res_429 = network:request c (network.http_request with method = "GET", path = "/v1/429")
    expect res_429.status is 429
    expect (get res_429.headers "retry-after" or "") is "5"

    # 3. Transport error returns status 0, non-empty error, empty headers
    res_err = network:request c (network.http_request with method = "GET", url = "http://127.0.0.1:1/unreachable", timeout = 0.2)
    expect res_err.status is 0
    expect res_err.error is not ""
    expect size res_err.headers is 0

    # 4. PATCH auto Content-Type and HEAD empty body + headers
    res_patch = network:request c (network.http_request with method = "PATCH", path = "/v1/patch", body = '{"k":1}')
    expect res_patch.status is 200
    expect res_patch.body is 'ct=application/json|body={"k":1}'

    res_head = network:request c (network.http_request with method = "HEAD", path = "/v1/head")
    expect res_head.status is 204
    expect res_head.body is ""
    expect (get res_head.headers "etag" or "") is '"head-v1"'

    # 5. Client encoding/timeout inheritance vs explicit req overrides
    res_latin1 = network:request c (network.http_request with method = "GET", path = "/v1/latin1")
    expect res_latin1.body is "© äöüß"

    c_tok = network.network with
        url     = "%s"
        headers = map of text by text with
            "Authorization" -> "Bearer client-tok"
        end
    end
    req_ovr = network.http_request with
        method   = "GET"
        url      = "%s/v1/override"
        timeout  = 2
        encoding = "utf-8"
        headers  = map of text by text with
            "Authorization" -> "Bearer req-tok"
        end
    end
    res_ovr = network:request c_tok req_ovr
    expect res_ovr.body is "override-auth=Bearer req-tok"

    # 6. URL slash normalization across fetch, send, and request
    c_slash = network.network with url = "%s/"
    c_plain = network.network with url = "%s"

    expect (network:fetch c_slash "/api") is "uri=/api"
    expect (network:fetch c_slash "/") is "root=/"
    expect (network:fetch c_plain "api") is "uri=/api"
    expect (network:fetch c_plain "") is "root=/"
    expect (network:fetch c_slash "") is "root=/"
    expect (network:fetch c_plain "?a=1") is "root=/?a=1"
    expect (network:fetch c_slash "?a=1") is "root=/?a=1"
    expect (network:send c_slash "/api" "x") is "uri=/api"
    expect (network:request c_plain (network.http_request with method = "GET", path = "api")).body is "uri=/api"
end
`, srv.URL, srv.URL, srv.URL, srv.URL, srv.URL)

	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 30 {
		t.Fatalf("expected 30 passed / 0 failed checks, got %d passed / %d failed:\n%+v", rep.Passed, rep.Failed, rep.Results)
	}

	// 7. Static TypeError when accessing nonexistent field on network:request result.
	badFieldSrc := `import network
to start
    c = network.network with url = "http://127.0.0.1:1"
    res = network:request c (network.http_request with method = "GET", path = "/")
    say res.nonexistent
end
`
	if _, pErr := ParseProgram(badFieldSrc); pErr == nil || !strings.Contains(pErr.Error(), "nonexistent") {
		t.Fatalf("expected static TypeError for res.nonexistent on network:request result, got: %v", pErr)
	}
}

func TestLoadSaveAndCSVMapping(t *testing.T) {
	tmpDir := t.TempDir()
	txtPath := filepath.Join(tmpDir, "notes.txt")
	binPath := filepath.Join(tmpDir, "image.bin")
	asiaCSVPath := filepath.Join(tmpDir, "export_asia.csv")
	cleanCSVPath := filepath.Join(tmpDir, "sales_clean.csv")
	badUTF8Path := filepath.Join(tmpDir, "bad.bin")
	badCSVPath := filepath.Join(tmpDir, "bad.csv")
	emptyCSVPath := filepath.Join(tmpDir, "empty.csv")
	dupCSVPath := filepath.Join(tmpDir, "dup.csv")
	nanCSVPath := filepath.Join(tmpDir, "nan.csv")

	// Write BOM + NFD text file to verify BOM stripping & NFC normalization on load.
	if err := os.WriteFile(txtPath, []byte("\uFEFFa\u0308"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Write BOM + mixed/non-ASCII CSV matching the README boundary-mapping example.
	asiaCSV := "\uFEFFProduct Name,单价 (EUR),Order Status\n" +
		"Mechanical Keyboard,89.50,paid\n" +
		"Wireless Mouse,25.00,refunded\n"
	if err := os.WriteFile(asiaCSVPath, []byte(asiaCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanCSV := "product,price,status\nKeyboard,89.50,paid\nMouse,25.00,refunded\n"
	if err := os.WriteFile(cleanCSVPath, []byte(cleanCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badUTF8Path, []byte{0xff, 0xfe, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badCSVPath, []byte("a,b\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyCSVPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dupCSVPath, []byte("id,id\n1,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nanCSVPath, []byte("product,price,status\nKeyboard,NaN,paid\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	happySrc := fmt.Sprintf(`import system

def sale_status = "paid" | "refunded"

def sales_entry
    product = ""
    price   = 0
    status  = "paid" | "refunded"
end

test "load, save, bytes, and CSV boundary mapping"
    # 1. Text load (with BOM strip + NFC) & save round-trip (save is void)
    loaded_txt = system:load %q
    expect loaded_txt is "ä"
    expect (system:load %q as text) is "ä"
    system:save %q "hello ä"
    expect system:load %q is "hello ä"

    # 2. Binary save & load as bytes (1:1 raw, including 0xFF/0xFE)
    raw_bytes = sequence 0, 137, 80, 78, 71, 255, 254
    system:save %q raw_bytes as bytes
    loaded_bytes = system:load %q as bytes
    expect loaded_bytes is raw_bytes

    # 3. CSV boundary mapping with mixed/non-ASCII headers (index + dynamic key)
    raw_rows = system:load %q as csv
    expect size raw_rows is 2
    expect get (first raw_rows) "Product Name" is "Mechanical Keyboard"
    expect get (first raw_rows) "单价 (EUR)" is "89.50"

    entries = sequence of sales_entry
    loop over raw_rows
        entry = sales_entry with
            product = get it 1
            price   = get it 2 as number
            status  = get it 3 as sale_status
        end
        entries = append entries entry
    end

    paid = filter entries where it.status is "paid"
    expect size paid is 1
    expect (first paid).product is "Mechanical Keyboard"
    expect (first paid).price is 89.5

    # 4. Direct CSV cast (`+"`as sales_entry`"+`) converts CSV numeric cells
    clean_rows = system:load %q as csv
    direct_entries = clean_rows as sales_entry
    expect size direct_entries is 2
    expect (first direct_entries).price is 89.5
end
`, txtPath, txtPath, txtPath, txtPath, binPath, binPath, asiaCSVPath, cleanCSVPath)

	report, err := RunChecks(happySrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 12 {
		t.Fatalf("expected 12 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}
	for _, tc := range []struct {
		name string
		code string
	}{
		{"bad utf8 text", fmt.Sprintf("import system\nsay (system:load %q)\n", badUTF8Path)},
		{"bad utf8 csv", fmt.Sprintf("import system\nsay (size (system:load %q as csv))\n", badUTF8Path)},
		{"bad csv", fmt.Sprintf("import system\nsay (size (system:load %q as csv))\n", badCSVPath)},
		{"empty csv", fmt.Sprintf("import system\nsay (size (system:load %q as csv))\n", emptyCSVPath)},
		{"dup csv", fmt.Sprintf("import system\nsay (size (system:load %q as csv))\n", dupCSVPath)},
		{"nan csv cast", fmt.Sprintf("import system\ndef sales_entry\n  id = 0\n  product = \"\"\n  price = 0\n  paid = \"\"\nend\nto start\n  r = system:load %q as csv\n  say (size (r as sales_entry))\nend\nstart\n", nanCSVPath)},
		{"csv row index 99", fmt.Sprintf("import system\nto start\n  r = system:load %q as csv\n  say (get (first r) 99)\nend\nstart\n", cleanCSVPath)},
		{"csv row missing key", fmt.Sprintf("import system\nto start\n  r = system:load %q as csv\n  say (get (first r) \"missing\")\nend\nstart\n", cleanCSVPath)},
		{"save bytes -1", fmt.Sprintf("import system\nto start\n  system:save %q (sequence -1) as bytes\nend\nstart\n", binPath)},
		{"save bytes 256", fmt.Sprintf("import system\nto start\n  system:save %q (sequence 256) as bytes\nend\nstart\n", binPath)},
		{"save bytes 1.5", fmt.Sprintf("import system\nto start\n  system:save %q (sequence 1.5) as bytes\nend\nstart\n", binPath)},
	} {
		if _, err := EvalProgram(tc.code, &bytes.Buffer{}); err == nil {
			t.Fatalf("expected error for %s, got nil", tc.name)
		}
	}

	// Verify static TypeError when `as bytes` is used outside `load`/`save`.
	if _, err := ParseProgram("to start\n    x = (sequence 1, 2) as bytes\n    say size x\nend\n"); err == nil || !strings.Contains(err.Error(), "can only be used with 'load <path> as bytes' or 'save <path> <data> as bytes'") {
		t.Fatalf("expected static TypeError for bare 'as bytes', got: %v", err)
	}

	// Verify specific English error messages for duplicate CSV header & NaN CSV cell.
	if _, err := EvalProgram(fmt.Sprintf("import system\nto start\n    x = system:load %q as csv\n    say size x\nend\nstart\n", dupCSVPath), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Duplicate CSV header") {
		t.Fatalf("expected Duplicate CSV header error, got: %v", err)
	}
	if _, err := EvalProgram(fmt.Sprintf("import system\ndef s\n  product = \"\"\n  price = 0\n  status = \"paid\"\nend\nto start\n    rows = system:load %q as csv\n    x = rows as s\n    say size x\nend\nstart\n", nanCSVPath), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "expected number") {
		t.Fatalf("expected NaN CSV number error, got: %v", err)
	}
}

func TestFileModules(t *testing.T) {
	dir := t.TempDir()

	// 1. Write billing.ease with constants, def, union, 0/1/2-arg verbs, and a module-local test block.
	billingPath := filepath.Join(dir, "billing.ease")
	billingSrc := `def default_tax = 0.19

def status = "open" | "paid"

def invoice
  id = ""
  net = 0
  state = "open"
end

def outcome = invoice | "empty"

to version returns text
  -> "v1"
end

to total inv returns number
  -> inv.net * (1 + default_tax)
end

to apply_tax amount rate returns number
  -> amount * (1 + rate)
end

test "module internal if should be ignored on import"
  expect 1 is 2
end
`
	if err := os.WriteFile(billingPath, []byte(billingSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Write two sibling modules with colliding names to verify encapsulation.
	aPath := filepath.Join(dir, "mod_a.ease")
	bPath := filepath.Join(dir, "mod_b.ease")
	if err := os.WriteFile(aPath, []byte("def rate = 10\ndef item\n  label = \"A\"\nend\nto tag x returns text\n  -> \"A:\" + x\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("def rate = 20\ndef item\n  label = \"B\"\nend\nto tag x returns text\n  -> \"B:\" + x\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Nested relative import test: sub/helper.ease imports ../mod_a.ease.
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(subDir, "helper.ease")
	if err := os.WriteFile(helperPath, []byte("import \"../mod_a.ease\" as ma\nto double_rate returns number\n  -> ma.rate * 2\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./billing.ease" as billing
import "./mod_a.ease" as a
import "./mod_b.ease" as b
import "./sub/helper.ease" as helper

def item
  label = "local"
end

to tag x returns text
  -> "L:" + x
end

to start
    inv = billing.invoice with id = "INV-1", net = 100
    inv2 = billing.invoice with id = "INV-1", net = 100

    raw = '[{"id": "INV-2", "net": 200, "state": "paid"}]' as json
    typed_list = raw as billing.invoice
    first_item = first typed_list

    res = (billing.invoice with id = "INV-3", net = 50) as billing.outcome
    res_label = ""
    if res is billing.invoice
      res_label = res.id
    else
      res_label = "none"
    end

    say billing:version
    say billing.default_tax
    say billing:total inv
    say billing:apply_tax 100 0.05
    if inv is billing.invoice
      say "inv_type_ok"
    end
    if inv is inv2
      say "inv_eq_ok"
    end
    if first_item.state is "paid"
      say "first_paid_ok"
    end
    say res_label
    say (a:tag "x") + "|" + (b:tag "y") + "|" + (tag "z")
    say a.rate + b.rate
    say helper:double_rate
end

start

test "main checks pass without running billing's failing test"
  inv = billing.invoice with id = "INV-1", net = 100
  inv2 = billing.invoice with id = "INV-1", net = 100
  raw = '[{"id": "INV-2", "net": 200, "state": "paid"}]' as json
  typed_list = raw as billing.invoice
  first_item = first typed_list
  expect inv is billing.invoice
  expect inv is inv2
  expect first_item.state is "paid"
  expect billing:total inv is 119
  expect billing:apply_tax 100 0.25 is 125
  expect helper:double_rate is 20
end
`
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if _, err := EvalProgramFromFile(mainSrc, mainPath, &out); err != nil {
		t.Fatalf("EvalProgramFromFile failed: %v", err)
	}
	expected := "v1\n0.19\n119\n105\ninv_type_ok\ninv_eq_ok\nfirst_paid_ok\nINV-3\nA:x|B:y|L:z\n30\n20\n"
	if out.String() != expected {
		t.Fatalf("unexpected output:\ngot:\n%s\nwant:\n%s", out.String(), expected)
	}

	report, err := RunChecksFromFile(mainSrc, mainPath)
	if err != nil {
		t.Fatalf("RunChecksFromFile failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 6 {
		t.Fatalf("expected 6 passed / 0 failed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	// Negative tests:
	// a) Missing file
	if _, err := ParseProgramFromFile("import \"./missing.ease\" as m\n", mainPath); err == nil || !strings.Contains(err.Error(), "ImportError") {
		t.Fatalf("expected ImportError for missing file, got: %v", err)
	}

	// b) Cyclic import
	cycA := filepath.Join(dir, "cyc_a.ease")
	cycB := filepath.Join(dir, "cyc_b.ease")
	_ = os.WriteFile(cycA, []byte("import \"./cyc_b.ease\" as b\n"), 0o644)
	_ = os.WriteFile(cycB, []byte("import \"./cyc_a.ease\" as a\n"), 0o644)
	if _, err := ParseProgramFromFile("import \"./cyc_b.ease\" as b\n", cycA); err == nil || !strings.Contains(err.Error(), "Cyclic import detected") {
		t.Fatalf("expected cyclic import error, got: %v", err)
	}

	// c) Dot call on module function (both without and with arguments)
	if _, err := ParseProgramFromFile("import \"./billing.ease\" as billing\nto start\n  x = billing.total\n  say x\nend\n", mainPath); err == nil || !strings.Contains(err.Error(), "Use ':' to call module functions") {
		t.Fatalf("expected ':' hint for billing.total, got: %v", err)
	}
	if _, err := ParseProgram("import system\nto start\n  cmd = system.command\n  system.run cmd\nend\n"); err == nil || !strings.Contains(err.Error(), "Use ':' to call module functions, e.g. 'system:run ...'") {
		t.Fatalf("expected ':' hint for system.run cmd, got: %v", err)
	}

	// d) Unknown module function
	if _, err := ParseProgramFromFile("import \"./billing.ease\" as billing\nto start\n  x = billing:nope\n  say x\nend\n", mainPath); err == nil || !strings.Contains(err.Error(), "has no function \"nope\"") {
		t.Fatalf("expected unknown module function error, got: %v", err)
	}

	// e) Non-exhaustive check on module union
	nonExhUnion := "import \"./billing.ease\" as billing\nto check_r x returns text\n  if x is billing.invoice -> x.id\nend\nto start\n  r = (billing.invoice with id = \"1\", net = 1) as billing.outcome\n  say check_r r\nend\n"
	if _, err := ParseProgramFromFile(nonExhUnion, mainPath); err == nil || !strings.Contains(err.Error(), "Non-exhaustive if") {
		t.Fatalf("expected non-exhaustive if error for billing.outcome, got: %v", err)
	}

	// f) Reassigning module alias
	if _, err := EvalProgramFromFile("import \"./billing.ease\" as billing\nto start\n  billing = 1\nend\n", mainPath, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "imported module alias") {
		t.Fatalf("expected module alias reassignment error, got: %v", err)
	}

	// g) `with` on module alias
	if _, err := ParseProgramFromFile("import \"./billing.ease\" as billing\nto start\n  x = billing with net = 1\n  say x\nend\n", mainPath); err == nil || !strings.Contains(err.Error(), "Cannot use 'with' on module") {
		t.Fatalf("expected with-on-module error, got: %v", err)
	}
}

func TestAskEOFLoopPreventionAndTestChecks(t *testing.T) {
	interactiveSrc := `def prompt_label = "> "

to format_cmd c returns text
  -> "{prompt_label}{c}"
end

to start
    loop
      cmd = ask prompt_label
      if cmd is "quit" -> stop
      say format_cmd cmd
    end
end
start

test "interactive loop does not hang ease test"
  expect format_cmd "help" is "> help"
end
`
	// 1. `ease test` stops top-level setup cleanly at `ask` EOF and runs all test blocks.
	report, err := RunChecks(interactiveSrc)
	if err != nil {
		t.Fatalf("RunChecks failed on interactive ask loop: %v", err)
	}
	if report.Passed != 1 || report.Failed != 0 {
		t.Fatalf("expected 1 passed / 0 failed, got %+v", report)
	}
	if _, askErr := EvalProgramWithInput("say (ask \"?\")\n", strings.NewReader(""), &bytes.Buffer{}); askErr == nil || !strings.Contains(askErr.Error(), "EOF") {
		t.Fatalf("expected EOF RuntimeError from ask, got: %v", askErr)
	}

	// 2. `ease run --ci` (headless) exits cleanly at `ask` EOF without hanging or failing.
	var headlessOut bytes.Buffer
	if _, hErr := EvalProgramHeadlessWithTrace(interactiveSrc, strings.NewReader(""), &headlessOut, nil); hErr != nil {
		t.Fatalf("EvalProgramHeadlessWithTrace failed on interactive ask loop: %v", hErr)
	}

	// 3. Regular `ease run` aborts cleanly with RuntimeError when stdin reaches EOF inside a loop.
	var runOut bytes.Buffer
	_, runErr := EvalProgramWithInput(interactiveSrc, strings.NewReader("look\n"), &runOut)
	if runErr == nil || !strings.Contains(runErr.Error(), "Unexpected end of input (EOF) in 'ask'") {
		t.Fatalf("expected RuntimeError on EOF in regular run, got: %v", runErr)
	}
	if runOut.String() != "> > look\n> " {
		t.Fatalf("expected single iteration output before EOF, got %q", runOut.String())
	}

	// 4. Trailing `def` constants after an `ask` EOF and pre-`ask` spawned workers do not break or hang `RunChecks` / headless `--ci`.
	spawnAndTrailingConstSrc := `to drain box
  loop
    v = take box
    say v
  end
end

to start
    box = inbox of text
    spawn drain box

    loop
      cmd = ask "> "
      if cmd is "q" -> stop
      put box cmd
    end
    close box
end

start

def cap = 40

test "trailing const visible and worker does not hang"
  expect cap is 40
end
`
	report2, err := RunChecks(spawnAndTrailingConstSrc)
	if err != nil {
		t.Fatalf("RunChecks failed with spawned worker + trailing const: %v", err)
	}
	if report2.Passed != 1 || report2.Failed != 0 {
		t.Fatalf("expected 1 passed / 0 failed, got %+v", report2)
	}
	if _, err := EvalProgramHeadlessWithTrace(spawnAndTrailingConstSrc, strings.NewReader(""), &bytes.Buffer{}, nil); err != nil {
		t.Fatalf("EvalProgramHeadlessWithTrace failed with spawned worker: %v", err)
	}

	// 5. Final line without trailing newline is read normally by `ask`; only the subsequent `ask` triggers EOF.
	noNewlineSrc := `to start
    first_line = ask ""
    say first_line
    second = ask ""
    say second
end
start
`
	var noNLOut bytes.Buffer
	_, noNLErr := EvalProgramWithInput(noNewlineSrc, strings.NewReader("Ada"), &noNLOut)
	if noNLErr == nil || !strings.Contains(noNLErr.Error(), "Unexpected end of input (EOF) in 'ask'") {
		t.Fatalf("expected RuntimeError on second ask after non-newline EOF line, got: %v", noNLErr)
	}
	if noNLOut.String() != "Ada\n" {
		t.Fatalf("expected first ask without trailing newline to yield Ada, got %q", noNLOut.String())
	}
}

func TestStandaloneBundleMultiFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "sub")
	sharedDir := filepath.Join(dir, "shared")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	utilPath := filepath.Join(sharedDir, "util.ease")
	if err := os.WriteFile(utilPath, []byte("to bonus x returns number\n  -> x + 5\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	combatPath := filepath.Join(subDir, "combat.ease")
	combatSrc := "import \"../shared/util.ease\" as util\ndef crit = 1.5\ndef fighter\n  hp = 100\nend\nto strike f power returns fighter\n  -> f with hp = f.hp - util:bonus (power * crit)\nend\n"
	if err := os.WriteFile(combatPath, []byte(combatSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	mainPath := filepath.Join(subDir, "main.ease")
	mainSrc := "import \"./combat.ease\" as combat\nto start\n  g = combat.fighter with hp = 30\n  hit = combat:strike g 10\n  say hit.hp\nend\nstart\ntest \"bundled\"\n  g_t = combat.fighter with hp = 30\n  hit_t = combat:strike g_t 10\n  expect hit_t.hp is 10\nend\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	hostBin := filepath.Join(dir, "host.bin")
	outBin := filepath.Join(dir, "app.bin")
	if err := os.WriteFile(hostBin, []byte("DUMMYHOST"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := BuildStandaloneExeFromFile(hostBin, mainSrc, mainPath, outBin); err != nil {
		t.Fatalf("BuildStandaloneExeFromFile failed: %v", err)
	}

	bundle, ok, err := ReadEmbeddedBundle(outBin)
	if err != nil || !ok {
		t.Fatalf("ReadEmbeddedBundle failed: ok=%v err=%v", ok, err)
	}
	if bundle.Entry != "sub/main.ease" || len(bundle.Files) != 3 {
		t.Fatalf("unexpected bundle contents: entry=%q files=%d", bundle.Entry, len(bundle.Files))
	}

	// Unpack and verify the bundled files execute and pass `test` cleanly from a fresh directory
	unpackDir := filepath.Join(dir, "unpacked")
	for rel, content := range bundle.Files {
		target := filepath.Join(unpackDir, filepath.FromSlash(rel))
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
		if wErr := os.WriteFile(target, []byte(content), 0o644); wErr != nil {
			t.Fatal(wErr)
		}
	}
	unpackedEntry := filepath.Join(unpackDir, filepath.FromSlash(bundle.Entry))
	var out bytes.Buffer
	if _, evErr := EvalProgramFromFile(bundle.Files[bundle.Entry], unpackedEntry, &out); evErr != nil {
		t.Fatalf("EvalProgramFromFile on unpacked bundle failed: %v", evErr)
	}
	if out.String() != "10\n" {
		t.Fatalf("unexpected unpacked output: got %q, want %q", out.String(), "10\n")
	}
	report, err := RunChecksFromFile(bundle.Files[bundle.Entry], unpackedEntry)
	if err != nil || report.Failed != 0 || report.Passed != 1 {
		t.Fatalf("RunChecksFromFile on unpacked bundle failed: report=%+v err=%v", report, err)
	}
}

func TestSystemModuleArgsExitAndImmutability(t *testing.T) {
	// 1. system.arguments is populated in EvalProgramWithOptions (including inside imported file modules).
	dir := t.TempDir()
	modPath := filepath.Join(dir, "cli_mod.ease")
	modSrc := `import system
to first_arg returns text
    if size system.arguments is 0 -> ""
    -> first system.arguments
end
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import system
import "./cli_mod.ease" as cli
say size system.arguments
say get system.arguments 2
say cli:first_arg
`
	var out bytes.Buffer
	_, err := EvalProgramWithOptions(mainSrc, mainPath, EvalOptions{
		Out:  &out,
		Args: []string{"--port", "8080"},
	})
	if err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	if got, want := strings.TrimSpace(strings.ReplaceAll(out.String(), "\r\n", "\n")), "2\n8080\n--port"; got != want {
		t.Fatalf("unexpected system.arguments output: got %q, want %q", got, want)
	}

	// 2. system:exit returns ExitError with exact Code / Message.
	_, errOk := EvalProgramWithOptions("import system\nsystem:exit system.ok\n", "", EvalOptions{Out: &bytes.Buffer{}})
	var exitErr *ExitError
	if !errors.As(errOk, &exitErr) || exitErr.Code != 0 || exitErr.Message != "" {
		t.Fatalf("expected ExitError{Code: 0}, got: %v", errOk)
	}

	_, errMsg := EvalProgramWithOptions("import system\nsystem:exit \"Konfiguration fehlt\"\n", "", EvalOptions{Out: &bytes.Buffer{}})
	if !errors.As(errMsg, &exitErr) || exitErr.Code != 1 || exitErr.Message != "Konfiguration fehlt" {
		t.Fatalf("expected ExitError{Code: 1, Message: 'Konfiguration fehlt'}, got: %v", errMsg)
	}

	// 3. Static rejections: reassigning system.arguments, system:exit in swarm loop, wrong type, direct sys_args/sys_exit.
	negCases := []struct {
		name string
		src  string
	}{
		{"reassign system.arguments", "import system\nsystem.arguments = list \"x\"\n"},
		{"system:exit in swarm helper", "import system\nto fail_fast x returns number\n  system:exit 1\n  -> x\nend\nxs = swarm over range 1 2 -> fail_fast it\n"},
		{"system:exit wrong static type", "import system\nsystem:exit (list 1, 2)\n"},
		{"direct sys_args", "say sys_args\n"},
		{"direct sys_exit", "sys_exit 0\n"},
		{"direct sys_run", "say sys_run 1\n"},
		{"system:run wrong arg type", "import system\nrep = system:run \"echo\"\nsay rep.code\n"},
		{"system:run result field typo", "import system\ncmd = system.command with program = \"go\"\nrep = system:run cmd\nsay rep.typo\n"},
	}
	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseProgram(tc.src); err == nil {
				t.Fatalf("expected static parse/typecheck error for %s, got nil", tc.name)
			}
		})
	}
}

func TestRollingBufferWrapAndUTF8Healing(t *testing.T) {
	// 1. Exact fit without wrap
	rb := newRollingBuffer(64)
	msg := strings.Repeat("a", 64)
	if _, err := rb.Write([]byte(msg)); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	if got := string(rb.Bytes()); got != msg {
		t.Fatalf("exact fit mismatch: got %d bytes, want 64", len(got))
	}

	// 2. Wrap-around retains the tail
	rb2 := newRollingBuffer(64)
	_, _ = rb2.Write([]byte(strings.Repeat("x", 50)))
	_, _ = rb2.Write([]byte(strings.Repeat("y", 40)))
	got2 := string(rb2.Bytes())
	want2 := strings.Repeat("x", 24) + strings.Repeat("y", 40)
	if got2 != want2 {
		t.Fatalf("wrap tail mismatch:\ngot:  %q\nwant: %q", got2, want2)
	}

	// 3. Multi-byte UTF-8 rune split across truncation boundary heals cleanly
	rb3 := newRollingBuffer(64)
	// Prefix with 63 'a's + 3-byte euro sign '€' (total 66 bytes -> drops first 2 bytes, wait:
	// let's put 1 'a' + '€' (3 bytes) + 63 'b's = 67 bytes -> drops first 3 bytes (a + 2 bytes of €),
	// leaving 1 trailing continuation byte of € followed by 63 'b's!)
	payload := "a€" + strings.Repeat("b", 63)
	_, _ = rb3.Write([]byte(payload))
	healed := rb3.Bytes()
	if !utf8.Valid(healed) {
		t.Fatalf("expected healed rolling buffer to be valid UTF-8, got %x", healed)
	}
	if got := string(healed); got != strings.Repeat("b", 63) {
		t.Fatalf("expected 63 'b's after UTF-8 boundary healing, got %q", got)
	}

	// 4. 4-byte emoji split across incremental writes heals cleanly
	rb4 := newRollingBuffer(64)
	_, _ = rb4.Write([]byte("😀" + strings.Repeat("z", 63))) // 67 bytes -> drops 3 bytes of 😀, 1 continuation byte remains
	healed4 := rb4.Bytes()
	if !utf8.Valid(healed4) || string(healed4) != strings.Repeat("z", 63) {
		t.Fatalf("expected 4-byte emoji healing to yield 63 'z's, got valid=%v str=%q", utf8.Valid(healed4), string(healed4))
	}
}

func TestSystemRunExecutionAndValidation(t *testing.T) {
	src := `import system

test "system:run captures exit 0, non-zero process_report, and rejects invalid config"
    ok_cmd = system.command with
        program = "go"
        args    = sequence "version"
    end
    expect ok_cmd.timeout is 30
    expect ok_cmd.max_mb is 10
    rep = system:run ok_cmd
    expect rep is system.process_report
    expect rep.code is 0
    expect contains rep.stdout "go version"

    # Non-zero exit code returns process_report (NOT RuntimeError)
    bad_sub = system.command with
        program = "go"
        args    = sequence "no_such_subcommand_ease_test"
    end
    bad_rep = system:run bad_sub
    expect bad_rep is system.process_report
    expect bad_rep.code > 0
    expect size bad_rep.stderr > 0
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 8 {
		t.Fatalf("expected 8 passed / 0 failed, got passed=%d failed=%d results=%+v", report.Passed, report.Failed, report.Results)
	}
	for _, cmdExpr := range []string{
		`system.command`,
		`system.command with program = ""`,
		`system.command with program = "go", timeout = 0`,
		`system.command with program = "go", max_mb = 0`,
		`system.command with program = "go", max_mb = 600`,
		`system.command with program = "definitely_missing_binary_ease_999"`,
	} {
		if _, rErr := EvalProgram("import system\nsay (system:run ("+cmdExpr+")).code\n", &bytes.Buffer{}); rErr == nil {
			t.Fatalf("expected RuntimeError for system:run (%s)", cmdExpr)
		}
	}
}

func TestSystemEnvironmentCommandStdinEnvAndRemove(t *testing.T) {
	// 1. Hermetic `ease test`: system.environment is deterministically empty
	hermeticSrc := `import system

test "system.environment is empty in ease test"
    expect system.environment is map
    expect size system.environment is 0
    expect ((get system.environment "PORT" or "8080") as number or 8080) is 8080
    expect (get system.environment "REGION" or "eu-central-1") is "eu-central-1"
end
`
	rep, err := RunChecks(hermeticSrc)
	if err != nil || rep.Failed != 0 || rep.Passed != 4 {
		t.Fatalf("hermetic system.environment failed: err=%v rep=%+v", err, rep)
	}

	// 2. EvalOptions{Env: ...}: valid entries NFC-normalized, invalid UTF-8 entries skipped, no extra parens needed
	envSrc := `import system

to start
    p = get system.environment "PORT" as number or 8080
    r = get system.environment "REGION" or "eu-central-1"
    u = get system.environment "GREET" or ""
    pos = filter system.environment where (it.value as number or -1) >= 1
    say "{p}|{r}|{u}|{size pos}"
end

start
`
	var envOut bytes.Buffer
	_, err = EvalProgramWithOptions(envSrc, "", EvalOptions{
		Out: &envOut,
		Env: []string{
			"PORT=9090",
			"REGION=us-east-1",
			"GREET=a\u0308", // NFD ä -> NFC ä
			"=emptykey",
			"BAD_UTF8=\xff\xfe",
			"BAD_\xff_KEY=val",
		},
	})
	if err != nil {
		t.Fatalf("EvalProgramWithOptions with Env failed: %v", err)
	}
	if strings.TrimSpace(envOut.String()) != "9090|us-east-1|ä|1" {
		t.Fatalf("unexpected system.environment output: %q", envOut.String())
	}

	// 3. Direct sys_env and sys_remove calls are statically forbidden
	for _, bad := range []string{"say sys_env\n", "sys_remove \"./x\"\n", "import system\nx = system:remove \"./x\"\n"} {
		if _, pErr := ParseProgram(bad); pErr == nil {
			t.Fatalf("expected TypeError for %q, got nil", bad)
		}
	}

	// 4. system.command with stdin & env (using `go env` / `gofmt` or `go version` — let's use `gofmt` for stdin piping!)
	cmdSrc := `import system

test "system.command stdin and env"
    fmt_cmd = system.command with
        program = "gofmt"
        stdin   = "package main\nfunc main()\{x:=1\}\n"
    end
    rep = system:run fmt_cmd
    expect rep.code is 0
    expect contains rep.stdout "x := 1"

    env_cmd = system.command with
        program = "go"
        args    = sequence "env", "GOPROXY"
        env     = map of text by text with
            "GOPROXY" -> "https://example.invalid"
        end
    end
    rep2 = system:run env_cmd
    expect rep2.code is 0
    expect (trim rep2.stdout) is "https://example.invalid"
end
`
	repCmd, err := RunChecks(cmdSrc)
	if err != nil {
		t.Fatalf("RunChecks command stdin/env failed: %v", err)
	}
	if repCmd.Failed != 0 || repCmd.Passed != 4 {
		t.Fatalf("expected 4 passed / 0 failed, got %+v", repCmd)
	}
	badEnvSrc := "import system\nto start\n  bad_env = system.command with\n    program = \"go\"\n    args = sequence \"version\"\n    env = map of text by text with\n      \"BAD=KEY\" -> \"1\"\n    end\n  end\n  say (system:run bad_env).code\nend\nstart\n"
	if _, eErr := EvalProgram(badEnvSrc, &bytes.Buffer{}); eErr == nil {
		t.Fatalf("expected RuntimeError for BAD=KEY env var")
	}

	// 5. system:remove (file, recursive dir, idempotent, safety guards)
	tmpDir := t.TempDir()
	targetFile := filepath.Join(tmpDir, "temp.txt")
	targetDir := filepath.Join(tmpDir, "sub", "nested")
	if wErr := os.WriteFile(targetFile, []byte("hi"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if mkErr := os.MkdirAll(targetDir, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(targetDir, "a.txt"), []byte("1"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	subDir := filepath.Join(tmpDir, "sub")
	missingPath := filepath.Join(tmpDir, "does_not_exist.txt")

	remSrc := fmt.Sprintf(`import system

test "system:remove file, dir, idempotency, and safety guards"
    system:remove %q
    expect (system:load %q or "gone") is "gone"

    system:remove %q
    expect (system:load %q or "gone") is "gone"

    # Idempotent on non-existent path
    system:remove %q
end
`, targetFile, targetFile, subDir, filepath.Join(targetDir, "a.txt"), missingPath)
	repRem, err := RunChecks(remSrc)
	if err != nil {
		t.Fatalf("RunChecks system:remove failed: %v", err)
	}
	if repRem.Failed != 0 || repRem.Passed != 2 {
		t.Fatalf("expected 2 passed / 0 failed, got %+v", repRem)
	}
	for _, badTarget := range []string{"", "   ", ".", "..", "/"} {
		if _, rErr := EvalProgram(fmt.Sprintf("import system\nsystem:remove %q\n", badTarget), &bytes.Buffer{}); rErr == nil {
			t.Fatalf("expected RuntimeError for system:remove %q", badTarget)
		}
	}
}

func TestLoadOrFallbackRuntime(t *testing.T) {
	tmpDir := t.TempDir()
	okTxt := filepath.Join(tmpDir, "ok.txt")
	okBin := filepath.Join(tmpDir, "ok.bin")
	badUTF8 := filepath.Join(tmpDir, "bad.bin")
	subDir := filepath.Join(tmpDir, "dir")
	missing := filepath.Join(tmpDir, "missing.txt")

	if err := os.WriteFile(okTxt, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(okBin, []byte{1, 2, 255}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badUTF8, []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	src := fmt.Sprintf(`import system

to panic_if_eval returns text
    x = 1 / 0
    -> "never:{x}"
end

test "load ... [as text|bytes] or fallback"
    expect (system:load %q or "fb") is "hello"
    expect (system:load %q or panic_if_eval) is "hello"
    expect (system:load %q as text or "fb") is "hello"
    expect (system:load %q or "missing") is "missing"
    expect (system:load %q as text or "missing") is "missing"
    expect (system:load %q or "is_dir") is "is_dir"

    expect (system:load %q as bytes or sequence 9) is sequence 1, 2, 255
    expect (system:load %q as bytes or sequence 9, 8) is sequence 9, 8
    expect (system:load %q as bytes or sequence of number) is sequence of number
end
`, okTxt, okTxt, okTxt, missing, missing, subDir, okBin, missing, missing)

	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks TestLoadOrFallbackRuntime failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 9 {
		t.Fatalf("expected 9 passed / 0 failed, got %+v", rep)
	}
	// Hard contract errors must NOT be swallowed by 'or'
	if _, lErr := EvalProgram("import system\nsay (system:load \"\" or \"x\")\n", &bytes.Buffer{}); lErr == nil {
		t.Fatalf("expected RuntimeError for empty path load or")
	}
	if _, lErr := EvalProgram(fmt.Sprintf("import system\nsay (system:load %q or \"x\")\n", badUTF8), &bytes.Buffer{}); lErr == nil {
		t.Fatalf("expected RuntimeError for invalid UTF-8 load or")
	}
}

func TestSystemFSAndRuntimePrimitives(t *testing.T) {
	tmpDir := t.TempDir()
	workDir := filepath.Join(tmpDir, "nested", "dir")
	fileA := filepath.Join(workDir, "a.txt")
	fileB := filepath.Join(workDir, "b.txt")
	fileC := filepath.Join(workDir, "c.txt")
	missingPath := filepath.Join(tmpDir, "missing.txt")

	src := fmt.Sprintf(`import system

to start
    # load and save are now legal non-reserved identifiers
    load = 10
    save = 20
    expect_sum = load + save

    st_missing = system:stat %q
    system:mkdir %q
    system:mkdir %q

    system:save %q "hello"
    system:append_file %q " world"
    system:copy %q %q
    system:move %q %q

    st_file = system:stat %q
    st_dir = system:stat %q
    entries = system:list %q
    content = system:load %q
    wd = system:cwd
    system:sleep 0
    system:sleep 5
    joined = join entries ","

    say "{expect_sum}|{st_missing.kind}|{st_file.kind}:{st_file.size}|{st_dir.kind}|{joined}|{content}|{size wd > 0}"
end
start
`, missingPath, workDir, workDir, fileA, fileA, fileA, fileB, fileB, fileC, fileC, workDir, workDir, fileC)

	// Avoid condition inside interpolation
	src = strings.ReplaceAll(src, `{size wd > 0}`, `{size wd}`)
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("TestSystemFSAndRuntimePrimitives failed: %v", err)
	}
	got := strings.TrimSpace(out.String())
	if !strings.HasPrefix(got, "30|missing|file:11|dir|a.txt,c.txt|hello world|") {
		t.Fatalf("unexpected output: %q", got)
	}

	// Negative sleep must fail cleanly
	if _, err := EvalProgram("import system\nto start\n  system:sleep -5\nend\nstart\n", &bytes.Buffer{}); err == nil {
		t.Fatalf("expected error for negative system:sleep")
	}
}

func TestUnknownModuleHintStdlibVsFile(t *testing.T) {
	t.Setenv("EASE_STD", "")
	_, stdErr := EvalProgram("to f\n  s = text:recover (sequence 65) \"utf-8\" \"?\"\n  say s\nend\n", &bytes.Buffer{})
	if stdErr == nil {
		t.Fatal("expected error when calling text:recover without import text")
	}
	msg := stdErr.Error()
	if !strings.Contains(msg, "Add 'import text' at the top of the file.") {
		t.Fatalf("expected stdlib import hint, got:\n%s", msg)
	}
	if strings.Contains(msg, "./text.ease") {
		t.Fatalf("did not expect ./text.ease hint for stdlib module, got:\n%s", msg)
	}

	_, fileErr := EvalProgram("to f\n  x = foo:bar 1\n  say x\nend\n", &bytes.Buffer{})
	if fileErr == nil {
		t.Fatal("expected error when calling foo:bar without import")
	}
	fmsg := fileErr.Error()
	if !strings.Contains(fmsg, `import "./foo.ease" as foo`) {
		t.Fatalf("expected file import hint for foo, got:\n%s", fmsg)
	}
}
