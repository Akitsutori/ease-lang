package ease

import (
	"bytes"
	"ease-lang/internal/desktop"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type glbTestDoc struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	Scene  int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes []struct {
		Name        string    `json:"name"`
		Mesh        *int      `json:"mesh"`
		Children    []int     `json:"children"`
		Translation []float64 `json:"translation"`
		Rotation    []float64 `json:"rotation"`
		Scale       []float64 `json:"scale"`
	} `json:"nodes"`
	Meshes []struct {
		Name       string `json:"name"`
		Primitives []struct {
			Attributes map[string]int `json:"attributes"`
			Indices    int            `json:"indices"`
			Material   int            `json:"material"`
		} `json:"primitives"`
	} `json:"meshes"`
	Materials []struct {
		Name                 string    `json:"name"`
		AlphaMode            string    `json:"alphaMode"`
		EmissiveFactor       []float64 `json:"emissiveFactor"`
		PbrMetallicRoughness struct {
			BaseColorFactor  []float64 `json:"baseColorFactor"`
			MetallicFactor   float64   `json:"metallicFactor"`
			RoughnessFactor  float64   `json:"roughnessFactor"`
			BaseColorTexture *struct {
				Index int `json:"index"`
			} `json:"baseColorTexture"`
		} `json:"pbrMetallicRoughness"`
	} `json:"materials"`
	Textures []struct {
		Source int `json:"source"`
	} `json:"textures"`
	Images []struct {
		BufferView int    `json:"bufferView"`
		MimeType   string `json:"mimeType"`
	} `json:"images"`
	Accessors []struct {
		BufferView    int       `json:"bufferView"`
		ComponentType int       `json:"componentType"`
		Count         int       `json:"count"`
		Type          string    `json:"type"`
		Min           []float64 `json:"min"`
		Max           []float64 `json:"max"`
	} `json:"accessors"`
	BufferViews []struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
	} `json:"bufferViews"`
	Buffers []struct {
		ByteLength int `json:"byteLength"`
	} `json:"buffers"`
}

func validateGLBBytes(t *testing.T, raw []byte) glbTestDoc {
	t.Helper()
	if len(raw) < 28 {
		t.Fatalf("GLB too short: %d bytes", len(raw))
	}
	magic := binary.LittleEndian.Uint32(raw[0:4])
	version := binary.LittleEndian.Uint32(raw[4:8])
	totalLen := binary.LittleEndian.Uint32(raw[8:12])
	if magic != 0x46546C67 {
		t.Fatalf("bad GLB magic: 0x%08x", magic)
	}
	if version != 2 {
		t.Fatalf("bad GLB version: %d", version)
	}
	if int(totalLen) != len(raw) {
		t.Fatalf("GLB header length %d != file length %d", totalLen, len(raw))
	}

	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	jsonType := binary.LittleEndian.Uint32(raw[16:20])
	if jsonType != 0x4E4F534A || jsonLen%4 != 0 || 20+jsonLen+8 > len(raw) {
		t.Fatalf("invalid JSON chunk header: len=%d type=0x%08x", jsonLen, jsonType)
	}
	jsonBytes := raw[20 : 20+jsonLen]

	binHdrOff := 20 + jsonLen
	binLen := int(binary.LittleEndian.Uint32(raw[binHdrOff : binHdrOff+4]))
	binType := binary.LittleEndian.Uint32(raw[binHdrOff+4 : binHdrOff+8])
	if binType != 0x004E4942 || binLen%4 != 0 || binHdrOff+8+binLen != len(raw) {
		t.Fatalf("invalid BIN chunk header: len=%d type=0x%08x", binLen, binType)
	}
	binBytes := raw[binHdrOff+8:]

	var doc glbTestDoc
	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		t.Fatalf("invalid glTF JSON: %v", err)
	}
	if doc.Asset.Version != "2.0" {
		t.Fatalf("expected asset.version 2.0, got %q", doc.Asset.Version)
	}
	if len(doc.Buffers) == 0 || doc.Buffers[0].ByteLength > len(binBytes) {
		t.Fatalf("invalid buffers length: %+v vs bin %d", doc.Buffers, len(binBytes))
	}
	for i, bv := range doc.BufferViews {
		if bv.ByteOffset < 0 || bv.ByteLength <= 0 || bv.ByteOffset+bv.ByteLength > len(binBytes) {
			t.Fatalf("bufferView[%d] out of BIN bounds: %+v (bin=%d)", i, bv, len(binBytes))
		}
	}
	for i, acc := range doc.Accessors {
		if acc.BufferView < 0 || acc.BufferView >= len(doc.BufferViews) {
			t.Fatalf("accessor[%d] invalid bufferView %d", i, acc.BufferView)
		}
		bv := doc.BufferViews[acc.BufferView]
		elemBytes := 4
		switch acc.Type {
		case "VEC2":
			elemBytes = 8
		case "VEC3":
			elemBytes = 12
		case "SCALAR":
			if acc.ComponentType == 5123 {
				elemBytes = 2
			}
		}
		if acc.Count*elemBytes > bv.ByteLength {
			t.Fatalf("accessor[%d] exceeds bufferView[%d]: %d > %d", i, acc.BufferView, acc.Count*elemBytes, bv.ByteLength)
		}
	}
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			posAccIdx, ok := prim.Attributes["POSITION"]
			if !ok {
				t.Fatal("primitive missing POSITION attribute")
			}
			acc := doc.Accessors[posAccIdx]
			if len(acc.Min) != 3 || len(acc.Max) != 3 {
				t.Fatalf("POSITION accessor[%d] missing min/max", posAccIdx)
			}
			bv := doc.BufferViews[acc.BufferView]
			for v := range acc.Count {
				base := bv.ByteOffset + v*12
				for axis := range 3 {
					val := float64(math.Float32frombits(binary.LittleEndian.Uint32(binBytes[base+axis*4 : base+axis*4+4])))
					if val < acc.Min[axis]-1e-6 || val > acc.Max[axis]+1e-6 {
						t.Fatalf("vertex %d axis %d value %v outside [%v, %v]", v, axis, val, acc.Min[axis], acc.Max[axis])
					}
				}
			}
		}
	}
	for i, img := range doc.Images {
		if img.MimeType != "image/png" {
			t.Fatalf("image[%d] expected mimeType image/png, got %q", i, img.MimeType)
		}
		bv := doc.BufferViews[img.BufferView]
		if _, err := png.Decode(bytes.NewReader(binBytes[bv.ByteOffset : bv.ByteOffset+bv.ByteLength])); err != nil {
			t.Fatalf("image[%d] png.Decode failed: %v", i, err)
		}
	}
	return doc
}

func glbNodeMaxDepth(doc glbTestDoc, idx int) int {
	n := doc.Nodes[idx]
	if len(n.Children) == 0 {
		return 1
	}
	best := 0
	for _, ch := range n.Children {
		if d := glbNodeMaxDepth(doc, ch); d > best {
			best = d
		}
	}
	return 1 + best
}

func TestScreenExportGlbStructureAndWasmParity(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "go_out.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "wasm_out.glb"))

	makeSrc := func(outPath string) string {
		return `import screen
import math

to build_scene tex returns screen.World3D
    mat_wood = screen.Material3D with color = "#b46e37", roughness = 0.6, texture = tex
    mat_glass = screen.Material3D with color = "#88ccff", roughness = 0.1, metalness = 0.2, opacity = 0.5, glow = 0.4, emissive = "#224466"
    body = screen.Prop3D with name = "cabinet_body", mesh = (screen:box 1.2 1.8 0.6), position = (screen.Point3D with x = 0, y = 0.9, z = 0), material = mat_wood
    knob = screen.Prop3D with mesh = (screen:sphere 0.05), position = (screen.Point3D with x = 0.4, y = 0, z = 0.05), material = mat_glass
    cyl = screen.Prop3D with mesh = (screen:cylinder 0.04 0.2), position = (screen.Point3D with x = -0.5, y = 0.1, z = 0), material = mat_wood
    cap = screen.Prop3D with mesh = (screen:capsule 0.04 0.2), position = (screen.Point3D with x = 0.5, y = 0.1, z = 0), material = mat_wood
    tor = screen.Prop3D with mesh = (screen:torus 0.12 0.03), position = (screen.Point3D with x = 0, y = 2.0, z = 0), material = mat_glass
    bev = screen.Prop3D with name = "bevel_top", mesh = (screen:bevel 1.2 0.08 0.6 0.02), position = (screen.Point3D with x = 0, y = 1.84, z = 0), material = mat_wood
    prof = sequence (screen.Point2D with x = 0, y = 0)
    prof = append prof (screen.Point2D with x = 0.12, y = 0.05)
    prof = append prof (screen.Point2D with x = 0.08, y = 0.25)
    prof = append prof (screen.Point2D with x = 0.14, y = 0.40)
    prof = append prof (screen.Point2D with x = 0, y = 0.42)
    vase = screen.Prop3D with name = "lathe_vase", mesh = (screen:lathe prof 16), position = (screen.Point3D with x = 0.3, y = 1.88, z = 0), material = mat_glass

    ps = sequence body
    ps = append ps cyl
    ps = append ps cap
    ps = append ps tor
    ps = append ps bev
    ps = append ps vase
    door_grp = screen.Group3D with position = (screen.Point3D with x = 0, y = 0.9, z = 0.3), rotation = (screen.Point3D with x = 0, y = 0.4, z = 0), props = (sequence knob)
    cab_grp = screen.Group3D with name = "cabinet_root", position = (screen.Point3D with x = 0, y = 0, z = 0), rotation = (screen.Point3D with x = 0, y = math.pi / 6, z = 0), props = ps, groups = (sequence door_grp)
    -> screen.World3D with groups = (sequence cab_grp)
end

to run_export
    win = screen.Screen with width = 320, height = 240, title = "GLB Test", fps = 60
    g = grid 4 4 of screen.Color with (screen.Color with r = 180, g = 110, b = 55)
    tex = screen:texture win g
    w = build_scene tex
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_export
`
	}

	// 1. Run Go Evaluator
	goSrc := makeSrc(goPath)
	var goOut bytes.Buffer
	if _, err := EvalProgramWithOptions(goSrc, "", EvalOptions{
		Out:      &goOut,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("Go EvalProgramWithOptions failed: %v", err)
	}
	goGLB, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("reading go_out.glb failed: %v (output=%q)", err, goOut.String())
	}

	// 2. Validate strict GLB structure
	doc := validateGLBBytes(t, goGLB)
	if len(doc.Images) != 1 {
		t.Fatalf("expected 1 embedded PNG image, got %d", len(doc.Images))
	}
	if len(doc.Materials) < 2 {
		t.Fatalf("expected >= 2 materials, got %d", len(doc.Materials))
	}
	foundBlend := false
	for _, m := range doc.Materials {
		if m.AlphaMode == "BLEND" {
			foundBlend = true
		}
	}
	if !foundBlend {
		t.Fatal("expected at least one BLEND material for opacity < 1")
	}
	maxDepth := 0
	for _, root := range doc.Scenes[doc.Scene].Nodes {
		if d := glbNodeMaxDepth(doc, root); d > maxDepth {
			maxDepth = d
		}
	}
	if maxDepth < 3 {
		t.Fatalf("expected nested node hierarchy depth >= 3 (cab_grp -> door_grp -> knob), got %d", maxDepth)
	}
	wantNames := map[string]bool{"cabinet_root": false, "cabinet_body": false, "bevel_top": false, "lathe_vase": false}
	for _, n := range doc.Nodes {
		if _, ok := wantNames[n.Name]; ok {
			wantNames[n.Name] = true
		}
	}
	for name, seen := range wantNames {
		if !seen {
			t.Fatalf("expected glTF node named %q", name)
		}
	}
	if !bytes.Contains(goGLB, []byte(`"name":"bevel_top"`)) || !bytes.Contains(goGLB, []byte(`"name":"cabinet_root"`)) {
		t.Fatal("expected named nodes/meshes in GLB JSON")
	}

	// 3. Run WASM JIT (headless) and verify byte-identical GLB
	wasmSrc := makeSrc(wasmPath)
	prog, err := ParseProgramFromFile(wasmSrc, "")
	if err != nil {
		t.Fatalf("ParseProgramFromFile failed: %v", err)
	}
	wasmBytes, err := compileParsedProgramToWasmForHost(prog, wasmSrc, "")
	if err != nil {
		t.Fatalf("compileParsedProgramToWasmForHost failed: %v", err)
	}
	var outBuf, errBuf bytes.Buffer
	code, err := runWasmBytesDesktop(wasmBytes, &outBuf, &errBuf, 1)
	if err != nil || code != 0 {
		t.Fatalf("runWasmBytesDesktop failed: code=%d err=%v stderr=%s", code, err, errBuf.String())
	}
	wasmGLB, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("reading wasm_out.glb failed: %v", err)
	}
	if !bytes.Equal(goGLB, wasmGLB) {
		t.Fatalf("Go vs WASM GLB mismatch: go=%d bytes, wasm=%d bytes", len(goGLB), len(wasmGLB))
	}
}

func assertUnitNormals(t *testing.T, norms []float32) {
	t.Helper()
	for i := 0; i+2 < len(norms); i += 3 {
		l := math.Sqrt(float64(norms[i]*norms[i] + norms[i+1]*norms[i+1] + norms[i+2]*norms[i+2]))
		if math.Abs(l-1.0) > 1e-4 {
			t.Fatalf("non-unit normal at %d: (%v,%v,%v) len=%v", i/3, norms[i], norms[i+1], norms[i+2], l)
		}
	}
}

func TestBevelAndLatheMeshData(t *testing.T) {
	bm := desktop.BuildBevelMeshData(2.0, 1.0, 0.5, 0.08)
	if len(bm.Indices)/3 <= 12 {
		t.Fatalf("expected bevel mesh to have > 12 triangles, got %d", len(bm.Indices)/3)
	}
	assertUnitNormals(t, bm.Normals)
	for axis, half := range [3]float64{1.0, 0.5, 0.25} {
		if math.Abs(bm.MinPos[axis]+half) > 1e-5 || math.Abs(bm.MaxPos[axis]-half) > 1e-5 {
			t.Fatalf("bevel axis %d bounds [%v, %v], want [%v, %v]", axis, bm.MinPos[axis], bm.MaxPos[axis], -half, half)
		}
	}

	lm := desktop.BuildLatheMeshData([]desktop.Vec2{
		{X: 0, Y: 0},
		{X: 0.25, Y: 0.1},
		{X: 0.15, Y: 0.5},
		{X: 0.30, Y: 0.8},
		{X: 0, Y: 0.85},
	}, 20)
	if len(lm.Indices) == 0 {
		t.Fatal("expected non-empty lathe mesh")
	}
	assertUnitNormals(t, lm.Normals)
	if math.Abs(lm.MinPos[1]) > 1e-5 || math.Abs(lm.MaxPos[1]-0.85) > 1e-5 {
		t.Fatalf("lathe Y bounds [%v, %v], want [0, 0.85]", lm.MinPos[1], lm.MaxPos[1])
	}
	if math.Abs(lm.MaxPos[0]-0.30) > 1e-3 || math.Abs(lm.MinPos[0]+0.30) > 1e-3 {
		t.Fatalf("lathe X bounds [%v, %v], want [-0.30, 0.30]", lm.MinPos[0], lm.MaxPos[0])
	}
}

func TestGLBMaterialDeduplicationAndNames(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "dedup_go.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "dedup_wasm.glb"))

	makeSrc := func(outPath string) string {
		return `import screen

to run_dedup
    wood = screen.Material3D with name = "Wood", color = "#8b5a2b", roughness = 0.65
    clay = screen.Material3D with name = "Clay", color = "#c26a4a", roughness = 0.80
    p1 = screen.Prop3D with name = "Leg1", mesh = (screen:box 0.1 0.5 0.1), material = wood
    p2 = screen.Prop3D with name = "Leg2", mesh = (screen:box 0.1 0.5 0.1), material = wood
    p3 = screen.Prop3D with name = "Top", mesh = (screen:bevel 1.0 0.08 0.6 0.01), material = wood
    p4 = screen.Prop3D with name = "Pot", mesh = (screen:cylinder 0.2 0.3), material = clay
    ps = sequence p1
    ps = append ps p2
    ps = append ps p3
    ps = append ps p4
    w = screen.World3D with props = ps
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_dedup
`
	}

	var goOut bytes.Buffer
	if _, err := EvalProgramWithOptions(makeSrc(goPath), "", EvalOptions{
		Out:      &goOut,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("Go EvalProgramWithOptions failed: %v", err)
	}
	goGLB, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("reading dedup_go.glb failed: %v", err)
	}
	doc := validateGLBBytes(t, goGLB)
	if len(doc.Materials) != 2 {
		t.Fatalf("expected exactly 2 deduplicated materials, got %d", len(doc.Materials))
	}
	if doc.Materials[0].Name != "Wood" || doc.Materials[1].Name != "Clay" {
		t.Fatalf("expected material names [Wood, Clay], got [%q, %q]", doc.Materials[0].Name, doc.Materials[1].Name)
	}

	wasmSrc := makeSrc(wasmPath)
	prog, err := ParseProgramFromFile(wasmSrc, "")
	if err != nil {
		t.Fatalf("ParseProgramFromFile failed: %v", err)
	}
	wasmBytes, err := compileParsedProgramToWasmForHost(prog, wasmSrc, "")
	if err != nil {
		t.Fatalf("compileParsedProgramToWasmForHost failed: %v", err)
	}
	var outBuf, errBuf bytes.Buffer
	if code, runErr := runWasmBytesDesktop(wasmBytes, &outBuf, &errBuf, 1); runErr != nil || code != 0 {
		t.Fatalf("runWasmBytesDesktop failed: code=%d err=%v stderr=%s", code, runErr, errBuf.String())
	}
	wasmGLB, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("reading dedup_wasm.glb failed: %v", err)
	}
	if !bytes.Equal(goGLB, wasmGLB) {
		t.Fatalf("Go vs WASM GLB mismatch: go=%d bytes, wasm=%d bytes", len(goGLB), len(wasmGLB))
	}
}

func TestGLBHollowLatheFlowerpot(t *testing.T) {
	prof := []desktop.Vec2{
		{X: 0.00, Y: 0.00},
		{X: 0.28, Y: 0.00},
		{X: 0.35, Y: 0.60},
		{X: 0.30, Y: 0.60},
		{X: 0.27, Y: 0.34},
		{X: 0.24, Y: 0.08},
		{X: 0.00, Y: 0.08},
	}
	segs := 24
	m := desktop.BuildLatheMeshData(prof, segs)
	assertUnitNormals(t, m.Normals)

	// 6 profile segments * 24 radial segments * 2 tris = 288 tris (no opening cap)
	wantTris := 6 * segs * 2
	if len(m.Indices)/3 != wantTris {
		t.Fatalf("expected %d triangles for hollow pot (no opening cap), got %d", wantTris, len(m.Indices)/3)
	}
	if math.Abs(m.MinPos[1]) > 1e-6 {
		t.Fatalf("expected min.y == 0, got %v", m.MinPos[1])
	}

	// Inner wall vertices (row 3..4: 0.24 <= r <= 0.30, 0.08 < y < 0.60) must have inward normals (p_xz . n_xz < 0).
	innerChecked := 0
	for i := 0; i+2 < len(m.Positions); i += 3 {
		px, py, pz := float64(m.Positions[i]), float64(m.Positions[i+1]), float64(m.Positions[i+2])
		nx, _, nz := float64(m.Normals[i]), float64(m.Normals[i+1]), float64(m.Normals[i+2])
		r := math.Sqrt(px*px + pz*pz)
		if py > 0.09 && py < 0.59 && r < 0.305 {
			dot := px*nx + pz*nz
			if dot >= 0 {
				t.Fatalf("inner wall vertex (%v,%v,%v) has outward normal (%v,_,%v), dot=%v", px, py, pz, nx, nz, dot)
			}
			innerChecked++
		}
	}
	if innerChecked == 0 {
		t.Fatal("expected inner wall vertices to be checked")
	}
}
