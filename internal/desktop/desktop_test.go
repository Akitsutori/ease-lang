package desktop

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestDesktopFontAtlasPrintableASCIIAndAA(t *testing.T) {
	atlas, uvs := BuildFontAtlas()
	if len(atlas) != FontAtlasW*FontAtlasH {
		t.Fatalf("expected atlas size %d, got %d", FontAtlasW*FontAtlasH, len(atlas))
	}

	type uvEntry struct {
		r  rune
		uv GlyphUV
	}
	entries := make([]uvEntry, 0, len(uvs))
	for r, uv := range uvs {
		entries = append(entries, uvEntry{r: r, uv: uv})
	}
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

	for r := rune(32); r <= 126; r++ {
		uv, ok := uvs[r]
		if !ok {
			t.Fatalf("missing printable ASCII rune %d (%q)", r, r)
		}
		if uv.U0 < 0 || uv.V0 < 0 || uv.U1 > 1 || uv.V1 > 1 || uv.U1 <= uv.U0 || uv.V1 <= uv.V0 {
			t.Fatalf("invalid UV bounds for %q: %+v", r, uv)
		}
		quads := AppendFontLabel(nil, uvs, 10, 20, 16, string(r), RGBA{255, 255, 255, 255})
		if len(quads) != 6*8 {
			t.Fatalf("expected 48 floats for %q, got %d", r, len(quads))
		}
	}

	for _, r := range []rune{'ä', 'ö', 'ü', 'Ä', 'Ö', 'Ü', 'ß', '—'} {
		if _, ok := uvs[r]; !ok {
			t.Fatalf("missing extended rune %q", r)
		}
	}

	antiAliased := 0
	for _, b := range atlas {
		if b > 0 && b < 255 {
			antiAliased++
		}
	}
	if antiAliased == 0 {
		t.Fatal("expected smooth anti-aliased grayscale pixels (0 < a < 255) in gomono atlas")
	}
}

func TestDesktopShaderInvariants(t *testing.T) {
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
			t.Fatalf("shader %s missing '#version 330 core'", name)
		}
		if !strings.HasSuffix(src, "\x00") {
			t.Fatalf("shader %s missing null terminator", name)
		}
	}
}

func TestDesktop2DAnd3DGeometryBuilders(t *testing.T) {
	ov := AppendOverlayBox(nil, 10, 20, 100, 40, true, 0, RGBA{255, 0, 0, 255})
	ov = AppendOverlayBox(ov, 10, 20, 100, 40, false, 2, RGBA{0, 255, 0, 255})
	ov = AppendOverlayCircle(ov, 50, 50, 20, true, 2, RGBA{0, 0, 255, 255})
	ov = AppendOverlayLine(ov, 0, 0, 50, 50, 2, RGBA{255, 255, 255, 255})
	ov = AppendOverlayTriangle(ov, 0, 0, 20, 0, 10, 20, true, 2, RGBA{255, 255, 0, 255})
	if len(ov) == 0 || len(ov)%6 != 0 {
		t.Fatalf("invalid 2D overlay vertex float count: %d", len(ov))
	}

	tris := []Mesh3DTri{{
		A:     Vec3{-1, -1, 3},
		B:     Vec3{1, -1, 3},
		C:     Vec3{0, 1, 3},
		Color: RGBA{0, 255, 128, 255},
	}}
	lights := []Mesh3DLight{{Pos: Vec3{0, 0, 1}, R: 1, G: 1, B: 1, Intensity: 1.5}}
	verts := BuildRasterVertices(tris, lights, nil)
	if len(verts) != 18 {
		t.Fatalf("expected 18 floats, got %d", len(verts))
	}
	if verts[4] <= 0.2 {
		t.Fatalf("expected lit green channel > 0.2, got %v", verts[4])
	}
}

func TestDesktopLockedMouseDelta720(t *testing.T) {
	const cx, cy = 640, 360
	if dx, dy, moved := LockedMouseDelta(cx, cy, cx, cy); moved || dx != 0 || dy != 0 {
		t.Fatalf("expected recenter event to be ignored, got (%v,%v,%v)", dx, dy, moved)
	}
	mx, my := 1_000_000.0, 1_000_000.0
	for range 250 {
		dx, dy, moved := LockedMouseDelta(cx+15, cy-8, cx, cy)
		if !moved || dx != 15 || dy != -8 {
			t.Fatalf("unexpected delta (%v,%v,%v)", dx, dy, moved)
		}
		mx += dx
		my += dy
	}
	for range 400 {
		dx, dy, moved := LockedMouseDelta(cx-20, cy+5, cx, cy)
		if !moved {
			t.Fatal("expected left move")
		}
		mx += dx
		my += dy
	}
	if mx < 0 || my < 0 {
		t.Fatalf("virtual coords crossed < 0: (%v,%v)", mx, my)
	}
}

func TestDesktopPCMMixerPolyphonyAndClamping(t *testing.T) {
	mixer := NewPCMMixer()
	pcmA := make([]byte, 1024*4)
	pcmB := make([]byte, 1024*4)
	posSample := int16(25000)
	negSample := int16(-25000)
	for i := range 1024 {
		binary.LittleEndian.PutUint16(pcmA[i*4:i*4+2], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmA[i*4+2:i*4+4], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmB[i*4:i*4+2], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmB[i*4+2:i*4+4], uint16(negSample))
	}

	sA := mixer.NewStream(pcmA)
	sB := mixer.NewStream(pcmB)
	if sA.IsPlaying() || sB.IsPlaying() {
		t.Fatal("new stream should not be playing until Play()")
	}
	sA.Play()
	sB.Play()
	if !sA.IsPlaying() || !sB.IsPlaying() {
		t.Fatal("streams should report IsPlaying() after Play()")
	}

	out := make([]int16, 1024*2)
	mixer.RenderBlock(out)
	// Left channel: 25000 + 25000 = 50000 -> clamped to 32767
	if out[0] != 32767 {
		t.Fatalf("expected left channel clamped to 32767, got %d", out[0])
	}
	// Right channel: 25000 - 25000 = 0
	if out[1] != 0 {
		t.Fatalf("expected right channel canceled to 0, got %d", out[1])
	}
	if sA.IsPlaying() || sB.IsPlaying() {
		t.Fatal("streams should stop playing once all samples are consumed")
	}

	// Pause & Close lifecycle
	sC := mixer.NewStream(pcmA)
	sC.Play()
	sC.Pause()
	if sC.IsPlaying() {
		t.Fatal("paused stream should not report IsPlaying()")
	}
	if err := sC.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	// Verify UnpackBlitRGBA
	raw := make([]byte, 2*8)
	binary.LittleEndian.PutUint64(raw[0:8], math.Float64bits(float64(0x123456)))
	binary.LittleEndian.PutUint64(raw[8:16], math.Float64bits(math.NaN()))
	dst := make([]byte, 2*4)
	UnpackBlitRGBA(raw, dst, 2)
	if dst[0] != 0x12 || dst[1] != 0x34 || dst[2] != 0x56 || dst[7] != 255 {
		t.Fatalf("unexpected UnpackBlitRGBA output: %v", dst)
	}
}
