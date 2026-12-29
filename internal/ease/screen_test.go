package ease

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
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

func TestScreenHeadlessEventsInboxAndEarlyClose(t *testing.T) {
	src := `import screen

to render_loop win
    loop
        screen:clear win "midnight"
        st = screen:show win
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

	// Closing `events` from Ease stops screen:show immediately with status = "closed".
	earlyCloseSrc := `import screen

to start
    win = screen.Screen with fps = "unlimited"
    events = inbox of screen.Event
    screen:open win events
    close events

    screen:clear win "black"
    st = screen:show win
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

    screen:clear win "black"
    st = screen:show win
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

func TestScreenShowTypedFrameState(t *testing.T) {
	okSrc := `import screen

to check_frame win returns text
    st = screen:show win
    if st.status is "closed"
        -> "closed"
    end
    -> "{st.status}:{st.key}:{size st.keys}:{st.mouse_x}:{st.mouse_y}"
end
`
	if _, err := ParseProgram(okSrc); err != nil {
		t.Fatalf("expected valid typed screen:show program, got error: %v", err)
	}

	badSrc := `import screen

to check_bad win returns text
    st = screen:show win
    -> "{st.nonexistent}"
end
`
	_, err := ParseProgram(badSrc)
	if err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for invalid field st.nonexistent on screen:show result, got: %v", err)
	}
}

func TestAppendSceneFontLabelsIncludesShapeLabels(t *testing.T) {
	sc := screenScene{
		Shapes: []screenShape{
			{
				kind: "label",
				label: screenLabel{
					X:       100,
					Y:       80,
					Content: "space",
					Size:    32,
					Color:   "#ffffff",
					Font:    desktop.FontMono,
				},
			},
			{
				kind: "label",
				label: screenLabel{
					X:       100,
					Y:       140,
					Content: "A",
					Size:    24,
					Color:   "#38bdf8",
					Font:    desktop.FontSans,
				},
			},
		},
	}
	uvsFor := func(_ uint8) map[rune]desktop.GlyphUV {
		return map[rune]desktop.GlyphUV{
			's': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
			'p': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
			'a': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
			'c': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
			'e': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
			'A': {U0: 0, V0: 0, U1: 0.1, V1: 0.1, W: 0.5, H: 1, Adv: 0.6},
		}
	}
	var fontVerts [3][]float32
	fontVerts = appendSceneFontLabels(fontVerts, sc, uvsFor)
	if len(fontVerts[desktop.FontMono]) != 5*6*8 {
		t.Fatalf("expected 240 mono font floats for \"space\" in sc.Shapes, got %d", len(fontVerts[desktop.FontMono]))
	}
	if len(fontVerts[desktop.FontSans]) != 1*6*8 {
		t.Fatalf("expected 48 sans font floats for \"A\" in sc.Shapes, got %d", len(fontVerts[desktop.FontSans]))
	}
}
