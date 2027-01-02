package ease

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"ease-lang/internal/desktop"
)

func TestChordalSegmentsMathAndClamping(t *testing.T) {
	if got := chordalSegments(48, 8, 0.14, 0); got != 48 {
		t.Fatalf("maxError=0 should keep default 48, got %d", got)
	}
	if got := chordalSegments(48, 8, 0.01, 0.5); got != 8 {
		t.Fatalf("huge maxError should clamp to minSegs 8, got %d", got)
	}
	if got := chordalSegments(48, 8, 10.0, 0.0001); got != 48 {
		t.Fatalf("tiny maxError should clamp to default 48, got %d", got)
	}
	tiny := chordalSegments(48, 8, 0.015, 0.001)
	large := chordalSegments(48, 8, 0.15, 0.001)
	if tiny >= large {
		t.Fatalf("expected tiny radius (%d segs) < large radius (%d segs)", tiny, large)
	}
	// Verify analytical sagitta of chosen count <= maxError.
	sagitta := 0.15 * (1.0 - math.Cos(math.Pi/float64(large)))
	if sagitta > 0.001+1e-9 {
		t.Fatalf("large radius sagitta=%.6f exceeds maxError=0.001 (segs=%d)", sagitta, large)
	}
}

func TestEncodeWorld3DToGLBLODDefaultParityAndReduction(t *testing.T) {
	scene := glbScene{
		Props: []desktop.Prop3D{
			{Name: "tiny_weld", MeshKind: desktop.WorldPrimTorus, MeshSize: desktop.Vec3{X: 0.015, Y: 0.002, Z: 0.015}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
			{Name: "big_tire", MeshKind: desktop.WorldPrimTorus, MeshSize: desktop.Vec3{X: 0.14, Y: 0.025, Z: 0.14}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
			{Name: "grip_cap", MeshKind: desktop.WorldPrimSphere, MeshSize: desktop.Vec3{X: 0.016, Y: 0.016, Z: 0.016}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
			{Name: "spoke", MeshKind: desktop.WorldPrimCylinder, MeshSize: desktop.Vec3{X: 0.002, Y: 0.12, Z: 0.002}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
			{
				Name:         "hex_nut",
				MeshKind:     desktop.WorldPrimLathe,
				MeshSegments: 6,
				MeshProfile:  []desktop.Vec2{{X: 0, Y: 0}, {X: 0.01, Y: 0}, {X: 0.01, Y: 0.008}, {X: 0, Y: 0.008}},
				Scale:        desktop.Vec3{X: 1, Y: 1, Z: 1},
			},
		},
	}

	hero, err := encodeWorld3DToGLB(scene, nil)
	if err != nil {
		t.Fatalf("hero export failed: %v", err)
	}
	zeroOpts, err := encodeWorld3DToGLBWithOptions(scene, nil, GLBExportOptions{})
	if err != nil {
		t.Fatalf("zero-opts export failed: %v", err)
	}
	if !bytes.Equal(hero, zeroOpts) {
		t.Fatalf("GLBExportOptions{} must match default encodeWorld3DToGLB byte-for-byte")
	}

	lod, err := encodeWorld3DToGLBWithOptions(scene, nil, GLBExportOptions{MaxError: 0.001})
	if err != nil {
		t.Fatalf("LOD export failed: %v", err)
	}
	repHero, err := desktop.InspectGLB(hero)
	if err != nil {
		t.Fatalf("InspectGLB hero failed: %v", err)
	}
	repLOD, err := desktop.InspectGLB(lod)
	if err != nil {
		t.Fatalf("InspectGLB lod failed: %v", err)
	}
	if !repLOD.OK {
		t.Fatalf("LOD GLB failed validation: %+v", repLOD.Errors)
	}
	if repLOD.Triangles >= repHero.Triangles/3 {
		t.Fatalf("expected strong triangle reduction: hero=%d lod=%d", repHero.Triangles, repLOD.Triangles)
	}

	// Verify geometric error stays tight (<= 2x maxError accounting for diagonal chord / sampling).
	cmp, err := desktop.CompareGLB(hero, lod, desktop.GLBCompareBudget{})
	if err != nil {
		t.Fatalf("CompareGLB failed: %v", err)
	}
	if cmp.HausdorffDist > 0.0025 {
		t.Fatalf("LOD HausdorffDist=%.5fm exceeds bound 0.0025m", cmp.HausdorffDist)
	}

	// Verify hex_nut (segments=6) kept its exact triangle count!
	var heroHex, lodHex, lodSpoke int
	for _, nt := range repHero.NodeTris {
		if nt.Node == "hex_nut" {
			heroHex = nt.Triangles
		}
	}
	for _, nt := range repLOD.NodeTris {
		if nt.Node == "hex_nut" {
			lodHex = nt.Triangles
		}
		if nt.Node == "spoke" {
			lodSpoke = nt.Triangles
		}
	}
	if heroHex == 0 || heroHex != lodHex {
		t.Fatalf("expected low-poly hex_nut preserved untouched: hero=%d lod=%d", heroHex, lodHex)
	}
	// Thin spoke cylinder (r=0.002 <= 2*0.001) drops caps and uses 4 sides = 8 tris.
	if lodSpoke != 8 {
		t.Fatalf("expected thin spoke LOD = 8 tris (4-sided uncapped), got %d", lodSpoke)
	}
	// Verify small featured cylinders (r=0.025, e.g. badges/rings) stay round when MaxRelError is set!
	badgeScene := glbScene{
		Props: []desktop.Prop3D{
			{Name: "badge_mount", MeshKind: desktop.WorldPrimCylinder, MeshSize: desktop.Vec3{X: 0.025, Y: 0.008, Z: 0.025}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
			{Name: "wire", MeshKind: desktop.WorldPrimCylinder, MeshSize: desktop.Vec3{X: 0.002, Y: 0.12, Z: 0.002}, Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}},
		},
	}
	badgeLOD, err := encodeWorld3DToGLBWithOptions(badgeScene, nil, GLBExportOptions{MaxError: 0.0024, MaxRelError: 0.015, ThinRadius: 0.004})
	if err != nil {
		t.Fatalf("badge LOD export failed: %v", err)
	}
	repBadge, err := desktop.InspectGLB(badgeLOD)
	if err != nil {
		t.Fatalf("InspectGLB badge LOD failed: %v", err)
	}
	var mountTris, wireTris int
	for _, nt := range repBadge.NodeTris {
		if nt.Node == "badge_mount" {
			mountTris = nt.Triangles
		}
		if nt.Node == "wire" {
			wireTris = nt.Triangles
		}
	}
	// 1.5% relative error -> >= 19 sides -> >= 76 tris (not a 6-8 sided heptagon!).
	if mountTris < 72 {
		t.Fatalf("expected badge_mount to stay round (>=72 tris), got %d", mountTris)
	}
	if wireTris != 8 {
		t.Fatalf("expected thin wire to still collapse to 8 tris, got %d", wireTris)
	}
}

func TestEvalGLBPathSuffixAndMaxError(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.ToSlash(filepath.Join(dir, "part.glb"))
	wantLOD := filepath.Join(dir, "part_game.glb")
	src := `import screen

to run
    p = screen.Prop3D with name = "ring", mesh = (screen:torus 0.12 0.02)
    w = screen.World3D with props = (sequence p)
    n = screen:exportGlb w "` + basePath + `"
    say n
end

run
`
	if _, err := EvalProgramWithOptions(src, "", EvalOptions{
		Headless:      true,
		Policy:        CapabilityPolicy{AllowAllWrite: true},
		GLBMaxError:   0.001,
		GLBPathSuffix: "_game",
	}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	if _, err := os.Stat(basePath); !os.IsNotExist(err) {
		t.Fatalf("expected basePath %q not to be written when GLBPathSuffix is set", basePath)
	}
	data, err := os.ReadFile(wantLOD)
	if err != nil {
		t.Fatalf("expected suffixed LOD file %q: %v", wantLOD, err)
	}
	rep, err := desktop.InspectGLB(data)
	if err != nil || !rep.OK {
		t.Fatalf("InspectGLB failed: ok=%v err=%v", rep.OK, err)
	}
	if rep.Triangles >= 1920 {
		t.Fatalf("expected LOD torus < 1920 tris, got %d", rep.Triangles)
	}
}

func TestSimplifySweepPackedRDP(t *testing.T) {
	// 21 collinear points along +Y (constant radius) -> collapses to 2 endpoints!
	var line []desktop.Vec2
	for i := range 21 {
		line = append(line, desktop.Vec2{X: 0, Y: float64(i) * 0.05}, desktop.Vec2{X: 0, Y: 0.01})
	}
	gotLine := simplifySweepPacked(line, 0.001)
	if len(gotLine) != 4 {
		t.Fatalf("expected collinear sweep to collapse to 2 pts (4 Vec2s), got %d Vec2s", len(gotLine))
	}

	// Curved arc of radius 0.2m (quarter circle, 32 pts): must keep endpoints and bound error <= 0.001m.
	var arc []desktop.Vec2
	for i := range 33 {
		a := float64(i) / 32.0 * (math.Pi * 0.5)
		arc = append(arc, desktop.Vec2{X: 0.2 * math.Cos(a), Y: 0.2 * math.Sin(a)}, desktop.Vec2{X: 0, Y: 0.01})
	}
	gotArc := simplifySweepPacked(arc, 0.001)
	if len(gotArc) >= len(arc)/2 {
		t.Fatalf("expected curved arc simplification (>50%% reduction), got %d -> %d Vec2s", len(arc), len(gotArc))
	}
	if gotArc[0] != arc[0] || gotArc[len(gotArc)-2] != arc[len(arc)-2] {
		t.Fatalf("expected endpoints preserved exactly")
	}

	// Zero maxError preserves input untouched.
	if same := simplifySweepPacked(arc, 0); len(same) != len(arc) {
		t.Fatalf("expected maxError=0 to preserve all %d Vec2s, got %d", len(arc), len(same))
	}
}
