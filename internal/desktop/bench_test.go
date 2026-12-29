package desktop

import (
	"encoding/binary"
	"testing"
)

func BenchmarkBuildFontAtlas(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		atlas, uvs := BuildFontAtlasFamily(FontMono)
		if len(atlas) == 0 || len(uvs) == 0 {
			b.Fatal("empty atlas")
		}
	}
}

func BenchmarkSpreadsheet2DGeometry(b *testing.B) {
	_, uvs := BuildFontAtlasFamily(FontMono)
	ov := make([]float32, 0, 500*36)
	fv := make([]float32, 0, 200*8*6*8)
	colCell := RGBA{30, 41, 59, 255}
	colText := RGBA{226, 232, 240, 255}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ov = ov[:0]
		fv = fv[:0]
		for i := range 500 {
			x := float32((i % 20) * 60)
			y := float32((i / 20) * 24)
			ov = AppendOverlayQuad(ov, x, y, 58, 22, colCell)
		}
		for i := range 200 {
			x := float64((i % 10) * 90)
			y := float64((i / 10) * 24)
			fv = AppendFontLabel(fv, uvs, x, y, 13, "123.45", colText)
		}
	}
}

func BenchmarkWorld3DPrimitiveBuild(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		verts := BuildUnitBoxVerts()
		if len(verts) == 0 {
			b.Fatal("empty box verts")
		}
	}
}

func BenchmarkPCMMixerRenderBlock(b *testing.B) {
	mixer := NewPCMMixer()
	pcm := make([]byte, 44100*4)
	posSample := int16(4000)
	negSample := int16(-4000)
	for i := 0; i < len(pcm); i += 4 {
		binary.LittleEndian.PutUint16(pcm[i:i+2], uint16(posSample))
		binary.LittleEndian.PutUint16(pcm[i+2:i+4], uint16(negSample))
	}
	for range 4 {
		s := mixer.NewStream(pcm)
		s.Play()
	}
	out := make([]int16, 1024*2)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		mixer.RenderBlock(out)
		// Rewind streams in-place when exhausted during long benchmark iterations
		mixer.rewindAllForBench()
	}
}
