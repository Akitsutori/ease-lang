package ease

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInboxAddOnCloseRunsOnceAndOnAlreadyClosed(t *testing.T) {
	ib := newInboxValue("number")
	var count atomic.Int32
	ib.AddOnClose(func() { count.Add(1) })
	ib.AddOnClose(func() { count.Add(1) })
	ib.Close()
	ib.Close()
	if got := count.Load(); got != 2 {
		t.Fatalf("expected 2 onClose invocations, got %d", got)
	}
	ib.AddOnClose(func() { count.Add(1) })
	if got := count.Load(); got != 3 {
		t.Fatalf("expected immediate invocation on already-closed inbox, got %d", got)
	}
}

func TestNetServeHTTPConcurrentAndUTF8ContentLength(t *testing.T) {
	src := `import network

def api_info
    service = ""
    status  = "ok"
end

to handle_req req
    route = match req.path
        "/hello" -> "hello"
        "/json"  -> "json"
        else     -> "missing"
    end
    if route is "hello"
        network:reply_text req 200 "Grüß Gott!"
    else
        if route is "json"
            network:reply_json req 200 (api_info with service = "ease-net")
        else
            network:reply_text req 404 "not found"
        end
    end
end

to serve_loop requests
    loop
        req = take requests
        spawn handle_req req
    end
end

to start
    requests = inbox of network.http_request
    port = network:serve_http 0 requests
    spawn serve_loop requests

    api = network.network with url = "http://127.0.0.1:{port}"
    paths = sequence "/hello", "/json", "/hello", "/missing"
    bodies = swarm over paths -> network:fetch api it

    say bodies
    close requests
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "Grüß Gott!") {
		t.Fatalf("expected UTF-8 greeting in output, got %q", got)
	}
	if !strings.Contains(got, "ease-net") {
		t.Fatalf("expected JSON response in output, got %q", got)
	}
}

func TestNetServeTCPInboxEcho(t *testing.T) {
	src := `import network

to handle_client client
    loop
        line = take client.lines
        network:tcp_send client "echo:{line}\n"
        if line is "bye"
            close client.lines
        end
    end
end

to accept_clients clients
    loop
        client = take clients
        spawn handle_client client
    end
end

to start
    clients = inbox of network.tcp_client
    port = network:serve_tcp 0 clients
    spawn accept_clients clients
    say "PORT={port}"
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluatorWithInput(src, prog, strings.NewReader(""), &out)
	defer ev.Close()
	if ev.initErr != nil {
		t.Fatalf("initErr: %v", ev.initErr)
	}

	// Execute top-level statements (`clients`, `port`, `spawn accept_clients`).
	if _, execErr := ev.ExecStatements(prog.Body, ev.global); execErr != nil {
		t.Fatalf("ExecStatements failed: %v", execErr)
	}

	outStr := strings.TrimSpace(out.String())
	var port int
	if _, scanErr := fmt.Sscanf(outStr, "PORT=%d", &port); scanErr != nil || port <= 0 {
		t.Fatalf("expected valid bound port, got %q", outStr)
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		t.Fatalf("net.DialTimeout failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	_, _ = fmt.Fprint(conn, "ping\nbye\n")
	br := bufio.NewReader(conn)
	l1, err := br.ReadString('\n')
	if err != nil || l1 != "echo:ping\n" {
		t.Fatalf("expected 'echo:ping\\n', got %q (err=%v)", l1, err)
	}
	l2, err := br.ReadString('\n')
	if err != nil || l2 != "echo:bye\n" {
		t.Fatalf("expected 'echo:bye\\n', got %q (err=%v)", l2, err)
	}
}

func TestNetHeadlessCheckReturnsZeroPort(t *testing.T) {
	src := `import network

to start
    requests = inbox of network.http_request
    port = network:serve_http 8080 requests
    say port
    close requests
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &out, nil); err != nil {
		t.Fatalf("EvalProgramHeadlessWithTrace failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "0" {
		t.Fatalf("expected port 0 in headless --ci mode, got %q", out.String())
	}
}

func TestNetCloseUnblocksBlockedServersNoLeak(t *testing.T) {
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	before := runtime.NumGoroutine()

	src := `import network

to serve_loop requests
    loop
        req = take requests
        network:reply_text req 200 "ok"
    end
end

to start
    requests = inbox of network.http_request
    port = network:serve_http 0 requests
    say "PORT={port}"
    spawn serve_loop requests
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluatorWithInput(src, prog, strings.NewReader(""), &out)
	if ev.initErr != nil {
		t.Fatalf("initErr: %v", ev.initErr)
	}
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("ExecStatements failed: %v", err)
	}

	time.Sleep(50 * time.Millisecond)

	done := make(chan struct{})
	go func() {
		ev.Close()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("ev.Close() deadlocked instead of shutting down serve_http")
	}

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= before+2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	after := runtime.NumGoroutine()
	if after > before+2 {
		t.Fatalf("goroutine leak suspected: before=%d, after=%d", before, after)
	}
}

func TestHTTPCallRejectsHTTPSDowngrade(t *testing.T) {
	httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "downgraded")
	}))
	defer httpTarget.Close()

	tlsSrc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, httpTarget.URL+"/secret", http.StatusFound)
	}))
	defer tlsSrc.Close()

	ev := NewEvaluator("", nil, io.Discard)
	defer ev.Close()
	// Use TLS server's trusted transport while preserving hardened CheckRedirect.
	ev.httpClient = &http.Client{
		Transport:     tlsSrc.Client().Transport,
		CheckRedirect: checkHTTPRedirect,
	}

	reqRec := &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     tlsSrc.URL,
			"token":   "super-secret",
			"timeout": float64(5),
			"headers": NewMap("text", "text"),
		},
	}
	resp, err := ev.execHTTPCall(reqRec, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	errMsg, _ := resp.Fields["error"].(string)
	if !strings.Contains(errMsg, "downgrade") {
		t.Fatalf("expected HTTPS->HTTP downgrade error, got status=%v error=%q body=%q",
			resp.Fields["status"], errMsg, resp.Fields["body"])
	}
}

func TestHTTPCallStripsHeadersOnCrossOriginRedirect(t *testing.T) {
	var gotAuth, gotAPIKey string
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("X-API-Key")
		_, _ = io.WriteString(w, "ok-b")
	}))
	defer srvB.Close()

	var srvAURL string
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop1" {
			http.Redirect(w, r, srvAURL+"/hop2", http.StatusFound)
			return
		}
		http.Redirect(w, r, srvB.URL+"/final", http.StatusFound)
	}))
	defer srvA.Close()
	srvAURL = srvA.URL

	ev := NewEvaluator("", nil, io.Discard)
	defer ev.Close()

	hdrs := NewMap("text", "text")
	hdrs, _ = hdrs.Insert("X-API-Key", "custom-secret")
	reqRec := &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     srvA.URL + "/hop1",
			"token":   "bearer-secret",
			"timeout": float64(5),
			"headers": hdrs,
		},
	}
	resp, err := ev.execHTTPCall(reqRec, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Fields["body"] != "ok-b" {
		t.Fatalf("expected ok-b, got status=%v error=%q body=%q",
			resp.Fields["status"], resp.Fields["error"], resp.Fields["body"])
	}
	if gotAuth != "" || gotAPIKey != "" {
		t.Fatalf("expected Authorization and X-API-Key stripped on cross-origin redirect, got auth=%q apiKey=%q",
			gotAuth, gotAPIKey)
	}
}

func TestHTTPCallValidatesSchemeTimeoutAndCancel(t *testing.T) {
	ev := NewEvaluator("", nil, io.Discard)

	fileReq := &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     "file:///etc/passwd",
			"headers": NewMap("text", "text"),
		},
	}
	fileResp, err := ev.execHTTPCall(fileReq, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if errStr, _ := fileResp.Fields["error"].(string); !strings.Contains(errStr, "http:// or https://") {
		t.Fatalf("expected scheme rejection error, got %q", errStr)
	}

	nanReq := &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     "http://127.0.0.1:1/",
			"timeout": math.NaN(),
			"headers": NewMap("text", "text"),
		},
	}
	nanResp, err := ev.execHTTPCall(nanReq, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if errStr, _ := nanResp.Fields["error"].(string); !strings.Contains(errStr, "finite") {
		t.Fatalf("expected finite timeout error, got %q", errStr)
	}

	release := make(chan struct{})
	defer close(release)
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slowSrv.Close()

	go func() {
		time.Sleep(60 * time.Millisecond)
		ev.Close()
	}()

	start := time.Now()
	hangReq := &RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     slowSrv.URL,
			"timeout": float64(99999),
			"headers": NewMap("text", "text"),
		},
	}
	hangResp, err := ev.execHTTPCall(hangReq, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("expected ev.Close() to cancel hanging HTTP request promptly")
	}
	if errStr, _ := hangResp.Fields["error"].(string); errStr == "" {
		t.Fatalf("expected cancellation error on aborted HTTP request")
	}
}

func TestHTTPRedirectSSRFPolicy(t *testing.T) {
	pubReq, _ := http.NewRequest("GET", "https://example.com/start", nil)
	blockedTargets := []string{
		"https://127.0.0.1/admin",
		"https://169.254.169.254/latest/meta-data/",
		"https://10.0.0.1/internal",
		"https://[::ffff:127.0.0.1]/admin",
		"https://localhost/admin",
	}
	for _, target := range blockedTargets {
		u, _ := url.Parse(target)
		nextReq := &http.Request{URL: u, Header: make(http.Header)}
		if err := checkHTTPRedirect(nextReq, []*http.Request{pubReq}); err == nil {
			t.Fatalf("expected redirect from public host to %s to be blocked", target)
		}
	}

	localOrigin, _ := http.NewRequest("GET", "http://127.0.0.1:8080/a", nil)
	localTarget, _ := url.Parse("http://127.0.0.1:8081/b")
	if err := checkHTTPRedirect(&http.Request{URL: localTarget, Header: make(http.Header)}, []*http.Request{localOrigin}); err != nil {
		t.Fatalf("expected local->local redirect to remain allowed, got %v", err)
	}
}

func TestNetServeTCPUnregistersInboxesOnDisconnect(t *testing.T) {
	src := `import network

to handle_client c
    loop
        line = take c.lines
        network:tcp_send c "ok:{line}\n"
    end
end

to accept_clients clients
    loop
        client = take clients
        spawn handle_client client
    end
end

to start
    clients = inbox of network.tcp_client
    port = network:serve_tcp 0 clients
    spawn accept_clients clients
    say "PORT={port}"
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluatorWithInput(src, prog, strings.NewReader(""), &out)
	defer ev.Close()
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("ExecStatements failed: %v", err)
	}
	var port int
	if _, err := fmt.Sscanf(strings.TrimSpace(out.String()), "PORT=%d", &port); err != nil || port <= 0 {
		t.Fatalf("expected valid port, got %q", out.String())
	}

	ev.rt.mu.Lock()
	baseInboxes := len(ev.rt.inboxes)
	ev.rt.mu.Unlock()

	for range 5 {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
		if err != nil {
			t.Fatalf("dial failed: %v", err)
		}
		_, _ = fmt.Fprint(c, "hi\n")
		_, _ = bufio.NewReader(c).ReadString('\n')
		_ = c.Close()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ev.rt.mu.Lock()
		cur := len(ev.rt.inboxes)
		ev.rt.mu.Unlock()
		if cur <= baseInboxes {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	ev.rt.mu.Lock()
	final := len(ev.rt.inboxes)
	ev.rt.mu.Unlock()
	t.Fatalf("expected rt.inboxes to return to %d after disconnects, got %d", baseInboxes, final)
}

func TestNetServeHTTPConnectionLimit(t *testing.T) {
	src := `import network

to serve_loop requests
    loop
        req = take requests
        network:reply_text req 200 "ok"
    end
end

to start
    requests = inbox of network.http_request
    port = network:serve_http 0 requests
    spawn serve_loop requests
    say "PORT={port}"
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	ev := NewEvaluatorWithInput(src, prog, strings.NewReader(""), &out)
	defer ev.Close()
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("ExecStatements failed: %v", err)
	}
	var port int
	if _, err := fmt.Sscanf(strings.TrimSpace(out.String()), "PORT=%d", &port); err != nil || port <= 0 {
		t.Fatalf("expected valid port, got %q", out.String())
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	conns := make([]net.Conn, 0, maxNetConns)
	for i := range maxNetConns {
		c, dialErr := net.DialTimeout("tcp", addr, 2*time.Second)
		if dialErr != nil {
			t.Fatalf("dial %d failed: %v", i, dialErr)
		}
		conns = append(conns, c)
	}
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()

	extra, dialErr := net.DialTimeout("tcp", addr, 2*time.Second)
	if dialErr != nil {
		t.Fatalf("dial extra failed: %v", dialErr)
	}
	defer func() { _ = extra.Close() }()
	_ = extra.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.WriteString(extra, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
	buf, _ := io.ReadAll(extra)
	if len(buf) != 0 {
		t.Fatalf("expected excess connection to be closed immediately, got %q", string(buf))
	}
}
