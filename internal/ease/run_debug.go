package ease

import (
	"bufio"
	"crypto/subtle"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type debugInputEvent struct {
	Key        string
	Keys       []string
	HasMouseX  bool
	MouseX     int
	HasMouseY  bool
	MouseY     int
	MouseDX    int
	MouseDY    int
	HasMouseDn bool
	MouseDown  int
	WheelX     float64
	WheelY     float64
	Close      bool
	Remaining  int
}

type debugStdinReader struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	closed bool
}

func newDebugStdinReader() *debugStdinReader {
	r := &debugStdinReader{}
	r.cond = sync.NewCond(&r.mu)
	return r
}

func (r *debugStdinReader) WriteLine(line string) {
	r.mu.Lock()
	if !r.closed {
		r.buf = append(r.buf, line...)
		r.buf = append(r.buf, '\n')
		r.cond.Broadcast()
	}
	r.mu.Unlock()
}

func (r *debugStdinReader) Close() {
	r.mu.Lock()
	r.closed = true
	r.cond.Broadcast()
	r.mu.Unlock()
}

func (r *debugStdinReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.buf) == 0 && !r.closed {
		r.cond.Wait()
	}
	if len(r.buf) == 0 && r.closed {
		return 0, io.EOF
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

// RunDebugServer provides a token-protected loopback debug, EFRAME inspection,
// and input-injection interface for any `ease run` program.
type RunDebugServer struct {
	filePath string
	ln       net.Listener
	addr     string
	port     int
	token    string
	ctrl     *DebugController
	stdin    *debugStdinReader

	mu          sync.Mutex
	cond        *sync.Cond
	conns       map[net.Conn]struct{}
	closed      bool
	wg          sync.WaitGroup
	holdFrames  bool
	frameBudget int
	frameCount  int
	lastFrame   *debugFrameSnapshot
	prevFrame   *debugFrameSnapshot
	inputQueue  []debugInputEvent
	virtualMX   int
	virtualMY   int
	virtualMDn  int
	lastKeys    map[string]bool
	aborted     bool
	programDone bool
}

// StartRunDebugServer binds strictly to 127.0.0.1:<port> with a random auth token.
func StartRunDebugServer(filePath string, port int, headless bool) (*RunDebugServer, error) {
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("debug port %d out of range (0..65535)", port)
	}
	token, err := generateDebugToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	s := &RunDebugServer{
		filePath:   filePath,
		ln:         ln,
		addr:       ln.Addr().String(),
		port:       actualPort,
		token:      token,
		ctrl:       NewDebugController(false, nil),
		stdin:      newDebugStdinReader(),
		conns:      make(map[net.Conn]struct{}),
		holdFrames: headless,
	}
	s.cond = sync.NewCond(&s.mu)
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// Addr returns the bound loopback address (e.g. "127.0.0.1:7889").
func (s *RunDebugServer) Addr() string { return s.addr }

// Token returns the required :auth token.
func (s *RunDebugServer) Token() string { return s.token }

// Controller returns the attached DebugController for breakpoints/stepping/eval.
func (s *RunDebugServer) Controller() *DebugController { return s.ctrl }

// StdinReader returns an io.Reader fed by `:stdin <line>` commands.
func (s *RunDebugServer) StdinReader() io.Reader { return s.stdin }

// MarkDone notifies waiting debug clients that the program has finished executing.
func (s *RunDebugServer) MarkDone() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.programDone = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Close terminates the debug server and releases all waiting goroutines.
func (s *RunDebugServer) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	already := s.closed
	s.closed = true
	s.aborted = true
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.conns = make(map[net.Conn]struct{})
	s.cond.Broadcast()
	s.mu.Unlock()

	s.stdin.Close()
	if s.ctrl != nil {
		s.ctrl.Abort()
	}
	if !already {
		_ = s.ln.Close()
		for _, c := range conns {
			_ = c.Close()
		}
	}
	s.wg.Wait()
}

// RecordAndWaitFrame stores the rendered scene/pixel snapshot and, in headless
// hold mode, waits until `:stepframe` releases the next frame budget.
func (s *RunDebugServer) RecordAndWaitFrame(sc screenScene) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.frameCount++
	snap := newFrameSnapshot(s.frameCount, sc)
	s.prevFrame = s.lastFrame
	s.lastFrame = snap
	s.cond.Broadcast()

	if s.holdFrames && !s.aborted {
		for s.holdFrames && s.frameBudget <= 0 && !s.aborted {
			s.cond.Wait()
		}
		if s.frameBudget > 0 {
			s.frameBudget--
		}
	}
	s.mu.Unlock()
}

func (s *RunDebugServer) applyInputEventLocked(st screenFrameState, ev debugInputEvent, overlay bool) screenFrameState {
	if ev.Key != "" {
		st.Key = ev.Key
	}
	if len(ev.Keys) > 0 {
		if overlay {
			st.Keys = append(st.Keys, ev.Keys...)
		} else {
			st.Keys = append([]string(nil), ev.Keys...)
		}
		if st.Key == "" {
			st.Key = ev.Keys[0]
		}
	} else if ev.Key != "" {
		if overlay {
			st.Keys = append(st.Keys, ev.Key)
		} else {
			st.Keys = []string{ev.Key}
		}
	}
	if ev.HasMouseX {
		s.virtualMX = ev.MouseX
	}
	if ev.HasMouseY {
		s.virtualMY = ev.MouseY
	}
	s.virtualMX += ev.MouseDX
	s.virtualMY += ev.MouseDY
	if ev.HasMouseDn {
		s.virtualMDn = ev.MouseDown
	}
	if !overlay || ev.HasMouseX || ev.MouseDX != 0 {
		st.MouseX = s.virtualMX
	}
	if !overlay || ev.HasMouseY || ev.MouseDY != 0 {
		st.MouseY = s.virtualMY
	}
	if !overlay || ev.HasMouseDn {
		st.MouseDown = s.virtualMDn
	}
	if !overlay || ev.WheelX != 0 {
		st.WheelX = ev.WheelX
	}
	if !overlay || ev.WheelY != 0 {
		st.WheelY = ev.WheelY
	}
	return st
}

func (s *RunDebugServer) emitEventDiffsLocked(events *InboxValue, st screenFrameState, prevMX, prevMY, prevMDn int) {
	curKeys := make(map[string]bool, len(st.Keys))
	for _, k := range st.Keys {
		curKeys[k] = true
		if !s.lastKeys[k] {
			events.TryPut(newScreenEventRecord("key", k, st.MouseX, st.MouseY))
			events.TryPut(newScreenEventRecord("key_down", k, st.MouseX, st.MouseY))
		}
	}
	for k := range s.lastKeys {
		if !curKeys[k] {
			events.TryPut(newScreenEventRecord("key_up", k, st.MouseX, st.MouseY))
		}
	}
	s.lastKeys = curKeys
	if st.MouseDown == 1 && prevMDn == 0 {
		events.TryPut(newScreenEventRecord("click", "left", st.MouseX, st.MouseY))
		events.TryPut(newScreenEventRecord("mouse_down", "left", st.MouseX, st.MouseY))
	} else if st.MouseDown == 0 && prevMDn == 1 {
		events.TryPut(newScreenEventRecord("mouse_up", "left", st.MouseX, st.MouseY))
	}
	if st.MouseX != prevMX || st.MouseY != prevMY {
		events.TryPut(newScreenEventRecord("move", "", st.MouseX, st.MouseY))
	}
	if st.WheelX != 0 || st.WheelY != 0 {
		events.TryPut(newScreenEventRecord("wheel", "", int(st.WheelX), int(st.WheelY)))
	}
}

func (s *RunDebugServer) applyQueuedInputLocked(st screenFrameState, events *InboxValue, overlay bool) screenFrameState {
	prevMX, prevMY, prevMDn := s.virtualMX, s.virtualMY, s.virtualMDn
	if len(s.inputQueue) > 0 {
		ev := s.inputQueue[0]
		if ev.Close {
			st.Status = "closed"
			s.inputQueue = s.inputQueue[1:]
			if events != nil {
				events.TryPut(newScreenEventRecord("close", "", prevMX, prevMY))
				events.Close()
			}
			return st
		}
		st = s.applyInputEventLocked(st, ev, overlay)
		ev.Remaining--
		if ev.Remaining <= 0 {
			s.inputQueue = s.inputQueue[1:]
		} else {
			s.inputQueue[0] = ev
		}
	}
	if events != nil {
		s.emitEventDiffsLocked(events, st, prevMX, prevMY, prevMDn)
	}
	return st
}

// NextHeadlessFrameState builds the next synthetic FrameState from the input queue.
func (s *RunDebugServer) NextHeadlessFrameState(events *InboxValue) screenFrameState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.aborted {
		return screenFrameState{Status: "closed", Keys: []string{}}
	}
	st := screenFrameState{
		Status:    "open",
		Keys:      []string{},
		MouseX:    s.virtualMX,
		MouseY:    s.virtualMY,
		MouseDown: s.virtualMDn,
	}
	return s.applyQueuedInputLocked(st, events, false)
}

// OverlayInput overlays queued synthetic input (if any) on top of a live window FrameState.
func (s *RunDebugServer) OverlayInput(st screenFrameState) screenFrameState {
	if s == nil {
		return st
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyQueuedInputLocked(st, nil, true)
}

func (s *RunDebugServer) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed || len(s.conns) >= maxDebugConns {
			s.mu.Unlock()
			_ = conn.Close()
			if s.closed {
				return
			}
			continue
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

func (s *RunDebugServer) writeLine(conn net.Conn, format string, args ...any) {
	_ = conn.SetWriteDeadline(time.Now().Add(debugWriteTimeout))
	_, _ = fmt.Fprintf(conn, format+"\n", args...)
}

func (s *RunDebugServer) authenticateConn(conn net.Conn, scanner *bufio.Scanner) bool {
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
		s.writeLine(conn, "error: authentication required")
		return false
	}
	got = strings.TrimSpace(got)
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		s.writeLine(conn, "error: authentication required")
		return false
	}
	s.writeLine(conn, "ok: authenticated")
	return true
}

func (s *RunDebugServer) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()

	s.writeLine(conn, "ease run debug ready (%s) — type :help", s.filePath)
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if !s.authenticateConn(conn, scanner) {
		return
	}

	for {
		_ = conn.SetReadDeadline(time.Now().Add(debugIdleTimeout))
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(strings.TrimRight(scanner.Text(), "\r"))
		if line == "" {
			continue
		}
		if s.handleCommand(conn, line) {
			return
		}
	}
}

func (s *RunDebugServer) handleCommand(conn net.Conn, line string) (quit bool) {
	parts := strings.Fields(line)
	cmd := parts[0]
	args := parts[1:]

	switch cmd {
	case ":help":
		s.writeLine(conn, "Commands:")
		s.writeLine(conn, "  :status                                   - Frame count, hold mode, queue, mouse")
		s.writeLine(conn, "  :scene                                    - Structured scene/HUD summary")
		s.writeLine(conn, "  :frame [exact|q16|depth|diff] [w [h]]     - EFRAME Palette+RLE snapshot")
		s.writeLine(conn, "  :frame crop <x> <y> <w> <h> [exact|q16|depth]")
		s.writeLine(conn, "  :frame png <path>                         - Write raw PNG snapshot")
		s.writeLine(conn, "  :input key=<k> keys=<a,b> mouse_dx=<n> mouse_dy=<n> mouse_x=<n> mouse_y=<n> mouse_down=0|1 close frames=<n>")
		s.writeLine(conn, "  :clearinput                               - Clear queued synthetic input")
		s.writeLine(conn, "  :stepframe [n]                            - Advance n frames (default 1) and wait")
		s.writeLine(conn, "  :freerun / :hold                          - Toggle automatic frame pause")
		s.writeLine(conn, "  :stdin <line>                             - Feed a line to program stdin ('ask')")
		s.writeLine(conn, "  :pause / :continue / :step                - Execution debugger control")
		s.writeLine(conn, "  :stack / :eval <expr>                     - Inspect stack or evaluate when paused")
		s.writeLine(conn, "  :quit                                     - Close debug connection")
		s.writeLine(conn, "END")
		return false

	case ":status":
		s.mu.Lock()
		fc := s.frameCount
		hold := s.holdFrames
		qlen := len(s.inputQueue)
		mx, my, md := s.virtualMX, s.virtualMY, s.virtualMDn
		hasBuf := s.lastFrame != nil && s.lastFrame.Width > 0
		w, h := 0, 0
		if hasBuf {
			w, h = s.lastFrame.Width, s.lastFrame.Height
		}
		s.mu.Unlock()
		s.writeLine(conn, "file=%s frames=%d hold=%t buffer=%dx%d input_queue=%d mouse=(%d,%d) down=%d",
			s.filePath, fc, hold, w, h, qlen, mx, my, md)
		return false

	case ":scene":
		s.mu.Lock()
		snap := s.lastFrame
		s.mu.Unlock()
		if snap == nil {
			s.writeLine(conn, "SCENE none\nEND")
			return false
		}
		s.writeLine(conn, "%s\nEND", formatSceneSummary(&snap.Scene))
		return false

	case ":frame":
		s.handleFrameCmd(conn, args)
		return false

	case ":input":
		ev, err := parseDebugInputArgs(args)
		if err != nil {
			s.writeLine(conn, "error: %v", err)
			return false
		}
		s.mu.Lock()
		s.inputQueue = append(s.inputQueue, ev)
		qlen := len(s.inputQueue)
		s.mu.Unlock()
		s.writeLine(conn, "ok: queued (remaining=%d, queue=%d)", ev.Remaining, qlen)
		return false

	case ":clearinput":
		s.mu.Lock()
		s.inputQueue = nil
		s.mu.Unlock()
		s.writeLine(conn, "ok: input queue cleared")
		return false

	case ":stepframe":
		n := 1
		if len(args) > 0 {
			parsed, err := strconv.Atoi(args[0])
			if err != nil || parsed < 1 {
				s.writeLine(conn, "error: invalid frame count %q", args[0])
				return false
			}
			n = parsed
		}
		s.mu.Lock()
		start := s.frameCount
		target := start + n
		s.frameBudget += n
		s.cond.Broadcast()
		deadline := time.Now().Add(15 * time.Second)
		for s.frameCount < target && !s.aborted && !s.programDone && time.Now().Before(deadline) {
			s.mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			s.mu.Lock()
		}
		cur := s.frameCount
		done := s.programDone
		s.mu.Unlock()
		if done && cur < target {
			s.writeLine(conn, "ok: frame=%d (advanced=%d/%d, exited=true)", cur, cur-start, n)
		} else {
			s.writeLine(conn, "ok: frame=%d (advanced=%d/%d)", cur, cur-start, n)
		}
		return false

	case ":freerun":
		s.mu.Lock()
		s.holdFrames = false
		s.cond.Broadcast()
		s.mu.Unlock()
		s.writeLine(conn, "ok: hold=false")
		return false

	case ":hold":
		s.mu.Lock()
		s.holdFrames = true
		s.mu.Unlock()
		s.writeLine(conn, "ok: hold=true")
		return false

	case ":stdin":
		text := strings.TrimPrefix(line, ":stdin")
		text = strings.TrimPrefix(text, " ")
		s.stdin.WriteLine(text)
		s.writeLine(conn, "ok: stdin queued")
		return false

	case ":pause":
		s.ctrl.Pause()
		s.writeLine(conn, "ok: pause requested")
		return false

	case ":continue":
		s.ctrl.Continue()
		s.writeLine(conn, "ok: continued")
		return false

	case ":step":
		s.ctrl.StepOver()
		s.writeLine(conn, "ok: step over")
		return false

	case ":stack":
		frames := s.ctrl.StackTrace()
		for _, f := range frames {
			s.writeLine(conn, "#%d %s (%s:%d:%d)", f.ID, f.Name, f.Source, f.Line, f.Col)
		}
		s.writeLine(conn, "END")
		return false

	case ":eval":
		expr := strings.TrimSpace(strings.TrimPrefix(line, ":eval"))
		dv, err := s.ctrl.EvaluateInFrame(0, expr)
		if err != nil {
			s.writeLine(conn, "error: %v", err)
			return false
		}
		s.writeLine(conn, "%s (%s)", dv.Value, dv.Type)
		return false

	case ":quit", ":exit":
		s.writeLine(conn, "bye")
		return true

	default:
		s.writeLine(conn, "error: unknown command %q (type :help)", cmd)
		return false
	}
}

func (s *RunDebugServer) handleFrameCmd(conn net.Conn, args []string) {
	s.mu.Lock()
	snap := s.lastFrame
	prev := s.prevFrame
	s.mu.Unlock()

	if len(args) > 0 && args[0] == "png" {
		if len(args) < 2 {
			s.writeLine(conn, "error: usage :frame png <path>")
			return
		}
		if err := saveFramePNG(snap, args[1]); err != nil {
			s.writeLine(conn, "error: %v", err)
			return
		}
		s.writeLine(conn, "ok: saved %s", args[1])
		return
	}

	opts := eframeOptions{Mode: "q16", DiffMode: "q16"}
	if len(args) > 0 && args[0] == "crop" {
		if len(args) < 5 {
			s.writeLine(conn, "error: usage :frame crop <x> <y> <w> <h> [exact|q16|depth]")
			return
		}
		x, err1 := strconv.Atoi(args[1])
		y, err2 := strconv.Atoi(args[2])
		w, err3 := strconv.Atoi(args[3])
		h, err4 := strconv.Atoi(args[4])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || w <= 0 || h <= 0 {
			s.writeLine(conn, "error: invalid crop rect")
			return
		}
		opts.HasCrop = true
		opts.CropX, opts.CropY, opts.CropW, opts.CropH = x, y, w, h
		opts.Mode = "exact"
		if len(args) >= 6 {
			opts.Mode = args[5]
		}
	} else {
		idx := 0
		if len(args) > idx {
			switch args[idx] {
			case "exact", "q16", "depth", "diff":
				opts.Mode = args[idx]
				idx++
			}
		}
		if len(args) > idx {
			if w, err := strconv.Atoi(args[idx]); err == nil && w > 0 {
				opts.OutW = w
				idx++
			}
		}
		if len(args) > idx {
			if h, err := strconv.Atoi(args[idx]); err == nil && h > 0 {
				opts.OutH = h
			}
		}
	}
	s.writeLine(conn, "%s", encodeEFrame(snap, prev, opts))
}

func parseDebugInputArgs(args []string) (debugInputEvent, error) {
	ev := debugInputEvent{Remaining: 1}
	if len(args) == 0 {
		return ev, fmt.Errorf("missing input fields")
	}
	for _, tok := range args {
		if tok == "close" {
			ev.Close = true
			continue
		}
		k, v, ok := strings.Cut(tok, "=")
		if !ok {
			return ev, fmt.Errorf("invalid token %q (expected key=val)", tok)
		}
		switch k {
		case "key":
			ev.Key = strings.ToLower(v)
		case "keys":
			for item := range strings.SplitSeq(v, ",") {
				item = strings.ToLower(strings.TrimSpace(item))
				if item != "" {
					ev.Keys = append(ev.Keys, item)
				}
			}
		case "mouse_x":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ev, err
			}
			ev.HasMouseX, ev.MouseX = true, n
		case "mouse_y":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ev, err
			}
			ev.HasMouseY, ev.MouseY = true, n
		case "mouse_dx":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ev, err
			}
			ev.MouseDX = n
		case "mouse_dy":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ev, err
			}
			ev.MouseDY = n
		case "mouse_down":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ev, err
			}
			ev.HasMouseDn, ev.MouseDown = true, n
		case "wheel_x":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return ev, err
			}
			ev.WheelX = f
		case "wheel_y":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return ev, err
			}
			ev.WheelY = f
		case "frames":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return ev, fmt.Errorf("invalid frames=%q", v)
			}
			ev.Remaining = n
		default:
			return ev, fmt.Errorf("unknown input field %q", k)
		}
	}
	return ev, nil
}
