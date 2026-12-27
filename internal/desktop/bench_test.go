package desktop

import (
	"encoding/binary"
	"testing"
)

func BenchmarkBuildFontAtlas(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		atlas, uvs := BuildFontAtlas()
		if len(atlas) == 0 || len(uvs) == 0 {
			b.Fatal("empty atlas")
		}
	}
}

func BenchmarkSpreadsheet2DGeometry(b *testing.B) {
	_, uvs := BuildFontAtlas()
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

func BenchmarkRasterMeshVertexBuild(b *testing.B) {
	tris := make([]Mesh3DTri, 1000)
	for i := range tris {
		f := float64(i) * 0.01
		tris[i] = Mesh3DTri{
			A:     Vec3{f, 0, 3},
			B:     Vec3{f + 1, 0, 3},
			C:     Vec3{f, 1, 3},
			Color: RGBA{56, 189, 248, 255},
		}
	}
	lights := []Mesh3DLight{
		{Pos: Vec3{0, 4, 2}, R: 1, G: 0.9, B: 0.8, Intensity: 1.5},
		{Pos: Vec3{5, 2, 5}, R: 0.2, G: 0.8, B: 1.0, Intensity: 1.2},
	}
	dst := make([]float32, 0, 1000*18)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		dst = BuildRasterVertices(tris, lights, dst)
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
