package ease

import (
	"bytes"
	"context"
	"ease-lang/internal/desktop"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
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

func TestAllScreenMesh3DConstructorsHaveRenderAndExportParity(t *testing.T) {
	mod, err := LoadModuleDoc("screen")
	if err != nil {
		t.Fatalf("LoadModuleDoc(screen) failed: %v", err)
	}
	var meshFns []string
	for _, fn := range mod.Functions {
		if fn.ReturnType == "Mesh3D" {
			meshFns = append(meshFns, fn.Name)
		}
	}
	if len(meshFns) < 7 {
		t.Fatalf("expected at least 7 Mesh3D constructors in screen, got %v", meshFns)
	}

	samples := map[string]struct {
		expr string
		kind uint8
	}{
		"box":           {"screen:box 0.8 0.6 0.4", desktop.WorldPrimBox},
		"sphere":        {"screen:sphere 0.5", desktop.WorldPrimSphere},
		"cylinder":      {"screen:cylinder 0.3 0.9", desktop.WorldPrimCylinder},
		"capsule":       {"screen:capsule 0.25 0.8", desktop.WorldPrimCapsule},
		"torus":         {"screen:torus 0.4 0.1", desktop.WorldPrimTorus},
		"bevel":         {"screen:bevel 0.8 0.5 0.4 0.02", desktop.WorldPrimBevel},
		"lathe":         {"screen:lathe prof 16", desktop.WorldPrimLathe},
		"extrude":       {"screen:extrude prof (sequence (screen.Ring2D with points = hole)) 0.06", desktop.WorldPrimExtrude},
		"extrude_uv":    {"screen:extrude_uv prof (sequence (screen.Ring2D with points = hole)) 0.06 \"normalized\"", desktop.WorldPrimExtrude},
		"sweep":         {"screen:sweep (sequence (screen.Point3D with x = 0, y = 0, z = 0), (screen.Point3D with x = 0.05, y = 0.5, z = 0.02), (screen.Point3D with x = 0, y = 1.0, z = 0)) (sequence 0.03, 0.02, 0.015) 8", desktop.WorldPrimSweep},
		"sweep_profile": {"screen:sweep_profile prof (sequence (screen.Point3D with x = 0, y = 0, z = 0), (screen.Point3D with x = 0.05, y = 0.5, z = 0.02), (screen.Point3D with x = 0, y = 1.0, z = 0)) (sequence 1.0, 0.8, 0.5) (sequence 0.0, 0.5, 1.0)", desktop.WorldPrimSweepProfile},
		"loft":          {"screen:loft (sequence (screen.Ring2D with points = (screen:ring_points 0.2 8)), (screen.Ring2D with points = (screen:ring_points 0.1 8))) (sequence 0.0, 0.5)", desktop.WorldPrimLoft},
		"patch":         {"screen:patch 0.4 0.6 8 10 -0.15 0.05 0.2 0.02", desktop.WorldPrimPatch},
		"deform":        {"screen:deform (screen:box 0.4 0.6 0.02) -0.12 0.04 0.15 0.01", desktop.WorldPrimBox},
		"displace":      {"screen:displace (screen:sphere 0.3) 0.02", desktop.WorldPrimSphere},
		"decal_patch":   {"screen:decal_patch prof 0.05 0.4 0.0 1.2 0.0015", desktop.WorldPrimSurface},
		"disc":          {"screen:disc 0.2 16", desktop.WorldPrimExtrude},
		"surface":       {"screen:surface (swarm over (grid 4 4 of screen.Point3D) -> screen.Point3D with x = (it.x - 2.5) * 0.1, y = (it.y - 1) * 0.1, z = 0.02 * (it.x - 2.5) * (it.y - 1))", desktop.WorldPrimSurface},
	}

	dir := t.TempDir()
	for _, name := range meshFns {
		spec, ok := samples[name]
		if !ok {
			t.Fatalf("Mesh3D constructor screen:%s has no parity test sample — add wire, desktop/WebGL, and glTF support + sample", name)
		}
		goPath := filepath.ToSlash(filepath.Join(dir, name+"_go.glb"))
		wasmPath := filepath.ToSlash(filepath.Join(dir, name+"_wasm.glb"))

		makeSrc := func(outPath string) string {
			return `import math
import screen

to run_case
    prof = sequence (screen.Point2D with x = 0, y = 0)
    prof = append prof (screen.Point2D with x = 0.25, y = 0)
    prof = append prof (screen.Point2D with x = 0.20, y = 0.5)
    prof = append prof (screen.Point2D with x = 0, y = 0.5)
    hole = sequence (screen.Point2D with x = 0.06, y = 0.1)
    hole = append hole (screen.Point2D with x = 0.14, y = 0.1)
    hole = append hole (screen.Point2D with x = 0.14, y = 0.4)
    hole = append hole (screen.Point2D with x = 0.06, y = 0.4)
    m = ` + spec.expr + `
    p = screen.Prop3D with name = "` + name + `", mesh = m
    w = screen.World3D with props = (sequence p)
    win = screen.Screen with width = 320, height = 240, title = "parity", fps = 60
    screen:render win w
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_case
`
		}

		// 1. Go evaluator exportGlb
		var goOut bytes.Buffer
		if _, evalErr := EvalProgramWithOptions(makeSrc(goPath), "", EvalOptions{
			Out:      &goOut,
			Headless: true,
			Policy:   CapabilityPolicy{AllowAllWrite: true},
		}); evalErr != nil {
			t.Fatalf("[%s] Go EvalProgramWithOptions failed: %v", name, evalErr)
		}
		goGLB, readErr := os.ReadFile(goPath)
		if readErr != nil {
			t.Fatalf("[%s] read go GLB failed: %v", name, readErr)
		}
		doc := validateGLBBytes(t, goGLB)
		if len(doc.Meshes) != 1 || len(doc.Meshes[0].Primitives) != 1 {
			t.Fatalf("[%s] expected 1 mesh primitive in GLB, got %+v", name, doc.Meshes)
		}

		// 2. WASM unified wire format: verify both render_world and export_glb
		wasmSrc := makeSrc(wasmPath)
		prog, parseErr := ParseProgramFromFile(wasmSrc, "")
		if parseErr != nil {
			t.Fatalf("[%s] ParseProgramFromFile failed: %v", name, parseErr)
		}
		wasmBytes, compErr := compileParsedProgramToWasmForHost(prog, wasmSrc, "")
		if compErr != nil {
			t.Fatalf("[%s] compileParsedProgramToWasmForHost failed: %v", name, compErr)
		}

		var gotRenderKind uint8
		var gotRenderProfileLen int
		ctx := context.Background()
		rt := wazero.NewRuntime(ctx)
		st := &wasmJITState{ctx: ctx, nextTexHandle: 0}
		_, hostErr := rt.NewHostModuleBuilder("env").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
			NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
			t.Fatalf("[%s] wasm panic: %s", name, jitReadStr(m, p, l))
		}).Export("panic").
			NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
			NewFunctionBuilder().WithFunc(st.hostExportGlb).Export("export_glb").
			NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
			NewFunctionBuilder().WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			buf, ok := mod.Memory().Read(ptr, length)
			if !ok {
				return
			}
			_, scene, okDec := jitDecodeWorld3D(mod, buf)
			if !okDec || len(scene.Props) != 1 {
				return
			}
			gotRenderKind = scene.Props[0].MeshKind
			gotRenderProfileLen = len(scene.Props[0].MeshProfile)
		}).Export("render_world").
			NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
			NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
			NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
			NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
			NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
			NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
			NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
			NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
			NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
			NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
			NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
			NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
			NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
			NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("grid_proj_dispatch").
			Instantiate(ctx)
		if hostErr != nil {
			_ = rt.Close(ctx)
			t.Fatalf("[%s] instantiate env: %v", name, hostErr)
		}
		modInst, instErr := rt.Instantiate(ctx, wasmBytes)
		if instErr != nil {
			_ = rt.Close(ctx)
			t.Fatalf("[%s] instantiate wasm: %v", name, instErr)
		}
		if _, callErr := modInst.ExportedFunction("ease_init").Call(ctx); callErr != nil {
			_ = rt.Close(ctx)
			t.Fatalf("[%s] ease_init failed: %v", name, callErr)
		}
		_ = rt.Close(ctx)

		if gotRenderKind != spec.kind {
			t.Fatalf("[%s] render_world decoded MeshKind=%d, want %d", name, gotRenderKind, spec.kind)
		}
		if spec.kind == desktop.WorldPrimLathe && gotRenderProfileLen != 4 {
			t.Fatalf("[%s] render_world decoded lathe profileLen=%d, want 4", name, gotRenderProfileLen)
		}
		wasmGLB, readWasmErr := os.ReadFile(wasmPath)
		if readWasmErr != nil {
			t.Fatalf("[%s] read wasm GLB failed: %v", name, readWasmErr)
		}
		if !bytes.Equal(goGLB, wasmGLB) {
			t.Fatalf("[%s] Go vs WASM GLB mismatch: go=%d, wasm=%d", name, len(goGLB), len(wasmGLB))
		}
	}
}

func pointInTri2DFloat(px, py, ax, ay, bx, by, cx, cy float32) bool {
	c1 := (bx-ax)*(py-ay) - (by-ay)*(px-ax)
	c2 := (cx-bx)*(py-by) - (cy-by)*(px-bx)
	c3 := (ax-cx)*(py-cy) - (ay-cy)*(px-cx)
	return (c1 >= -1e-5 && c2 >= -1e-5 && c3 >= -1e-5) || (c1 <= 1e-5 && c2 <= 1e-5 && c3 <= 1e-5)
}

func TestGLBExtrudeLegAndFrameWithHole(t *testing.T) {
	t.Setenv("EASE_STD", "")
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "extrude_go.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "extrude_wasm.glb"))

	// 1. Direct geometry validation: curved leg & frame with centered hole.
	legOut := []desktop.Vec2{{X: 0, Y: 0}, {X: 0.08, Y: 0}, {X: 0.06, Y: 0.35}, {X: 0.14, Y: 0.72}, {X: 0.04, Y: 0.72}, {X: 0.01, Y: 0.35}}
	legMD := desktop.BuildExtrudeMeshData(legOut, nil, 0.04)
	if len(legMD.Indices) == 0 {
		t.Fatal("expected non-empty leg mesh")
	}
	assertUnitNormals(t, legMD.Normals)
	if math.Abs(float64(legMD.MinPos[2])+0.02) > 1e-4 || math.Abs(float64(legMD.MaxPos[2])-0.02) > 1e-4 {
		t.Fatalf("leg Z bounds [%v, %v], want [-0.02, 0.02]", legMD.MinPos[2], legMD.MaxPos[2])
	}

	frameOut := []desktop.Vec2{{X: -0.5, Y: -0.7}, {X: 0.5, Y: -0.7}, {X: 0.5, Y: 0.7}, {X: -0.5, Y: 0.7}}
	glassHole := [][]desktop.Vec2{{{X: -0.25, Y: -0.40}, {X: 0.25, Y: -0.40}, {X: 0.25, Y: 0.40}, {X: -0.25, Y: 0.40}}}
	frameMD := desktop.BuildExtrudeMeshData(frameOut, glassHole, 0.06)
	assertUnitNormals(t, frameMD.Normals)
	if math.Abs(float64(frameMD.MinPos[2])+0.03) > 1e-4 || math.Abs(float64(frameMD.MaxPos[2])-0.03) > 1e-4 {
		t.Fatalf("frame Z bounds [%v, %v], want [-0.03, 0.03]", frameMD.MinPos[2], frameMD.MaxPos[2])
	}
	var hasRightHoleWall, hasLeftHoleWall, hasTopHoleWall, hasBottomHoleWall bool
	for tIdx := 0; tIdx+2 < len(frameMD.Indices); tIdx += 3 {
		i0, i1, i2 := frameMD.Indices[tIdx]*3, frameMD.Indices[tIdx+1]*3, frameMD.Indices[tIdx+2]*3
		ax, ay := frameMD.Positions[i0], frameMD.Positions[i0+1]
		bx, by := frameMD.Positions[i1], frameMD.Positions[i1+1]
		cx, cy := frameMD.Positions[i2], frameMD.Positions[i2+1]
		nx, ny, nz := frameMD.Normals[i0], frameMD.Normals[i0+1], frameMD.Normals[i0+2]
		if math.Abs(float64(nz)) > 0.9 {
			if pointInTri2DFloat(0, 0, ax, ay, bx, by, cx, cy) {
				t.Fatalf("front/back triangle covers hole center (0,0): (%v,%v) (%v,%v) (%v,%v)", ax, ay, bx, by, cx, cy)
			}
		}
		if math.Abs(float64(ax-0.25)) < 1e-4 && math.Abs(float64(bx-0.25)) < 1e-4 && math.Abs(float64(cx-0.25)) < 1e-4 && nx < -0.9 {
			hasRightHoleWall = true
		}
		if math.Abs(float64(ax+0.25)) < 1e-4 && math.Abs(float64(bx+0.25)) < 1e-4 && math.Abs(float64(cx+0.25)) < 1e-4 && nx > 0.9 {
			hasLeftHoleWall = true
		}
		if math.Abs(float64(ay-0.40)) < 1e-4 && math.Abs(float64(by-0.40)) < 1e-4 && math.Abs(float64(cy-0.40)) < 1e-4 && ny < -0.9 {
			hasTopHoleWall = true
		}
		if math.Abs(float64(ay+0.40)) < 1e-4 && math.Abs(float64(by+0.40)) < 1e-4 && math.Abs(float64(cy+0.40)) < 1e-4 && ny > 0.9 {
			hasBottomHoleWall = true
		}
	}
	if !hasRightHoleWall || !hasLeftHoleWall || !hasTopHoleWall || !hasBottomHoleWall {
		t.Fatalf("missing inward-facing hole walls: right=%v left=%v top=%v bottom=%v",
			hasRightHoleWall, hasLeftHoleWall, hasTopHoleWall, hasBottomHoleWall)
	}

	makeSrc := func(outPath string) string {
		return `import screen

to pt x y returns screen.Point2D
    -> screen.Point2D with x = x, y = y
end

to run_extrude
    leg_out = sequence (pt 0 0)
    leg_out = append leg_out (pt 0.08 0)
    leg_out = append leg_out (pt 0.06 0.35)
    leg_out = append leg_out (pt 0.14 0.72)
    leg_out = append leg_out (pt 0.04 0.72)
    leg_out = append leg_out (pt 0.01 0.35)
    leg_mesh = screen:extrude leg_out (sequence of screen.Ring2D) 0.04
    leg_prop = screen.Prop3D with name = "curved_leg", mesh = leg_mesh

    frame_out = sequence (pt -0.5 -0.7)
    frame_out = append frame_out (pt 0.5 -0.7)
    frame_out = append frame_out (pt 0.5 0.7)
    frame_out = append frame_out (pt -0.5 0.7)
    glass_hole = sequence (pt -0.25 -0.40)
    glass_hole = append glass_hole (pt 0.25 -0.40)
    glass_hole = append glass_hole (pt 0.25 0.40)
    glass_hole = append glass_hole (pt -0.25 0.40)
    frame_mesh = screen:extrude frame_out (sequence (screen.Ring2D with points = glass_hole)) 0.06
    frame_prop = screen.Prop3D with name = "glass_door", mesh = frame_mesh

    w = screen.World3D with props = (sequence leg_prop, frame_prop)
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_extrude
`
	}

	// 2. Go evaluator exportGlb
	var goOut bytes.Buffer
	if _, err := EvalProgramWithOptions(makeSrc(goPath), "", EvalOptions{
		Out:      &goOut,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	goGLB, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("read Go GLB: %v", err)
	}
	doc := validateGLBBytes(t, goGLB)
	if len(doc.Meshes) != 2 {
		t.Fatalf("expected 2 meshes in GLB, got %d", len(doc.Meshes))
	}

	// 3. Go-vs-WASM byte equality.
	wasmBytes, err := CompileProgramToWasmForHost(makeSrc(wasmPath), "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	st := &wasmJITState{ctx: ctx, nextTexHandle: 0}
	if _, hostErr := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(st.hostExportGlb).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("grid_proj_dispatch").
		Instantiate(ctx); hostErr != nil {
		t.Fatalf("instantiate env: %v", hostErr)
	}
	modInst, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, callErr := modInst.ExportedFunction("ease_init").Call(ctx); callErr != nil {
		t.Fatalf("ease_init: %v", callErr)
	}
	wasmGLB, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("read WASM GLB: %v", err)
	}
	if !bytes.Equal(goGLB, wasmGLB) {
		t.Fatalf("Go vs WASM GLB mismatch: go=%d wasm=%d", len(goGLB), len(wasmGLB))
	}
}

func TestScreenNormalsGoAndWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import math
import screen

to main
    flat = grid 4 4 of number with 0.5
    fn = screen:normals flat 4.0
    c0 = get fn 1 1
    say "flat={c0.r},{c0.g},{c0.b},{c0.a}"

    hm = swarm over (grid 8 8 of number) -> math:pnoise (it.x / 2.0) (it.y / 2.0) 4 4
    nrm = screen:normals hm 6.0
    ca = get nrm 1 1
    cb = get nrm 8 8
    cc = get nrm 4 5
    say "a={ca.r},{ca.g},{ca.b}"
    say "b={cb.r},{cb.g},{cb.b}"
    say "c={cc.r},{cc.g},{cc.b}"
end

main
`
	var goOut bytes.Buffer
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	var wasmLines []string
	_, hostErr := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		wasmLines = append(wasmLines, jitReadStr(m, p, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := strconv.FormatFloat(val, 'f', -1, 64)
		b := []byte(s)
		if len(b) > int(bufCap) {
			b = b[:bufCap]
		}
		_ = m.Memory().Write(bufPtr, b)
		return uint32(len(b))
	}).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
		if fn := mod.ExportedFunction("__ease_gp_" + strconv.Itoa(int(kernelIdx))); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
	}).Export("grid_proj_dispatch").
		Instantiate(ctx)
	if hostErr != nil {
		t.Fatalf("instantiate env: %v", hostErr)
	}
	modInst, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, callErr := modInst.ExportedFunction("ease_init").Call(ctx); callErr != nil {
		t.Fatalf("ease_init: %v", callErr)
	}
	goStr := strings.TrimSpace(goOut.String())
	wasmStr := strings.Join(wasmLines, "\n")
	if goStr != wasmStr {
		t.Fatalf("Go vs WASM mismatch:\nGo:\n%s\nWASM:\n%s", goStr, wasmStr)
	}
	if !strings.HasPrefix(goStr, "flat=128,128,255,255\n") {
		t.Fatalf("unexpected flat normal: %q", goStr)
	}
}

func TestGLBRoughnessMetalnessAndNormalMaps(t *testing.T) {
	t.Setenv("EASE_STD", "")
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "pbr_go.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "pbr_wasm.glb"))

	makeSrc := func(outPath string) string {
		return `import math
import screen

to gray_cell x lo hi returns screen.Color
    v = lo
    if x > 4
        v = hi
    end
    c = math:clamp (round v) 0 255
    -> screen.Color with r = c, g = c, b = c
end

to run_pbr
    win = screen.Screen with width = 320, height = 240, title = "pbr", fps = 60
    hm = swarm over (grid 8 8 of number) -> math:pnoise (it.x / 2.0) (it.y / 2.0) 4 4
    albedo_g = loop over (grid 8 8 of screen.Color) -> screen.Color with r = 180, g = 90, b = 45
    rough_g = loop over (grid 8 8 of number) -> gray_cell it.x 50 230
    metal_g = loop over (grid 8 8 of number) -> gray_cell it.x 210 20
    norm_g = screen:normals hm 6.0

    tex_c = screen:texture win albedo_g
    tex_r = screen:texture win rough_g
    tex_m = screen:texture win metal_g
    tex_n = screen:texture win norm_g

    mat = screen.Material3D with name = "RustedSteel", texture = tex_c, roughness_map = tex_r, metalness_map = tex_m, normal_map = tex_n
    p1 = screen.Prop3D with name = "post_a", mesh = (screen:box 0.2 1.0 0.2), material = mat
    p2 = screen.Prop3D with name = "post_b", mesh = (screen:box 0.2 1.0 0.2), position = (screen.Point3D with x = 0.5, y = 0, z = 0), material = mat
    w = screen.World3D with props = (sequence p1, p2)
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_pbr
`
	}

	var goOut bytes.Buffer
	if _, err := EvalProgramWithOptions(makeSrc(goPath), "", EvalOptions{
		Out:      &goOut,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	goGLB, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("read Go GLB: %v", err)
	}
	doc := validateGLBBytes(t, goGLB)
	if len(doc.Materials) != 1 {
		t.Fatalf("expected 1 deduplicated material, got %d", len(doc.Materials))
	}
	jsonLen := int(binary.LittleEndian.Uint32(goGLB[12:16]))
	binStart := 20 + jsonLen + 8
	binData := goGLB[binStart:]

	var rawMap map[string]any
	if unmErr := json.Unmarshal(bytes.TrimRight(goGLB[20:20+jsonLen], " "), &rawMap); unmErr != nil {
		t.Fatalf("unmarshal gltf json: %v", unmErr)
	}
	mats := rawMap["materials"].([]any)
	m0 := mats[0].(map[string]any)
	pbr := m0["pbrMetallicRoughness"].(map[string]any)
	if pbr["roughnessFactor"].(float64) != 1.0 || pbr["metallicFactor"].(float64) != 1.0 {
		t.Fatalf("expected roughnessFactor=1, metallicFactor=1, got %v, %v", pbr["roughnessFactor"], pbr["metallicFactor"])
	}
	mrTex := pbr["metallicRoughnessTexture"].(map[string]any)
	mrIdx := int(mrTex["index"].(float64))
	if _, ok := m0["normalTexture"].(map[string]any); !ok {
		t.Fatal("expected normalTexture on material")
	}

	textures := rawMap["textures"].([]any)
	images := rawMap["images"].([]any)
	bvs := rawMap["bufferViews"].([]any)
	mrImgIdx := int(textures[mrIdx].(map[string]any)["source"].(float64))
	mrBVIdx := int(images[mrImgIdx].(map[string]any)["bufferView"].(float64))
	mrBV := bvs[mrBVIdx].(map[string]any)
	mrOff := int(mrBV["byteOffset"].(float64))
	mrLen := int(mrBV["byteLength"].(float64))
	mrImg, err := png.Decode(bytes.NewReader(binData[mrOff : mrOff+mrLen]))
	if err != nil {
		t.Fatalf("decode metallicRoughnessTexture PNG: %v", err)
	}
	_, gL, bL, _ := mrImg.At(0, 0).RGBA()
	_, gR, bR, _ := mrImg.At(7, 0).RGBA()
	if uint8(gL>>8) != 50 || uint8(bL>>8) != 210 || uint8(gR>>8) != 230 || uint8(bR>>8) != 20 {
		t.Fatalf("unexpected packed G/B channels: left=(%d,%d) right=(%d,%d)", gL>>8, bL>>8, gR>>8, bR>>8)
	}

	// Go-vs-WASM byte equality
	wasmBytes, err := CompileProgramToWasmForHost(makeSrc(wasmPath), "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	st := &wasmJITState{ctx: ctx, nextTexHandle: 0}
	if _, hostErr := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(st.hostUploadTexture).Export("upload_texture").
		NewFunctionBuilder().WithFunc(st.hostUploadRGBA).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(st.hostUploadImageBytes).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(st.hostExportGlb).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
		if fn := mod.ExportedFunction("__ease_gp_" + strconv.Itoa(int(kernelIdx))); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
	}).Export("grid_proj_dispatch").
		Instantiate(ctx); hostErr != nil {
		t.Fatalf("instantiate env: %v", hostErr)
	}
	modInst, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, callErr := modInst.ExportedFunction("ease_init").Call(ctx); callErr != nil {
		t.Fatalf("ease_init: %v", callErr)
	}
	wasmGLB, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("read WASM GLB: %v", err)
	}
	if !bytes.Equal(goGLB, wasmGLB) {
		t.Fatalf("Go vs WASM GLB mismatch: go=%d wasm=%d", len(goGLB), len(wasmGLB))
	}
}

func TestGLBUVScaleTextureTransform(t *testing.T) {
	t.Setenv("EASE_STD", "")
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "uv_go.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "uv_wasm.glb"))

	makeSrc := func(outPath string, sx, sy float64) string {
		return `import screen

to run_uv
    win = screen.Screen with width = 320, height = 240, title = "uv", fps = 60
    albedo_g = grid 4 4 of screen.Color with (screen.Color with r = 200, g = 150, b = 100)
    rough_g = grid 4 4 of screen.Color with (screen.Color with r = 120, g = 120, b = 120)
    norm_g = screen:normals (grid 4 4 of number with 0.5) 2.0
    tc = screen:texture win albedo_g
    tr = screen:texture win rough_g
    tn = screen:texture win norm_g
    mat = screen.Material3D with name = "TiledRoof", texture = tc, roughness_map = tr, normal_map = tn, uv_scale = (screen.Point2D with x = ` + strconv.FormatFloat(sx, 'f', -1, 64) + `, y = ` + strconv.FormatFloat(sy, 'f', -1, 64) + `)
    p = screen.Prop3D with name = "roof", mesh = (screen:box 3.0 0.1 1.0), material = mat
    w = screen.World3D with props = (sequence p)
    n = screen:exportGlb w "` + outPath + `"
    say n
end

run_uv
`
	}

	// 1. uv_scale = (1, 1) -> KHR_texture_transform must be omitted.
	if _, err := EvalProgramWithOptions(makeSrc(goPath, 1, 1), "", EvalOptions{
		Out:      &bytes.Buffer{},
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("Go eval (1,1) failed: %v", err)
	}
	glb1, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("read Go GLB (1,1): %v", err)
	}
	if bytes.Contains(glb1, []byte("KHR_texture_transform")) {
		t.Fatal("expected KHR_texture_transform to be omitted when uv_scale is (1, 1)")
	}

	// 2. uv_scale = (4, 2) -> KHR_texture_transform emitted in extensionsUsed & texture infos, Go == WASM.
	if _, evalErr := EvalProgramWithOptions(makeSrc(goPath, 4, 2), "", EvalOptions{
		Out:      &bytes.Buffer{},
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); evalErr != nil {
		t.Fatalf("Go eval (4,2) failed: %v", evalErr)
	}
	goGLB, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatalf("read Go GLB (4,2): %v", err)
	}
	validateGLBBytes(t, goGLB)
	jsonLen := int(binary.LittleEndian.Uint32(goGLB[12:16]))
	var rawMap map[string]any
	if unmErr := json.Unmarshal(bytes.TrimRight(goGLB[20:20+jsonLen], " "), &rawMap); unmErr != nil {
		t.Fatalf("unmarshal gltf json: %v", unmErr)
	}
	exts, _ := rawMap["extensionsUsed"].([]any)
	if len(exts) != 1 || exts[0] != "KHR_texture_transform" {
		t.Fatalf("expected extensionsUsed=[\"KHR_texture_transform\"], got %v", exts)
	}
	m0 := rawMap["materials"].([]any)[0].(map[string]any)
	pbr := m0["pbrMetallicRoughness"].(map[string]any)
	for _, texInfo := range []map[string]any{
		pbr["baseColorTexture"].(map[string]any),
		pbr["metallicRoughnessTexture"].(map[string]any),
		m0["normalTexture"].(map[string]any),
	} {
		ext := texInfo["extensions"].(map[string]any)["KHR_texture_transform"].(map[string]any)
		sc := ext["scale"].([]any)
		if sc[0].(float64) != 4.0 || sc[1].(float64) != 2.0 {
			t.Fatalf("unexpected KHR_texture_transform scale: %v", sc)
		}
	}

	wasmBytes, err := CompileProgramToWasmForHost(makeSrc(wasmPath, 4, 2), "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	st := &wasmJITState{ctx: ctx, nextTexHandle: 0}
	if _, hostErr := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(st.hostUploadTexture).Export("upload_texture").
		NewFunctionBuilder().WithFunc(st.hostUploadRGBA).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(st.hostUploadImageBytes).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(st.hostExportGlb).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("grid_proj_dispatch").
		Instantiate(ctx); hostErr != nil {
		t.Fatalf("instantiate env: %v", hostErr)
	}
	modInst, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, callErr := modInst.ExportedFunction("ease_init").Call(ctx); callErr != nil {
		t.Fatalf("ease_init: %v", callErr)
	}
	wasmGLB, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("read WASM GLB: %v", err)
	}
	if !bytes.Equal(goGLB, wasmGLB) {
		t.Fatalf("Go vs WASM GLB mismatch: go=%d wasm=%d", len(goGLB), len(wasmGLB))
	}
}

func TestScreenExportGlbSweepAndAlphaMask(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.ToSlash(filepath.Join(dir, "sweep_mask.glb"))
	src := `import screen
to run_test
    win = screen.Screen with width = 320, height = 240, title = "t", fps = 60
    tex_g = grid 4 4 of screen.Color
    loop over tex_g
        a = 0
        if it.x is 2 or it.x is 3
            a = 255
        end
        tex_g = update tex_g it.x it.y (screen.Color with r = 110, g = 70, b = 40, a = a)
    end
    tex = screen:texture win tex_g
    mat = screen.Material3D with name = "CutoutMat", color = "#ffffff", opacity = 1.0, texture = tex
    path = sequence (screen.Point3D with x = 0, y = 0, z = 0), (screen.Point3D with x = 0.02, y = 0.5, z = 0.01), (screen.Point3D with x = 0, y = 1.0, z = 0)
    radii = sequence 0.02, 0.016, 0.012
    tube = screen.Prop3D with name = "crooked_handle", mesh = (screen:sweep path radii 8), material = mat
    card = screen.Prop3D with name = "bristle_card", mesh = (screen:box 0.2 0.4 0.002), position = (screen.Point3D with x = 0, y = 0.2, z = 0), material = mat
    w = screen.World3D with props = (sequence tube, card)
    n = screen:exportGlb w "` + outPath + `"
    say n
end
run_test
`
	var buf bytes.Buffer
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{
		Out:      &buf,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read GLB: %v", err)
	}
	doc := validateGLBBytes(t, raw)
	if len(doc.Meshes) != 2 || len(doc.Materials) != 1 {
		t.Fatalf("expected 2 meshes and 1 material, got %d meshes, %d mats", len(doc.Meshes), len(doc.Materials))
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	js := string(raw[20 : 20+jsonLen])
	if !strings.Contains(js, `"alphaMode":"MASK"`) || !strings.Contains(js, `"doubleSided":true`) {
		t.Fatalf("expected alphaMode MASK and doubleSided true in glTF JSON, got: %s", js)
	}
}

func TestScreenExportGlbNew3DEngineHelpers(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.ToSlash(filepath.Join(dir, "helpers.glb"))
	src := `import math
import screen
import pbr

to run_test
    win = screen.Screen with width = 320, height = 240, title = "t", fps = 60
    wood_mat = pbr:wood win "WoodTest" 16 120 96 74 0.5
    metal_mat = pbr:metal win "MetalTest" 16 136 140 144 0.4
    p0 = screen.Point2D with x = 0.0, y = 0.0
    p1 = screen.Point2D with x = -0.05, y = 0.1
    p2 = screen.Point2D with x = -0.04, y = 0.25
    p3 = screen.Point2D with x = 0.05, y = 0.35
    samp = screen:bezier_at p0 p1 p2 p3 0.5
    if (abs (samp.normal.x * samp.normal.x + samp.normal.y * samp.normal.y - 1.0)) >= 0.001
        say "bad_normal"
    end
    curve = screen:bezier p0 p1 p2 p3 10
    shell = screen:offset_curve curve 0.01
    blade = screen.Prop3D with name = "blade", mesh = (screen:extrude_uv shell (sequence of screen.Ring2D) 0.4 "normalized"), material = wood_mat
    rivet = screen.Prop3D with name = "rivet", mesh = (screen:sphere 0.01), position = (screen.Point3D with x = 0, y = samp.position.y, z = samp.position.x), material = metal_mat
    w = screen.World3D with props = (sequence blade, rivet)
    n = screen:exportGlb w "` + outPath + `"
    say n
end
run_test
`
	var buf bytes.Buffer
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{
		Out:      &buf,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read GLB: %v", err)
	}
	doc := validateGLBBytes(t, raw)
	if len(doc.Meshes) != 2 || len(doc.Materials) != 2 {
		t.Fatalf("expected 2 meshes and 2 materials, got %d meshes, %d mats", len(doc.Meshes), len(doc.Materials))
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	js := string(raw[20 : 20+jsonLen])
	for _, want := range []string{`"WoodTest"`, `"MetalTest"`, `"metallicRoughnessTexture"`, `"normalTexture"`} {
		if !strings.Contains(js, want) {
			t.Fatalf("expected %s in glTF JSON", want)
		}
	}
}

func TestScreenExportGlbEmissiveMapAndDoubleSided(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.ToSlash(filepath.Join(dir, "emissive_sided.glb"))
	src := `import screen

to run_test
    win = screen.Screen with width = 320, height = 240, title = "t", fps = 60
    em_grid = grid 1 1 of screen.Color with
        screen.Color with r = 40, g = 180, b = 255
    end
    em_tex = screen:texture win em_grid
    mat = screen.Material3D with name = "RuneGlow", color = "#102030", emissive_map = em_tex, glow = 1.5, sided = "double"
    p = screen.Prop3D with name = "rune", mesh = (screen:box 1.0 1.0 0.1), material = mat
    w = screen.World3D with props = (sequence p)
    n = screen:exportGlb w "` + outPath + `"
    say n
end
run_test
`
	var buf bytes.Buffer
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{
		Out:      &buf,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read GLB: %v", err)
	}
	doc := validateGLBBytes(t, raw)
	if len(doc.Materials) != 1 {
		t.Fatalf("expected 1 material, got %d", len(doc.Materials))
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	js := string(raw[20 : 20+jsonLen])
	for _, want := range []string{`"emissiveTexture"`, `"emissiveFactor":[1,1,1]`, `"doubleSided":true`} {
		if !strings.Contains(js, want) {
			t.Fatalf("expected %s in glTF JSON, got: %s", want, js)
		}
	}
}

func TestGLTFPrimitiveOutwardWinding(t *testing.T) {
	check := func(name string, md desktop.MeshData3D) {
		t.Helper()
		bad := 0
		for i := 0; i+2 < len(md.Indices); i += 3 {
			i0, i1, i2 := int(md.Indices[i])*3, int(md.Indices[i+1])*3, int(md.Indices[i+2])*3
			e1x, e1y, e1z := float64(md.Positions[i1]-md.Positions[i0]), float64(md.Positions[i1+1]-md.Positions[i0+1]), float64(md.Positions[i1+2]-md.Positions[i0+2])
			e2x, e2y, e2z := float64(md.Positions[i2]-md.Positions[i0]), float64(md.Positions[i2+1]-md.Positions[i0+1]), float64(md.Positions[i2+2]-md.Positions[i0+2])
			cx, cy, cz := e1y*e2z-e1z*e2y, e1z*e2x-e1x*e2z, e1x*e2y-e1y*e2x
			cl := math.Sqrt(cx*cx + cy*cy + cz*cz)
			if cl < 1e-9 {
				continue // degenerate pole triangle
			}
			nx, ny, nz := float64(md.Normals[i0]+md.Normals[i1]+md.Normals[i2]), float64(md.Normals[i0+1]+md.Normals[i1+1]+md.Normals[i2+1]), float64(md.Normals[i0+2]+md.Normals[i1+2]+md.Normals[i2+2])
			if cx*nx+cy*ny+cz*nz < 0 {
				bad++
			}
		}
		if bad > 0 {
			t.Errorf("%s has %d/%d inward-facing (back-face) triangles!", name, bad, len(md.Indices)/3)
		}
	}
	toMD := func(m gltfMeshData) desktop.MeshData3D {
		return desktop.MeshData3D{Positions: m.Positions, Normals: m.Normals, UVs: m.UVs, Indices: m.Indices, MinPos: m.MinPos, MaxPos: m.MaxPos}
	}
	check("sphere", toMD(buildGLTFSphereMesh(0.5)))
	check("cylinder", toMD(buildGLTFCylinderMesh(0.3, 1.0)))
	check("capsule", toMD(buildGLTFCapsuleMesh(0.25, 1.0)))
	check("torus", toMD(buildGLTFTorusMesh(0.4, 0.1)))
	check("box", desktop.BuildBoxMeshData(1, 1, 1))
	check("bevel", desktop.BuildBevelMeshData(1, 1, 1, 0.05))
	check("lathe", desktop.BuildLatheMeshData([]desktop.Vec2{{X: 0, Y: 0}, {X: 0.3, Y: 0}, {X: 0.2, Y: 0.5}, {X: 0, Y: 0.5}}, 16))
	check("sweep", desktop.BuildSweepMeshData([]desktop.Vec2{{X: 0, Y: 0}, {X: 0, Y: 0.05}, {X: 0, Y: 1}, {X: 0, Y: 0.04}}, 12))
	check("patch", desktop.BuildPatchMeshData(0.4, 0.6, 8, []desktop.Vec2{{X: 10, Y: -0.1}, {X: 0.03, Y: 0.1}, {X: 0.01, Y: 0}}))
}

func TestScreenExportGlbSweepProfileAndLoft(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.ToSlash(filepath.Join(dir, "organic.glb"))
	src := `import screen

to run_test
    prof = screen:ring_points 0.04 8
    path = screen:helix_path 0.08 0.4 1.5 16
    scales = sequence 1.0, 0.8
    twists = sequence 0.0, 1.5
    coil = screen.Prop3D with name = "coil", mesh = (screen:sweep_profile prof path scales twists)
    r0 = screen.Ring2D with points = (screen:ring_points 0.12 10)
    r1 = screen.Ring2D with points = (screen:ring_points 0.05 10)
    cone = screen.Prop3D with name = "cone", mesh = (screen:loft (sequence r0, r1) (sequence 0.0, 0.5))
    w = screen.World3D with props = (sequence coil, cone)
    n = screen:exportGlb w "` + outPath + `"
    say n
end
run_test
`
	var buf bytes.Buffer
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{
		Out:      &buf,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read GLB: %v", err)
	}
	doc := validateGLBBytes(t, raw)
	if len(doc.Meshes) != 2 {
		t.Fatalf("expected 2 meshes, got %d", len(doc.Meshes))
	}
}

func TestPbrSmartMaterialLayers(t *testing.T) {
	src := `import pbr
import screen

to run_test
    crease = pbr.SurfaceCtx with u = 0.4, v = 0.2, curvature = -0.8, ao = 0.25, normal_y = 0.1, height_y = 0.05, seed = 1.0
    flat   = pbr.SurfaceCtx with u = 0.4, v = 0.2, curvature = 0.0,  ao = 1.00, normal_y = 0.1, height_y = 0.90, seed = 1.0
    edge   = pbr.SurfaceCtx with u = 0.4, v = 0.2, curvature = 0.9,  ao = 1.00, normal_y = 0.2, height_y = 0.50, seed = 1.0
    top    = pbr.SurfaceCtx with u = 0.4, v = 0.2, curvature = 0.0,  ao = 0.60, normal_y = 0.95, height_y = 0.80, seed = 1.0
    under  = pbr.SurfaceCtx with u = 0.4, v = 0.2, curvature = 0.0,  ao = 0.95, normal_y = -0.8, height_y = 0.20, seed = 1.0

    if (pbr:corrosion_mask crease 0.6) <= (pbr:corrosion_mask flat 0.6)
        say "bad_corrosion"
    end
    if (pbr:edge_wear_mask edge 0.6) <= (pbr:edge_wear_mask flat 0.6)
        say "bad_edge_wear"
    end
    if (pbr:moss_mask top 0.6) <= (pbr:moss_mask under 0.6)
        say "bad_moss"
    end
    if (pbr:dust_mask top 0.6) <= (pbr:dust_mask under 0.6)
        say "bad_dust"
    end

    a = pbr:sample (pbr:rgb 40 60 80) 0.2 0.3 0.9
    b = pbr:corrosion crease
    m0 = pbr:layer a b 0.0
    m1 = pbr:layer a b 1.0
    if (abs (m0.roughness - a.roughness)) > 0.0001
        say "bad_layer_0"
    end
    if (abs (m1.roughness - b.roughness)) > 0.0001
        say "bad_layer_1"
    end
    say "ok"
end
run_test
`
	var buf bytes.Buffer
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{Out: &buf, Headless: true}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	if got := strings.TrimSpace(buf.String()); got != "ok" {
		t.Fatalf("expected ok, got %q", got)
	}
}
