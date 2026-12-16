package ease

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	maxDebugConns     = 8
	debugAuthTimeout  = 10 * time.Second
	debugIdleTimeout  = 10 * time.Minute
	debugWriteTimeout = 10 * time.Second
)

var httpRequestPrefixes = []string{
	"GET ", "POST ", "PUT ", "HEAD ", "OPTIONS ", "DELETE ", "PATCH ", "CONNECT ", "TRACE ",
}

type debugServer struct {
	svc   *Service
	ln    net.Listener
	addr  string
	port  int
	token string

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

func generateDebugToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate debug token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

func startDebugServer(svc *Service, port int, token string) (*debugServer, error) {
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("debug port %d out of range (0..65535)", port)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		var err error
		token, err = generateDebugToken()
		if err != nil {
			return nil, err
		}
	}
	// Strictly bind loopback 127.0.0.1 only, never 0.0.0.0.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	ds := &debugServer{
		svc:   svc,
		ln:    ln,
		addr:  ln.Addr().String(),
		port:  actualPort,
		token: token,
		conns: make(map[net.Conn]struct{}),
	}
	ds.wg.Add(1)
	go ds.acceptLoop()
	return ds, nil
}

func (ds *debugServer) logPanic(where string, r any) {
	if ds != nil && ds.svc != nil {
		ds.svc.logEvent("debug_panic", map[string]any{"where": where, "panic": fmt.Sprintf("%v", r)},
			fmt.Sprintf("[serve] debug %s panic: %v", where, r), true)
	}
}

func (ds *debugServer) acceptLoop() {
	defer ds.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			ds.logPanic("accept", r)
		}
	}()
	for {
		conn, err := ds.ln.Accept()
		if err != nil {
			return
		}
		ds.mu.Lock()
		if ds.closed {
			ds.mu.Unlock()
			_ = conn.Close()
			return
		}
		if len(ds.conns) >= maxDebugConns {
			ds.mu.Unlock()
			_ = conn.Close()
			continue
		}
		ds.conns[conn] = struct{}{}
		ds.mu.Unlock()

		ds.wg.Add(1)
		go ds.handleConn(conn)
	}
}

func (ds *debugServer) writeLine(conn net.Conn, format string, args ...any) {
	_ = conn.SetWriteDeadline(time.Now().Add(debugWriteTimeout))
	_, _ = fmt.Fprintf(conn, format+"\n", args...)
}

func isHTTPRequestLine(line string) bool {
	trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
	if strings.Contains(trimmed, "HTTP/") {
		return true
	}
	for _, prefix := range httpRequestPrefixes {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func (ds *debugServer) authenticateConn(conn net.Conn, scanner *bufio.Scanner) bool {
	_ = conn.SetReadDeadline(time.Now().Add(debugAuthTimeout))
	if !scanner.Scan() {
		return false
	}
	rawLine := strings.TrimRight(scanner.Text(), "\r")
	if isHTTPRequestLine(rawLine) {
		return false
	}
	trimmed := strings.TrimSpace(rawLine)
	got, ok := strings.CutPrefix(trimmed, ":auth ")
	if !ok {
		ds.writeLine(conn, "error: authentication required")
		return false
	}
	got = strings.TrimSpace(got)
	if subtle.ConstantTimeCompare([]byte(got), []byte(ds.token)) != 1 {
		ds.writeLine(conn, "error: authentication required")
		return false
	}
	ds.writeLine(conn, "ok: authenticated")
	return true
}

func (ds *debugServer) handleDebugCommand(conn net.Conn, trimmed string, pending *strings.Builder) (handled bool, quit bool) {
	switch trimmed {
	case "":
		return true, false
	case ":help":
		ds.writeLine(conn, "Commands:")
		ds.writeLine(conn, "  :help    - Show available debug commands")
		ds.writeLine(conn, "  :status  - Show active listeners, workers, and inboxes")
		ds.writeLine(conn, "  :funcs   - List loaded 'to' functions")
		ds.writeLine(conn, "  :reload  - Hot-reload the entry file cleanly")
		ds.writeLine(conn, "  :quit    - Close this debug session")
		ds.writeLine(conn, "  <ease>   - Evaluate Ease code or 'to name args returns <type> -> expr'")
		return true, false
	case ":status":
		ds.writeStatus(conn)
		return true, false
	case ":funcs":
		ds.writeFuncs(conn)
		return true, false
	case ":reload":
		if err := ds.svc.HotReloadFile(ds.svc.entryPath); err != nil {
			ds.writeLine(conn, "error: %v", err)
		} else {
			ds.writeLine(conn, "ok: reloaded %s", ds.svc.entryPath)
		}
		return true, false
	case ":quit", ":exit":
		ds.writeLine(conn, "bye")
		return true, true
	case ":reset":
		pending.Reset()
		ds.writeLine(conn, "ok: buffer cleared")
		return true, false
	default:
		return false, false
	}
}

func (ds *debugServer) handleConn(conn net.Conn) {
	defer ds.wg.Done()
	defer func() {
		ds.mu.Lock()
		delete(ds.conns, conn)
		ds.mu.Unlock()
		_ = conn.Close()
	}()
	defer func() {
		if r := recover(); r != nil {
			ds.logPanic("session", r)
		}
	}()

	entryPath := ""
	if ds.svc != nil {
		entryPath = ds.svc.entryPath
	}
	ds.writeLine(conn, "ease debug ready (%s) — type :help", entryPath)

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	if !ds.authenticateConn(conn, scanner) {
		return
	}

	var pending strings.Builder
	for {
		_ = conn.SetReadDeadline(time.Now().Add(debugIdleTimeout))
		if !scanner.Scan() {
			break
		}
		rawLine := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(rawLine)

		if pending.Len() == 0 {
			handled, quit := ds.handleDebugCommand(conn, trimmed, &pending)
			if quit {
				return
			}
			if handled {
				continue
			}
		}

		if pending.Len() > 0 {
			pending.WriteByte('\n')
		}
		pending.WriteString(rawLine)
		chunk := pending.String()

		res, err := ds.svc.EvalDebugChunk(chunk)
		if err != nil {
			if IsIncompleteBlockError(err) {
				continue
			}
			pending.Reset()
			ds.writeLine(conn, "error: %v", err)
			continue
		}
		pending.Reset()
		if res != "" {
			ds.writeLine(conn, "%s", res)
		} else {
			ds.writeLine(conn, "ok")
		}
	}
	if err := scanner.Err(); err != nil {
		ds.writeLine(conn, "error: %v", err)
	}
}

func (ds *debugServer) writeStatus(conn net.Conn) {
	listeners := ds.svc.Listeners()
	workers := ds.svc.ActiveWorkers()
	inboxes := ds.svc.Inboxes()

	ds.writeLine(conn, "listeners: %d, workers: %d, inboxes: %d", len(listeners), workers, len(inboxes))
	for _, l := range listeners {
		ds.writeLine(conn, "  listener %s (%s) %s", l.ID, l.Kind, l.Addr)
	}
	for _, ib := range inboxes {
		state := "open"
		if ib.Closed {
			state = "closed"
		}
		ds.writeLine(conn, "  inbox %s: inbox<%s> (buffered=%d, %s)", ib.Name, ib.ElemType, ib.Buffered, state)
	}
}

func (ds *debugServer) writeFuncs(conn net.Conn) {
	funcs := ds.svc.Funcs()
	ds.writeLine(conn, "functions: %d", len(funcs))
	for _, fn := range funcs {
		params := ""
		if len(fn.Params) > 0 {
			params = " " + strings.Join(fn.Params, " ")
		}
		ds.writeLine(conn, "  to %s%s", fn.Name, params)
	}
}

func (ds *debugServer) close() {
	if ds == nil {
		return
	}
	ds.mu.Lock()
	already := ds.closed
	ds.closed = true
	conns := make([]net.Conn, 0, len(ds.conns))
	for c := range ds.conns {
		conns = append(conns, c)
	}
	ds.conns = make(map[net.Conn]struct{})
	ds.mu.Unlock()

	if !already {
		_ = ds.ln.Close()
		for _, c := range conns {
			_ = c.Close()
		}
	}
	ds.wg.Wait()
}
