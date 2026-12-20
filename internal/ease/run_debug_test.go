package ease

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestEncodeEFrameExactPreservesSinglePixelCrack(t *testing.T) {
	w, h := 10, 4
	pix := make([]byte, w*h*4)
	zbuf := make([]float64, w*h)
	for y := range h {
		for x := range w {
			i := y*w + x
			pi := i * 4
			// Solid slate background
			pix[pi], pix[pi+1], pix[pi+2], pix[pi+3] = 0x1e, 0x29, 0x3b, 255
			zbuf[i] = 5.0
		}
	}
	// Inject a single 1-pixel crack at (4, 2)
	ci := (2*w + 4) * 4
	pix[ci], pix[ci+1], pix[ci+2] = 0xef, 0x44, 0x44
	zbuf[2*w+4] = 9999999999999999999999999999999.0

	snap := &debugFrameSnapshot{
		Frame:  1,
		Scene:  screenScene{Background: "#1e293b"},
		Width:  w,
		Height: h,
		Pixels: pix,
		Depth:  zbuf,
	}

	out := encodeEFrame(snap, nil, eframeOptions{Mode: "exact"})
	if !strings.Contains(out, "EFRAME 10x4 frame=1 mode=exact") {
		t.Fatalf("missing header: %s", out)
	}
	if !strings.Contains(out, "#ef4444") {
		t.Fatalf("single pixel crack color lost: %s", out)
	}
	if !strings.Contains(out, "y2: 0*4 1 0*5") {
		t.Fatalf("expected crack explicitly in row y2, got:\n%s", out)
	}
	if !strings.Contains(out, "\"=1") {
		t.Fatalf("expected row repeat marker, got:\n%s", out)
	}

	// Diff against same frame with one changed pixel
	pix2 := append([]byte(nil), pix...)
	pi := (1*w + 7) * 4
	pix2[pi], pix2[pi+1], pix2[pi+2] = 0x4a, 0xde, 0x80
	snap2 := &debugFrameSnapshot{
		Frame:  2,
		Scene:  screenScene{Background: "#1e293b"},
		Width:  w,
		Height: h,
		Pixels: pix2,
		Depth:  zbuf,
	}
	diffOut := encodeEFrame(snap2, snap, eframeOptions{Mode: "diff", DiffMode: "exact"})
	if !strings.Contains(diffOut, "DIFF base=1 cur=2 changed_rows=1/4") {
		t.Fatalf("expected exactly 1 changed row in diff, got:\n%s", diffOut)
	}
	if !strings.Contains(diffOut, "y1:") {
		t.Fatalf("expected row y1 in diff, got:\n%s", diffOut)
	}

	// Crop around the crack at 1:1
	cropOut := encodeEFrame(snap, nil, eframeOptions{Mode: "exact", HasCrop: true, CropX: 3, CropY: 1, CropW: 3, CropH: 3})
	if !strings.Contains(cropOut, "EFRAME 3x3 frame=1 mode=exact crop=3,1+3x3") {
		t.Fatalf("unexpected crop header:\n%s", cropOut)
	}
	if !strings.Contains(cropOut, "#ef4444") {
		t.Fatalf("crop lost crack pixel:\n%s", cropOut)
	}

	// Depth mode detects background hole
	depthOut := encodeEFrame(snap, nil, eframeOptions{Mode: "depth"})
	if !strings.Contains(depthOut, "inf") {
		t.Fatalf("depth mode missed inf hole:\n%s", depthOut)
	}
}

func readUntilLine(t *testing.T, r *bufio.Reader, endMarker string) string {
	t.Helper()
	var b strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read failed: %v (got %q)", err, b.String())
		}
		b.WriteString(line)
		if strings.TrimSpace(line) == endMarker {
			return b.String()
		}
	}
}

func TestRunDebugServerAuthAndStdin(t *testing.T) {
	srv, err := StartRunDebugServer("stdin_test.ease", 0, true)
	if err != nil {
		t.Fatalf("StartRunDebugServer: %v", err)
	}
	defer srv.Close()

	// HTTP request must be rejected
	cHTTP, err := net.DialTimeout("tcp", srv.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_, _ = cHTTP.Write([]byte("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n"))
	_ = cHTTP.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 256)
	n, _ := cHTTP.Read(buf)
	_ = cHTTP.Close()
	if strings.Contains(string(buf[:n]), "authenticated") {
		t.Fatalf("HTTP request must not authenticate")
	}

	// Valid auth + :stdin feeds `ask`
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		_, evalErr := EvalProgramWithOptions("to main\n  name = ask \"who?\"\n  say \"hi {name}\"\nend\nmain\n", "stdin_test.ease", EvalOptions{
			In:       srv.StdinReader(),
			Out:      &out,
			Headless: true,
			RunDebug: srv,
		})
		done <- evalErr
	}()

	conn, err := net.DialTimeout("tcp", srv.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	_, _ = r.ReadString('\n') // banner
	_, _ = conn.Write([]byte(":auth " + srv.Token() + "\n"))
	authLine, err := r.ReadString('\n')
	if err != nil || !strings.Contains(authLine, "ok: authenticated") {
		t.Fatalf("auth failed: %q %v", authLine, err)
	}

	_, _ = conn.Write([]byte(":stdin EaseAgent\n"))
	resp, _ := r.ReadString('\n')
	if !strings.Contains(resp, "ok: stdin queued") {
		t.Fatalf("unexpected stdin response: %q", resp)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("program timed out waiting for stdin")
	}
	if !strings.Contains(out.String(), "hi EaseAgent") {
		t.Fatalf("unexpected stdout: %q", out.String())
	}
}

func TestRunDebugServerHeadlessFrameStepAndInput(t *testing.T) {
	src := `
import screen
to main
    win = screen.Screen with width = 320, height = 200, title = "Test", fps = 60
    x = 10
    loop
        screen:clear win "#000000"
        screen:draw win (screen.Label with x = 10, y = 10, content = "X={x}", size = 14, color = "#ffffff")
        f = screen:show win
        if f.status is "closed" -> stop
        if f.key is "d"
            x = x + 5
        end
    end
end
main
`
	srv, err := StartRunDebugServer("frame_test.ease", 0, true)
	if err != nil {
		t.Fatalf("StartRunDebugServer: %v", err)
	}
	defer srv.Close()

	done := make(chan error, 1)
	go func() {
		_, evalErr := EvalProgramWithOptions(src, "frame_test.ease", EvalOptions{
			In:       srv.StdinReader(),
			Out:      &bytes.Buffer{},
			Headless: true,
			RunDebug: srv,
		})
		done <- evalErr
	}()

	conn, err := net.DialTimeout("tcp", srv.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	_, _ = r.ReadString('\n') // banner
	_, _ = conn.Write([]byte(":auth " + srv.Token() + "\n"))
	_, _ = r.ReadString('\n')

	// Wait until frame 1 is captured
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("program exited early: %v", err)
		default:
		}
		_, _ = conn.Write([]byte(":status\n"))
		st, _ := r.ReadString('\n')
		if strings.Contains(st, "frames=1") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	_, _ = conn.Write([]byte(":scene\n"))
	scene1 := readUntilLine(t, r, "END")
	if !strings.Contains(scene1, "X=10") {
		t.Fatalf("expected X=10 in frame 1 scene, got:\n%s", scene1)
	}

	_, _ = conn.Write([]byte(":input key=d frames=2\n"))
	_, _ = r.ReadString('\n')
	_, _ = conn.Write([]byte(":stepframe 2\n"))
	stepResp, _ := r.ReadString('\n')
	if !strings.Contains(stepResp, "ok: frame=3") {
		t.Fatalf("unexpected stepframe response: %q", stepResp)
	}

	_, _ = conn.Write([]byte(":scene\n"))
	scene3 := readUntilLine(t, r, "END")
	if !strings.Contains(scene3, "X=20") {
		t.Fatalf("expected X=20 after two 'd' inputs, got:\n%s", scene3)
	}

	_, _ = conn.Write([]byte(":input close\n"))
	_, _ = r.ReadString('\n')
	_, _ = conn.Write([]byte(":stepframe 1\n"))
	_, _ = r.ReadString('\n')

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("program did not close after :input close")
	}
}

func TestRunDebugServerEmitsFullEventSet(t *testing.T) {
	srv, err := StartRunDebugServer("events_test.ease", 0, true)
	if err != nil {
		t.Fatalf("StartRunDebugServer: %v", err)
	}
	defer srv.Close()

	ib := newInboxValue("screen.Event")
	srv.inputQueue = []debugInputEvent{
		{Keys: []string{"w"}, HasMouseDn: true, MouseDown: 1, MouseDX: 12, WheelY: -1, Remaining: 1},
		{HasMouseDn: true, MouseDown: 0, Remaining: 1},
		{Close: true, Remaining: 1},
	}
	srv.NextHeadlessFrameState(ib)
	srv.NextHeadlessFrameState(ib)
	srv.NextHeadlessFrameState(ib)

	seen := map[string]bool{}
	for {
		val, ok, err := ib.Recv(context.Background())
		if !ok || err != nil {
			break
		}
		if rec, isRec := val.(*RecordValue); isRec {
			if k, isStr := rec.Fields["kind"].(string); isStr {
				seen[k] = true
			}
		}
	}
	for _, want := range []string{"key", "key_down", "key_up", "click", "mouse_down", "mouse_up", "move", "wheel", "close"} {
		if !seen[want] {
			t.Fatalf("missing event kind %q (got %v)", want, seen)
		}
	}
}
