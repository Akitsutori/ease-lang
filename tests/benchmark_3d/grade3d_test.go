package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"testing"
)

func buildMinimalTestGLB(t *testing.T) []byte {
	t.Helper()
	var pngBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	// Minimal 1-triangle mesh (3 vertices * 12 bytes = 36 bytes, 3 uint16 indices = 6 bytes -> padded 8)
	var bin bytes.Buffer
	verts := []float32{
		0, 0, 0,
		1, 0, 0,
		0, 1, 0,
	}
	for _, f := range verts {
		_ = binary.Write(&bin, binary.LittleEndian, f)
	}
	idx := []uint16{0, 1, 2, 0}
	for _, u := range idx {
		_ = binary.Write(&bin, binary.LittleEndian, u)
	}
	imgOff := bin.Len()
	bin.Write(pngBytes)
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}

	doc := map[string]any{
		"asset": map[string]any{"version": "2.0"},
		"scene": 0,
		"scenes": []map[string]any{
			{"nodes": []int{0}},
		},
		"nodes": []map[string]any{
			{"name": "root_group", "children": []int{1}},
			{"name": "tri_prop", "mesh": 0},
		},
		"meshes": []map[string]any{
			{
				"name": "tri_mesh",
				"primitives": []map[string]any{
					{
						"attributes": map[string]any{"POSITION": 0},
						"indices":    1,
						"material":   0,
					},
				},
			},
		},
		"materials": []map[string]any{
			{
				"name":          "PBRMat",
				"normalTexture": map[string]any{"index": 0},
				"pbrMetallicRoughness": map[string]any{
					"baseColorTexture":         map[string]any{"index": 0},
					"metallicRoughnessTexture": map[string]any{"index": 0},
				},
			},
		},
		"textures": []map[string]any{{"source": 0}},
		"images":   []map[string]any{{"bufferView": 2, "mimeType": "image/png"}},
		"accessors": []map[string]any{
			{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": []float64{0, 0, 0}, "max": []float64{1, 1, 0}},
			{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
		},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": 0, "byteLength": 36},
			{"buffer": 0, "byteOffset": 36, "byteLength": 6},
			{"buffer": 0, "byteOffset": imgOff, "byteLength": len(pngBytes)},
		},
		"buffers": []map[string]any{{"byteLength": bin.Len()}},
	}
	jsonRaw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(jsonRaw)%4 != 0 {
		jsonRaw = append(jsonRaw, ' ')
	}

	total := 12 + 8 + len(jsonRaw) + 8 + bin.Len()
	var glb bytes.Buffer
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x46546C67))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(2))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(total))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(len(jsonRaw)))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x4E4F534A))
	glb.Write(jsonRaw)
	_ = binary.Write(&glb, binary.LittleEndian, uint32(bin.Len()))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x004E4942))
	glb.Write(bin.Bytes())
	return glb.Bytes()
}

func TestGradeGLBValidAsset(t *testing.T) {
	raw := buildMinimalTestGLB(t)
	rep, err := GradeGLB(raw)
	if err != nil {
		t.Fatalf("GradeGLB failed: %v", err)
	}
	if rep.MaxHierarchyDepth != 2 {
		t.Fatalf("expected hierarchy depth 2, got %d", rep.MaxHierarchyDepth)
	}
	if rep.MaxTexRes != 128 {
		t.Fatalf("expected max tex res 128, got %d", rep.MaxTexRes)
	}
	if !rep.HasBaseColorTex || !rep.HasMetalRoughTex || !rep.HasNormalTex {
		t.Fatalf("expected all 3 PBR maps detected, got %+v", rep)
	}
	if !rep.Grounded {
		t.Fatalf("expected grounded=true, got bounds %v..%v", rep.BoundsMin, rep.BoundsMax)
	}
	if rep.TotalScore <= 0 || rep.TotalScore > 100 {
		t.Fatalf("unexpected total score %d", rep.TotalScore)
	}
}
