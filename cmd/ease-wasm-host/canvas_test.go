package main

import (
	"bufio"
	"ease-lang/internal/desktop"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

func mkRGBA(r, g, b, a uint8) rgba { return rgba{R: r, G: g, B: b, A: a} }

func TestResolveColor(t *testing.T) {
	cases := []struct {
		in   string
		want rgba
	}{
		{"midnight", mkRGBA(0x0f, 0x17, 0x2a, 0xff)},
		{"SLATE", mkRGBA(0x1e, 0x29, 0x3b, 0xff)},
		{"amber", mkRGBA(0xf5, 0x9e, 0x0b, 0xff)},
		{"emerald", mkRGBA(0x10, 0xb9, 0x81, 0xff)},
		{"crimson", mkRGBA(0xef, 0x44, 0x44, 0xff)},
		{"cream", mkRGBA(0xfe, 0xf3, 0xc7, 0xff)},
		{"indigo", mkRGBA(0x31, 0x2e, 0x81, 0xff)},
		{"silver", mkRGBA(0xcb, 0xd5, 0xe1, 0xff)},
		{"#f0a", mkRGBA(0xff, 0x00, 0xaa, 0xff)},
		{"#38bdf8", mkRGBA(0x38, 0xbd, 0xf8, 0xff)},
		{"#11223380", mkRGBA(0x11, 0x22, 0x33, 0x80)},
		{"", mkRGBA(0xff, 0xff, 0xff, 0xff)},
		{"unknown-color", mkRGBA(0xff, 0xff, 0xff, 0xff)},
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

	// Build 5 individual draw_shape ops (one of each opcode 1..5).
	var ops [][]byte

	// 1: Circle solid at (30, 30), r=10, amber
	var op1 []byte
	op1 = append(op1, 1)
	op1 = appendF64(op1, 30)
	op1 = appendF64(op1, 30)
	op1 = appendF64(op1, 10)
	op1 = appendF64(op1, 1)
	op1 = append(op1, 1)
	op1 = appendU32(op1, 2)
	op1 = appendU32(op1, 5)
	op1 = appendF32(op1, 1.0)
	op1 = append(op1, 0)
	ops = append(ops, op1)

	// 2: Box solid at (60, 20, 20, 20), emerald
	var op2 []byte
	op2 = append(op2, 2)
	op2 = appendF64(op2, 60)
	op2 = appendF64(op2, 20)
	op2 = appendF64(op2, 20)
	op2 = appendF64(op2, 20)
	op2 = appendF64(op2, 1)
	op2 = append(op2, 1)
	op2 = appendU32(op2, 3)
	op2 = appendU32(op2, 7)
	op2 = appendF32(op2, 1.0)
	op2 = append(op2, 0)
	ops = append(ops, op2)

	// 3: Line (10, 70) -> (90, 70), w=4, silver
	var op3 []byte
	op3 = append(op3, 3)
	op3 = appendF64(op3, 10)
	op3 = appendF64(op3, 70)
	op3 = appendF64(op3, 90)
	op3 = appendF64(op3, 70)
	op3 = appendF64(op3, 4)
	op3 = appendU32(op3, 4)
	op3 = appendU32(op3, 6)
	op3 = appendF32(op3, 1.0)
	op3 = append(op3, 0)
	ops = append(ops, op3)

	// 4: Triangle solid (100,10)-(120,40)-(80,40), crimson
	var op4 []byte
	op4 = append(op4, 4)
	op4 = appendF64(op4, 100)
	op4 = appendF64(op4, 10)
	op4 = appendF64(op4, 120)
	op4 = appendF64(op4, 40)
	op4 = appendF64(op4, 80)
	op4 = appendF64(op4, 40)
	op4 = appendF64(op4, 1)
	op4 = append(op4, 1)
	op4 = appendU32(op4, 6)
	op4 = appendU32(op4, 7)
	op4 = appendF32(op4, 1.0)
	op4 = append(op4, 0)
	ops = append(ops, op4)

	// 5: Label "äöüÄÖÜß—" at (10, 90), size=13, cream, font=mono(0)
	var op5 []byte
	op5 = append(op5, 5)
	op5 = appendF64(op5, 10)
	op5 = appendF64(op5, 90)
	op5 = appendF64(op5, 13)
	op5 = appendU32(op5, 7)
	op5 = appendU32(op5, 17)
	op5 = appendU32(op5, 5)
	op5 = appendU32(op5, 5)
	op5 = append(op5, 0)
	ops = append(ops, op5)

	c := NewCanvas(160, 120)
	c.Clear(resolveColor("midnight"))
	for _, op := range ops {
		if err := c.DrawShape(op, readStr); err != nil {
			t.Fatalf("DrawShape failed: %v", err)
		}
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

func TestFontUmlautGlyphs(t *testing.T) {
	for _, r := range []rune{'ä', 'ö', 'ü', 'Ä', 'Ö', 'Ü', 'ß', '—'} {
		if !desktop.HasGlyph(r) {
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

func TestCanvasBlitGrid(t *testing.T) {
	// 1. BlitGrid: 2x2 packed RGB scaled to 8x8 with top-down orientation and NaN safety
	c := NewCanvas(8, 8)
	c.Clear(mkRGBA(0, 0, 0, 255))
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

	circleOp := appendAddCircle(nil)
	c := NewCanvas(40, 40)
	c.Clear(resolveColor("black"))
	if err := c.DrawShape(circleOp, readStr); err != nil {
		t.Fatalf("DrawShape(1) failed: %v", err)
	}
	p1 := c.pixelAt(20, 20)

	c.Clear(resolveColor("black"))
	for range 2 {
		if err := c.DrawShape(circleOp, readStr); err != nil {
			t.Fatalf("DrawShape(2) failed: %v", err)
		}
	}
	p2 := c.pixelAt(20, 20)

	if p2.R <= p1.R+60 {
		t.Fatalf("expected two additive circles to be brighter: p1=%+v p2=%+v", p1, p2)
	}
}

func TestCanvasPolygonSolidAndOutline(t *testing.T) {
	appendU32 := func(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
	appendF32 := func(b []byte, v float32) []byte { return binary.LittleEndian.AppendUint32(b, math.Float32bits(v)) }
	appendF64 := func(b []byte, v float64) []byte { return binary.LittleEndian.AppendUint64(b, math.Float64bits(v)) }
	colStr := "emerald"
	readStr := func(p, l uint32) string {
		if p == 1 && l == uint32(len(colStr)) {
			return colStr
		}
		return ""
	}
	buildPolyOp := func(filled byte, add byte) []byte {
		pts := [][2]float64{{10, 10}, {60, 10}, {60, 25}, {25, 25}, {25, 60}, {10, 60}}
		b := []byte{7}
		b = appendF64(b, 3) // stroke
		b = append(b, filled)
		b = appendU32(b, 1)
		b = appendU32(b, uint32(len(colStr)))
		b = appendF32(b, 1.0)
		b = append(b, add)
		b = appendU32(b, uint32(len(pts)))
		for _, pt := range pts {
			b = appendF64(b, pt[0])
			b = appendF64(b, pt[1])
		}
		return b
	}

	c := NewCanvas(80, 80)
	c.Clear(resolveColor("black"))
	if err := c.DrawShape(buildPolyOp(1, 0), readStr); err != nil {
		t.Fatalf("DrawShape solid polygon failed: %v", err)
	}
	want := resolveColor("emerald")
	if got := c.pixelAt(18, 18); got != want {
		t.Fatalf("solid L-corner (18,18) = %+v, want %+v", got, want)
	}
	if got := c.pixelAt(50, 18); got != want {
		t.Fatalf("solid L-top-arm (50,18) = %+v, want %+v", got, want)
	}
	if got := c.pixelAt(18, 50); got != want {
		t.Fatalf("solid L-left-arm (18,50) = %+v, want %+v", got, want)
	}
	if got := c.pixelAt(45, 45); got != resolveColor("black") {
		t.Fatalf("concave notch (45,45) = %+v, want black", got)
	}

	c.Clear(resolveColor("black"))
	if err := c.DrawShape(buildPolyOp(0, 1), readStr); err != nil {
		t.Fatalf("DrawShape outline polygon failed: %v", err)
	}
	if got := c.pixelAt(35, 10); got != want {
		t.Fatalf("outline top edge (35,10) = %+v, want %+v", got, want)
	}
	if got := c.pixelAt(45, 45); got != resolveColor("black") {
		t.Fatalf("outline notch (45,45) = %+v, want black", got)
	}
}
