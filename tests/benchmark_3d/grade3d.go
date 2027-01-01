package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type gltfDoc struct {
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
			Indices    *int           `json:"indices"`
			Material   *int           `json:"material"`
		} `json:"primitives"`
	} `json:"meshes"`
	Materials []struct {
		Name          string `json:"name"`
		NormalTexture *struct {
			Index int `json:"index"`
		} `json:"normalTexture"`
		PbrMetallicRoughness struct {
			BaseColorTexture *struct {
				Index int `json:"index"`
			} `json:"baseColorTexture"`
			MetallicRoughnessTexture *struct {
				Index int `json:"index"`
			} `json:"metallicRoughnessTexture"`
		} `json:"pbrMetallicRoughness"`
	} `json:"materials"`
	Images []struct {
		BufferView int    `json:"bufferView"`
		MimeType   string `json:"mimeType"`
	} `json:"images"`
	Accessors []struct {
		Count int       `json:"count"`
		Min   []float64 `json:"min"`
		Max   []float64 `json:"max"`
	} `json:"accessors"`
	BufferViews []struct {
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
	} `json:"bufferViews"`
}

// GLBReport holds deterministic glTF 2.0 quality metrics and 0-100 score.
type GLBReport struct {
	FileBytes         int        `json:"file_bytes"`
	NodeCount         int        `json:"node_count"`
	GroupCount        int        `json:"group_count"`
	MaxHierarchyDepth int        `json:"max_hierarchy_depth"`
	NamedNodeRatio    float64    `json:"named_node_ratio"`
	MeshPropCount     int        `json:"mesh_prop_count"`
	TotalTriangles    int        `json:"total_triangles"`
	NonBoxMeshCount   int        `json:"non_box_mesh_count"`
	MaterialCount     int        `json:"material_count"`
	HasBaseColorTex   bool       `json:"has_base_color_tex"`
	HasMetalRoughTex  bool       `json:"has_metal_rough_tex"`
	HasNormalTex      bool       `json:"has_normal_tex"`
	ImageCount        int        `json:"image_count"`
	ValidPNGCount     int        `json:"valid_png_count"`
	MaxTexRes         int        `json:"max_tex_res"`
	BoundsMin         [3]float64 `json:"bounds_min"`
	BoundsMax         [3]float64 `json:"bounds_max"`
	Grounded          bool       `json:"grounded"`
	StructureScore    int        `json:"structure_score"`
	GeometryScore     int        `json:"geometry_score"`
	PBRScore          int        `json:"pbr_score"`
	HygieneScore      int        `json:"hygiene_score"`
	TotalScore        int        `json:"total_score"`
}

// EaseRunReport holds efficiency and pipeline pass metrics for an .ease asset.
type EaseRunReport struct {
	EaseFile    string     `json:"ease_file"`
	SourceBytes int        `json:"source_bytes"`
	SourceLines int        `json:"source_lines"`
	EstTokens   int        `json:"est_tokens"`
	CheckPass   bool       `json:"check_pass"`
	TestPass    bool       `json:"test_pass"`
	ExportPass  bool       `json:"export_pass"`
	BuildMs     int64      `json:"build_ms"`
	GLBPath     string     `json:"glb_path,omitempty"`
	GLB         *GLBReport `json:"glb,omitempty"`
	Error       string     `json:"error,omitempty"`
}

type mat4 [16]float64

func mat4Identity() mat4 {
	return mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func mat4Mul(a, b mat4) mat4 {
	var out mat4
	for c := range 4 {
		for r := range 4 {
			out[c*4+r] = a[0*4+r]*b[c*4+0] + a[1*4+r]*b[c*4+1] + a[2*4+r]*b[c*4+2] + a[3*4+r]*b[c*4+3]
		}
	}
	return out
}

func nodeLocalMat(t, q, s []float64) mat4 {
	tx, ty, tz := 0.0, 0.0, 0.0
	if len(t) == 3 {
		tx, ty, tz = t[0], t[1], t[2]
	}
	qx, qy, qz, qw := 0.0, 0.0, 0.0, 1.0
	if len(q) == 4 {
		qx, qy, qz, qw = q[0], q[1], q[2], q[3]
	}
	sx, sy, sz := 1.0, 1.0, 1.0
	if len(s) == 3 {
		sx, sy, sz = s[0], s[1], s[2]
	}
	xx, yy, zz := qx*qx, qy*qy, qz*qz
	xy, xz, yz := qx*qy, qx*qz, qy*qz
	wx, wy, wz := qw*qx, qw*qy, qw*qz
	return mat4{
		(1 - 2*(yy+zz)) * sx, (2 * (xy + wz)) * sx, (2 * (xz - wy)) * sx, 0,
		(2 * (xy - wz)) * sy, (1 - 2*(xx+zz)) * sy, (2 * (yz + wx)) * sy, 0,
		(2 * (xz + wy)) * sz, (2 * (yz - wx)) * sz, (1 - 2*(xx+yy)) * sz, 0,
		tx, ty, tz, 1,
	}
}

func transformPoint(m mat4, p [3]float64) [3]float64 {
	return [3]float64{
		m[0]*p[0] + m[4]*p[1] + m[8]*p[2] + m[12],
		m[1]*p[0] + m[5]*p[1] + m[9]*p[2] + m[13],
		m[2]*p[0] + m[6]*p[1] + m[10]*p[2] + m[14],
	}
}

func parseGLBChunks(raw []byte) (gltfDoc, []byte, error) {
	var doc gltfDoc
	if len(raw) < 28 {
		return doc, nil, fmt.Errorf("GLB too short (%d bytes)", len(raw))
	}
	if binary.LittleEndian.Uint32(raw[0:4]) != 0x46546C67 || binary.LittleEndian.Uint32(raw[4:8]) != 2 {
		return doc, nil, fmt.Errorf("invalid GLB magic or version")
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	if binary.LittleEndian.Uint32(raw[16:20]) != 0x4E4F534A || 20+jsonLen+8 > len(raw) {
		return doc, nil, fmt.Errorf("invalid GLB JSON chunk")
	}
	if err := json.Unmarshal(raw[20:20+jsonLen], &doc); err != nil {
		return doc, nil, fmt.Errorf("invalid glTF JSON: %w", err)
	}
	binOff := 20 + jsonLen
	binLen := int(binary.LittleEndian.Uint32(raw[binOff : binOff+4]))
	if binary.LittleEndian.Uint32(raw[binOff+4:binOff+8]) != 0x004E4942 || binOff+8+binLen > len(raw) {
		return doc, nil, fmt.Errorf("invalid GLB BIN chunk")
	}
	return doc, raw[binOff+8 : binOff+8+binLen], nil
}

func analyzeGLBNodes(doc *gltfDoc, rep *GLBReport) {
	rep.NodeCount = len(doc.Nodes)
	named := 0
	for _, n := range doc.Nodes {
		if strings.TrimSpace(n.Name) != "" {
			named++
		}
		if len(n.Children) > 0 {
			rep.GroupCount++
		}
		if n.Mesh != nil {
			rep.MeshPropCount++
		}
	}
	if rep.NodeCount > 0 {
		rep.NamedNodeRatio = float64(named) / float64(rep.NodeCount)
	}
	var depthOf func(int) int
	depthOf = func(idx int) int {
		if idx < 0 || idx >= len(doc.Nodes) {
			return 0
		}
		best := 0
		for _, ch := range doc.Nodes[idx].Children {
			if d := depthOf(ch); d > best {
				best = d
			}
		}
		return 1 + best
	}
	if len(doc.Scenes) > 0 {
		sc := doc.Scenes[min(doc.Scene, len(doc.Scenes)-1)]
		for _, root := range sc.Nodes {
			if d := depthOf(root); d > rep.MaxHierarchyDepth {
				rep.MaxHierarchyDepth = d
			}
		}
	}
}

func computeGLBMeshStats(doc *gltfDoc) ([]int, [][2][3]float64) {
	meshTris := make([]int, len(doc.Meshes))
	meshBounds := make([][2][3]float64, len(doc.Meshes))
	for mi, m := range doc.Meshes {
		mn := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		mx := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		hasB := false
		for _, prim := range m.Primitives {
			if prim.Indices != nil && *prim.Indices >= 0 && *prim.Indices < len(doc.Accessors) {
				meshTris[mi] += doc.Accessors[*prim.Indices].Count / 3
			} else if posIdx, ok := prim.Attributes["POSITION"]; ok && posIdx < len(doc.Accessors) {
				meshTris[mi] += doc.Accessors[posIdx].Count / 3
			}
			posIdx, ok := prim.Attributes["POSITION"]
			if !ok || posIdx >= len(doc.Accessors) {
				continue
			}
			acc := doc.Accessors[posIdx]
			if len(acc.Min) != 3 || len(acc.Max) != 3 {
				continue
			}
			for k := range 3 {
				mn[k] = math.Min(mn[k], acc.Min[k])
				mx[k] = math.Max(mx[k], acc.Max[k])
			}
			hasB = true
		}
		if hasB {
			meshBounds[mi] = [2][3]float64{mn, mx}
		}
	}
	return meshTris, meshBounds
}

func expandBoxBounds(world mat4, b [2][3]float64, wMin, wMax *[3]float64) {
	for cx := range 2 {
		for cy := range 2 {
			for cz := range 2 {
				pt := transformPoint(world, [3]float64{b[cx][0], b[cy][1], b[cz][2]})
				for k := range 3 {
					wMin[k] = math.Min(wMin[k], pt[k])
					wMax[k] = math.Max(wMax[k], pt[k])
				}
			}
		}
	}
}

func accumulateWorldBounds(doc *gltfDoc, meshTris []int, meshBounds [][2][3]float64, rep *GLBReport) bool {
	hasWorldBounds := false
	wMin := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	wMax := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	var walkNode func(int, mat4)
	walkNode = func(idx int, parent mat4) {
		if idx < 0 || idx >= len(doc.Nodes) {
			return
		}
		n := doc.Nodes[idx]
		world := mat4Mul(parent, nodeLocalMat(n.Translation, n.Rotation, n.Scale))
		if n.Mesh != nil && *n.Mesh >= 0 && *n.Mesh < len(doc.Meshes) {
			mi := *n.Mesh
			rep.TotalTriangles += meshTris[mi]
			if meshTris[mi] > 12 {
				rep.NonBoxMeshCount++
			}
			expandBoxBounds(world, meshBounds[mi], &wMin, &wMax)
			hasWorldBounds = true
		}
		for _, ch := range n.Children {
			walkNode(ch, world)
		}
	}
	if len(doc.Scenes) > 0 {
		sc := doc.Scenes[min(doc.Scene, len(doc.Scenes)-1)]
		for _, root := range sc.Nodes {
			walkNode(root, mat4Identity())
		}
	}
	if hasWorldBounds {
		rep.BoundsMin = wMin
		rep.BoundsMax = wMax
		rep.Grounded = math.Abs(wMin[1]) <= 0.05
	}
	return hasWorldBounds
}

func analyzeGLBMaterials(doc *gltfDoc, binBytes []byte, rep *GLBReport) {
	rep.MaterialCount = len(doc.Materials)
	for _, mat := range doc.Materials {
		if mat.PbrMetallicRoughness.BaseColorTexture != nil {
			rep.HasBaseColorTex = true
		}
		if mat.PbrMetallicRoughness.MetallicRoughnessTexture != nil {
			rep.HasMetalRoughTex = true
		}
		if mat.NormalTexture != nil {
			rep.HasNormalTex = true
		}
	}
	rep.ImageCount = len(doc.Images)
	for _, img := range doc.Images {
		if img.BufferView < 0 || img.BufferView >= len(doc.BufferViews) {
			continue
		}
		bv := doc.BufferViews[img.BufferView]
		if bv.ByteOffset < 0 || bv.ByteOffset+bv.ByteLength > len(binBytes) {
			continue
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(binBytes[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]))
		if err != nil {
			continue
		}
		rep.ValidPNGCount++
		rep.MaxTexRes = max(rep.MaxTexRes, max(cfg.Width, cfg.Height))
	}
}

func scoreGLBReport(doc *gltfDoc, hasWorldBounds bool, rep *GLBReport) {
	switch {
	case rep.MaxHierarchyDepth >= 3:
		rep.StructureScore += 6
	case rep.MaxHierarchyDepth >= 2:
		rep.StructureScore += 4
	}
	switch {
	case rep.NamedNodeRatio >= 0.85:
		rep.StructureScore += 6
	case rep.NamedNodeRatio >= 0.50:
		rep.StructureScore += 3
	}
	switch {
	case rep.MeshPropCount >= 30:
		rep.StructureScore += 8
	case rep.MeshPropCount >= 15:
		rep.StructureScore += 5
	case rep.MeshPropCount >= 5:
		rep.StructureScore += 2
	}

	switch {
	case rep.TotalTriangles >= 2000:
		rep.GeometryScore += 10
	case rep.TotalTriangles >= 600:
		rep.GeometryScore += 7
	case rep.TotalTriangles >= 150:
		rep.GeometryScore += 3
	}
	if rep.MeshPropCount > 0 {
		ratio := float64(rep.NonBoxMeshCount) / float64(rep.MeshPropCount)
		switch {
		case ratio >= 0.6:
			rep.GeometryScore += 10
		case ratio >= 0.25:
			rep.GeometryScore += 6
		case rep.NonBoxMeshCount > 0:
			rep.GeometryScore += 3
		}
	}
	if rep.Grounded {
		rep.GeometryScore += 5
	}

	switch {
	case rep.MaterialCount >= 3:
		rep.PBRScore += 7
	case rep.MaterialCount >= 2:
		rep.PBRScore += 4
	case rep.MaterialCount >= 1:
		rep.PBRScore += 2
	}
	if rep.HasBaseColorTex {
		rep.PBRScore += 6
	}
	if rep.HasMetalRoughTex {
		rep.PBRScore += 6
	}
	if rep.HasNormalTex {
		rep.PBRScore += 6
	}
	switch {
	case rep.MaxTexRes >= 512:
		rep.PBRScore += 10
	case rep.MaxTexRes >= 256:
		rep.PBRScore += 8
	case rep.MaxTexRes >= 128:
		rep.PBRScore += 5
	case rep.MaxTexRes >= 32:
		rep.PBRScore += 2
	}

	if doc.Asset.Version == "2.0" {
		rep.HygieneScore += 6
	}
	if rep.ImageCount == rep.ValidPNGCount {
		rep.HygieneScore += 7
	}
	if hasWorldBounds && rep.BoundsMax[0] > rep.BoundsMin[0] && rep.BoundsMax[1] > rep.BoundsMin[1] {
		rep.HygieneScore += 7
	}
	rep.TotalScore = rep.StructureScore + rep.GeometryScore + rep.PBRScore + rep.HygieneScore
}

// GradeGLB parses a glTF 2.0 binary (.glb) and scores it on a 0-100 scale.
func GradeGLB(raw []byte) (GLBReport, error) {
	var rep GLBReport
	rep.FileBytes = len(raw)
	doc, binBytes, err := parseGLBChunks(raw)
	if err != nil {
		return rep, err
	}
	analyzeGLBNodes(&doc, &rep)
	meshTris, meshBounds := computeGLBMeshStats(&doc)
	hasWorldBounds := accumulateWorldBounds(&doc, meshTris, meshBounds, &rep)
	analyzeGLBMaterials(&doc, binBytes, &rep)
	scoreGLBReport(&doc, hasWorldBounds, &rep)
	return rep, nil
}

func runEaseCmd(ctx context.Context, easeBin, workDir string, args ...string) error {
	var cmd *exec.Cmd
	if easeBin != "" {
		cmd = exec.CommandContext(ctx, easeBin, args...)
	} else {
		fullArgs := append([]string{"run", "./cmd/ease"}, args...)
		cmd = exec.CommandContext(ctx, "go", fullArgs...)
	}
	if workDir != "" {
		cmd.Dir = workDir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func resolveEaseBin(flagBin string) string {
	if flagBin != "" {
		if abs, err := filepath.Abs(flagBin); err == nil {
			return abs
		}
		return flagBin
	}
	for _, cand := range []string{"ease.exe", "ease"} {
		if abs, err := filepath.Abs(cand); err == nil {
			if _, statErr := os.Stat(abs); statErr == nil {
				return abs
			}
		}
	}
	return ""
}

func gradeEaseFile(easePath, easeBin string) EaseRunReport {
	rep := EaseRunReport{EaseFile: easePath}
	absEase, err := filepath.Abs(easePath)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	src, err := os.ReadFile(absEase)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.SourceBytes = len(src)
	rep.SourceLines = strings.Count(string(src), "\n") + 1
	rep.EstTokens = (len(src) + 3) / 4

	bin := resolveEaseBin(easeBin)
	if bin == "" {
		// Build a temp ease binary once so `ease run` can execute inside an isolated temp dir.
		tmpBinDir, mkErr := os.MkdirTemp("", "ease-bin-*")
		if mkErr != nil {
			rep.Error = mkErr.Error()
			return rep
		}
		defer func() { _ = os.RemoveAll(tmpBinDir) }()
		bin = filepath.Join(tmpBinDir, "ease.exe")
		buildCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if bErr := runEaseCmd(buildCtx, "go", "", "build", "-o", bin, "./cmd/ease"); bErr != nil {
			rep.Error = fmt.Sprintf("build ease failed: %v", bErr)
			return rep
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if checkErr := runEaseCmd(ctx, bin, "", "check", absEase); checkErr != nil {
		rep.Error = fmt.Sprintf("ease check failed: %v", checkErr)
		return rep
	}
	rep.CheckPass = true

	if testErr := runEaseCmd(ctx, bin, "", "test", absEase); testErr != nil {
		rep.Error = fmt.Sprintf("ease test failed: %v", testErr)
		return rep
	}
	rep.TestPass = true

	tmpOut, err := os.MkdirTemp("", "ease-glb-*")
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	defer func() { _ = os.RemoveAll(tmpOut) }()

	start := time.Now()
	if runErr := runEaseCmd(ctx, bin, tmpOut, "run", absEase); runErr != nil {
		rep.Error = fmt.Sprintf("ease run failed: %v", runErr)
		return rep
	}
	rep.BuildMs = time.Since(start).Milliseconds()

	glbs, _ := filepath.Glob(filepath.Join(tmpOut, "*.glb"))
	if len(glbs) == 0 {
		rep.Error = "no .glb exported by ease run"
		return rep
	}
	rep.ExportPass = true
	rep.GLBPath = filepath.Base(glbs[0])
	raw, err := os.ReadFile(glbs[0])
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	glbRep, err := GradeGLB(raw)
	if err != nil {
		rep.Error = fmt.Sprintf("GradeGLB failed: %v", err)
		return rep
	}
	rep.GLB = &glbRep
	return rep
}

func printMarkdownGLB(r GLBReport) {
	fmt.Printf("| Metric | Value |\n|---|---|\n")
	fmt.Printf("| File Size | %d bytes |\n", r.FileBytes)
	fmt.Printf("| Nodes / Groups / Mesh Props | %d / %d / %d |\n", r.NodeCount, r.GroupCount, r.MeshPropCount)
	fmt.Printf("| Hierarchy Depth / Named Ratio | %d / %.0f%% |\n", r.MaxHierarchyDepth, r.NamedNodeRatio*100)
	fmt.Printf("| Total Triangles / Non-Box Meshes | %d / %d |\n", r.TotalTriangles, r.NonBoxMeshCount)
	fmt.Printf("| Materials / Images / Max Tex Res | %d / %d / %d px |\n", r.MaterialCount, r.ImageCount, r.MaxTexRes)
	fmt.Printf("| PBR Maps (Base / RoughMetal / Normal) | %v / %v / %v |\n", r.HasBaseColorTex, r.HasMetalRoughTex, r.HasNormalTex)
	fmt.Printf("| World Bounds Min / Max | [%.2f, %.2f, %.2f] / [%.2f, %.2f, %.2f] |\n",
		r.BoundsMin[0], r.BoundsMin[1], r.BoundsMin[2], r.BoundsMax[0], r.BoundsMax[1], r.BoundsMax[2])
	fmt.Printf("| Grounded (`|minY| <= 0.05`) | %v |\n", r.Grounded)
	fmt.Printf("| **Score Breakdown** | Structure %d/20, Geometry %d/25, PBR %d/35, Hygiene %d/20 |\n",
		r.StructureScore, r.GeometryScore, r.PBRScore, r.HygieneScore)
	fmt.Printf("| **Total Deterministic Score** | **%d / 100** |\n", r.TotalScore)
}

func main() {
	easeFlag := flag.String("ease", "", "Path to .ease asset file to check, test, run, and grade")
	glbFlag := flag.String("glb", "", "Path to standalone .glb file to grade")
	easeBinFlag := flag.String("ease-bin", "", "Optional path to ease executable")
	jsonFlag := flag.Bool("json", false, "Output JSON instead of Markdown")
	flag.Parse()

	if *easeFlag != "" {
		rep := gradeEaseFile(*easeFlag, *easeBinFlag)
		if *jsonFlag {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
			return
		}
		fmt.Printf("## Ease 3D Asset Report: `%s`\n\n", rep.EaseFile)
		fmt.Printf("- Source: `%d` bytes, `%d` lines, ~`%d` est. tokens\n", rep.SourceBytes, rep.SourceLines, rep.EstTokens)
		fmt.Printf("- Pipeline: check=`%v`, test=`%v`, export=`%v` (`%d ms`)\n\n", rep.CheckPass, rep.TestPass, rep.ExportPass, rep.BuildMs)
		if rep.Error != "" {
			fmt.Printf("ERROR: %s\n", rep.Error)
			os.Exit(1)
		}
		if rep.GLB != nil {
			printMarkdownGLB(*rep.GLB)
		}
		return
	}

	if *glbFlag != "" {
		raw, err := os.ReadFile(*glbFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", *glbFlag, err)
			os.Exit(1)
		}
		rep, err := GradeGLB(raw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "grade %s: %v\n", *glbFlag, err)
			os.Exit(1)
		}
		if *jsonFlag {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
			return
		}
		fmt.Printf("## GLB Asset Report: `%s`\n\n", *glbFlag)
		printMarkdownGLB(rep)
		return
	}

	fmt.Fprintln(os.Stderr, "usage: grade3d -ease <file.ease> | -glb <file.glb> [-json]")
	os.Exit(2)
}
