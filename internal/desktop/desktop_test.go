package desktop

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestDesktopFontAtlasPrintableASCIIAndAA(t *testing.T) {
	atlas, uvs := BuildFontAtlasFamily(FontMono)
	if len(atlas) != FontAtlasW*FontAtlasH {
		t.Fatalf("expected atlas size %d, got %d", FontAtlasW*FontAtlasH, len(atlas))
	}

	type uvEntry struct {
		r  rune
		uv GlyphUV
	}
	entries := make([]uvEntry, 0, len(uvs))
	for r, uv := range uvs {
		entries = append(entries, uvEntry{r: r, uv: uv})
	}
	for i := range entries {
		a := entries[i]
		for j := i + 1; j < len(entries); j++ {
			b := entries[j]
			overlapX := a.uv.U0 < b.uv.U1 && b.uv.U0 < a.uv.U1
			overlapY := a.uv.V0 < b.uv.V1 && b.uv.V0 < a.uv.V1
			if overlapX && overlapY {
				t.Fatalf("overlapping UV rects for %q (%+v) and %q (%+v)", a.r, a.uv, b.r, b.uv)
			}
		}
	}

	for r := rune(32); r <= 126; r++ {
		uv, ok := uvs[r]
		if !ok {
			t.Fatalf("missing printable ASCII rune %d (%q)", r, r)
		}
		if uv.U0 < 0 || uv.V0 < 0 || uv.U1 > 1 || uv.V1 > 1 || uv.U1 <= uv.U0 || uv.V1 <= uv.V0 {
			t.Fatalf("invalid UV bounds for %q: %+v", r, uv)
		}
		quads := AppendFontLabel(nil, uvs, 10, 20, 16, string(r), RGBA{255, 255, 255, 255})
		if len(quads) != 6*8 {
			t.Fatalf("expected 48 floats for %q, got %d", r, len(quads))
		}
	}

	for _, r := range []rune{'ä', 'ö', 'ü', 'Ä', 'Ö', 'Ü', 'ß', '—'} {
		if _, ok := uvs[r]; !ok {
			t.Fatalf("missing extended rune %q", r)
		}
	}

	antiAliased := 0
	for _, b := range atlas {
		if b > 0 && b < 255 {
			antiAliased++
		}
	}
	if antiAliased == 0 {
		t.Fatal("expected smooth anti-aliased grayscale pixels (0 < a < 255) in gomono atlas")
	}
}

func TestDesktopShaderInvariants(t *testing.T) {
	shaders := map[string]string{
		"blitVS":      glBlitVS,
		"blitFS":      glBlitFS,
		"overlay2DVS": glOverlay2DVS,
		"overlay2DFS": glOverlay2DFS,
		"fontVS":      glFontVS,
		"fontFS":      glFontFS,
		"world3DVS":   glWorld3DVS,
		"world3DFS":   glWorld3DFS,
	}
	for name, src := range shaders {
		if !strings.HasPrefix(src, "#version 330 core\n") {
			t.Fatalf("shader %s missing '#version 330 core'", name)
		}
		if !strings.HasSuffix(src, "\x00") {
			t.Fatalf("shader %s missing null terminator", name)
		}
	}
}

func TestDesktop2DAnd3DGeometryBuilders(t *testing.T) {
	ov := AppendOverlayBox(nil, 10, 20, 100, 40, true, 0, RGBA{255, 0, 0, 255})
	ov = AppendOverlayBox(ov, 10, 20, 100, 40, false, 2, RGBA{0, 255, 0, 255})
	ov = AppendOverlayCircle(ov, 50, 50, 20, true, 2, RGBA{0, 0, 255, 255})
	ov = AppendOverlayLine(ov, 0, 0, 50, 50, 2, RGBA{255, 255, 255, 255})
	ov = AppendOverlayTriangle(ov, 0, 0, 20, 0, 10, 20, true, 2, RGBA{255, 255, 0, 255})
	if len(ov) == 0 || len(ov)%6 != 0 {
		t.Fatalf("invalid 2D overlay vertex float count: %d", len(ov))
	}

	box := BuildUnitBoxVerts()
	if len(box) == 0 || len(box)%8 != 0 {
		t.Fatalf("invalid unit box vertex float count: %d", len(box))
	}
}

func TestMesh3DExtrudeAndBevelUVs(t *testing.T) {
	// 1. Extrude wall UVs must span [0, perimeter] x [0, depth] instead of [0,1]x[0,1]
	var arc []Vec2
	const segs = 12
	for i := 0; i <= segs; i++ {
		ang := float64(i) / float64(segs) * math.Pi
		arc = append(arc, Vec2{X: math.Cos(ang) * 0.65, Y: math.Sin(ang) * 0.65})
	}
	const depth = 3.36
	ext := BuildExtrudeMeshData(arc, nil, depth)
	if len(ext.Indices) == 0 || len(ext.UVs) == 0 {
		t.Fatal("expected non-empty extrude mesh")
	}
	minWallU, maxWallU := math.Inf(1), math.Inf(-1)
	minWallV, maxWallV := math.Inf(1), math.Inf(-1)
	wallCount := 0
	for i := 0; i < len(ext.Normals)/3; i++ {
		nz := math.Abs(float64(ext.Normals[i*3+2]))
		if nz < 0.1 {
			u := float64(ext.UVs[i*2])
			v := float64(ext.UVs[i*2+1])
			if u < minWallU {
				minWallU = u
			}
			if u > maxWallU {
				maxWallU = u
			}
			if v < minWallV {
				minWallV = v
			}
			if v > maxWallV {
				maxWallV = v
			}
			wallCount++
		}
	}
	if wallCount == 0 {
		t.Fatal("expected extrude side wall vertices")
	}
	if math.Abs(minWallU) > 1e-4 || maxWallU < 3.0 {
		t.Fatalf("expected extrude wall U in [0, ~3.34], got [%.3f, %.3f]", minWallU, maxWallU)
	}
	if math.Abs(minWallV) > 1e-4 || math.Abs(maxWallV-depth) > 1e-3 {
		t.Fatalf("expected extrude wall V in [0, %.2f], got [%.3f, %.3f]", depth, minWallV, maxWallV)
	}

	// 2. Bevel UVs must be meter-proportional on elongated posts (0.055 x 2.00 x 0.055, r=0.005)
	bev := BuildBevelMeshData(0.055, 2.0, 0.055, 0.005)
	maxFrontU, maxFrontV := 0.0, 0.0
	for i := 0; i < len(bev.Normals)/3; i++ {
		nz := float64(bev.Normals[i*3+2])
		if nz > 0.99 {
			u := float64(bev.UVs[i*2])
			v := float64(bev.UVs[i*2+1])
			if u > maxFrontU {
				maxFrontU = u
			}
			if v > maxFrontV {
				maxFrontV = v
			}
		}
	}
	if math.Abs(maxFrontU-0.045) > 1e-3 || math.Abs(maxFrontV-1.99) > 1e-3 {
		t.Fatalf("expected proportional bevel front UVs (0.045, 1.99), got (%.4f, %.4f)", maxFrontU, maxFrontV)
	}

	// 3. Smooth normals on curved extrude wall vs sharp normals on 90-deg rectangle
	distinctWallNormals := map[[2]int]bool{}
	for i := 0; i < len(ext.Normals)/3; i++ {
		if math.Abs(float64(ext.Normals[i*3+2])) < 0.1 {
			distinctWallNormals[[2]int{int(math.Round(float64(ext.Normals[i*3]) * 100)), int(math.Round(float64(ext.Normals[i*3+1]) * 100))}] = true
		}
	}
	if len(distinctWallNormals) <= 2 {
		t.Fatalf("expected smooth interpolated wall normals on curved extrude arc, got %d", len(distinctWallNormals))
	}
	rect := BuildExtrudeMeshData([]Vec2{{-0.5, -0.5}, {0.5, -0.5}, {0.5, 0.5}, {-0.5, 0.5}}, nil, 1.0)
	for i := 0; i < len(rect.Normals)/3; i++ {
		nx := math.Abs(float64(rect.Normals[i*3]))
		ny := math.Abs(float64(rect.Normals[i*3+1]))
		nz := math.Abs(float64(rect.Normals[i*3+2]))
		if nz < 0.1 && nx > 0.1 && ny > 0.1 {
			t.Fatalf("expected sharp axis-aligned normals on 90-deg box extrude, got (%.2f, %.2f, %.2f)", nx, ny, nz)
		}
	}

	// 4. Meter-scale cap UVs on extrude semicircle (radius 0.65 -> width ~1.30, height ~0.65)
	maxCapU, maxCapV := 0.0, 0.0
	for i := 0; i < len(ext.Normals)/3; i++ {
		if float64(ext.Normals[i*3+2]) > 0.9 {
			if u := float64(ext.UVs[i*2]); u > maxCapU {
				maxCapU = u
			}
			if v := float64(ext.UVs[i*2+1]); v > maxCapV {
				maxCapV = v
			}
		}
	}
	if math.Abs(maxCapU-1.30) > 0.02 || math.Abs(maxCapV-0.65) > 0.02 {
		t.Fatalf("expected meter-scale extrude front cap UVs (~1.30, ~0.65), got (%.3f, %.3f)", maxCapU, maxCapV)
	}
}

func TestMesh3DSweepSmoothTube(t *testing.T) {
	// 4-point curved 3D path packed as (px,py), (pz,r)
	packed := []Vec2{
		{0, 0}, {0, 0.02},
		{0.02, 0.5}, {0.01, 0.018},
		{-0.01, 1.0}, {0.02, 0.015},
		{0.01, 1.5}, {0, 0.012},
	}
	sw := BuildSweepMeshData(packed, 10)
	if len(sw.Indices) == 0 || len(sw.Positions) == 0 || len(sw.UVs) == 0 {
		t.Fatal("expected non-empty sweep mesh")
	}
	if sw.MinPos[1] > 0.01 || sw.MaxPos[1] < 1.49 {
		t.Fatalf("unexpected sweep Y bounds: [%.3f, %.3f]", sw.MinPos[1], sw.MaxPos[1])
	}
	minV, maxV := 1.0, 0.0
	for i := 0; i < len(sw.UVs)/2; i++ {
		v := float64(sw.UVs[i*2+1])
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	if minV > 0.01 || maxV < 0.99 {
		t.Fatalf("expected continuous sweep v in [0, 1], got [%.3f, %.3f]", minV, maxV)
	}
	// Verify every triangle has CCW outward winding matching its vertex normals.
	for i := 0; i+2 < len(sw.Indices); i += 3 {
		i0, i1, i2 := int(sw.Indices[i])*3, int(sw.Indices[i+1])*3, int(sw.Indices[i+2])*3
		e1x, e1y, e1z := float64(sw.Positions[i1]-sw.Positions[i0]), float64(sw.Positions[i1+1]-sw.Positions[i0+1]), float64(sw.Positions[i1+2]-sw.Positions[i0+2])
		e2x, e2y, e2z := float64(sw.Positions[i2]-sw.Positions[i0]), float64(sw.Positions[i2+1]-sw.Positions[i0+1]), float64(sw.Positions[i2+2]-sw.Positions[i0+2])
		cx, cy, cz := e1y*e2z-e1z*e2y, e1z*e2x-e1x*e2z, e1x*e2y-e1y*e2x
		nx, ny, nz := float64(sw.Normals[i0]+sw.Normals[i1]+sw.Normals[i2]), float64(sw.Normals[i0+1]+sw.Normals[i1+1]+sw.Normals[i2+1]), float64(sw.Normals[i0+2]+sw.Normals[i1+2]+sw.Normals[i2+2])
		if cx*nx+cy*ny+cz*nz <= 0 {
			t.Fatalf("sweep triangle %d has inward (back-face) winding: dot=%.6f", i/3, cx*nx+cy*ny+cz*nz)
		}
	}
}

func TestDesktopLockedMouseDelta720(t *testing.T) {
	const cx, cy = 640, 360
	if dx, dy, moved := LockedMouseDelta(cx, cy, cx, cy); moved || dx != 0 || dy != 0 {
		t.Fatalf("expected recenter event to be ignored, got (%v,%v,%v)", dx, dy, moved)
	}
	mx, my := 1_000_000.0, 1_000_000.0
	for range 250 {
		dx, dy, moved := LockedMouseDelta(cx+15, cy-8, cx, cy)
		if !moved || dx != 15 || dy != -8 {
			t.Fatalf("unexpected delta (%v,%v,%v)", dx, dy, moved)
		}
		mx += dx
		my += dy
	}
	for range 400 {
		dx, dy, moved := LockedMouseDelta(cx-20, cy+5, cx, cy)
		if !moved {
			t.Fatal("expected left move")
		}
		mx += dx
		my += dy
	}
	if mx < 0 || my < 0 {
		t.Fatalf("virtual coords crossed < 0: (%v,%v)", mx, my)
	}
}

func TestExtrudeMultiHoleExactArea(t *testing.T) {
	outer := []Vec2{
		{0.0, 0.0},
		{0.045, -0.018},
		{0.095, 0.004},
		{0.125, 0.062},
		{0.128, 0.135},
		{0.112, 0.205},
		{0.072, 0.268},
		{0.0, 0.312},
		{-0.072, 0.268},
		{-0.112, 0.205},
		{-0.128, 0.135},
		{-0.125, 0.062},
		{-0.095, 0.004},
		{-0.045, -0.018},
	}
	slot := func(cx, cy, hw, hh float64) []Vec2 {
		return []Vec2{
			{cx - hw, cy - hh},
			{cx + hw, cy - hh},
			{cx + hw, cy + hh},
			{cx - hw, cy + hh},
		}
	}
	holes := [][]Vec2{
		slot(0.062, 0.095, 0.032, 0.009),
		slot(0.056, 0.155, 0.028, 0.009),
		slot(0.042, 0.212, 0.020, 0.008),
		slot(-0.062, 0.112, 0.032, 0.009),
		slot(-0.052, 0.176, 0.026, 0.009),
	}
	ringArea := func(r []Vec2) float64 {
		sum := 0.0
		for i := range r {
			a, b := r[i], r[(i+1)%len(r)]
			sum += a.X*b.Y - b.X*a.Y
		}
		return math.Abs(sum) * 0.5
	}
	wantCap := ringArea(outer)
	for _, h := range holes {
		wantCap -= ringArea(h)
	}
	md := BuildExtrudeMeshDataWithUV(outer, holes, 0.009, true)
	gotFront := 0.0
	for i := 0; i+2 < len(md.Indices); i += 3 {
		i0, i1, i2 := int(md.Indices[i]), int(md.Indices[i+1]), int(md.Indices[i+2])
		if md.Normals[i0*3+2] > 0.5 {
			ax, ay := float64(md.Positions[i0*3]), float64(md.Positions[i0*3+1])
			bx, by := float64(md.Positions[i1*3]), float64(md.Positions[i1*3+1])
			cx, cy := float64(md.Positions[i2*3]), float64(md.Positions[i2*3+1])
			gotFront += math.Abs((bx-ax)*(cy-ay)-(by-ay)*(cx-ax)) * 0.5
		}
	}
	if math.Abs(gotFront-wantCap) > 1e-4 {
		t.Fatalf("multi-hole extrude cap area mismatch: got %.6f, want %.6f (ratio %.3f)", gotFront, wantCap, gotFront/wantCap)
	}
}

func TestPatchAndDeformGeometry(t *testing.T) {
	p := BuildPatchMeshData(0.3, 0.4, 8, []Vec2{{10, -0.12}, {0.04, 0.2}, {0.015, 0}})
	if len(p.Indices) != 8*10*6 {
		t.Fatalf("unexpected patch index count: got %d, want %d", len(p.Indices), 8*10*6)
	}
	if p.MaxPos[2]-p.MinPos[2] < 0.05 {
		t.Fatalf("expected doubly-curved patch Z span > 0.05, got [%.4f, %.4f]", p.MinPos[2], p.MaxPos[2])
	}
	b := BuildBoxMeshData(0.3, 0.4, 0.01)
	bd := ApplyMeshDeform(b, [5]float64{-0.15, 0.05, 0.2, 0.02, 0.0})
	if bd.MaxPos[2]-bd.MinPos[2] <= b.MaxPos[2]-b.MinPos[2]+0.04 {
		t.Fatalf("expected deform to curve box Z span, got %.4f -> %.4f", b.MaxPos[2]-b.MinPos[2], bd.MaxPos[2]-bd.MinPos[2])
	}
	bn := ApplyMeshDeform(b, [5]float64{0, 0, 0, 0, 0.02})
	if bn.MaxPos[2]-bn.MinPos[2] <= b.MaxPos[2]-b.MinPos[2] {
		t.Fatalf("expected noise displace to expand box Z span, got %.4f -> %.4f", b.MaxPos[2]-b.MinPos[2], bn.MaxPos[2]-bn.MinPos[2])
	}
}

func TestDesktopPCMMixerPolyphonyAndClamping(t *testing.T) {
	mixer := NewPCMMixer()
	pcmA := make([]byte, 1024*4)
	pcmB := make([]byte, 1024*4)
	posSample := int16(25000)
	negSample := int16(-25000)
	for i := range 1024 {
		binary.LittleEndian.PutUint16(pcmA[i*4:i*4+2], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmA[i*4+2:i*4+4], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmB[i*4:i*4+2], uint16(posSample))
		binary.LittleEndian.PutUint16(pcmB[i*4+2:i*4+4], uint16(negSample))
	}

	sA := mixer.NewStream(pcmA)
	sB := mixer.NewStream(pcmB)
	if sA.IsPlaying() || sB.IsPlaying() {
		t.Fatal("new stream should not be playing until Play()")
	}
	sA.Play()
	sB.Play()
	if !sA.IsPlaying() || !sB.IsPlaying() {
		t.Fatal("streams should report IsPlaying() after Play()")
	}

	out := make([]int16, 1024*2)
	mixer.RenderBlock(out)
	// Left channel: 25000 + 25000 = 50000 -> clamped to 32767
	if out[0] != 32767 {
		t.Fatalf("expected left channel clamped to 32767, got %d", out[0])
	}
	// Right channel: 25000 - 25000 = 0
	if out[1] != 0 {
		t.Fatalf("expected right channel canceled to 0, got %d", out[1])
	}
	if sA.IsPlaying() || sB.IsPlaying() {
		t.Fatal("streams should stop playing once all samples are consumed")
	}

	// Pause & Close lifecycle
	sC := mixer.NewStream(pcmA)
	sC.Play()
	sC.Pause()
	if sC.IsPlaying() {
		t.Fatal("paused stream should not report IsPlaying()")
	}
	if err := sC.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	// Verify UnpackBlitRGBA
	raw := make([]byte, 2*8)
	binary.LittleEndian.PutUint64(raw[0:8], math.Float64bits(float64(0x123456)))
	binary.LittleEndian.PutUint64(raw[8:16], math.Float64bits(math.NaN()))
	dst := make([]byte, 2*4)
	UnpackBlitRGBA(raw, dst, 2)
	if dst[0] != 0x12 || dst[1] != 0x34 || dst[2] != 0x56 || dst[7] != 255 {
		t.Fatalf("unexpected UnpackBlitRGBA output: %v", dst)
	}
}

func TestLoftNormalsMatchOutwardWinding(t *testing.T) {
	// Ring going +Z -> +X -> -Z -> -X (CCW viewed from +Y, negative signed area in (x,z)) matches saddle_outline.
	// Taper top ring sharply (like saddle_pan r3 -> r4) so cap normal bugs are caught immediately.
	base := make([]Vec2, 16)
	top := make([]Vec2, 16)
	for i := range base {
		a := float64(i) * (2 * math.Pi / float64(len(base)))
		base[i] = Vec2{X: math.Sin(a) * 0.1, Y: math.Cos(a) * 0.1}
		top[i] = Vec2{X: math.Sin(a) * 0.048, Y: math.Cos(a)*0.052 - 0.01}
	}
	md := BuildLoftMeshData([][]Vec2{base, base, top}, []Vec2{{X: -0.02}, {X: 0.01}, {X: 0.013}})
	if len(md.Indices) == 0 || len(md.Indices)%3 != 0 {
		t.Fatalf("invalid loft index count: %d", len(md.Indices))
	}
	// Check every triangle's geometric winding normal agrees with each vertex's smooth normal,
	// and side-wall normals point radially outward from the Y axis.
	for i := 0; i < len(md.Indices); i += 3 {
		ia, ib, ic := int(md.Indices[i]), int(md.Indices[i+1]), int(md.Indices[i+2])
		pa := Vec3{float64(md.Positions[ia*3]), float64(md.Positions[ia*3+1]), float64(md.Positions[ia*3+2])}
		pb := Vec3{float64(md.Positions[ib*3]), float64(md.Positions[ib*3+1]), float64(md.Positions[ib*3+2])}
		pc := Vec3{float64(md.Positions[ic*3]), float64(md.Positions[ic*3+1]), float64(md.Positions[ic*3+2])}
		fn := vecCross(Vec3{pb.X - pa.X, pb.Y - pa.Y, pb.Z - pa.Z}, Vec3{pc.X - pa.X, pc.Y - pa.Y, pc.Z - pa.Z})
		fnLen := math.Sqrt(vecDot(fn, fn))
		if fnLen < 1e-9 {
			continue
		}
		fn = Vec3{fn.X / fnLen, fn.Y / fnLen, fn.Z / fnLen}
		isFlatCap := math.Abs(pa.Y-pb.Y) < 1e-6 && math.Abs(pa.Y-pc.Y) < 1e-6
		for _, iv := range []int{ia, ib, ic} {
			vn := Vec3{float64(md.Normals[iv*3]), float64(md.Normals[iv*3+1]), float64(md.Normals[iv*3+2])}
			minDot := 0.0
			if isFlatCap {
				minDot = 0.99
			}
			if d := vecDot(fn, vn); d < minDot {
				t.Fatalf("triangle %d vertex %d normal %+v disagrees with winding normal %+v (dot=%.3f < %.2f)", i/3, iv, vn, fn, d, minDot)
			}
			// Side wall vertices have |vn.Y| < 0.5; check they point radially outward.
			if math.Abs(vn.Y) < 0.5 {
				px, pz := float64(md.Positions[iv*3]), float64(md.Positions[iv*3+2])
				if rad := vn.X*px + vn.Z*pz; rad <= 0 {
					t.Fatalf("side vertex %d normal %+v points inward at (%.3f, %.3f)", iv, vn, px, pz)
				}
			}
		}
	}
}

func TestAllMeshBuildersNormalParity(t *testing.T) {
	// Circle ring going +Z -> +X -> -Z -> -X (CCW viewed from +Y) for loft.
	ccwXZ := make([]Vec2, 16)
	ccwXY := make([]Vec2, 16)
	for i := range 16 {
		a := float64(i) * (2 * math.Pi / 16.0)
		ccwXZ[i] = Vec2{X: math.Sin(a) * 0.12, Y: math.Cos(a) * 0.12}
		ccwXY[i] = Vec2{X: math.Cos(a) * 0.05, Y: math.Sin(a) * 0.05}
	}
	surfaceRows := make([][]Vec2, 4)
	for r := range 4 {
		row := make([]Vec2, 0, 8)
		for c := range 4 {
			x := float64(c-1) * 0.1
			y := float64(r-1) * 0.1
			z := 0.02 * math.Sin(float64(c))
			row = append(row, Vec2{X: x, Y: y}, Vec2{X: z, Y: 0})
		}
		surfaceRows[r] = row
	}
	cases := []struct {
		name string
		md   MeshData3D
	}{
		{"box", BuildBoxMeshData(0.3, 0.2, 0.4)},
		{"bevel", BuildBevelMeshData(0.3, 0.2, 0.4, 0.02)},
		{"lathe", BuildLatheMeshData([]Vec2{{0.0, 0.0}, {0.1, 0.0}, {0.12, 0.15}, {0.08, 0.3}, {0.0, 0.3}}, 16)},
		{"extrude_meters", BuildExtrudeMeshDataWithUV(ccwXY, nil, 0.04, false)},
		{"extrude_norm", BuildExtrudeMeshDataWithUV(ccwXY, nil, 0.04, true)},
		{"sweep", BuildSweepMeshData([]Vec2{{0, 0}, {0, 0.02}, {0.1, 0.2}, {0.05, 0.02}, {0.0, 0.4}, {0.1, 0.02}}, 12)},
		{"sweep_profile", BuildSweepProfileMeshData(ccwXY, [][]Vec2{{{0, 0}, {0, 1}, {0.04, 0.25}, {0.02, 0.8}, {0, 0.5}, {0, 0.5}}})},
		{"loft", BuildLoftMeshData([][]Vec2{ccwXZ, ccwXZ}, []Vec2{{X: -0.05}, {X: 0.05}})},
		{"patch", BuildPatchMeshData(0.3, 0.4, 8, []Vec2{{8, -0.08}, {0.04, 0.1}, {0.01, 0}})},
		{"surface", BuildSurfaceMeshData(surfaceRows)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.md.Indices) == 0 || len(tc.md.Indices)%3 != 0 {
				t.Fatalf("invalid index count: %d", len(tc.md.Indices))
			}
			bad := 0
			minDot := 1.0
			for i := 0; i < len(tc.md.Indices); i += 3 {
				ia, ib, ic := int(tc.md.Indices[i]), int(tc.md.Indices[i+1]), int(tc.md.Indices[i+2])
				pa := Vec3{float64(tc.md.Positions[ia*3]), float64(tc.md.Positions[ia*3+1]), float64(tc.md.Positions[ia*3+2])}
				pb := Vec3{float64(tc.md.Positions[ib*3]), float64(tc.md.Positions[ib*3+1]), float64(tc.md.Positions[ib*3+2])}
				pc := Vec3{float64(tc.md.Positions[ic*3]), float64(tc.md.Positions[ic*3+1]), float64(tc.md.Positions[ic*3+2])}
				fn := vecCross(Vec3{pb.X - pa.X, pb.Y - pa.Y, pb.Z - pa.Z}, Vec3{pc.X - pa.X, pc.Y - pa.Y, pc.Z - pa.Z})
				fl := math.Sqrt(vecDot(fn, fn))
				if fl < 1e-10 {
					continue
				}
				fn = Vec3{fn.X / fl, fn.Y / fl, fn.Z / fl}
				for _, iv := range []int{ia, ib, ic} {
					vn := Vec3{float64(tc.md.Normals[iv*3]), float64(tc.md.Normals[iv*3+1]), float64(tc.md.Normals[iv*3+2])}
					d := vecDot(fn, vn)
					if d < minDot {
						minDot = d
					}
					if d < -0.01 {
						bad++
					}
				}
			}
			if bad > 0 {
				t.Errorf("%s: %d triangle/vertex normals disagree with winding (minDot=%.3f)", tc.name, bad, minDot)
			}
		})
	}
}

func TestCylinderCapPlanarUVs(t *testing.T) {
	verts := BuildUnitCylinderVerts(16)
	if len(verts) == 0 || len(verts)%24 != 0 {
		t.Fatalf("unexpected cylinder vertex float count: %d", len(verts))
	}
	foundTopCenter := false
	foundBotRim := false
	for i := 0; i < len(verts); i += 8 {
		px, py, pz := verts[i], verts[i+1], verts[i+2]
		nx, ny, nz := verts[i+3], verts[i+4], verts[i+5]
		u, v := verts[i+6], verts[i+7]
		if math.Abs(float64(ny)) > 0.5 {
			wantU := float32(px*0.5 + 0.5)
			wantV := float32(pz*0.5 + 0.5)
			if math.Abs(float64(u-wantU)) > 1e-4 || math.Abs(float64(v-wantV)) > 1e-4 {
				t.Fatalf("cap vertex (%.2f,%.2f,%.2f) n=(%.1f,%.1f,%.1f) has non-planar UV (%.3f,%.3f), want (%.3f,%.3f)", px, py, pz, nx, ny, nz, u, v, wantU, wantV)
			}
			if ny > 0 && math.Abs(float64(px)) < 1e-4 && math.Abs(float64(pz)) < 1e-4 {
				foundTopCenter = true
			}
			if ny < 0 && math.Abs(float64(px*px+pz*pz)-1.0) < 1e-3 {
				foundBotRim = true
			}
		}
	}
	if !foundTopCenter || !foundBotRim {
		t.Fatalf("missing cap vertices: topCenter=%v botRim=%v", foundTopCenter, foundBotRim)
	}
	// Verify cap triangle winding matches cap normal (+Y top, -Y bottom).
	for i := 0; i < len(verts); i += 24 {
		ny := verts[i+4]
		if math.Abs(float64(ny)) < 0.5 {
			continue
		}
		p0 := Vec3{float64(verts[i]), float64(verts[i+1]), float64(verts[i+2])}
		p1 := Vec3{float64(verts[i+8]), float64(verts[i+9]), float64(verts[i+10])}
		p2 := Vec3{float64(verts[i+16]), float64(verts[i+17]), float64(verts[i+18])}
		fn := vecCross(Vec3{p1.X - p0.X, p1.Y - p0.Y, p1.Z - p0.Z}, Vec3{p2.X - p0.X, p2.Y - p0.Y, p2.Z - p0.Z})
		if fn.Y*float64(ny) <= 0 {
			t.Fatalf("cylinder cap triangle winding flips normal: ny=%.1f fn.Y=%.4f", ny, fn.Y)
		}
	}
}
