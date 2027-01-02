package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"
)

func buildBoxTestGLB(t *testing.T, sx, sy, sz float64, tx float64, invertWinding bool) []byte {
	t.Helper()
	md := BuildBoxMeshData(sx, sy, sz)
	indices := make([]uint16, len(md.Indices))
	for i := 0; i+2 < len(md.Indices); i += 3 {
		if invertWinding {
			indices[i] = uint16(md.Indices[i])
			indices[i+1] = uint16(md.Indices[i+2])
			indices[i+2] = uint16(md.Indices[i+1])
		} else {
			indices[i] = uint16(md.Indices[i])
			indices[i+1] = uint16(md.Indices[i+1])
			indices[i+2] = uint16(md.Indices[i+2])
		}
	}
	return encodeSimpleGLB(t, md.Positions, md.Normals, indices, tx)
}

func buildCylinderTestGLB(t *testing.T, r, h float64, segs int) []byte {
	t.Helper()
	var pos, nrm []float32
	var idx []uint16
	hy := float32(h * 0.5)
	rf := float32(r)
	for j := range segs {
		a0 := float64(j) / float64(segs) * 2 * math.Pi
		a1 := float64(j+1) / float64(segs) * 2 * math.Pi
		c0, s0 := float32(math.Cos(a0)), float32(math.Sin(a0))
		c1, s1 := float32(math.Cos(a1)), float32(math.Sin(a1))
		base := uint16(len(pos) / 3)
		pos = append(pos, c0*rf, -hy, s0*rf, c0*rf, hy, s0*rf, c1*rf, -hy, s1*rf, c1*rf, hy, s1*rf)
		nrm = append(nrm, c0, 0, s0, c0, 0, s0, c1, 0, s1, c1, 0, s1)
		idx = append(idx, base, base+1, base+2, base+1, base+3, base+2)
	}
	return encodeSimpleGLB(t, pos, nrm, idx, 0)
}

func encodeSimpleGLB(t *testing.T, pos, nrm []float32, idx []uint16, tx float64) []byte {
	t.Helper()
	var bin bytes.Buffer
	posOff := bin.Len()
	for _, v := range pos {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	posLen := bin.Len() - posOff
	nrmOff := bin.Len()
	for _, v := range nrm {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	nrmLen := bin.Len() - nrmOff
	idxOff := bin.Len()
	for _, v := range idx {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	idxLen := bin.Len() - idxOff
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}

	doc := map[string]any{
		"asset":  map[string]string{"version": "2.0"},
		"scene":  0,
		"scenes": []map[string]any{{"nodes": []int{0}}},
		"nodes":  []map[string]any{{"name": "part", "mesh": 0, "translation": []float64{tx, 0, 0}}},
		"meshes": []map[string]any{{
			"name": "part",
			"primitives": []map[string]any{{
				"attributes": map[string]int{"POSITION": 0, "NORMAL": 1},
				"indices":    2,
			}},
		}},
		"buffers": []map[string]any{{"byteLength": bin.Len()}},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": posOff, "byteLength": posLen},
			{"buffer": 0, "byteOffset": nrmOff, "byteLength": nrmLen},
			{"buffer": 0, "byteOffset": idxOff, "byteLength": idxLen},
		},
		"accessors": []map[string]any{
			{"bufferView": 0, "componentType": 5126, "count": len(pos) / 3, "type": "VEC3"},
			{"bufferView": 1, "componentType": 5126, "count": len(nrm) / 3, "type": "VEC3"},
			{"bufferView": 2, "componentType": 5123, "count": len(idx), "type": "SCALAR"},
		},
	}
	jsonBytes, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}
	var out bytes.Buffer
	out.WriteString("glTF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(2))
	_ = binary.Write(&out, binary.LittleEndian, uint32(12+8+len(jsonBytes)+8+bin.Len()))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(jsonBytes)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x4E4F534A))
	out.Write(jsonBytes)
	_ = binary.Write(&out, binary.LittleEndian, uint32(bin.Len()))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x004E4942))
	out.Write(bin.Bytes())
	return out.Bytes()
}

func TestCompareGLBIdentical(t *testing.T) {
	ref := buildBoxTestGLB(t, 1.0, 2.0, 0.5, 0, false)
	rep, err := CompareGLB(ref, ref, GLBCompareBudget{
		MaxHausdorffRatio: 0.001,
		MaxBBoxDeltaRatio: 0.001,
		MaxAreaDeltaRatio: 0.001,
		MaxVolDeltaRatio:  0.001,
	})
	if err != nil {
		t.Fatalf("CompareGLB failed: %v", err)
	}
	if !rep.OK {
		t.Fatalf("expected identical GLB comparison OK, got errors=%v", rep.Errors)
	}
	if rep.HausdorffDist > 1e-6 || rep.BBoxDelta > 1e-6 || rep.AreaDeltaRatio > 1e-6 || rep.VolDeltaRatio > 1e-6 {
		t.Fatalf("expected zero deltas for identical GLB, got %+v", rep)
	}
}

func TestCompareGLBCylinderSagitta(t *testing.T) {
	ref := buildCylinderTestGLB(t, 0.5, 1.0, 64)
	coarse := buildCylinderTestGLB(t, 0.5, 1.0, 8)
	rep, err := CompareGLB(ref, coarse, GLBCompareBudget{})
	if err != nil {
		t.Fatalf("CompareGLB failed: %v", err)
	}
	// Analytical sagitta between circle r=0.5 and inscribed 8-gon.
	wantSagitta := 0.5 * (1.0 - math.Cos(math.Pi/8.0))
	if rep.HausdorffDist < wantSagitta*0.65 || rep.HausdorffDist > wantSagitta*1.35 {
		t.Fatalf("HausdorffDist=%.5f, want near analytical sagitta %.5f", rep.HausdorffDist, wantSagitta)
	}
	if rep.CandTris >= rep.RefTris {
		t.Fatalf("expected fewer tris in coarse cylinder: cand=%d ref=%d", rep.CandTris, rep.RefTris)
	}
}

func TestCompareGLBDetectsShrinkAndShiftAndFlip(t *testing.T) {
	ref := buildBoxTestGLB(t, 1.0, 1.0, 1.0, 0, false)

	shrunk := buildBoxTestGLB(t, 0.8, 0.8, 0.8, 0, false)
	repShrink, err := CompareGLB(ref, shrunk, GLBCompareBudget{MaxHausdorffRatio: 0.02, MaxAreaDeltaRatio: 0.05})
	if err != nil {
		t.Fatalf("CompareGLB shrink failed: %v", err)
	}
	if repShrink.OK {
		t.Fatalf("expected shrunk box to fail budget, got %+v", repShrink)
	}
	if repShrink.BBoxDelta < 0.09 || repShrink.BBoxDelta > 0.11 {
		t.Fatalf("shrink BBoxDelta=%.4f, want ~0.10", repShrink.BBoxDelta)
	}
	if repShrink.AreaDeltaRatio < 0.35 || repShrink.AreaDeltaRatio > 0.37 {
		t.Fatalf("shrink AreaDeltaRatio=%.4f, want ~0.36", repShrink.AreaDeltaRatio)
	}

	shifted := buildBoxTestGLB(t, 1.0, 1.0, 1.0, 0.25, false)
	repShift, err := CompareGLB(ref, shifted, GLBCompareBudget{MaxBBoxDeltaRatio: 0.02})
	if err != nil {
		t.Fatalf("CompareGLB shift failed: %v", err)
	}
	if repShift.OK {
		t.Fatalf("expected shifted box to fail bbox budget, got %+v", repShift)
	}
	if repShift.BBoxDelta < 0.24 || repShift.BBoxDelta > 0.26 {
		t.Fatalf("shift BBoxDelta=%.4f, want ~0.25", repShift.BBoxDelta)
	}

	flipped := buildBoxTestGLB(t, 1.0, 1.0, 1.0, 0, true)
	repFlip, err := CompareGLB(ref, flipped, GLBCompareBudget{MaxVolDeltaRatio: 0.05})
	if err != nil {
		t.Fatalf("CompareGLB flip failed: %v", err)
	}
	if repFlip.OK {
		t.Fatalf("expected inverted winding box to fail volume budget, got %+v", repFlip)
	}
	if repFlip.CandVolume >= 0 {
		t.Fatalf("expected negative signed volume for inverted box, got %.4f", repFlip.CandVolume)
	}
}
