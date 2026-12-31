package main

import (
	"ease-lang/internal/desktop"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestGLFontAtlasPacking(t *testing.T) {
	atlas, uvs := desktop.BuildFontAtlasFamily(desktop.FontMono)
	if len(atlas) != desktop.FontAtlasW*desktop.FontAtlasH {
		t.Fatalf("expected atlas size %d, got %d", desktop.FontAtlasW*desktop.FontAtlasH, len(atlas))
	}
	if len(uvs) == 0 {
		t.Fatal("expected non-empty glyph UV map")
	}
	for _, r := range []rune{'A', 'Z', '0', '9', '?', 'ä', '—'} {
		uv, ok := uvs[r]
		if !ok {
			t.Fatalf("missing rune %q in packed font atlas", r)
		}
		if uv.U0 < 0 || uv.V0 < 0 || uv.U1 > 1 || uv.V1 > 1 || uv.U1 <= uv.U0 || uv.V1 <= uv.V0 {
			t.Fatalf("invalid UV rect for %q: %+v", r, uv)
		}
	}
	nonZero := 0
	antiAliased := 0
	for _, b := range atlas {
		if b != 0 {
			nonZero++
			if b < 255 {
				antiAliased++
			}
		}
	}
	if nonZero < 5000 {
		t.Fatalf("expected populated TrueType glyph pixels in atlas, got %d", nonZero)
	}
	if antiAliased == 0 {
		t.Fatal("expected smooth anti-aliased grayscale pixels (0 < a < 255) in gomono atlas")
	}
}

func TestGLShaderSourceInvariants(t *testing.T) {
	shaders := map[string]string{
		"blitVS":      desktop.GLBlitVS,
		"blitFS":      desktop.GLBlitFS,
		"overlay2DVS": desktop.GLOverlay2DVS,
		"overlay2DFS": desktop.GLOverlay2DFS,
		"fontVS":      desktop.GLFontVS,
		"fontFS":      desktop.GLFontFS,
	}
	for name, src := range shaders {
		if !strings.HasPrefix(src, "#version 330 core\n") {
			t.Fatalf("shader %s missing '#version 330 core' header", name)
		}
		if !strings.HasSuffix(src, "\x00") {
			t.Fatalf("shader %s missing null terminator", name)
		}
	}
	if !strings.Contains(desktop.GLBlitFS, "1.0 - vUV.y") {
		t.Fatal("GLBlitFS must flip V for top-down grid orientation")
	}
}

func TestGLUnpackBlitRGBAAndFontQuads(t *testing.T) {
	// 1. unpackBlitRGBA
	raw := make([]byte, 3*8)
	vals := [3]float64{float64(0x112233), math.NaN(), float64(0xaabbcc)}
	for i, v := range vals {
		binary.LittleEndian.PutUint64(raw[i*8:i*8+8], math.Float64bits(v))
	}
	dst := make([]byte, 3*4)
	desktop.UnpackBlitRGBA(raw, dst, 3)
	want := []byte{0x11, 0x22, 0x33, 255, 0, 0, 0, 255, 0xaa, 0xbb, 0xcc, 255}
	for i := range want {
		if dst[i] != want[i] {
			t.Fatalf("unpackBlitRGBA byte %d: got %#x want %#x", i, dst[i], want[i])
		}
	}

	// 2. 2D overlay & font label vertex emission
	ov := desktop.AppendOverlayQuad(nil, 10, 20, 30, 40, mkRGBA(255, 128, 0, 255))
	ov = desktop.AppendOverlayCircle(ov, 50, 50, 10, true, 2, mkRGBA(0, 200, 255, 255))
	if len(ov) == 0 || len(ov)%6 != 0 {
		t.Fatalf("unexpected overlay vertex float count: %d", len(ov))
	}
	_, uvs := desktop.BuildFontAtlasFamily(desktop.FontMono)
	fv := desktop.AppendFontLabel(nil, uvs, 8, 8, 16, "Ease", mkRGBA(255, 255, 255, 255))
	if len(fv) != 4*6*8 {
		t.Fatalf("expected %d font floats for 4 glyphs, got %d", 4*6*8, len(fv))
	}
}

func TestGLPrintableASCIIFontAtlasAndQuads(t *testing.T) {
	atlas, uvs := desktop.BuildFontAtlasFamily(desktop.FontMono)
	type uvEntry struct {
		r  rune
		uv desktop.GlyphUV
	}
	entries := make([]uvEntry, 0, len(uvs))
	for r, uv := range uvs {
		entries = append(entries, uvEntry{r: r, uv: uv})
	}

	// Verify no two glyphs in the packed atlas have overlapping UV rectangles.
	for i := range entries {
		a := entries[i]
		for j := i + 1; j < len(entries); j++ {
			b := entries[j]
			overlapX := a.uv.U0 < b.uv.U1 && b.uv.U0 < a.uv.U1
			overlapY := a.uv.V0 < b.uv.V1 && b.uv.V0 < a.uv.V1
			if overlapX && overlapY {
				t.Fatalf("overlapping UV rects for %q (%+v) and %q (%+v)", a.r, a.uv, b.r, b.uv)
			}
		}
	}

	// Verify every printable ASCII rune (32..126) has valid UVs, atlas pixels, and non-empty quads.
	for r := rune(32); r <= 126; r++ {
		uv, ok := uvs[r]
		if !ok {
			t.Fatalf("missing printable ASCII rune %d (%q)", r, r)
		}
		if uv.U0 < 0 || uv.V0 < 0 || uv.U1 > 1 || uv.V1 > 1 || uv.U1 <= uv.U0 || uv.V1 <= uv.V0 {
			t.Fatalf("invalid UV bounds for %q: %+v", r, uv)
		}
		if r >= 33 {
			x0 := int(math.Round(float64(uv.U0 * desktop.FontAtlasW)))
			y0 := int(math.Round(float64(uv.V0 * desktop.FontAtlasH)))
			x1 := int(math.Round(float64(uv.U1 * desktop.FontAtlasW)))
			y1 := int(math.Round(float64(uv.V1 * desktop.FontAtlasH)))
			lit := 0
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					if atlas[py*desktop.FontAtlasW+px] != 0 {
						lit++
					}
				}
			}
			if lit == 0 {
				t.Fatalf("printable ASCII rune %q has 0 lit pixels in atlas rect [%d,%d)-[%d,%d)", r, x0, y0, x1, y1)
			}
		}

		quads := desktop.AppendFontLabel(nil, uvs, 10, 20, 16, string(r), mkRGBA(255, 255, 255, 255))
		if len(quads) != 6*8 {
			t.Fatalf("expected 48 floats (1 quad) for %q, got %d", r, len(quads))
		}
		for vi := range 6 {
			u := quads[vi*8+2]
			v := quads[vi*8+3]
			if (u != uv.U0 && u != uv.U1) || (v != uv.V0 && v != uv.V1) {
				t.Fatalf("vertex %d UV (%v,%v) does not match glyph %q UV %+v", vi, u, v, r, uv)
			}
		}
	}
}
