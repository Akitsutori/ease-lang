package ease

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScreenParseColorHexAndNamed(t *testing.T) {
	cases := []struct {
		in   string
		want color.RGBA
	}{
		{"#fff", color.RGBA{R: 255, G: 255, B: 255, A: 255}},
		{"#0f172a", color.RGBA{R: 15, G: 23, B: 42, A: 255}},
		{"#ff00aa80", color.RGBA{R: 255, G: 0, B: 170, A: 128}},
		{"amber", color.RGBA{R: 245, G: 158, B: 11, A: 255}},
		{"midnight", color.RGBA{R: 15, G: 23, B: 42, A: 255}},
	}
	for _, tc := range cases {
		if got := parseColor(tc.in); got != tc.want {
			t.Errorf("parseColor(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestScreenParseConfigFPSModes(t *testing.T) {
	defaultCfg := parseScreenConfig(&RecordValue{Fields: map[string]Value{
		"width":  float64(640),
		"height": float64(360),
		"title":  "Lobby",
		"fps":    float64(0),
	}})
	if defaultCfg.fps != 60 || defaultCfg.unlimitedFPS {
		t.Fatalf("expected default fps=60 finite, got %+v", defaultCfg)
	}

	customCfg := parseScreenConfig(&RecordValue{Fields: map[string]Value{
		"fps": float64(30),
	}})
	if customCfg.fps != 30 || customCfg.unlimitedFPS {
		t.Fatalf("expected fps=30 finite, got %+v", customCfg)
	}

	unlimCfg := parseScreenConfig(&RecordValue{Fields: map[string]Value{
		"fps": "unlimited",
	}})
	if !unlimCfg.unlimitedFPS {
		t.Fatalf("expected unlimitedFPS=true, got %+v", unlimCfg)
	}
}

func TestScreenSceneConversionAllShapesAndPainterOrder(t *testing.T) {
	src := `import screen

step "scene"
    c = screen.Circle with x = 10, y = 20, size = 15, color = "#ffaa00", style = "outline", stroke = 3
    b = screen.Box with x = 5, y = 6, width = 80, height = 40, color = "slate", style = "outline", stroke = 4
    ln = screen.Line with start = (screen.Point2D with x = 1, y = 2), finish = (screen.Point2D with x = 30, y = 40), width = 5, color = "gold"
    tr = screen.Triangle with start = (screen.Point2D with x = 10, y = 10), middle = (screen.Point2D with x = 20, y = 30), finish = (screen.Point2D with x = 30, y = 10), color = "crimson", style = "solid"
    lb = screen.Label with x = 12, y = 14, content = "Room 13", size = 18, color = "cream"

    mixed = sequence of screen.Shape
    mixed = append mixed c
    mixed = append mixed tr
    mixed = append mixed lb

    sc = screen.Scene with
        background = "#0f172a"
        circles    = sequence c
        boxes      = sequence b
        lines      = sequence ln
        triangles  = sequence tr
        labels     = sequence lb
        shapes     = mixed
    end
end
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	defer ev.Close()
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("ExecStatements failed: %v", err)
	}
	scVal, ok := ev.global.Lookup("sc")
	if !ok {
		t.Fatalf("missing 'sc' variable")
	}
	sc := recordToScreenScene(scVal.(*RecordValue))
	if sc.Background != "#0f172a" {
		t.Fatalf("unexpected background %q", sc.Background)
	}
	if len(sc.Circles) != 1 || sc.Circles[0].Filled || sc.Circles[0].Stroke != 3 {
		t.Fatalf("unexpected circles: %+v", sc.Circles)
	}
	if len(sc.Boxes) != 1 || sc.Boxes[0].Filled || sc.Boxes[0].Stroke != 4 {
		t.Fatalf("unexpected boxes: %+v", sc.Boxes)
	}
	if len(sc.Lines) != 1 || sc.Lines[0].Width != 5 || sc.Lines[0].Color != "gold" {
		t.Fatalf("unexpected lines: %+v", sc.Lines)
	}
	if len(sc.Triangles) != 1 || !sc.Triangles[0].Filled || sc.Triangles[0].X2 != 20 {
		t.Fatalf("unexpected triangles: %+v", sc.Triangles)
	}
	if len(sc.Labels) != 1 || sc.Labels[0].Content != "Room 13" || sc.Labels[0].Size != 18 {
		t.Fatalf("unexpected labels: %+v", sc.Labels)
	}
	if len(sc.Shapes) != 3 || sc.Shapes[0].kind != "circle" || sc.Shapes[1].kind != "triangle" || sc.Shapes[2].kind != "label" {
		t.Fatalf("unexpected mixed shapes order: %+v", sc.Shapes)
	}
}

func TestScreenHeadlessEventsInboxAndEarlyClose(t *testing.T) {
	src := `import screen

to render_loop win
    loop
        sc = screen.Scene with background = "midnight"
        st = screen:present win sc
        if st.status is "closed" -> stop
    end
end

to start
    win = screen.Screen with width = 640, height = 480, title = "Event Test", fps = 60
    events = inbox of screen.Event
    screen:open win events
    spawn render_loop win

    seen = sequence of text
    loop
        ev = take events
        seen = append seen "{ev.kind}:{ev.key}:{ev.x}:{ev.y}"
        if ev.kind is "close" -> stop
    end

    say (seen as json)
end

start
`
	var out bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &out, nil); err != nil {
		t.Fatalf("EvalProgramHeadlessWithTrace failed: %v", err)
	}
	want := `["key:right:0:0","click:left:320:240","close::0:0"]`
	if strings.TrimSpace(out.String()) != want {
		t.Fatalf("expected events %s, got %q", want, strings.TrimSpace(out.String()))
	}

	// Closing `events` from Ease stops screen:present immediately with status = "closed".
	earlyCloseSrc := `import screen

to start
    win = screen.Screen with fps = "unlimited"
    events = inbox of screen.Event
    screen:open win events
    close events

    st = screen:present win (screen.Scene)
    say st.status
end

start
`
	var out2 bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(earlyCloseSrc, strings.NewReader(""), &out2, nil); err != nil {
		t.Fatalf("early close headless failed: %v", err)
	}
	if strings.TrimSpace(out2.String()) != "closed" {
		t.Fatalf("expected 'closed' after close events, got %q", out2.String())
	}
}

func TestScreenLegacyExample06HeadlessStillWorks(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "06_window.ease"))
	if err != nil {
		t.Fatalf("read 06_window.ease failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(string(raw), strings.NewReader(""), &out, nil); err != nil {
		t.Fatalf("06_window.ease headless failed: %v", err)
	}
	if !strings.Contains(out.String(), "Fenster geschlossen") {
		t.Fatalf("expected legacy close message, got %q", out.String())
	}
}

func TestScreenFrameStateKeysSerialization(t *testing.T) {
	src := `import screen

to start
    win = screen.Screen with fps = "unlimited"
    events = inbox of screen.Event
    screen:open win events

    st = screen:present win (screen.Scene)
    say "{st.status}:{st.key}:{size st.keys}:{first st.keys}"
end

start
`
	var out bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &out, nil); err != nil {
		t.Fatalf("headless frame_state keys failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "open:right:1:right" {
		t.Fatalf("expected 'open:right:1:right', got %q", out.String())
	}
}

func TestScreenImmediateClearDrawShowHeadless(t *testing.T) {
	src := `import screen

to start
    win = screen.Screen with width = 320, height = 240, fps = 60
    boxes = sequence of screen.Box with
        x = 10, y = 20, width = 30, height = 30, color = "#06b6d4", style = "solid"
    end

    frames = 0
    loop
        screen:clear win "#0f172a"
        screen:draw win (screen.Line with start = (screen.Point2D with x = 0, y = 0), finish = (screen.Point2D with x = 100, y = 100), color = "#1e293b")
        screen:draw win boxes
        screen:draw win (screen.Label with x = 5, y = 5, content = "OK", size = 14)
        st = screen:show win
        frames = frames + 1
        if st.status is "closed" -> stop
        say "{frames}:{st.status}:{st.key}:{size st.keys}:{st.mouse_x}"
    end
    say "done:{frames}"
end

start
`
	var out bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &out, nil); err != nil {
		t.Fatalf("headless immediate screen failed: %v", err)
	}
	want := "1:open:right:1:0\n2:open::0:320\ndone:3"
	if strings.TrimSpace(out.String()) != want {
		t.Fatalf("expected %q, got %q", want, strings.TrimSpace(out.String()))
	}
}

func TestParseScreenConfigClampsOversizedDimensions(t *testing.T) {
	rec := &RecordValue{
		TypeName: "window",
		Fields: map[string]Value{
			"width":  float64(100000),
			"height": float64(100000),
		},
	}
	cfg := parseScreenConfig(rec)
	if cfg.width < 1 || cfg.width > maxScreenDim || cfg.height < 1 || cfg.height > maxScreenDim {
		t.Fatalf("expected clamped dimensions in 1..%d, got %dx%d", maxScreenDim, cfg.width, cfg.height)
	}
	if cfg.width*cfg.height > maxCanvasPixels {
		t.Fatalf("expected pixel count <= %d, got %d", maxCanvasPixels, cfg.width*cfg.height)
	}
}

func TestScreenPresentTypedFrameState(t *testing.T) {
	okSrc := `import screen

to check_frame win sc returns text
    st = screen:present win sc
    if st.status is "closed"
        -> "closed"
    end
    -> "{st.status}:{st.key}:{size st.keys}:{st.mouse_x}:{st.mouse_y}"
end
`
	if _, err := ParseProgram(okSrc); err != nil {
		t.Fatalf("expected valid typed screen:present program, got error: %v", err)
	}

	badSrc := `import screen

to check_bad win sc returns text
    st = screen:present win sc
    -> "{st.nonexistent}"
end
`
	_, err := ParseProgram(badSrc)
	if err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for invalid field st.nonexistent on screen:present result, got: %v", err)
	}
}
