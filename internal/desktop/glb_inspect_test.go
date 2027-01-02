package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func buildTestGLB(t *testing.T, invertNormals bool) []byte {
	t.Helper()
	var bin bytes.Buffer
	pos := []float32{
		-0.5, -0.5, 0,
		0.5, -0.5, 0,
		0.5, 0.5, 0,
	}
	nz := float32(1)
	if invertNormals {
		nz = -1
	}
	nrm := []float32{
		0, 0, nz,
		0, 0, nz,
		0, 0, nz,
	}
	uv := []float32{0, 0, 1, 0, 1, 1}
	idx := []uint16{0, 1, 2}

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

	uvOff := bin.Len()
	for _, v := range uv {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	uvLen := bin.Len() - uvOff

	idxOff := bin.Len()
	for _, v := range idx {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	idxLen := bin.Len() - idxOff
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatal(err)
	}
	imgOff := bin.Len()
	bin.Write(imgBuf.Bytes())
	imgLen := imgBuf.Len()
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}

	doc := map[string]any{
		"asset":  map[string]string{"version": "2.0"},
		"scene":  0,
		"scenes": []map[string]any{{"nodes": []int{0}}},
		"nodes":  []map[string]any{{"name": "tri_node", "mesh": 0, "translation": []float64{1, 2, 3}}},
		"meshes": []map[string]any{{
			"name": "tri_mesh",
			"primitives": []map[string]any{{
				"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2},
				"indices":    3,
				"material":   0,
			}},
		}},
		"materials": []map[string]any{{
			"name":      "mat0",
			"alphaMode": "MASK",
			"pbrMetallicRoughness": map[string]any{
				"baseColorTexture": map[string]int{"index": 0},
			},
		}},
		"textures": []map[string]any{{"source": 0}},
		"images":   []map[string]any{{"bufferView": 4, "mimeType": "image/png"}},
		"buffers":  []map[string]any{{"byteLength": bin.Len()}},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": posOff, "byteLength": posLen},
			{"buffer": 0, "byteOffset": nrmOff, "byteLength": nrmLen},
			{"buffer": 0, "byteOffset": uvOff, "byteLength": uvLen},
			{"buffer": 0, "byteOffset": idxOff, "byteLength": idxLen},
			{"buffer": 0, "byteOffset": imgOff, "byteLength": imgLen},
		},
		"accessors": []map[string]any{
			{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
			{"bufferView": 1, "componentType": 5126, "count": 3, "type": "VEC3"},
			{"bufferView": 2, "componentType": 5126, "count": 3, "type": "VEC2"},
			{"bufferView": 3, "componentType": 5123, "count": 3, "type": "SCALAR"},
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

func TestInspectAndLoadGLB(t *testing.T) {
	good := buildTestGLB(t, false)
	rep, err := InspectGLB(good)
	if err != nil {
		t.Fatalf("InspectGLB good failed: %v", err)
	}
	if !rep.OK || rep.Triangles != 1 || rep.BadNormalDots != 0 || rep.Images != 1 {
		t.Fatalf("unexpected good report: %+v", rep)
	}
	if rep.MinPos[0] != 0.5 || rep.MaxPos[0] != 1.5 || rep.MinPos[1] != 1.5 {
		t.Fatalf("expected node translation applied to bounds, got min=%v max=%v", rep.MinPos, rep.MaxPos)
	}
	if rep.ImagesInfo[0].Width != 2 || rep.ImagesInfo[0].Height != 2 {
		t.Fatalf("expected 2x2 image config, got %+v", rep.ImagesInfo[0])
	}

	bad := buildTestGLB(t, true)
	badRep, err := InspectGLB(bad)
	if err != nil {
		t.Fatalf("InspectGLB bad returned error: %v", err)
	}
	if badRep.OK || badRep.BadNormalDots != 3 {
		t.Fatalf("expected inverted normals flagged (3 bad dots), got %+v", badRep)
	}

	world, tex, err := LoadGLBToWorld3D(good)
	if err != nil {
		t.Fatalf("LoadGLBToWorld3D failed: %v", err)
	}
	if len(world.Props) != 1 || world.Props[0].CustomMesh == nil || len(tex) != 1 {
		t.Fatalf("unexpected loaded GLB world: props=%d tex=%d", len(world.Props), len(tex))
	}
	if world.Props[0].Material.AlphaMode != 2 {
		t.Fatalf("expected MASK alpha mode (2), got %d", world.Props[0].Material.AlphaMode)
	}
}
