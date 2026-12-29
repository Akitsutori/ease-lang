package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestResolveColor(t *testing.T) {
	cases := []struct {
		in   string
		want rgba
	}{
		{"midnight", rgba{0x0f, 0x17, 0x2a, 0xff}},
		{"SLATE", rgba{0x1e, 0x29, 0x3b, 0xff}},
		{"amber", rgba{0xf5, 0x9e, 0x0b, 0xff}},
		{"emerald", rgba{0x10, 0xb9, 0x81, 0xff}},
		{"crimson", rgba{0xef, 0x44, 0x44, 0xff}},
		{"cream", rgba{0xfe, 0xf3, 0xc7, 0xff}},
		{"indigo", rgba{0x31, 0x2e, 0x81, 0xff}},
		{"silver", rgba{0xcb, 0xd5, 0xe1, 0xff}},
		{"#f0a", rgba{0xff, 0x00, 0xaa, 0xff}},
		{"#38bdf8", rgba{0x38, 0xbd, 0xf8, 0xff}},
		{"#11223380", rgba{0x11, 0x22, 0x33, 0x80}},
		{"", rgba{0xff, 0xff, 0xff, 0xff}},
		{"unknown-color", rgba{0xff, 0xff, 0xff, 0xff}},
	}
	for _, tc := range cases {
		got := resolveColor(tc.in)
		if got != tc.want {
			t.Errorf("resolveColor(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestCanvasOutOfBoundsClipping(t *testing.T) {
	c := NewCanvas(64, 48)
	c.Clear(resolveColor("midnight"))

	// Must not panic or wrap across scanlines with negative or huge coordinates.
	c.FillRect(-50, -50, 40, 40, resolveColor("amber"))
	c.FillRect(50, 40, 9999, 9999, resolveColor("emerald"))
	c.StrokeRect(-20, -20, 9999, 9999, 4, resolveColor("crimson"))
	c.FillCircle(-30, 24, 15, resolveColor("cyan"))
	c.StrokeCircle(9999, 9999, 50, 3, resolveColor("silver"))
	c.DrawLine(-100, -100, 9999, 9999, 5, resolveColor("yellow"))
	c.FillTriangle(-50, 10, 200, -40, 30, 200, resolveColor("purple"))
	c.StrokeTriangle(-10, -10, 9999, 10, 10, 9999, 2, resolveColor("white"))
	c.DrawLabel(-40, -10, 16, "Out of bounds ÄÖÜß — test!", resolveColor("cream"))

	if len(c.Pixels) != 64*48*4 {
		t.Fatalf("unexpected pixel buffer size: %d", len(c.Pixels))
	}
}

func TestCanvasSolidVsOutlineAndAlpha(t *testing.T) {
	bg := resolveColor("black")
	fg := resolveColor("red")
	c := NewCanvas(100, 100)

	// Outline box: edge is fg, center stays bg.
	c.Clear(bg)
	c.StrokeRect(20, 20, 40, 40, 4, fg)
	if got := c.pixelAt(20, 20); got != fg {
		t.Errorf("box outline edge (20,20) = %+v, want %+v", got, fg)
	}
	if got := c.pixelAt(40, 40); got != bg {
		t.Errorf("box outline center (40,40) = %+v, want bg %+v", got, bg)
	}

	// Outline circle: perimeter is fg, center stays bg.
	c.Clear(bg)
	c.StrokeCircle(50, 50, 20, 4, fg)
	if got := c.pixelAt(70, 50); got != fg {
		t.Errorf("circle outline rim (70,50) = %+v, want %+v", got, fg)
	}
	if got := c.pixelAt(50, 50); got != bg {
		t.Errorf("circle outline center (50,50) = %+v, want bg %+v", got, bg)
	}

	// Outline triangle: vertex/edge is fg, interior stays bg.
	c.Clear(bg)
	c.StrokeTriangle(20, 80, 50, 20, 80, 80, 3, fg)
	if got := c.pixelAt(50, 20); got != fg {
		t.Errorf("triangle outline vertex (50,20) = %+v, want %+v", got, fg)
	}
	if got := c.pixelAt(50, 60); got != bg {
		t.Errorf("triangle outline interior (50,60) = %+v, want bg %+v", got, bg)
	}

	// Alpha blending: 50% white over black -> ~128 grey.
	c.Clear(bg)
	c.FillRect(10, 10, 10, 10, resolveColor("#ffffff80"))
	px := c.pixelAt(15, 15)
	if px.R < 120 || px.R > 136 || px.G != px.R || px.B != px.R {
		t.Errorf("alpha blend pixel = %+v, expected ~128 grey", px)
	}
}

func TestCanvasBinaryPresentAndDrawShape(t *testing.T) {
	strings := map[uint32]string{
		1: "midnight",
		2: "amber",
		3: "emerald",
		4: "silver",
		5: "cream",
		6: "crimson",
		7: "äöüÄÖÜß—",
	}
	readStr := func(ptr, _ uint32) string { return strings[ptr] }

	appendF64 := func(b []byte, v float64) []byte {
		var tmp [8]byte
		binary.LittleEndian.PutUint64(tmp[:], math.Float64bits(v))
		return append(b, tmp[:]...)
	}
	appendF32 := func(b []byte, v float32) []byte {
		return binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	appendU32 := func(b []byte, v uint32) []byte {
		var tmp [4]byte
		binary.LittleEndian.PutUint32(tmp[:], v)
		return append(b, tmp[:]...)
	}

	// Build a present_scene buffer with 5 ops (one of each opcode 1..5).
	var scene []byte
	scene = appendU32(scene, 1) // bgPtr ("midnight")
	scene = appendU32(scene, 8) // bgLen
	scene = appendU32(scene, 5) // count = 5

	// 1: Circle solid at (30, 30), r=10, amber
	scene = append(scene, 1)
	scene = appendF64(scene, 30)
	scene = appendF64(scene, 30)
	scene = appendF64(scene, 10)
	scene = appendF64(scene, 1)
	scene = append(scene, 1)
	scene = appendU32(scene, 2)
	scene = appendU32(scene, 5)
	scene = appendF32(scene, 1.0)
	scene = append(scene, 0)

	// 2: Box solid at (60, 20, 20, 20), emerald
	scene = append(scene, 2)
	scene = appendF64(scene, 60)
	scene = appendF64(scene, 20)
	scene = appendF64(scene, 20)
	scene = appendF64(scene, 20)
	scene = appendF64(scene, 1)
	scene = append(scene, 1)
	scene = appendU32(scene, 3)
	scene = appendU32(scene, 7)
	scene = appendF32(scene, 1.0)
	scene = append(scene, 0)

	// 3: Line (10, 70) -> (90, 70), w=4, silver
	scene = append(scene, 3)
	scene = appendF64(scene, 10)
	scene = appendF64(scene, 70)
	scene = appendF64(scene, 90)
	scene = appendF64(scene, 70)
	scene = appendF64(scene, 4)
	scene = appendU32(scene, 4)
	scene = appendU32(scene, 6)
	scene = appendF32(scene, 1.0)
	scene = append(scene, 0)

	// 4: Triangle solid (100,10)-(120,40)-(80,40), crimson
	scene = append(scene, 4)
	scene = appendF64(scene, 100)
	scene = appendF64(scene, 10)
	scene = appendF64(scene, 120)
	scene = appendF64(scene, 40)
	scene = appendF64(scene, 80)
	scene = appendF64(scene, 40)
	scene = appendF64(scene, 1)
	scene = append(scene, 1)
	scene = appendU32(scene, 6)
	scene = appendU32(scene, 7)
	scene = appendF32(scene, 1.0)
	scene = append(scene, 0)

	// 5: Label "äöüÄÖÜß—" at (10, 90), size=13, cream
	scene = append(scene, 5)
	scene = appendF64(scene, 10)
	scene = appendF64(scene, 90)
	scene = appendF64(scene, 13)
	scene = appendU32(scene, 7)
	scene = appendU32(scene, 17)
	scene = appendU32(scene, 5)
	scene = appendU32(scene, 5)

	c := NewCanvas(160, 120)
	if err := c.PresentScene(scene, readStr); err != nil {
		t.Fatalf("PresentScene failed: %v", err)
	}
	if got := c.pixelAt(30, 30); got != resolveColor("amber") {
		t.Errorf("circle pixel (30,30) = %+v, want amber", got)
	}
	if got := c.pixelAt(70, 30); got != resolveColor("emerald") {
		t.Errorf("box pixel (70,30) = %+v, want emerald", got)
	}
	if got := c.pixelAt(50, 70); got != resolveColor("silver") {
		t.Errorf("line pixel (50,70) = %+v, want silver", got)
	}
	if got := c.pixelAt(100, 30); got != resolveColor("crimson") {
		t.Errorf("triangle pixel (100,30) = %+v, want crimson", got)
	}

	// Verify umlauts & em-dash rendered non-background pixels in label area.
	bg := resolveColor("midnight")
	lit := 0
	for y := 90; y < 105; y++ {
		for x := 10; x < 70; x++ {
			if c.pixelAt(x, y) != bg {
				lit++
			}
		}
	}
	if lit < 15 {
		t.Errorf("expected umlaut+em-dash label to light >=15 non-bg pixels, got %d (bg=%+v)", lit, bg)
	}

	// Verify DrawShape immediate-mode path too.
	var boxOp []byte
	boxOp = append(boxOp, 2)
	boxOp = appendF64(boxOp, 2)
	boxOp = appendF64(boxOp, 2)
	boxOp = appendF64(boxOp, 6)
	boxOp = appendF64(boxOp, 6)
	boxOp = appendF64(boxOp, 1)
	boxOp = append(boxOp, 1)
	boxOp = appendU32(boxOp, 2)
	boxOp = appendU32(boxOp, 5)
	boxOp = appendF32(boxOp, 1.0)
	boxOp = append(boxOp, 0)
	if err := c.DrawShape(boxOp, readStr); err != nil {
		t.Fatalf("DrawShape failed: %v", err)
	}
	if got := c.pixelAt(4, 4); got != resolveColor("amber") {
		t.Errorf("DrawShape pixel (4,4) = %+v, want amber", got)
	}
}

func TestFontHUDWidthAndUmlautGlyphs(t *testing.T) {
	hud := "Audio(muted): M  Reset: R  Esc"
	w := MeasureTextWidth(hud, 13)
	if w > 186.0 {
		t.Fatalf("Tetris HUD string width at size=13 is %.2fpx, exceeds 186px budget (332 + %.2f > 518)", w, w)
	}
	for _, r := range []rune{'ä', 'ö', 'ü', 'Ä', 'Ö', 'Ü', 'ß', '—'} {
		if _, ok := fontGlyphs[r]; !ok {
			t.Errorf("missing glyph for rune %q", r)
		}
	}
}

func TestCanvasResizeClampsAndHostAskLimits(t *testing.T) {
	c := NewCanvas(10, 10)
	c.Resize(100000, 100000)
	if c.Width < 1 || c.Width > maxScreenDim || c.Height < 1 || c.Height > maxScreenDim {
		t.Fatalf("expected clamped canvas dims in 1..%d, got %dx%d", maxScreenDim, c.Width, c.Height)
	}
	if c.Width*c.Height > maxCanvasPixels {
		t.Fatalf("expected canvas pixels <= %d, got %d", maxCanvasPixels, c.Width*c.Height)
	}

	if maxWasmMemoryPages != 32768 {
		t.Fatalf("expected maxWasmMemoryPages=32768, got %d", maxWasmMemoryPages)
	}

	med := strings.Repeat("b", 9*1024) + "\n"
	got, err := readHostLimitedLine(bufio.NewReader(strings.NewReader(med)), maxAskLineBytes)
	if err != nil || len(got) != len(med) {
		t.Fatalf("expected 9 KiB host ask line to succeed, got len=%d err=%v", len(got), err)
	}

	huge := strings.Repeat("b", maxAskLineBytes+64) + "\n"
	if _, err := readHostLimitedLine(bufio.NewReader(strings.NewReader(huge)), maxAskLineBytes); !errors.Is(err, errAskLineTooLong) {
		t.Fatalf("expected errAskLineTooLong, got %v", err)
	}
}

func TestCanvasBlitGridAndRasterMesh(t *testing.T) {
	// 1. BlitGrid: 2x2 packed RGB scaled to 8x8 with top-down orientation and NaN safety
	c := NewCanvas(8, 8)
	c.Clear(rgba{0, 0, 0, 255})
	raw := make([]byte, 4*8)
	vals := [4]float64{
		float64(0xff0000), // top-left: red
		float64(0x00ff00), // top-right: green
		float64(0x0000ff), // bottom-left: blue
		math.NaN(),        // bottom-right: treated as black (0,0,0)
	}
	for i, v := range vals {
		binary.LittleEndian.PutUint64(raw[i*8:i*8+8], math.Float64bits(v))
	}
	c.BlitGrid(raw, 2, 2)
	tl := c.pixelAt(0, 0)
	tr := c.pixelAt(7, 0)
	bl := c.pixelAt(0, 7)
	br := c.pixelAt(7, 7)
	if tl.R < 200 || tl.G > 40 || tl.B > 40 {
		t.Fatalf("expected red top-left after BlitGrid, got %+v", tl)
	}
	if tr.G < 200 || tr.R > 40 || tr.B > 40 {
		t.Fatalf("expected green top-right after BlitGrid, got %+v", tr)
	}
	if bl.B < 200 || bl.R > 40 || bl.G > 40 {
		t.Fatalf("expected blue bottom-left after BlitGrid, got %+v", bl)
	}
	if br.R > 40 || br.G > 40 || br.B > 40 {
		t.Fatalf("expected black bottom-right (NaN) after BlitGrid, got %+v", br)
	}

	// Short buffer must be a safe no-op
	c.BlitGrid(raw[:8], 2, 2)

	// 2. RasterMesh: centered lit triangle in front of camera (+Z)
	c2 := NewCanvas(64, 48)
	c2.Clear(rgba{10, 14, 24, 255})
	buf := make([]byte, 36+44+24)
	putF32 := func(off int, v float32) {
		binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(v))
	}
	// Camera at origin looking +Z, fov 70
	putF32(24, 70)
	binary.LittleEndian.PutUint32(buf[28:32], 1) // triCount
	binary.LittleEndian.PutUint32(buf[32:36], 1) // lightCount
	// Triangle spanning center at z=3
	putF32(36, -2)
	putF32(40, -2)
	putF32(44, 3)
	putF32(48, 2)
	putF32(52, -2)
	putF32(56, 3)
	putF32(60, 0)
	putF32(64, 2)
	putF32(68, 3)
	binary.LittleEndian.PutUint32(buf[72:76], 1) // color tag "1"
	binary.LittleEndian.PutUint32(buf[76:80], 1)
	// Point light in front of triangle
	putF32(80, 0)
	putF32(84, 0)
	putF32(88, 1)
	putF32(92, 1.5)
	binary.LittleEndian.PutUint32(buf[96:100], 2) // color tag "2"
	binary.LittleEndian.PutUint32(buf[100:104], 1)

	c2.RasterMesh(buf, func(ptr, _ uint32) string {
		if ptr == 1 {
			return "#00ff88"
		}
		return "#ffffff"
	})
	mid := c2.pixelAt(32, 24)
	if mid.G <= 50 {
		t.Fatalf("expected lit green center pixel from RasterMesh, got %+v", mid)
	}
	// Bounds-safe short buffer
	c2.RasterMesh(buf[:16], func(_, _ uint32) string { return "#ffffff" })
}

func TestCanvasAdditiveBlend(t *testing.T) {
	readStr := func(ptr, _ uint32) string {
		if ptr == 1 {
			return "black"
		}
		return "#ff0000"
	}
	appendF64 := func(b []byte, v float64) []byte {
		return binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
	}
	appendF32 := func(b []byte, v float32) []byte {
		return binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	appendU32 := func(b []byte, v uint32) []byte {
		return binary.LittleEndian.AppendUint32(b, v)
	}
	appendAddCircle := func(b []byte) []byte {
		b = append(b, 1)
		b = appendF64(b, 20)
		b = appendF64(b, 20)
		b = appendF64(b, 10)
		b = appendF64(b, 1)
		b = append(b, 1)
		b = appendU32(b, 2)
		b = appendU32(b, 7)
		b = appendF32(b, 0.5)
		return append(b, 1)
	}

	buildScene := func(circles int) []byte {
		var b []byte
		b = appendU32(b, 1)
		b = appendU32(b, 5)
		b = appendU32(b, uint32(circles))
		for range circles {
			b = appendAddCircle(b)
		}
		return b
	}

	c := NewCanvas(40, 40)
	if err := c.PresentScene(buildScene(1), readStr); err != nil {
		t.Fatalf("PresentScene(1) failed: %v", err)
	}
	p1 := c.pixelAt(20, 20)

	if err := c.PresentScene(buildScene(2), readStr); err != nil {
		t.Fatalf("PresentScene(2) failed: %v", err)
	}
	p2 := c.pixelAt(20, 20)

	if p2.R <= p1.R+60 {
		t.Fatalf("expected two additive circles to be brighter: p1=%+v p2=%+v", p1, p2)
	}
}
