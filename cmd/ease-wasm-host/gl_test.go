package main

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestGLFontAtlasPacking(t *testing.T) {
	atlas, uvs := buildFontAtlas()
	if len(atlas) != fontAtlasW*fontAtlasH {
		t.Fatalf("expected atlas size %d, got %d", fontAtlasW*fontAtlasH, len(atlas))
	}
	if len(uvs) == 0 {
		t.Fatal("expected non-empty glyph UV map")
	}
	for _, r := range []rune{'A', 'Z', '0', '9', '?', 'ä', '—'} {
		uv, ok := uvs[r]
		if !ok {
			t.Fatalf("missing rune %q in packed font atlas", r)
		}
		if uv.u0 < 0 || uv.v0 < 0 || uv.u1 > 1 || uv.v1 > 1 || uv.u1 <= uv.u0 || uv.v1 <= uv.v0 {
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
		"blitVS":      glBlitVS,
		"blitFS":      glBlitFS,
		"rasterVS":    glRasterVS,
		"rasterFS":    glRasterFS,
		"overlay2DVS": glOverlay2DVS,
		"overlay2DFS": glOverlay2DFS,
		"fontVS":      glFontVS,
		"fontFS":      glFontFS,
	}
	for name, src := range shaders {
		if !strings.HasPrefix(src, "#version 330 core\n") {
			t.Fatalf("shader %s missing '#version 330 core' header", name)
		}
		if !strings.HasSuffix(src, "\x00") {
			t.Fatalf("shader %s missing null terminator", name)
		}
	}
	if !strings.Contains(glBlitFS, "1.0 - vUV.y") {
		t.Fatal("glBlitFS must flip V for top-down grid orientation")
	}
	if !strings.Contains(glRasterFS, "0.055") || !strings.Contains(glRasterFS, "vec3(0.04, 0.055, 0.095)") {
		t.Fatal("glRasterFS fog constants must match screen_mesh3d.go and wasm_assets.go")
	}
}

func TestGLUnpackBlitRGBAAndRasterWire(t *testing.T) {
	// 1. unpackBlitRGBA
	raw := make([]byte, 3*8)
	vals := [3]float64{float64(0x112233), math.NaN(), float64(0xaabbcc)}
	for i, v := range vals {
		binary.LittleEndian.PutUint64(raw[i*8:i*8+8], math.Float64bits(v))
	}
	dst := make([]byte, 3*4)
	unpackBlitRGBA(raw, dst, 3)
	want := []byte{0x11, 0x22, 0x33, 255, 0, 0, 0, 255, 0xaa, 0xbb, 0xcc, 255}
	for i := range want {
		if dst[i] != want[i] {
			t.Fatalf("unpackBlitRGBA byte %d: got %#x want %#x", i, dst[i], want[i])
		}
	}

	// 2. decodeRasterHeader + buildRasterVertexData
	buf := make([]byte, 36+44+24)
	putF32 := func(off int, v float32) {
		binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(v))
	}
	putF32(24, 72)
	binary.LittleEndian.PutUint32(buf[28:32], 1)
	binary.LittleEndian.PutUint32(buf[32:36], 1)
	putF32(36, -1)
	putF32(40, -1)
	putF32(44, 4)
	putF32(48, 1)
	putF32(52, -1)
	putF32(56, 4)
	putF32(60, 0)
	putF32(64, 1)
	putF32(68, 4)
	binary.LittleEndian.PutUint32(buf[72:76], 1)
	binary.LittleEndian.PutUint32(buf[76:80], 1)
	putF32(80, 0)
	putF32(84, 0)
	putF32(88, 2)
	putF32(92, 1.5)
	binary.LittleEndian.PutUint32(buf[96:100], 2)
	binary.LittleEndian.PutUint32(buf[100:104], 1)

	hdr := decodeRasterHeader(buf)
	if !hdr.valid || hdr.triCount != 1 || hdr.lightCnt != 1 || hdr.fovDeg != 72 {
		t.Fatalf("unexpected decoded raster header: %+v", hdr)
	}
	verts := buildRasterVertexData(buf, hdr, nil, func(ptr, _ uint32) string {
		if ptr == 1 {
			return "#00ff88"
		}
		return "#ffffff"
	})
	if len(verts) != 18 {
		t.Fatalf("expected 18 floats (1 lit triangle), got %d", len(verts))
	}
	if verts[4] <= 0.2 {
		t.Fatalf("expected lit green channel > 0.2, got %v", verts[4])
	}
	// Short header rejected cleanly
	if decodeRasterHeader(buf[:16]).valid {
		t.Fatal("expected short buffer to fail decodeRasterHeader")
	}

	// 3. 2D overlay & font label vertex emission
	ov := appendOverlayQuad(nil, 10, 20, 30, 40, rgba{255, 128, 0, 255})
	ov = appendOverlayCircle(ov, 50, 50, 10, true, 2, rgba{0, 200, 255, 255})
	if len(ov) == 0 || len(ov)%6 != 0 {
		t.Fatalf("unexpected overlay vertex float count: %d", len(ov))
	}
	_, uvs := buildFontAtlas()
	fv := appendFontLabel(nil, uvs, 8, 8, 16, "Ease", rgba{255, 255, 255, 255})
	if len(fv) != 4*6*8 {
		t.Fatalf("expected %d font floats for 4 glyphs, got %d", 4*6*8, len(fv))
	}
}

func TestGLPrintableASCIIFontAtlasAndQuads(t *testing.T) {
	atlas, uvs := buildFontAtlas()
	type uvEntry struct {
		r  rune
		uv glyphUV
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
			overlapX := a.uv.u0 < b.uv.u1 && b.uv.u0 < a.uv.u1
			overlapY := a.uv.v0 < b.uv.v1 && b.uv.v0 < a.uv.v1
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
		if uv.u0 < 0 || uv.v0 < 0 || uv.u1 > 1 || uv.v1 > 1 || uv.u1 <= uv.u0 || uv.v1 <= uv.v0 {
			t.Fatalf("invalid UV bounds for %q: %+v", r, uv)
		}
		if r >= 33 {
			x0 := int(math.Round(float64(uv.u0 * fontAtlasW)))
			y0 := int(math.Round(float64(uv.v0 * fontAtlasH)))
			x1 := int(math.Round(float64(uv.u1 * fontAtlasW)))
			y1 := int(math.Round(float64(uv.v1 * fontAtlasH)))
			lit := 0
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					if atlas[py*fontAtlasW+px] != 0 {
						lit++
					}
				}
			}
			if lit == 0 {
				t.Fatalf("printable ASCII rune %q has 0 lit pixels in atlas rect [%d,%d)-[%d,%d)", r, x0, y0, x1, y1)
			}
		}

		quads := appendFontLabel(nil, uvs, 10, 20, 16, string(r), rgba{255, 255, 255, 255})
		if len(quads) != 6*8 {
			t.Fatalf("expected 48 floats (1 quad) for %q, got %d", r, len(quads))
		}
		for vi := range 6 {
			u := quads[vi*8+2]
			v := quads[vi*8+3]
			if (u != uv.u0 && u != uv.u1) || (v != uv.v0 && v != uv.v1) {
				t.Fatalf("vertex %d UV (%v,%v) does not match glyph %q UV %+v", vi, u, v, r, uv)
			}
		}
	}
}
