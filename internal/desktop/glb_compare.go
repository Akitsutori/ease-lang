package desktop

import (
	"fmt"
	"math"
)

// GLBCompareBudget sets optional maximum deviation ratios (0 = unchecked).
type GLBCompareBudget struct {
	MaxHausdorffRatio float64
	MaxBBoxDeltaRatio float64
	MaxAreaDeltaRatio float64
	MaxVolDeltaRatio  float64
}

// GLBCompareReport summarizes geometric fidelity between a reference (hero) GLB
// and a candidate (e.g. game-LOD or packed) GLB without requiring GPU rendering.
type GLBCompareReport struct {
	OK             bool     `json:"ok"`
	RefTris        int      `json:"ref_tris"`
	CandTris       int      `json:"cand_tris"`
	TriRatio       float64  `json:"tri_ratio"`
	RefMaterials   int      `json:"ref_materials"`
	CandMaterials  int      `json:"cand_materials"`
	RefImages      int      `json:"ref_images"`
	CandImages     int      `json:"cand_images"`
	RefDiag        float64  `json:"ref_diag"`
	BBoxDelta      float64  `json:"bbox_delta"`
	BBoxDeltaRatio float64  `json:"bbox_delta_ratio"`
	RefArea        float64  `json:"ref_area"`
	CandArea       float64  `json:"cand_area"`
	AreaDeltaRatio float64  `json:"area_delta_ratio"`
	RefVolume      float64  `json:"ref_volume"`
	CandVolume     float64  `json:"cand_volume"`
	VolDeltaRatio  float64  `json:"vol_delta_ratio"`
	RefToCandMax   float64  `json:"ref_to_cand_max"`
	CandToRefMax   float64  `json:"cand_to_ref_max"`
	HausdorffDist  float64  `json:"hausdorff_dist"`
	HausdorffRatio float64  `json:"hausdorff_ratio"`
	RMSDist        float64  `json:"rms_dist"`
	RMSRatio       float64  `json:"rms_ratio"`
	SampleCount    int      `json:"sample_count"`
	Errors         []string `json:"errors,omitempty"`
}

type cmpTri struct {
	a, b, c Vec3
	mn, mx  Vec3
}

type cmpMesh struct {
	tris      []cmpTri
	minPos    [3]float64
	maxPos    [3]float64
	area      float64
	volume    float64
	materials int
	images    int
}

type triBVHNode struct {
	mn, mx      Vec3
	left, right int
	start, end  int
}

type triBVH struct {
	tris  []cmpTri
	order []int
	nodes []triBVHNode
}

func vecMin(a, b Vec3) Vec3 {
	return Vec3{math.Min(a.X, b.X), math.Min(a.Y, b.Y), math.Min(a.Z, b.Z)}
}

func vecMax(a, b Vec3) Vec3 {
	return Vec3{math.Max(a.X, b.X), math.Max(a.Y, b.Y), math.Max(a.Z, b.Z)}
}

func vecSub(a, b Vec3) Vec3 {
	return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z}
}

func vecAdd3(a, b Vec3) Vec3 {
	return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z}
}

func vecScale3(a Vec3, s float64) Vec3 {
	return Vec3{a.X * s, a.Y * s, a.Z * s}
}

func extractCmpMesh(data []byte) (cmpMesh, error) {
	doc, bin, err := parseGLBChunks(data)
	if err != nil {
		return cmpMesh{}, err
	}
	cm := cmpMesh{
		minPos:    [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)},
		maxPos:    [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
		materials: len(doc.Materials),
		images:    len(doc.Images),
	}
	worlds := glbNodeWorldMatrices(doc)
	for ni, node := range doc.Nodes {
		if node.Mesh == nil || *node.Mesh < 0 || *node.Mesh >= len(doc.Meshes) {
			continue
		}
		for _, prim := range doc.Meshes[*node.Mesh].Primitives {
			if err := appendCmpPrimitive(&cm, doc, bin, prim, worlds[ni]); err != nil {
				return cmpMesh{}, err
			}
		}
	}
	if len(cm.tris) == 0 {
		cm.minPos = [3]float64{0, 0, 0}
		cm.maxPos = [3]float64{0, 0, 0}
	}
	return cm, nil
}

func appendCmpPrimitive(cm *cmpMesh, doc glbDoc, bin []byte, prim glbPrimitive, wm mat4d) error {
	if prim.Mode != nil && *prim.Mode != 4 {
		return nil
	}
	posAcc, ok := prim.Attributes["POSITION"]
	if !ok {
		return nil
	}
	pos, err := readAccessorVec3(doc, bin, posAcc)
	if err != nil {
		return err
	}
	indices, err := readGLBIndices(doc, bin, prim, len(pos))
	if err != nil {
		return err
	}
	wp := make([]Vec3, len(pos))
	for i, p := range pos {
		tp := mat4TransformPoint(wm, p)
		v := Vec3{float64(tp[0]), float64(tp[1]), float64(tp[2])}
		wp[i] = v
		cm.minPos[0], cm.maxPos[0] = math.Min(cm.minPos[0], v.X), math.Max(cm.maxPos[0], v.X)
		cm.minPos[1], cm.maxPos[1] = math.Min(cm.minPos[1], v.Y), math.Max(cm.maxPos[1], v.Y)
		cm.minPos[2], cm.maxPos[2] = math.Min(cm.minPos[2], v.Z), math.Max(cm.maxPos[2], v.Z)
	}
	for i := 0; i+2 < len(indices); i += 3 {
		ia, ib, ic := int(indices[i]), int(indices[i+1]), int(indices[i+2])
		if ia >= len(wp) || ib >= len(wp) || ic >= len(wp) {
			continue
		}
		a, b, c := wp[ia], wp[ib], wp[ic]
		cr := vecCross(vecSub(b, a), vecSub(c, a))
		cm.area += 0.5 * math.Sqrt(vecDot(cr, cr))
		cm.volume += vecDot(a, vecCross(b, c)) / 6.0
		cm.tris = append(cm.tris, cmpTri{
			a: a, b: b, c: c,
			mn: vecMin(vecMin(a, b), c),
			mx: vecMax(vecMax(a, b), c),
		})
	}
	return nil
}

func buildTriBVH(tris []cmpTri) *triBVH {
	b := &triBVH{
		tris:  tris,
		order: make([]int, len(tris)),
	}
	for i := range tris {
		b.order[i] = i
	}
	if len(tris) > 0 {
		b.buildNode(0, len(tris))
	}
	return b
}

func (b *triBVH) nodeBounds(start, end int) (Vec3, Vec3) {
	first := b.tris[b.order[start]]
	mn, mx := first.mn, first.mx
	for i := start + 1; i < end; i++ {
		t := b.tris[b.order[i]]
		mn = vecMin(mn, t.mn)
		mx = vecMax(mx, t.mx)
	}
	return mn, mx
}

func (b *triBVH) axisCoord(v Vec3, axis int) float64 {
	if axis == 0 {
		return v.X
	}
	if axis == 1 {
		return v.Y
	}
	return v.Z
}

func (b *triBVH) buildNode(start, end int) int {
	mn, mx := b.nodeBounds(start, end)
	idx := len(b.nodes)
	b.nodes = append(b.nodes, triBVHNode{mn: mn, mx: mx, left: -1, right: -1, start: start, end: end})
	if end-start <= 8 {
		return idx
	}
	dx, dy, dz := mx.X-mn.X, mx.Y-mn.Y, mx.Z-mn.Z
	axis := 0
	if dy >= dx && dy >= dz {
		axis = 1
	} else if dz >= dx && dz >= dy {
		axis = 2
	}
	midVal := 0.5 * (b.axisCoord(mn, axis) + b.axisCoord(mx, axis))
	split := start
	for i := start; i < end; i++ {
		t := b.tris[b.order[i]]
		cent := (b.axisCoord(t.a, axis) + b.axisCoord(t.b, axis) + b.axisCoord(t.c, axis)) / 3.0
		if cent < midVal {
			b.order[i], b.order[split] = b.order[split], b.order[i]
			split++
		}
	}
	if split == start || split == end {
		split = (start + end) / 2
	}
	left := b.buildNode(start, split)
	right := b.buildNode(split, end)
	b.nodes[idx].left = left
	b.nodes[idx].right = right
	return idx
}

func aabbDistSq(p, mn, mx Vec3) float64 {
	var d float64
	if p.X < mn.X {
		t := mn.X - p.X
		d += t * t
	} else if p.X > mx.X {
		t := p.X - mx.X
		d += t * t
	}
	if p.Y < mn.Y {
		t := mn.Y - p.Y
		d += t * t
	} else if p.Y > mx.Y {
		t := p.Y - mx.Y
		d += t * t
	}
	if p.Z < mn.Z {
		t := mn.Z - p.Z
		d += t * t
	} else if p.Z > mx.Z {
		t := p.Z - mx.Z
		d += t * t
	}
	return d
}

// pointTriDistSq computes the exact squared Euclidean distance from p to triangle (a, b, c).
func pointTriDistSq(p, a, b, c Vec3) float64 {
	ab := vecSub(b, a)
	ac := vecSub(c, a)
	ap := vecSub(p, a)
	d1 := vecDot(ab, ap)
	d2 := vecDot(ac, ap)
	if d1 <= 0 && d2 <= 0 {
		return vecDot(ap, ap)
	}
	bp := vecSub(p, b)
	d3 := vecDot(ab, bp)
	d4 := vecDot(ac, bp)
	if d3 >= 0 && d4 <= d3 {
		return vecDot(bp, bp)
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		diff := vecSub(p, vecAdd3(a, vecScale3(ab, v)))
		return vecDot(diff, diff)
	}
	cp := vecSub(p, c)
	d5 := vecDot(ab, cp)
	d6 := vecDot(ac, cp)
	if d6 >= 0 && d5 <= d6 {
		return vecDot(cp, cp)
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		diff := vecSub(p, vecAdd3(a, vecScale3(ac, w)))
		return vecDot(diff, diff)
	}
	va := d3*d6 - d5*d4
	if va <= 0 && (d4-d3) >= 0 && (d5-d6) >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		diff := vecSub(p, vecAdd3(b, vecScale3(vecSub(c, b), w)))
		return vecDot(diff, diff)
	}
	denom := 1.0 / (va + vb + vc)
	v := vb * denom
	w := vc * denom
	closest := vecAdd3(a, vecAdd3(vecScale3(ab, v), vecScale3(ac, w)))
	diff := vecSub(p, closest)
	return vecDot(diff, diff)
}

func (b *triBVH) nearestDist(p Vec3) float64 {
	if len(b.nodes) == 0 {
		return math.Inf(1)
	}
	best := math.Inf(1)
	stack := make([]int, 0, 64)
	stack = append(stack, 0)
	for len(stack) > 0 {
		nIdx := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n := b.nodes[nIdx]
		if aabbDistSq(p, n.mn, n.mx) >= best {
			continue
		}
		if n.left < 0 {
			for i := n.start; i < n.end; i++ {
				t := b.tris[b.order[i]]
				if d := pointTriDistSq(p, t.a, t.b, t.c); d < best {
					best = d
				}
			}
			continue
		}
		dl := aabbDistSq(p, b.nodes[n.left].mn, b.nodes[n.left].mx)
		dr := aabbDistSq(p, b.nodes[n.right].mn, b.nodes[n.right].mx)
		if dl < dr {
			if dr < best {
				stack = append(stack, n.right)
			}
			if dl < best {
				stack = append(stack, n.left)
			}
		} else {
			if dl < best {
				stack = append(stack, n.left)
			}
			if dr < best {
				stack = append(stack, n.right)
			}
		}
	}
	return math.Sqrt(best)
}

func sampleMeshPoints(tris []cmpTri, maxSamples int) []Vec3 {
	if len(tris) == 0 || maxSamples <= 0 {
		return nil
	}
	// Each triangle yields 4 deterministic points (vertices + centroid) or edge midpoints for small meshes.
	rawCount := len(tris) * 4
	if rawCount <= maxSamples {
		pts := make([]Vec3, 0, len(tris)*7)
		for _, t := range tris {
			pts = append(pts, t.a, t.b, t.c,
				vecScale3(vecAdd3(vecAdd3(t.a, t.b), t.c), 1.0/3.0),
				vecScale3(vecAdd3(t.a, t.b), 0.5),
				vecScale3(vecAdd3(t.b, t.c), 0.5),
				vecScale3(vecAdd3(t.c, t.a), 0.5),
			)
		}
		return pts
	}
	stride := float64(len(tris)) / float64(maxSamples)
	pts := make([]Vec3, 0, maxSamples)
	for i := range maxSamples {
		t := tris[int(float64(i)*stride)]
		pts = append(pts, vecScale3(vecAdd3(vecAdd3(t.a, t.b), t.c), 1.0/3.0))
	}
	return pts
}

func directionalSurfaceError(pts []Vec3, bvh *triBVH) (maxD, sumSq float64) {
	for _, p := range pts {
		d := bvh.nearestDist(p)
		if d > maxD {
			maxD = d
		}
		sumSq += d * d
	}
	return maxD, sumSq
}

func applyCompareBudget(rep *GLBCompareReport, b GLBCompareBudget) {
	if b.MaxHausdorffRatio > 0 && rep.HausdorffRatio > b.MaxHausdorffRatio {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare max-hausdorff-ratio exceeded: %.5f > %.5f", rep.HausdorffRatio, b.MaxHausdorffRatio))
	}
	if b.MaxBBoxDeltaRatio > 0 && rep.BBoxDeltaRatio > b.MaxBBoxDeltaRatio {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare max-bbox-ratio exceeded: %.5f > %.5f", rep.BBoxDeltaRatio, b.MaxBBoxDeltaRatio))
	}
	if b.MaxAreaDeltaRatio > 0 && rep.AreaDeltaRatio > b.MaxAreaDeltaRatio {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare max-area-ratio exceeded: %.5f > %.5f", rep.AreaDeltaRatio, b.MaxAreaDeltaRatio))
	}
	if b.MaxVolDeltaRatio > 0 && rep.VolDeltaRatio > b.MaxVolDeltaRatio {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare max-volume-ratio exceeded: %.5f > %.5f", rep.VolDeltaRatio, b.MaxVolDeltaRatio))
	}
	rep.OK = len(rep.Errors) == 0
}

// CompareGLB measures bidirectional geometric fidelity (bounds, area, signed volume,
// sampled Hausdorff & RMS point-to-triangle distance) between refData and candData.
func CompareGLB(refData, candData []byte, budget GLBCompareBudget) (GLBCompareReport, error) {
	ref, err := extractCmpMesh(refData)
	if err != nil {
		return GLBCompareReport{}, fmt.Errorf("reference glb: %w", err)
	}
	cand, err := extractCmpMesh(candData)
	if err != nil {
		return GLBCompareReport{}, fmt.Errorf("candidate glb: %w", err)
	}
	dx := ref.maxPos[0] - ref.minPos[0]
	dy := ref.maxPos[1] - ref.minPos[1]
	dz := ref.maxPos[2] - ref.minPos[2]
	diag := math.Sqrt(dx*dx + dy*dy + dz*dz)
	safeDiag := math.Max(1e-9, diag)

	var bboxDelta float64
	for k := range 3 {
		bboxDelta = math.Max(bboxDelta, math.Abs(cand.minPos[k]-ref.minPos[k]))
		bboxDelta = math.Max(bboxDelta, math.Abs(cand.maxPos[k]-ref.maxPos[k]))
	}
	var areaDeltaRatio, volDeltaRatio float64
	if ref.area > 1e-9 {
		areaDeltaRatio = math.Abs(cand.area-ref.area) / ref.area
	}
	if math.Abs(ref.volume) > 1e-9 {
		volDeltaRatio = math.Abs(cand.volume-ref.volume) / math.Abs(ref.volume)
	}
	var triRatio float64
	if len(ref.tris) > 0 {
		triRatio = float64(len(cand.tris)) / float64(len(ref.tris))
	}

	const maxSamplesPerDir = 6000
	refPts := sampleMeshPoints(ref.tris, maxSamplesPerDir)
	candPts := sampleMeshPoints(cand.tris, maxSamplesPerDir)
	r2cMax, r2cSq := directionalSurfaceError(refPts, buildTriBVH(cand.tris))
	c2rMax, c2rSq := directionalSurfaceError(candPts, buildTriBVH(ref.tris))
	hDist := math.Max(r2cMax, c2rMax)
	nSamples := len(refPts) + len(candPts)
	var rms float64
	if nSamples > 0 {
		rms = math.Sqrt((r2cSq + c2rSq) / float64(nSamples))
	}

	rep := GLBCompareReport{
		OK:             true,
		RefTris:        len(ref.tris),
		CandTris:       len(cand.tris),
		TriRatio:       triRatio,
		RefMaterials:   ref.materials,
		CandMaterials:  cand.materials,
		RefImages:      ref.images,
		CandImages:     cand.images,
		RefDiag:        diag,
		BBoxDelta:      bboxDelta,
		BBoxDeltaRatio: bboxDelta / safeDiag,
		RefArea:        ref.area,
		CandArea:       cand.area,
		AreaDeltaRatio: areaDeltaRatio,
		RefVolume:      ref.volume,
		CandVolume:     cand.volume,
		VolDeltaRatio:  volDeltaRatio,
		RefToCandMax:   r2cMax,
		CandToRefMax:   c2rMax,
		HausdorffDist:  hDist,
		HausdorffRatio: hDist / safeDiag,
		RMSDist:        rms,
		RMSRatio:       rms / safeDiag,
		SampleCount:    nSamples,
	}
	applyCompareBudget(&rep, budget)
	return rep, nil
}
