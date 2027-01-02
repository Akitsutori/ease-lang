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

func encodeCustomGLB(t *testing.T, doc map[string]any, bin []byte) []byte {
	t.Helper()
	jsonBytes, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	var out bytes.Buffer
	out.WriteString("glTF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(2))
	_ = binary.Write(&out, binary.LittleEndian, uint32(12+8+len(jsonBytes)+8+len(bin)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(jsonBytes)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x4E4F534A))
	out.Write(jsonBytes)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(bin)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x004E4942))
	out.Write(bin)
	return out.Bytes()
}

func encodeTestPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeFloats(buf *bytes.Buffer, vals []float32) (off, length int) {
	off = buf.Len()
	for _, v := range vals {
		_ = binary.Write(buf, binary.LittleEndian, v)
	}
	return off, buf.Len() - off
}

func padBin4(buf *bytes.Buffer) {
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
}

func TestInspectGLBEquivalenceEdgeCases(t *testing.T) {
	// 1. Corrupt bytes -> error and OK=false.
	if rep, err := InspectGLB([]byte("nope")); err == nil || rep.OK || len(rep.Errors) == 0 {
		t.Fatalf("expected error on corrupt GLB, got rep=%+v err=%v", rep, err)
	}

	// 2. Empty scene (no meshes) -> OK=true, zeroed bounds.
	empty := encodeCustomGLB(t, map[string]any{
		"asset": map[string]string{"version": "2.0"},
		"nodes": []map[string]any{{"name": "empty"}},
	}, nil)
	eRep, err := InspectGLB(empty)
	if err != nil || !eRep.OK || eRep.Triangles != 0 || eRep.MinPos != [3]float64{0, 0, 0} || eRep.MaxPos != [3]float64{0, 0, 0} {
		t.Fatalf("unexpected empty report: %+v err=%v", eRep, err)
	}

	// 3. Missing POSITION -> OK=false with explicit error.
	noPos := encodeCustomGLB(t, map[string]any{
		"asset":  map[string]string{"version": "2.0"},
		"nodes":  []map[string]any{{"name": "np", "mesh": 0}},
		"meshes": []map[string]any{{"primitives": []map[string]any{{"attributes": map[string]int{}}}}},
	}, nil)
	npRep, err := InspectGLB(noPos)
	if err != nil || npRep.OK || len(npRep.Errors) != 1 {
		t.Fatalf("expected missing POSITION error, got %+v err=%v", npRep, err)
	}

	// 4. Non-indexed, missing normals, mode=1 skipped, zero-length normals, and full material flags.
	var bin bytes.Buffer
	pOff, pLen := writeFloats(&bin, []float32{0, 0, 0, 1, 0, 0, 0, 1, 0})
	nOff, nLen := writeFloats(&bin, []float32{0, 0, 0, 0, 0, 0, 0, 0, 0})
	padBin4(&bin)
	pngBytes := encodeTestPNG(t, color.NRGBA{100, 128, 200, 255})
	iOff := bin.Len()
	bin.Write(pngBytes)
	iLen := len(pngBytes)
	padBin4(&bin)

	rich := encodeCustomGLB(t, map[string]any{
		"asset": map[string]string{"version": "2.0"},
		"nodes": []map[string]any{
			{"name": "no_nrm", "mesh": 0},
			{"name": "zero_nrm", "mesh": 1},
			{"name": "lines", "mesh": 2},
		},
		"meshes": []map[string]any{
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0}, "material": 0}}},
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0, "NORMAL": 1}, "material": 1}}},
			{"primitives": []map[string]any{{"mode": 1, "attributes": map[string]int{"POSITION": 0}}}},
		},
		"materials": []map[string]any{
			{"name": "default_alpha", "doubleSided": true, "pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]int{"index": 0}, "metallicRoughnessTexture": map[string]int{"index": 0}}, "normalTexture": map[string]int{"index": 0}},
			{"name": "blend_mat", "alphaMode": "BLEND"},
		},
		"textures": []map[string]any{{"source": 0}},
		"images":   []map[string]any{{"bufferView": 2, "mimeType": "image/png"}},
		"buffers":  []map[string]any{{"byteLength": bin.Len()}},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": pOff, "byteLength": pLen},
			{"buffer": 0, "byteOffset": nOff, "byteLength": nLen},
			{"buffer": 0, "byteOffset": iOff, "byteLength": iLen},
		},
		"accessors": []map[string]any{
			{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
			{"bufferView": 1, "componentType": 5126, "count": 3, "type": "VEC3"},
		},
	}, bin.Bytes())

	rRep, err := InspectGLB(rich)
	if err != nil {
		t.Fatalf("InspectGLB rich failed: %v", err)
	}
	if rRep.OK || rRep.Triangles != 2 || rRep.ZeroLengthNormals != 3 || len(rRep.MeshIssues) != 2 {
		t.Fatalf("unexpected rich report: %+v", rRep)
	}
	if rRep.MaterialsInfo[0].AlphaMode != "OPAQUE" || !rRep.MaterialsInfo[0].DoubleSided || !rRep.MaterialsInfo[0].HasBaseTex || !rRep.MaterialsInfo[0].HasMRTex || !rRep.MaterialsInfo[0].HasNormTex {
		t.Fatalf("unexpected mat0 info: %+v", rRep.MaterialsInfo[0])
	}
	if rRep.MaterialsInfo[1].AlphaMode != "BLEND" {
		t.Fatalf("expected BLEND alphaMode, got %+v", rRep.MaterialsInfo[1])
	}
}

func TestLoadGLBToWorld3DEquivalence(t *testing.T) {
	if _, _, err := LoadGLBToWorld3D([]byte("bad")); err == nil {
		t.Fatal("expected error for corrupt GLB")
	}

	noMeshes := encodeCustomGLB(t, map[string]any{
		"asset": map[string]string{"version": "2.0"},
		"nodes": []map[string]any{{"name": "empty"}},
	}, nil)
	if _, _, err := LoadGLBToWorld3D(noMeshes); err == nil {
		t.Fatal("expected error for GLB with no renderable triangle meshes")
	}

	var bin bytes.Buffer
	pOff, pLen := writeFloats(&bin, []float32{0, 0, 0, 1, 0, 0, 0, 1, 0})
	padBin4(&bin)
	pngBytes := encodeTestPNG(t, color.NRGBA{20, 128, 200, 255})
	iOff := bin.Len()
	bin.Write(pngBytes)
	iLen := len(pngBytes)
	padBin4(&bin)

	rf := 0.4
	mf := 0.6
	glb := encodeCustomGLB(t, map[string]any{
		"asset": map[string]string{"version": "2.0"},
		"nodes": []map[string]any{
			{"name": "m0", "mesh": 0, "translation": []float64{2, 0, 0}},
			{"name": "m1", "mesh": 1},
			{"name": "m2", "mesh": 2},
			{"name": "skip", "mesh": 3},
		},
		"meshes": []map[string]any{
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0}, "material": 0}}},
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0}, "material": 1}}},
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0}}}},
			{"primitives": []map[string]any{{"mode": 1, "attributes": map[string]int{"POSITION": 0}}}},
		},
		"materials": []map[string]any{
			{
				"doubleSided":    true,
				"alphaMode":      "BLEND",
				"emissiveFactor": []float64{0.5, 1.0, 2.0},
				"pbrMetallicRoughness": map[string]any{
					"baseColorFactor":          []float64{1.0, 0.5, 0.0, 0.8},
					"roughnessFactor":          rf,
					"metallicFactor":           mf,
					"baseColorTexture":         map[string]any{"index": 0, "extensions": map[string]any{"KHR_texture_transform": map[string]any{"scale": []float64{3, 4}}}},
					"metallicRoughnessTexture": map[string]any{"index": 0},
				},
				"normalTexture":   map[string]any{"index": 0},
				"emissiveTexture": map[string]any{"index": 0},
			},
			{"alphaMode": "OPAQUE"},
		},
		"textures": []map[string]any{{"source": 0}},
		"images":   []map[string]any{{"bufferView": 1, "mimeType": "image/png"}},
		"buffers":  []map[string]any{{"byteLength": bin.Len()}},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": pOff, "byteLength": pLen},
			{"buffer": 0, "byteOffset": iOff, "byteLength": iLen},
		},
		"accessors": []map[string]any{
			{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
		},
	}, bin.Bytes())

	w, tex, err := LoadGLBToWorld3D(glb)
	if err != nil {
		t.Fatalf("LoadGLBToWorld3D failed: %v", err)
	}
	if len(w.Props) != 3 {
		t.Fatalf("expected 3 props (mode=1 skipped), got %d", len(w.Props))
	}
	// Shared base/normal/emissive texture cached to 1 handle + 2 split MR handles = 3 total.
	if len(tex) != 3 {
		t.Fatalf("expected 3 cached textures (1 base + 2 split MR), got %d", len(tex))
	}
	m0 := w.Props[0].Material
	if m0.DoubleSided != 1 || m0.AlphaMode != 3 || m0.Opacity != 0.8 || m0.Roughness != rf || m0.Metalness != mf {
		t.Fatalf("unexpected m0 PBR: %+v", m0)
	}
	if m0.UVScale != (Vec2{X: 3, Y: 4}) || m0.Glow != 2.0 || m0.Emissive.B != 255 {
		t.Fatalf("unexpected m0 UV/emissive: %+v", m0)
	}
	if m0.Texture == 0 || m0.NormalMap != m0.Texture || m0.EmissiveMap != m0.Texture || m0.RoughnessMap == 0 || m0.MetalnessMap == 0 {
		t.Fatalf("unexpected m0 texture handles: %+v", m0)
	}
	// Roughness channel comes from PNG G=128, metalness from B=200.
	if tex[m0.RoughnessMap].RGBA[0] != 128 || tex[m0.MetalnessMap].RGBA[0] != 200 {
		t.Fatalf("unexpected MR split: r=%d m=%d", tex[m0.RoughnessMap].RGBA[0], tex[m0.MetalnessMap].RGBA[0])
	}
	// Missing normals default to (0, 1, 0) and translation X=2 applies to bounds.
	if w.Props[0].CustomMesh.Normals[1] != 1 || w.Props[0].CustomMesh.MinPos[0] != 2 || w.Props[0].CustomMesh.MaxPos[0] != 3 {
		t.Fatalf("unexpected mesh normals/bounds: n=%v min=%v max=%v", w.Props[0].CustomMesh.Normals, w.Props[0].CustomMesh.MinPos, w.Props[0].CustomMesh.MaxPos)
	}
	// m1 has OPAQUE and no MRTex -> default roughness=0.7, metalness=0.0.
	m1 := w.Props[1].Material
	if m1.AlphaMode != 1 || m1.Roughness != 0.7 || m1.Metalness != 0.0 {
		t.Fatalf("unexpected m1 defaults: %+v", m1)
	}
	// m2 has no material -> fallback gray.
	m2 := w.Props[2].Material
	if m2.Color != (RGBA{220, 220, 220, 255}) || m2.Roughness != 0.7 || m2.Opacity != 1.0 {
		t.Fatalf("unexpected m2 fallback: %+v", m2)
	}
}

func TestGLBReportBudgetAndTopTriGroups(t *testing.T) {
	var bin bytes.Buffer
	pOff, pLen := writeFloats(&bin, []float32{0, 0, 0, 1, 0, 0, 0, 1, 0})
	padBin4(&bin)
	glb := encodeCustomGLB(t, map[string]any{
		"asset": map[string]string{"version": "2.0"},
		"nodes": []map[string]any{
			{"name": "wheel_spoke_1", "mesh": 0},
			{"name": "wheel_spoke_2", "mesh": 0},
			{"name": "wheel_spoke_3", "mesh": 0},
			{"name": "frame", "mesh": 0},
		},
		"meshes": []map[string]any{
			{"primitives": []map[string]any{{"attributes": map[string]int{"POSITION": 0}}}},
		},
		"materials": []map[string]any{
			{"name": "m0"},
			{"name": "m1"},
		},
		"buffers":     []map[string]any{{"byteLength": bin.Len()}},
		"bufferViews": []map[string]any{{"buffer": 0, "byteOffset": pOff, "byteLength": pLen}},
		"accessors":   []map[string]any{{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"}},
	}, bin.Bytes())

	rep, err := InspectGLB(glb)
	if err != nil {
		t.Fatalf("InspectGLB failed: %v", err)
	}
	if len(rep.NodeTris) != 4 || rep.Triangles != 4 {
		t.Fatalf("expected 4 NodeTris / 4 Triangles, got %+v", rep.NodeTris)
	}

	groups := rep.TopTriGroups(1)
	if len(groups) != 1 || groups[0].Key != "wheel_spoke_*" || groups[0].Count != 3 || groups[0].Triangles != 3 {
		t.Fatalf("unexpected top group: %+v", groups)
	}
	allGroups := rep.TopTriGroups(0)
	if len(allGroups) != 2 || allGroups[1].Key != "frame" || allGroups[1].Count != 1 {
		t.Fatalf("unexpected all groups: %+v", allGroups)
	}

	// Passing budget leaves OK=true.
	if errs := rep.ApplyBudget(GLBBudget{MaxTris: 4, MaxMeshes: 1, MaxMaterials: 2}); len(errs) != 0 || !rep.OK {
		t.Fatalf("expected passing budget, got errs=%v ok=%v", errs, rep.OK)
	}

	// Exceeding budget records all violations and sets OK=false.
	errs := rep.ApplyBudget(GLBBudget{MaxTris: 3, MaxMeshes: 0, MaxMaterials: 1})
	if len(errs) != 2 || rep.OK {
		t.Fatalf("expected 2 budget errors & OK=false, got errs=%v ok=%v", errs, rep.OK)
	}
}
