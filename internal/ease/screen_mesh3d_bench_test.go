package ease

import (
	"math"
	"testing"
)

func BenchmarkCPUSoftwareRasterizer1000Tris(b *testing.B) {
	const fbW, fbH = 480, 270
	pix := make([]byte, fbW*fbH*4)
	zbuf := make([]float64, fbW*fbH)
	focal := (float64(fbH) * 0.5) / math.Tan((70.0*math.Pi/180.0)*0.5)

	tris := make([][3]meshVec3, 1000)
	for i := range tris {
		ox := float64(i%20)*0.12 - 1.2
		oy := float64(i/20)*0.04 - 1.0
		tris[i] = [3]meshVec3{
			{ox, oy, 3.0},
			{ox + 0.5, oy, 3.0},
			{ox + 0.25, oy + 0.5, 3.0},
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for i := range zbuf {
			zbuf[i] = math.MaxFloat64
		}
		for i := range tris {
			t := tris[i]
			rasterizeClippedTri(pix, zbuf, fbW, fbH, focal, t[0], t[1], t[2], 0.8, 0.8, 0.8, 0.22, 0.74, 0.97)
		}
	}
}
