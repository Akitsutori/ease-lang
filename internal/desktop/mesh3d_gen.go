package desktop

import (
	"math"
	"sort"
)

// MeshData3D holds indexed right-handed triangle geometry (CCW outward) shared by GLTF export and live 3D renderers.
type MeshData3D struct {
	Positions []float32
	Normals   []float32
	UVs       []float32
	Indices   []uint32
	MinPos    [3]float64
	MaxPos    [3]float64
}

func appendMeshVert(m *MeshData3D, p, n [3]float32, uv [2]float32) uint32 {
	idx := uint32(len(m.Positions) / 3)
	m.Positions = append(m.Positions, p[0], p[1], p[2])
	m.Normals = append(m.Normals, n[0], n[1], n[2])
	m.UVs = append(m.UVs, uv[0], uv[1])
	return idx
}

func computeMeshBounds3D(pos []float32) ([3]float64, [3]float64) {
	if len(pos) < 3 {
		return [3]float64{}, [3]float64{}
	}
	mn := [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}
	mx := mn
	for i := 3; i+2 < len(pos); i += 3 {
		for k := range 3 {
			v := float64(pos[i+k])
			if v < mn[k] {
				mn[k] = v
			}
			if v > mx[k] {
				mx[k] = v
			}
		}
	}
	return mn, mx
}

// InterleavedPNU expands an indexed MeshData3D into non-indexed [px,py,pz,nx,ny,nz,u,v] vertices for OpenGL.
func InterleavedPNU(m MeshData3D) []float32 {
	out := make([]float32, 0, len(m.Indices)*8)
	for _, idx := range m.Indices {
		p := int(idx) * 3
		t := int(idx) * 2
		out = append(out,
			m.Positions[p], m.Positions[p+1], m.Positions[p+2],
			m.Normals[p], m.Normals[p+1], m.Normals[p+2],
			m.UVs[t], m.UVs[t+1],
		)
	}
	return out
}

func addOrientedTri(m *MeshData3D, pts [3][3]float32, uvs [3][2]float32, n [3]float32) {
	p0, p1, p2 := pts[0], pts[1], pts[2]
	uv0, uv1, uv2 := uvs[0], uvs[1], uvs[2]
	e1 := [3]float32{p1[0] - p0[0], p1[1] - p0[1], p1[2] - p0[2]}
	e2 := [3]float32{p2[0] - p0[0], p2[1] - p0[1], p2[2] - p0[2]}
	cx := e1[1]*e2[2] - e1[2]*e2[1]
	cy := e1[2]*e2[0] - e1[0]*e2[2]
	cz := e1[0]*e2[1] - e1[1]*e2[0]
	if cx*n[0]+cy*n[1]+cz*n[2] < 0 {
		p1, p2 = p2, p1
		uv1, uv2 = uv2, uv1
	}
	i0 := appendMeshVert(m, p0, n, uv0)
	i1 := appendMeshVert(m, p1, n, uv1)
	i2 := appendMeshVert(m, p2, n, uv2)
	m.Indices = append(m.Indices, i0, i1, i2)
}

func addOrientedQuad(m *MeshData3D, pts [4][3]float32, n [3]float32) {
	addOrientedTri(m, [3][3]float32{pts[0], pts[1], pts[2]}, [3][2]float32{{0, 0}, {1, 0}, {1, 1}}, n)
	addOrientedTri(m, [3][3]float32{pts[0], pts[2], pts[3]}, [3][2]float32{{0, 0}, {1, 1}, {0, 1}}, n)
}

func addOrientedQuadUV(m *MeshData3D, pts [4][3]float32, uvs [4][2]float32, n [3]float32) {
	addOrientedTri(m, [3][3]float32{pts[0], pts[1], pts[2]}, [3][2]float32{uvs[0], uvs[1], uvs[2]}, n)
	addOrientedTri(m, [3][3]float32{pts[0], pts[2], pts[3]}, [3][2]float32{uvs[0], uvs[2], uvs[3]}, n)
}

func normalizeVec3F32(x, y, z float64) [3]float32 {
	l := math.Sqrt(x*x + y*y + z*z)
	if l <= 1e-12 {
		return [3]float32{0, 1, 0}
	}
	return [3]float32{float32(x / l), float32(y / l), float32(z / l)}
}

// BuildBoxMeshData constructs an axis-aligned closed box centered at origin.
func BuildBoxMeshData(w, h, d float64) MeshData3D {
	w = math.Max(0.001, w)
	h = math.Max(0.001, h)
	d = math.Max(0.001, d)
	hx, hy, hz := float32(w*0.5), float32(h*0.5), float32(d*0.5)
	var m MeshData3D
	addOrientedQuad(&m, [4][3]float32{{-hx, -hy, hz}, {hx, -hy, hz}, {hx, hy, hz}, {-hx, hy, hz}}, [3]float32{0, 0, 1})
	addOrientedQuad(&m, [4][3]float32{{hx, -hy, -hz}, {-hx, -hy, -hz}, {-hx, hy, -hz}, {hx, hy, -hz}}, [3]float32{0, 0, -1})
	addOrientedQuad(&m, [4][3]float32{{hx, -hy, hz}, {hx, -hy, -hz}, {hx, hy, -hz}, {hx, hy, hz}}, [3]float32{1, 0, 0})
	addOrientedQuad(&m, [4][3]float32{{-hx, -hy, -hz}, {-hx, -hy, hz}, {-hx, hy, hz}, {-hx, hy, -hz}}, [3]float32{-1, 0, 0})
	addOrientedQuad(&m, [4][3]float32{{-hx, hy, hz}, {hx, hy, hz}, {hx, hy, -hz}, {-hx, hy, -hz}}, [3]float32{0, 1, 0})
	addOrientedQuad(&m, [4][3]float32{{-hx, -hy, -hz}, {hx, -hy, -hz}, {hx, -hy, hz}, {-hx, -hy, hz}}, [3]float32{0, -1, 0})
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

// BuildBevelMeshData constructs a closed box with chamfered/beveled edges of width radius.
func BuildBevelMeshData(w, h, d, radius float64) MeshData3D {
	w = math.Max(0.001, w)
	h = math.Max(0.001, h)
	d = math.Max(0.001, d)
	if radius <= 1e-6 {
		return BuildBoxMeshData(w, h, d)
	}
	minDim := math.Min(w, math.Min(h, d))
	r := math.Min(radius, 0.499*minDim)
	hx, hy, hz := float32(w*0.5), float32(h*0.5), float32(d*0.5)
	ix, iy, iz := float32(w*0.5-r), float32(h*0.5-r), float32(d*0.5-r)
	sw, sh, sd := float32(w-2*r), float32(h-2*r), float32(d-2*r)
	sc := float32(r * math.Sqrt2)

	var m MeshData3D
	// 6 main faces (meter-proportional UVs)
	uvFront := [4][2]float32{{0, 0}, {sw, 0}, {sw, sh}, {0, sh}}
	uvSide := [4][2]float32{{0, 0}, {sd, 0}, {sd, sh}, {0, sh}}
	uvTop := [4][2]float32{{0, 0}, {sw, 0}, {sw, sd}, {0, sd}}
	addOrientedQuadUV(&m, [4][3]float32{{-ix, -iy, hz}, {ix, -iy, hz}, {ix, iy, hz}, {-ix, iy, hz}}, uvFront, [3]float32{0, 0, 1})
	addOrientedQuadUV(&m, [4][3]float32{{ix, -iy, -hz}, {-ix, -iy, -hz}, {-ix, iy, -hz}, {ix, iy, -hz}}, uvFront, [3]float32{0, 0, -1})
	addOrientedQuadUV(&m, [4][3]float32{{hx, -iy, iz}, {hx, -iy, -iz}, {hx, iy, -iz}, {hx, iy, iz}}, uvSide, [3]float32{1, 0, 0})
	addOrientedQuadUV(&m, [4][3]float32{{-hx, -iy, -iz}, {-hx, -iy, iz}, {-hx, iy, iz}, {-hx, iy, -iz}}, uvSide, [3]float32{-1, 0, 0})
	addOrientedQuadUV(&m, [4][3]float32{{-ix, hy, iz}, {ix, hy, iz}, {ix, hy, -iz}, {-ix, hy, -iz}}, uvTop, [3]float32{0, 1, 0})
	addOrientedQuadUV(&m, [4][3]float32{{-ix, -hy, -iz}, {ix, -hy, -iz}, {ix, -hy, iz}, {-ix, -hy, iz}}, uvTop, [3]float32{0, -1, 0})

	// 12 edge chamfers (meter-proportional UVs)
	uvChZ := [4][2]float32{{0, 0}, {sd, 0}, {sd, sc}, {0, sc}}
	uvChY := [4][2]float32{{0, 0}, {sh, 0}, {sh, sc}, {0, sc}}
	uvChX := [4][2]float32{{0, 0}, {sw, 0}, {sw, sc}, {0, sc}}
	for _, sx := range []float32{-1, 1} {
		for _, sy := range []float32{-1, 1} {
			n := normalizeVec3F32(float64(sx), float64(sy), 0)
			addOrientedQuadUV(&m, [4][3]float32{{sx * hx, sy * iy, -iz}, {sx * hx, sy * iy, iz}, {sx * ix, sy * hy, iz}, {sx * ix, sy * hy, -iz}}, uvChZ, n)
		}
		for _, sz := range []float32{-1, 1} {
			n := normalizeVec3F32(float64(sx), 0, float64(sz))
			addOrientedQuadUV(&m, [4][3]float32{{sx * hx, -iy, sz * iz}, {sx * hx, iy, sz * iz}, {sx * ix, iy, sz * hz}, {sx * ix, -iy, sz * hz}}, uvChY, n)
		}
	}
	for _, sy := range []float32{-1, 1} {
		for _, sz := range []float32{-1, 1} {
			n := normalizeVec3F32(0, float64(sy), float64(sz))
			addOrientedQuadUV(&m, [4][3]float32{{-ix, sy * hy, sz * iz}, {ix, sy * hy, sz * iz}, {ix, sy * iy, sz * hz}, {-ix, sy * iy, sz * hz}}, uvChX, n)
		}
	}

	// 8 corner triangles
	for _, sx := range []float32{-1, 1} {
		for _, sy := range []float32{-1, 1} {
			for _, sz := range []float32{-1, 1} {
				n := normalizeVec3F32(float64(sx), float64(sy), float64(sz))
				addOrientedTri(&m,
					[3][3]float32{{sx * hx, sy * iy, sz * iz}, {sx * ix, sy * hy, sz * iz}, {sx * ix, sy * iy, sz * hz}},
					[3][2]float32{{0, 0}, {sc, 0}, {0.5 * sc, sc}}, n,
				)
			}
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

func prepareLatheProfile(profile []Vec2) ([]Vec2, []float64, [][2]float64) {
	pts := make([]Vec2, len(profile))
	copy(pts, profile)
	if pts[0].Y > pts[len(pts)-1].Y {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	for i := range pts {
		if pts[i].X < 0 {
			pts[i].X = 0
		}
	}
	arc := make([]float64, len(pts))
	for i := 1; i < len(pts); i++ {
		dr := pts[i].X - pts[i-1].X
		dy := pts[i].Y - pts[i-1].Y
		arc[i] = arc[i-1] + math.Sqrt(dr*dr+dy*dy)
	}
	totalArc := arc[len(arc)-1]
	vCoords := make([]float64, len(pts))
	for i := range pts {
		if totalArc > 1e-9 {
			vCoords[i] = arc[i] / totalArc
		} else {
			vCoords[i] = float64(i) / float64(len(pts)-1)
		}
	}
	norms := make([][2]float64, len(pts))
	for i := range pts {
		var nr, ny float64
		if i > 0 {
			dr := pts[i].X - pts[i-1].X
			dy := pts[i].Y - pts[i-1].Y
			l := math.Sqrt(dr*dr + dy*dy)
			if l > 1e-9 {
				nr += dy / l
				ny += -dr / l
			}
		}
		if i+1 < len(pts) {
			dr := pts[i+1].X - pts[i].X
			dy := pts[i+1].Y - pts[i].Y
			l := math.Sqrt(dr*dr + dy*dy)
			if l > 1e-9 {
				nr += dy / l
				ny += -dr / l
			}
		}
		l := math.Sqrt(nr*nr + ny*ny)
		if l > 1e-9 {
			norms[i] = [2]float64{nr / l, ny / l}
		} else if i == 0 {
			norms[i] = [2]float64{0, -1}
		} else {
			norms[i] = [2]float64{0, 1}
		}
	}
	if pts[0].X <= 1e-6 {
		norms[0] = [2]float64{0, -1}
	}
	if pts[len(pts)-1].X <= 1e-6 {
		norms[len(pts)-1] = [2]float64{0, 1}
	}
	return pts, vCoords, norms
}

// BuildLatheMeshData revolves a 2D profile (x=radius >= 0, y=height) around +Y (CCW outward).
func BuildLatheMeshData(profile []Vec2, segments int) MeshData3D {
	if len(profile) < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	if segments <= 0 {
		segments = 24
	}
	if segments < 3 {
		segments = 3
	}
	if segments > 128 {
		segments = 128
	}
	pts, vCoords, norms := prepareLatheProfile(profile)
	var m MeshData3D
	cols := segments + 1
	for i, pt := range pts {
		nr, ny := norms[i][0], norms[i][1]
		for j := range cols {
			u := float64(j) / float64(segments)
			th := u * 2.0 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			px := float32(pt.X * ct)
			py := float32(pt.Y)
			pz := float32(-pt.X * st)
			var nx, nny, nz float32
			if pt.X <= 1e-6 {
				nx, nny, nz = 0, float32(ny), 0
			} else {
				n := normalizeVec3F32(nr*ct, ny, -nr*st)
				nx, nny, nz = n[0], n[1], n[2]
			}
			appendMeshVert(&m, [3]float32{px, py, pz}, [3]float32{nx, nny, nz}, [2]float32{float32(u), float32(vCoords[i])})
		}
	}
	stride := uint32(cols)
	for i := range uint32(len(pts) - 1) {
		for j := range uint32(segments) {
			a := i*stride + j
			b := a + 1
			c := (i+1)*stride + j
			d := c + 1
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}
	addLatheCap := func(pt Vec2, ny float32) {
		if pt.X <= 1e-6 {
			return
		}
		center := appendMeshVert(&m, [3]float32{0, float32(pt.Y), 0}, [3]float32{0, ny, 0}, [2]float32{0.5, 0.5})
		ringStart := uint32(len(m.Positions) / 3)
		for j := range cols {
			th := float64(j) / float64(segments) * 2.0 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			appendMeshVert(&m, [3]float32{float32(pt.X * ct), float32(pt.Y), float32(-pt.X * st)}, [3]float32{0, ny, 0}, [2]float32{float32(ct*0.5 + 0.5), float32(-st*0.5 + 0.5)})
		}
		for j := range uint32(segments) {
			if ny > 0 {
				m.Indices = append(m.Indices, center, ringStart+j, ringStart+j+1)
			} else {
				m.Indices = append(m.Indices, center, ringStart+j+1, ringStart+j)
			}
		}
	}
	addLatheCap(pts[0], -1)
	addLatheCap(pts[len(pts)-1], 1)
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

// Transform3D holds local position, Euler rotation (R_y*R_x*R_z), and scale.
type Transform3D struct {
	Pos, Rot, Scale Vec3
}

func rotateEulerVec3(p, r Vec3) Vec3 {
	cx, sx := math.Cos(r.X), math.Sin(r.X)
	cy, sy := math.Cos(r.Y), math.Sin(r.Y)
	cz, sz := math.Cos(r.Z), math.Sin(r.Z)
	ax, ay, az := p.X*cz-p.Y*sz, p.X*sz+p.Y*cz, p.Z
	bx, by, bz := ax, ay*cx-az*sx, ay*sx+az*cx
	return Vec3{X: bx*cy + bz*sy, Y: by, Z: -bx*sy + bz*cy}
}

func EulerToMat3(r Vec3) [9]float64 {
	cx, sx := math.Cos(r.X), math.Sin(r.X)
	cy, sy := math.Cos(r.Y), math.Sin(r.Y)
	cz, sz := math.Cos(r.Z), math.Sin(r.Z)
	return [9]float64{
		cy*cz + sy*sx*sz, -cy*sz + sy*sx*cz, sy * cx,
		cx * sz, cx * cz, -sx,
		-sy*cz + cy*sx*sz, sy*sz + cy*sx*cz, cy * cx,
	}
}

func composeEulerAngles(parentRot, childRot Vec3) Vec3 {
	if parentRot.X == 0 && parentRot.Y == 0 && parentRot.Z == 0 {
		return childRot
	}
	if childRot.X == 0 && childRot.Y == 0 && childRot.Z == 0 {
		return parentRot
	}
	a := EulerToMat3(parentRot)
	b := EulerToMat3(childRot)
	var m [9]float64
	for r := range 3 {
		for c := range 3 {
			m[r*3+c] = a[r*3+0]*b[0*3+c] + a[r*3+1]*b[1*3+c] + a[r*3+2]*b[2*3+c]
		}
	}
	negSinX := math.Max(-1.0, math.Min(1.0, -m[5]))
	rx := math.Asin(negSinX)
	if math.Abs(math.Cos(rx)) > 1e-6 {
		return Vec3{X: rx, Y: math.Atan2(m[2], m[8]), Z: math.Atan2(m[3], m[4])}
	}
	return Vec3{X: rx, Y: math.Atan2(-m[6], m[0]), Z: 0}
}

// ComposeTransform3D composes a child Transform3D inside a parent Transform3D.
func ComposeTransform3D(parent, child Transform3D) Transform3D {
	scaled := Vec3{X: child.Pos.X * parent.Scale.X, Y: child.Pos.Y * parent.Scale.Y, Z: child.Pos.Z * parent.Scale.Z}
	rotPos := rotateEulerVec3(scaled, parent.Rot)
	return Transform3D{
		Pos:   Vec3{X: parent.Pos.X + rotPos.X, Y: parent.Pos.Y + rotPos.Y, Z: parent.Pos.Z + rotPos.Z},
		Rot:   composeEulerAngles(parent.Rot, child.Rot),
		Scale: Vec3{X: child.Scale.X * parent.Scale.X, Y: child.Scale.Y * parent.Scale.Y, Z: child.Scale.Z * parent.Scale.Z},
	}
}

func cleanRing2D(pts []Vec2) []Vec2 {
	if len(pts) == 0 {
		return nil
	}
	out := make([]Vec2, 0, len(pts))
	for _, p := range pts {
		if len(out) > 0 {
			prev := out[len(out)-1]
			if math.Abs(p.X-prev.X) < 1e-7 && math.Abs(p.Y-prev.Y) < 1e-7 {
				continue
			}
		}
		out = append(out, p)
	}
	if len(out) > 1 {
		first, last := out[0], out[len(out)-1]
		if math.Abs(first.X-last.X) < 1e-7 && math.Abs(first.Y-last.Y) < 1e-7 {
			out = out[:len(out)-1]
		}
	}
	return out
}

func signedArea2D(pts []Vec2) float64 {
	var sum float64
	n := len(pts)
	for i := range n {
		j := (i + 1) % n
		sum += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return sum * 0.5
}

func orientRing2D(pts []Vec2, ccw bool) []Vec2 {
	area := signedArea2D(pts)
	out := make([]Vec2, len(pts))
	copy(out, pts)
	if (ccw && area < 0) || (!ccw && area > 0) {
		for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
			out[l], out[r] = out[r], out[l]
		}
	}
	return out
}

func cross2D(a, b, c Vec2) float64 {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}

func pointInTri2D(p, a, b, c Vec2) bool {
	if (math.Abs(p.X-a.X) < 1e-8 && math.Abs(p.Y-a.Y) < 1e-8) ||
		(math.Abs(p.X-b.X) < 1e-8 && math.Abs(p.Y-b.Y) < 1e-8) ||
		(math.Abs(p.X-c.X) < 1e-8 && math.Abs(p.Y-c.Y) < 1e-8) {
		return false
	}
	c1 := cross2D(a, b, p)
	c2 := cross2D(b, c, p)
	c3 := cross2D(c, a, p)
	return c1 >= -1e-9 && c2 >= -1e-9 && c3 >= -1e-9
}

func rightmostHoleIdx(hole []Vec2) int {
	best := 0
	for i := 1; i < len(hole); i++ {
		if hole[i].X > hole[best].X || (hole[i].X == hole[best].X && hole[i].Y > hole[best].Y) {
			best = i
		}
	}
	return best
}

func segProperIntersect2D(a, b, c, d Vec2) bool {
	if isSamePt2D(a, c) || isSamePt2D(a, d) || isSamePt2D(b, c) || isSamePt2D(b, d) {
		return false
	}
	o1 := cross2D(a, b, c)
	o2 := cross2D(a, b, d)
	o3 := cross2D(c, d, a)
	o4 := cross2D(c, d, b)
	return ((o1 > 1e-10 && o2 < -1e-10) || (o1 < -1e-10 && o2 > 1e-10)) &&
		((o3 > 1e-10 && o4 < -1e-10) || (o3 < -1e-10 && o4 > 1e-10))
}

func bridgeClear2D(poly []Vec2, m Vec2, pIdx int) bool {
	target := poly[pIdx]
	n := len(poly)
	for i := range n {
		a, b := poly[i], poly[(i+1)%n]
		if segProperIntersect2D(m, target, a, b) {
			return false
		}
	}
	return true
}

func findBridgeVertex(poly []Vec2, m Vec2) int {
	bestX := math.Inf(1)
	bestP := 0
	bestI := m
	found := false
	n := len(poly)
	for i := range n {
		a := poly[i]
		b := poly[(i+1)%n]
		// Only edges directed upward cross the +X ray leaving the interior (CCW outer / CW holes).
		if !(a.Y <= m.Y && b.Y > m.Y) || math.Abs(a.Y-b.Y) < 1e-12 {
			continue
		}
		t := (m.Y - a.Y) / (b.Y - a.Y)
		ix := a.X + t*(b.X-a.X)
		if ix >= m.X-1e-9 && ix < bestX {
			bestX = ix
			bestI = Vec2{X: ix, Y: m.Y}
			if a.X >= b.X {
				bestP = i
			} else {
				bestP = (i + 1) % n
			}
			found = true
		}
	}
	if !found {
		bestD := math.Inf(1)
		for i, p := range poly {
			dx, dy := p.X-m.X, p.Y-m.Y
			if d := dx*dx + dy*dy; d < bestD {
				bestD = d
				bestP = i
			}
		}
		return bestP
	}
	pCand := poly[bestP]
	bestCos := -2.0
	bestDist := math.Inf(1)
	chosen := bestP
	for i := range n {
		if i == bestP {
			continue
		}
		r := poly[i]
		if r.X < m.X-1e-9 {
			continue
		}
		// Only reflex vertices can block the line of sight to bestP.
		prev := poly[(i+n-1)%n]
		next := poly[(i+1)%n]
		if cross2D(prev, r, next) >= -1e-10 {
			continue
		}
		triCCW := cross2D(m, bestI, pCand) >= 0
		inTri := false
		if triCCW {
			inTri = pointInTri2D(r, m, bestI, pCand)
		} else {
			inTri = pointInTri2D(r, m, pCand, bestI)
		}
		if !inTri {
			continue
		}
		dx, dy := r.X-m.X, r.Y-m.Y
		d := math.Hypot(dx, dy)
		if d < 1e-9 {
			continue
		}
		c := dx / d
		if c > bestCos+1e-9 || (math.Abs(c-bestCos) <= 1e-9 && d < bestDist) {
			bestCos = c
			bestDist = d
			chosen = i
		}
	}
	if bridgeClear2D(poly, m, chosen) {
		return chosen
	}
	// Fallback: nearest visible vertex in poly.
	bestD := math.Inf(1)
	for i, p := range poly {
		if !bridgeClear2D(poly, m, i) {
			continue
		}
		d := (p.X-m.X)*(p.X-m.X) + (p.Y-m.Y)*(p.Y-m.Y)
		if d < bestD {
			bestD = d
			chosen = i
		}
	}
	return chosen
}

func spliceHoleIntoPoly(poly, hole []Vec2) []Vec2 {
	mIdx := rightmostHoleIdx(hole)
	pIdx := findBridgeVertex(poly, hole[mIdx])
	out := make([]Vec2, 0, len(poly)+len(hole)+2)
	out = append(out, poly[:pIdx+1]...)
	for k := range len(hole) {
		out = append(out, hole[(mIdx+k)%len(hole)])
	}
	out = append(out, hole[mIdx])
	out = append(out, poly[pIdx:]...)
	return out
}

func isEar2D(poly []Vec2, idx []int, pos int) bool {
	n := len(idx)
	iPrev := idx[(pos+n-1)%n]
	iCurr := idx[pos]
	iNext := idx[(pos+1)%n]
	a, b, c := poly[iPrev], poly[iCurr], poly[iNext]
	if cross2D(a, b, c) <= 1e-10 {
		return false
	}
	for k := range n {
		ik := idx[k]
		if ik == iPrev || ik == iCurr || ik == iNext {
			continue
		}
		if pointInTri2D(poly[ik], a, b, c) {
			return false
		}
	}
	return true
}

func isSamePt2D(a, b Vec2) bool {
	return math.Abs(a.X-b.X) < 1e-9 && math.Abs(a.Y-b.Y) < 1e-9
}

func earClip2D(poly []Vec2) [][3]int {
	n := len(poly)
	if n < 3 {
		return nil
	}
	idx := make([]int, n)
	for i := range n {
		idx[i] = i
	}
	tris := make([][3]int, 0, n-2)
	guard := n * n
	for len(idx) > 3 && guard > 0 {
		guard--
		m := len(idx)
		// Collapse duplicate consecutive vertices or zero-area spikes created by hole bridges.
		collapsed := false
		for pos := range m {
			iPrev := idx[(pos+m-1)%m]
			iCurr := idx[pos]
			iNext := idx[(pos+1)%m]
			if isSamePt2D(poly[iPrev], poly[iCurr]) || isSamePt2D(poly[iPrev], poly[iNext]) {
				idx = append(idx[:pos], idx[pos+1:]...)
				collapsed = true
				break
			}
		}
		if collapsed {
			continue
		}
		cut := -1
		for pos := range idx {
			if isEar2D(poly, idx, pos) {
				cut = pos
				break
			}
		}
		if cut < 0 {
			// Fallback: drop any strictly collinear vertex to unblock remaining ears.
			for pos := range m {
				iPrev := idx[(pos+m-1)%m]
				iCurr := idx[pos]
				iNext := idx[(pos+1)%m]
				if math.Abs(cross2D(poly[iPrev], poly[iCurr], poly[iNext])) <= 1e-10 {
					idx = append(idx[:pos], idx[pos+1:]...)
					collapsed = true
					break
				}
			}
			if collapsed {
				continue
			}
			break
		}
		tris = append(tris, [3]int{idx[(cut+m-1)%m], idx[cut], idx[(cut+1)%m]})
		idx = append(idx[:cut], idx[cut+1:]...)
	}
	if len(idx) == 3 && cross2D(poly[idx[0]], poly[idx[1]], poly[idx[2]]) > 1e-10 {
		tris = append(tris, [3]int{idx[0], idx[1], idx[2]})
	}
	return tris
}

func addExtrudeWallRing(m *MeshData3D, ring []Vec2, hz float32, depth float64, normalizedUV bool) {
	n := len(ring)
	edgeN := make([][2]float64, n)
	edgeValid := make([]bool, n)
	totalArc := 0.0
	for i := range n {
		p0 := ring[i]
		p1 := ring[(i+1)%n]
		dx, dy := p1.X-p0.X, p1.Y-p0.Y
		segLen := math.Hypot(dx, dy)
		if segLen >= 1e-9 {
			edgeN[i] = [2]float64{dy / segLen, -dx / segLen}
			edgeValid[i] = true
			totalArc += segLen
		}
	}
	if totalArc < 1e-9 {
		totalArc = 1.0
	}
	smoothCorner := func(a, b int) [3]float32 {
		na := edgeN[a]
		if a != b && edgeValid[b] {
			nb := edgeN[b]
			if na[0]*nb[0]+na[1]*nb[1] > 0.75 {
				sx, sy := na[0]+nb[0], na[1]+nb[1]
				l := math.Hypot(sx, sy)
				if l > 1e-9 {
					return [3]float32{float32(sx / l), float32(sy / l), 0}
				}
			}
		}
		return [3]float32{float32(na[0]), float32(na[1]), 0}
	}
	arc := 0.0
	v0, v1 := float32(0), float32(depth)
	if normalizedUV {
		v1 = 1.0
	}
	for i := range n {
		if !edgeValid[i] {
			continue
		}
		p0 := ring[i]
		p1 := ring[(i+1)%n]
		segLen := math.Hypot(p1.X-p0.X, p1.Y-p0.Y)
		n0 := smoothCorner(i, (i+n-1)%n)
		n1 := smoothCorner(i, (i+1)%n)
		u0 := float32(arc)
		u1 := float32(arc + segLen)
		if normalizedUV {
			u0 = float32(arc / totalArc)
			u1 = float32((arc + segLen) / totalArc)
		}
		arc += segLen
		a := appendMeshVert(m, [3]float32{float32(p0.X), float32(p0.Y), hz}, n0, [2]float32{u0, v0})
		b := appendMeshVert(m, [3]float32{float32(p0.X), float32(p0.Y), -hz}, n0, [2]float32{u0, v1})
		c := appendMeshVert(m, [3]float32{float32(p1.X), float32(p1.Y), -hz}, n1, [2]float32{u1, v1})
		d := appendMeshVert(m, [3]float32{float32(p1.X), float32(p1.Y), hz}, n1, [2]float32{u1, v0})
		m.Indices = append(m.Indices, a, b, c, a, c, d)
	}
}

// TriangulatePolygon2D normalizes a 2D polygon to CCW and triangulates it via ear-clipping.
func TriangulatePolygon2D(pts []Vec2) ([]Vec2, [][3]int) {
	outer := cleanRing2D(pts)
	if len(outer) < 3 {
		return nil, nil
	}
	outer = orientRing2D(outer, true)
	return outer, earClip2D(outer)
}

// BuildExtrudeMeshData extrudes a closed 2D outline (and optional holes) along Z centered at 0 (UVs in meters).
func BuildExtrudeMeshData(outline []Vec2, holes [][]Vec2, depth float64) MeshData3D {
	return BuildExtrudeMeshDataWithUV(outline, holes, depth, false)
}

// BuildExtrudeMeshDataWithUV extrudes a closed 2D outline along Z with either meter-scale or normalized [0..1] UVs.
func BuildExtrudeMeshDataWithUV(outline []Vec2, holes [][]Vec2, depth float64, normalizedUV bool) MeshData3D {
	outer := cleanRing2D(outline)
	if len(outer) < 3 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	outer = orientRing2D(outer, true)
	cleanHoles := make([][]Vec2, 0, len(holes))
	for _, h := range holes {
		ch := cleanRing2D(h)
		if len(ch) >= 3 {
			cleanHoles = append(cleanHoles, orientRing2D(ch, false))
		}
	}
	sort.Slice(cleanHoles, func(i, j int) bool {
		hi := cleanHoles[i][rightmostHoleIdx(cleanHoles[i])]
		hj := cleanHoles[j][rightmostHoleIdx(cleanHoles[j])]
		if hi.X != hj.X {
			return hi.X > hj.X
		}
		return hi.Y > hj.Y
	})
	poly := outer
	for _, h := range cleanHoles {
		poly = spliceHoleIntoPoly(poly, h)
	}
	tris := earClip2D(poly)
	if len(tris) == 0 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	if depth < 0.001 {
		depth = 0.001
	}
	hz := float32(depth * 0.5)
	minX, maxX := outer[0].X, outer[0].X
	minY, maxY := outer[0].Y, outer[0].Y
	for _, p := range outer[1:] {
		if p.X < minX {
			minX = p.X
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	spanX := math.Max(maxX-minX, 1e-6)
	spanY := math.Max(maxY-minY, 1e-6)
	var m MeshData3D
	for _, t := range tris {
		a, b, c := poly[t[0]], poly[t[1]], poly[t[2]]
		ua, va := float32(a.X-minX), float32(a.Y-minY)
		ub, vb := float32(b.X-minX), float32(b.Y-minY)
		uc, vc := float32(c.X-minX), float32(c.Y-minY)
		uaB, ubB, ucB := float32(maxX-a.X), float32(maxX-b.X), float32(maxX-c.X)
		if normalizedUV {
			ua /= float32(spanX)
			ub /= float32(spanX)
			uc /= float32(spanX)
			va /= float32(spanY)
			vb /= float32(spanY)
			vc /= float32(spanY)
			uaB /= float32(spanX)
			ubB /= float32(spanX)
			ucB /= float32(spanX)
		}
		i0 := appendMeshVert(&m, [3]float32{float32(a.X), float32(a.Y), hz}, [3]float32{0, 0, 1}, [2]float32{ua, va})
		i1 := appendMeshVert(&m, [3]float32{float32(b.X), float32(b.Y), hz}, [3]float32{0, 0, 1}, [2]float32{ub, vb})
		i2 := appendMeshVert(&m, [3]float32{float32(c.X), float32(c.Y), hz}, [3]float32{0, 0, 1}, [2]float32{uc, vc})
		m.Indices = append(m.Indices, i0, i1, i2)
		j0 := appendMeshVert(&m, [3]float32{float32(a.X), float32(a.Y), -hz}, [3]float32{0, 0, -1}, [2]float32{uaB, va})
		j1 := appendMeshVert(&m, [3]float32{float32(c.X), float32(c.Y), -hz}, [3]float32{0, 0, -1}, [2]float32{ucB, vc})
		j2 := appendMeshVert(&m, [3]float32{float32(b.X), float32(b.Y), -hz}, [3]float32{0, 0, -1}, [2]float32{ubB, vb})
		m.Indices = append(m.Indices, j0, j1, j2)
	}
	addExtrudeWallRing(&m, outer, hz, depth, normalizedUV)
	for _, h := range cleanHoles {
		addExtrudeWallRing(&m, h, hz, depth, normalizedUV)
	}
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

// BuildSweepMeshData sweeps a twist-free tube along paired (px,py), (pz,r) profile entries.
func BuildSweepMeshData(packed []Vec2, segments int) MeshData3D {
	n := len(packed) / 2
	if n < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	if segments <= 0 {
		segments = 12
	}
	if segments < 3 {
		segments = 3
	}
	if segments > 64 {
		segments = 64
	}
	pts := make([]Vec3, n)
	rad := make([]float64, n)
	for i := range n {
		pts[i] = Vec3{X: packed[i*2].X, Y: packed[i*2].Y, Z: packed[i*2+1].X}
		rad[i] = math.Max(0, packed[i*2+1].Y)
	}

	arc := make([]float64, n)
	for i := 1; i < n; i++ {
		dx, dy, dz := pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y, pts[i].Z-pts[i-1].Z
		arc[i] = arc[i-1] + math.Sqrt(dx*dx+dy*dy+dz*dz)
	}
	totalArc := arc[n-1]

	tangents := make([]Vec3, n)
	for i := range n {
		var d Vec3
		switch i {
		case 0:
			d = Vec3{pts[1].X - pts[0].X, pts[1].Y - pts[0].Y, pts[1].Z - pts[0].Z}
		case n - 1:
			d = Vec3{pts[n-1].X - pts[n-2].X, pts[n-1].Y - pts[n-2].Y, pts[n-1].Z - pts[n-2].Z}
		default:
			d = Vec3{pts[i+1].X - pts[i-1].X, pts[i+1].Y - pts[i-1].Y, pts[i+1].Z - pts[i-1].Z}
		}
		l := math.Sqrt(vecDot(d, d))
		if l > 1e-9 {
			tangents[i] = Vec3{d.X / l, d.Y / l, d.Z / l}
		} else if i > 0 {
			tangents[i] = tangents[i-1]
		} else {
			tangents[i] = Vec3{0, 1, 0}
		}
	}

	normals := make([]Vec3, n)
	binorms := make([]Vec3, n)
	ref := Vec3{1, 0, 0}
	if math.Abs(vecDot(tangents[0], ref)) > 0.9 {
		ref = Vec3{0, 0, 1}
	}
	n0 := vecCross(tangents[0], ref)
	n0l := math.Sqrt(vecDot(n0, n0))
	normals[0] = Vec3{n0.X / n0l, n0.Y / n0l, n0.Z / n0l}
	binorms[0] = vecCross(tangents[0], normals[0])

	for i := 1; i < n; i++ {
		tPrev, tCurr := tangents[i-1], tangents[i]
		axis := vecCross(tPrev, tCurr)
		axisLen := math.Sqrt(vecDot(axis, axis))
		nCur := normals[i-1]
		if axisLen > 1e-7 {
			k := Vec3{axis.X / axisLen, axis.Y / axisLen, axis.Z / axisLen}
			cosA := math.Max(-1.0, math.Min(1.0, vecDot(tPrev, tCurr)))
			ang := math.Atan2(axisLen, cosA)
			cA, sA := math.Cos(ang), math.Sin(ang)
			kxn := vecCross(k, nCur)
			kdn := vecDot(k, nCur)
			nCur = Vec3{
				nCur.X*cA + kxn.X*sA + k.X*kdn*(1-cA),
				nCur.Y*cA + kxn.Y*sA + k.Y*kdn*(1-cA),
				nCur.Z*cA + kxn.Z*sA + k.Z*kdn*(1-cA),
			}
		}
		proj := vecDot(nCur, tCurr)
		nCur = Vec3{nCur.X - tCurr.X*proj, nCur.Y - tCurr.Y*proj, nCur.Z - tCurr.Z*proj}
		nl := math.Sqrt(vecDot(nCur, nCur))
		if nl > 1e-9 {
			normals[i] = Vec3{nCur.X / nl, nCur.Y / nl, nCur.Z / nl}
		} else {
			normals[i] = normals[i-1]
		}
		binorms[i] = vecCross(tCurr, normals[i])
	}

	var m MeshData3D
	cols := segments + 1
	for i := range n {
		vCoord := float32(i) / float32(n-1)
		if totalArc > 1e-9 {
			vCoord = float32(arc[i] / totalArc)
		}
		p, ni, bi, r := pts[i], normals[i], binorms[i], rad[i]
		for j := range cols {
			u := float64(j) / float64(segments)
			th := u * 2.0 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			dx, dy, dz := ni.X*ct+bi.X*st, ni.Y*ct+bi.Y*st, ni.Z*ct+bi.Z*st
			appendMeshVert(&m,
				[3]float32{float32(p.X + dx*r), float32(p.Y + dy*r), float32(p.Z + dz*r)},
				[3]float32{float32(dx), float32(dy), float32(dz)},
				[2]float32{float32(u), vCoord},
			)
		}
	}
	stride := uint32(cols)
	for i := range uint32(n - 1) {
		for j := range uint32(segments) {
			a := i*stride + j
			b := a + 1
			c := (i+1)*stride + j
			d := c + 1
			// CCW outward winding: (b-a) x (c-a) = B x T = +N.
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}

	addSweepCap := func(idx int, flip bool) {
		r := rad[idx]
		if r <= 1e-6 {
			return
		}
		p, ni, bi, ti := pts[idx], normals[idx], binorms[idx], tangents[idx]
		if flip {
			ti = Vec3{-ti.X, -ti.Y, -ti.Z}
		}
		cVert := appendMeshVert(&m, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, [3]float32{float32(ti.X), float32(ti.Y), float32(ti.Z)}, [2]float32{0.5, 0.5})
		rStart := uint32(len(m.Positions) / 3)
		for j := range cols {
			th := float64(j) / float64(segments) * 2.0 * math.Pi
			ct, st := math.Cos(th), math.Sin(th)
			dx, dy, dz := ni.X*ct+bi.X*st, ni.Y*ct+bi.Y*st, ni.Z*ct+bi.Z*st
			appendMeshVert(&m,
				[3]float32{float32(p.X + dx*r), float32(p.Y + dy*r), float32(p.Z + dz*r)},
				[3]float32{float32(ti.X), float32(ti.Y), float32(ti.Z)},
				[2]float32{float32(ct*0.5 + 0.5), float32(st*0.5 + 0.5)},
			)
		}
		for j := range uint32(segments) {
			if flip {
				m.Indices = append(m.Indices, cVert, rStart+j+1, rStart+j)
			} else {
				m.Indices = append(m.Indices, cVert, rStart+j, rStart+j+1)
			}
		}
	}
	addSweepCap(0, true)
	addSweepCap(n-1, false)
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

func computeParallelFrames(pts []Vec3) (tangents, normals, binorms []Vec3, arc []float64) {
	n := len(pts)
	arc = make([]float64, n)
	for i := 1; i < n; i++ {
		dx, dy, dz := pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y, pts[i].Z-pts[i-1].Z
		arc[i] = arc[i-1] + math.Sqrt(dx*dx+dy*dy+dz*dz)
	}
	tangents = make([]Vec3, n)
	for i := range n {
		var d Vec3
		switch i {
		case 0:
			d = Vec3{pts[1].X - pts[0].X, pts[1].Y - pts[0].Y, pts[1].Z - pts[0].Z}
		case n - 1:
			d = Vec3{pts[n-1].X - pts[n-2].X, pts[n-1].Y - pts[n-2].Y, pts[n-1].Z - pts[n-2].Z}
		default:
			d = Vec3{pts[i+1].X - pts[i-1].X, pts[i+1].Y - pts[i-1].Y, pts[i+1].Z - pts[i-1].Z}
		}
		l := math.Sqrt(vecDot(d, d))
		if l > 1e-9 {
			tangents[i] = Vec3{d.X / l, d.Y / l, d.Z / l}
		} else if i > 0 {
			tangents[i] = tangents[i-1]
		} else {
			tangents[i] = Vec3{0, 1, 0}
		}
	}
	normals = make([]Vec3, n)
	binorms = make([]Vec3, n)
	ref := Vec3{1, 0, 0}
	if math.Abs(vecDot(tangents[0], ref)) > 0.9 {
		ref = Vec3{0, 0, 1}
	}
	n0 := vecCross(tangents[0], ref)
	n0l := math.Sqrt(vecDot(n0, n0))
	normals[0] = Vec3{n0.X / n0l, n0.Y / n0l, n0.Z / n0l}
	binorms[0] = vecCross(tangents[0], normals[0])
	for i := 1; i < n; i++ {
		tPrev, tCurr := tangents[i-1], tangents[i]
		axis := vecCross(tPrev, tCurr)
		axisLen := math.Sqrt(vecDot(axis, axis))
		nCur := normals[i-1]
		if axisLen > 1e-7 {
			k := Vec3{axis.X / axisLen, axis.Y / axisLen, axis.Z / axisLen}
			cosA := math.Max(-1.0, math.Min(1.0, vecDot(tPrev, tCurr)))
			ang := math.Atan2(axisLen, cosA)
			cA, sA := math.Cos(ang), math.Sin(ang)
			kxn := vecCross(k, nCur)
			kdn := vecDot(k, nCur)
			nCur = Vec3{
				nCur.X*cA + kxn.X*sA + k.X*kdn*(1-cA),
				nCur.Y*cA + kxn.Y*sA + k.Y*kdn*(1-cA),
				nCur.Z*cA + kxn.Z*sA + k.Z*kdn*(1-cA),
			}
		}
		proj := vecDot(nCur, tCurr)
		nCur = Vec3{nCur.X - tCurr.X*proj, nCur.Y - tCurr.Y*proj, nCur.Z - tCurr.Z*proj}
		nl := math.Sqrt(vecDot(nCur, nCur))
		if nl > 1e-9 {
			normals[i] = Vec3{nCur.X / nl, nCur.Y / nl, nCur.Z / nl}
		} else {
			normals[i] = normals[i-1]
		}
		binorms[i] = vecCross(tCurr, normals[i])
	}
	return tangents, normals, binorms, arc
}

func appendSmoothRingsMesh(rings [][]Vec3, vCoords []float32, capEnds bool) MeshData3D {
	n := len(rings)
	mCount := len(rings[0])
	cols := mCount + 1
	var m MeshData3D
	// Build grid positions and smooth averaged normals.
	pos := make([][]Vec3, n)
	nrm := make([][]Vec3, n)
	for i := range n {
		pos[i] = make([]Vec3, cols)
		nrm[i] = make([]Vec3, cols)
		for j := range mCount {
			pos[i][j] = rings[i][j]
		}
		pos[i][mCount] = rings[i][0]
	}
	for i := range n {
		for j := range mCount {
			pPrevJ := pos[i][(j+mCount-1)%mCount]
			pNextJ := pos[i][(j+1)%mCount]
			tj := Vec3{pNextJ.X - pPrevJ.X, pNextJ.Y - pPrevJ.Y, pNextJ.Z - pPrevJ.Z}
			var ti Vec3
			switch i {
			case 0:
				ti = Vec3{pos[1][j].X - pos[0][j].X, pos[1][j].Y - pos[0][j].Y, pos[1][j].Z - pos[0][j].Z}
			case n - 1:
				ti = Vec3{pos[n-1][j].X - pos[n-2][j].X, pos[n-1][j].Y - pos[n-2][j].Y, pos[n-1][j].Z - pos[n-2][j].Z}
			default:
				ti = Vec3{pos[i+1][j].X - pos[i-1][j].X, pos[i+1][j].Y - pos[i-1][j].Y, pos[i+1][j].Z - pos[i-1][j].Z}
			}
			// Match outward triangle winding (b-a) x (c-a) = tj x ti so smooth normals agree with backface culling.
			c := vecCross(tj, ti)
			l := math.Sqrt(vecDot(c, c))
			if l > 1e-9 {
				nrm[i][j] = Vec3{c.X / l, c.Y / l, c.Z / l}
			} else {
				nrm[i][j] = Vec3{0, 1, 0}
			}
		}
		nrm[i][mCount] = nrm[i][0]
	}
	for i := range n {
		vc := vCoords[i]
		for j := range cols {
			u := float32(j) / float32(mCount)
			p, nm := pos[i][j], nrm[i][j]
			appendMeshVert(&m, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, [3]float32{float32(nm.X), float32(nm.Y), float32(nm.Z)}, [2]float32{u, vc})
		}
	}
	stride := uint32(cols)
	for i := range uint32(n - 1) {
		for j := range uint32(mCount) {
			a := i*stride + j
			b := a + 1
			c := (i+1)*stride + j
			d := c + 1
			// CCW outward winding: (b-a) x (c-a) = B x T = +N.
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}
	if capEnds && mCount >= 3 {
		addCap := func(idx int, flip bool) {
			var cx, cy, cz float64
			for _, p := range rings[idx] {
				cx += p.X
				cy += p.Y
				cz += p.Z
			}
			inv := 1.0 / float64(mCount)
			ctr := Vec3{cx * inv, cy * inv, cz * inv}
			// Compute cap normal from the cap ring's own triangle fan so tapered lofts stay flat-shaded upward/downward.
			var fnSum Vec3
			for j := range mCount {
				a := rings[idx][j]
				b := rings[idx][(j+1)%mCount]
				va := Vec3{a.X - ctr.X, a.Y - ctr.Y, a.Z - ctr.Z}
				vb := Vec3{b.X - ctr.X, b.Y - ctr.Y, b.Z - ctr.Z}
				var tri Vec3
				if flip {
					tri = vecCross(vb, va)
				} else {
					tri = vecCross(va, vb)
				}
				fnSum = Vec3{fnSum.X + tri.X, fnSum.Y + tri.Y, fnSum.Z + tri.Z}
			}
			dl := math.Sqrt(vecDot(fnSum, fnSum))
			fn := [3]float32{0, 1, 0}
			if dl > 1e-9 {
				fn = [3]float32{float32(fnSum.X / dl), float32(fnSum.Y / dl), float32(fnSum.Z / dl)}
			}
			cIdx := appendMeshVert(&m, [3]float32{float32(ctr.X), float32(ctr.Y), float32(ctr.Z)}, fn, [2]float32{0.5, 0.5})
			rStart := uint32(len(m.Positions) / 3)
			for j := range cols {
				p := pos[idx][j]
				u := float32(0.5 + 0.5*math.Cos(float64(j)/float64(mCount)*2*math.Pi))
				v := float32(0.5 + 0.5*math.Sin(float64(j)/float64(mCount)*2*math.Pi))
				appendMeshVert(&m, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, fn, [2]float32{u, v})
			}
			for j := range uint32(mCount) {
				if flip {
					m.Indices = append(m.Indices, cIdx, rStart+j+1, rStart+j)
				} else {
					m.Indices = append(m.Indices, cIdx, rStart+j, rStart+j+1)
				}
			}
		}
		addCap(0, true)
		addCap(n-1, false)
	}
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

// BuildSweepProfileMeshData sweeps a closed 2D profile along a 3D spine with optional per-step scale and twist.
// Packing: profile = 2D cross-section (>= 3 pts); holes[0] = paired (px,py),(pz,scale); optional holes[1] = (twist,0).
func BuildSweepProfileMeshData(profile []Vec2, holes [][]Vec2) MeshData3D {
	if len(profile) < 3 || len(holes) == 0 || len(holes[0])/2 < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	packed := holes[0]
	n := len(packed) / 2
	pts := make([]Vec3, n)
	scales := make([]float64, n)
	twists := make([]float64, n)
	for i := range n {
		pts[i] = Vec3{X: packed[i*2].X, Y: packed[i*2].Y, Z: packed[i*2+1].X}
		scales[i] = packed[i*2+1].Y
		if scales[i] < 0 {
			scales[i] = 0
		}
		if len(holes) > 1 && i < len(holes[1]) {
			twists[i] = holes[1][i].X
		}
	}
	_, normals, binorms, arc := computeParallelFrames(pts)
	tot := arc[n-1]
	rings := make([][]Vec3, n)
	vCoords := make([]float32, n)
	for i := range n {
		if tot > 1e-9 {
			vCoords[i] = float32(arc[i] / tot)
		} else {
			vCoords[i] = float32(i) / float32(n-1)
		}
		p, ni, bi, sc, tw := pts[i], normals[i], binorms[i], scales[i], twists[i]
		ct, st := math.Cos(tw), math.Sin(tw)
		r := make([]Vec3, len(profile))
		for j, q := range profile {
			qx := (q.X*ct - q.Y*st) * sc
			qy := (q.X*st + q.Y*ct) * sc
			r[j] = Vec3{
				X: p.X + ni.X*qx + bi.X*qy,
				Y: p.Y + ni.Y*qx + bi.Y*qy,
				Z: p.Z + ni.Z*qx + bi.Z*qy,
			}
		}
		rings[i] = r
	}
	return appendSmoothRingsMesh(rings, vCoords, true)
}

func resampleRing2D(ring []Vec2, count int) []Vec2 {
	if len(ring) == count || len(ring) == 0 {
		return ring
	}
	out := make([]Vec2, count)
	m := len(ring)
	for i := range count {
		f := float64(i) / float64(count) * float64(m)
		i0 := int(math.Floor(f)) % m
		i1 := (i0 + 1) % m
		t := f - math.Floor(f)
		out[i] = Vec2{
			X: ring[i0].X + (ring[i1].X-ring[i0].X)*t,
			Y: ring[i0].Y + (ring[i1].Y-ring[i0].Y)*t,
		}
	}
	return out
}

// BuildLoftMeshData connects a sequence of horizontal 2D cross-section rings (XZ) at heights profile[i].X.
func BuildLoftMeshData(rings2D [][]Vec2, heights []Vec2) MeshData3D {
	n := len(rings2D)
	if n < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	mCount := 0
	for _, r := range rings2D {
		if len(r) > mCount {
			mCount = len(r)
		}
	}
	if mCount < 3 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	// Auto-orient rings so they are CCW viewed from +Y (negative signed area in (x,z))
	// matching appendSmoothRingsMesh's outward winding and smooth normals regardless of caller order.
	reverseRings := signedArea2D(rings2D[0]) > 0
	rings := make([][]Vec3, n)
	vCoords := make([]float32, n)
	for i := range n {
		y := float64(i) / float64(n-1)
		if i < len(heights) {
			y = heights[i].X
		}
		vCoords[i] = float32(i) / float32(n-1)
		rr := resampleRing2D(rings2D[i], mCount)
		ring3 := make([]Vec3, mCount)
		for j, q := range rr {
			dst := j
			if reverseRings {
				dst = mCount - 1 - j
			}
			ring3[dst] = Vec3{X: q.X, Y: y, Z: q.Y}
		}
		rings[i] = ring3
	}
	return appendSmoothRingsMesh(rings, vCoords, true)
}

// HasMeshDeform reports whether any non-zero arch/cup/twist/wave/noise deformation parameter is active.
func HasMeshDeform(d [5]float64) bool {
	return math.Abs(d[0]) > 1e-6 || math.Abs(d[1]) > 1e-6 || math.Abs(d[2]) > 1e-6 || math.Abs(d[3]) > 1e-6 || math.Abs(d[4]) > 1e-6
}

// BuildPatchMeshData builds a doubly-curved parametric surface patch in [x=-w/2..w/2, y=0..h]
// with [0..1] UVs and smooth finite-difference normals.
// Packing: segsX = segments, profile = [(segsY, arch), (cup, twist), (wave, 0)].
func BuildPatchMeshData(w, h float64, segsX int, profile []Vec2) MeshData3D {
	w = math.Max(0.001, w)
	h = math.Max(0.001, h)
	if segsX < 2 {
		segsX = 16
	}
	if segsX > 64 {
		segsX = 64
	}
	segsY := 16
	arch, cup, twist, wave := 0.0, 0.0, 0.0, 0.0
	if len(profile) >= 1 {
		if sy := int(math.Round(profile[0].X)); sy >= 2 {
			segsY = min(64, sy)
		}
		arch = profile[0].Y
	}
	if len(profile) >= 2 {
		cup = profile[1].X
		twist = profile[1].Y
	}
	if len(profile) >= 3 {
		wave = profile[2].X
	}
	evalPt := func(u, v float64) Vec3 {
		x := (u - 0.5) * w
		y := v * h
		s := (u - 0.5) * 2.0
		z := arch*v*v + cup*s*s + wave*math.Sin(v*math.Pi*4.0)*s
		if math.Abs(twist) > 1e-6 {
			ang := twist * v
			ca, sa := math.Cos(ang), math.Sin(ang)
			x, z = x*ca-z*sa, x*sa+z*ca
		}
		return Vec3{X: x, Y: y, Z: z}
	}
	cols := segsX + 1
	rows := segsY + 1
	grid := make([]Vec3, cols*rows)
	for iy := range rows {
		v := float64(iy) / float64(segsY)
		for ix := range cols {
			u := float64(ix) / float64(segsX)
			grid[iy*cols+ix] = evalPt(u, v)
		}
	}
	var m MeshData3D
	for iy := range rows {
		v := float64(iy) / float64(segsY)
		for ix := range cols {
			u := float64(ix) / float64(segsX)
			p := grid[iy*cols+ix]
			ix0 := max(0, ix-1)
			ix1 := min(segsX, ix+1)
			iy0 := max(0, iy-1)
			iy1 := min(segsY, iy+1)
			pu := Vec3{grid[iy*cols+ix1].X - grid[iy*cols+ix0].X, grid[iy*cols+ix1].Y - grid[iy*cols+ix0].Y, grid[iy*cols+ix1].Z - grid[iy*cols+ix0].Z}
			pv := Vec3{grid[iy1*cols+ix].X - grid[iy0*cols+ix].X, grid[iy1*cols+ix].Y - grid[iy0*cols+ix].Y, grid[iy1*cols+ix].Z - grid[iy0*cols+ix].Z}
			nm := vecCross(pu, pv)
			l := math.Sqrt(vecDot(nm, nm))
			n3 := [3]float32{0, 0, 1}
			if l > 1e-9 {
				n3 = [3]float32{float32(nm.X / l), float32(nm.Y / l), float32(nm.Z / l)}
			}
			appendMeshVert(&m, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, n3, [2]float32{float32(u), float32(v)})
		}
	}
	stride := uint32(cols)
	for iy := range uint32(segsY) {
		for ix := range uint32(segsX) {
			a := iy*stride + ix
			b := a + 1
			c := (iy+1)*stride + ix
			d := c + 1
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}

func meshDispNoise3D(x, y, z float64) float64 {
	// Deterministic smooth trigonometric 3D noise in [-1..1] matching JS/WASM parity.
	return 0.55*math.Sin(x*13.1+y*7.3+z*5.7) +
		0.30*math.Sin(x*23.7-y*17.9+z*11.3) +
		0.15*math.Cos(x*31.3+y*29.1-z*19.7)
}

// ApplyMeshDeform applies arch, cup, twist, wave, and normal-space noise displacement ([5]float64)
// across normalized local (x, y) bounds and recomputes face-oriented normals.
func ApplyMeshDeform(md MeshData3D, deform [5]float64) MeshData3D {
	if !HasMeshDeform(deform) || len(md.Positions) < 3 || len(md.Indices) < 3 {
		return md
	}
	arch, cup, twist, wave, noiseAmp := deform[0], deform[1], deform[2], deform[3], deform[4]
	mn, mx := md.MinPos, md.MaxPos
	if mn == mx {
		mn, mx = computeMeshBounds3D(md.Positions)
	}
	spanX := math.Max(1e-6, mx[0]-mn[0])
	spanY := math.Max(1e-6, mx[1]-mn[1])
	pos := make([]float32, len(md.Positions))
	copy(pos, md.Positions)
	nrm := make([]float32, len(md.Normals))
	copy(nrm, md.Normals)
	for i := 0; i+2 < len(pos); i += 3 {
		x, y, z := float64(pos[i]), float64(pos[i+1]), float64(pos[i+2])
		if math.Abs(noiseAmp) > 1e-6 && i+2 < len(md.Normals) {
			d := meshDispNoise3D(x, y, z) * noiseAmp
			x += float64(md.Normals[i]) * d
			y += float64(md.Normals[i+1]) * d
			z += float64(md.Normals[i+2]) * d
		}
		u := (x-mn[0])/spanX - 0.5
		v := (y - mn[1]) / spanY
		s := u * 2.0
		dz := arch*v*v + cup*s*s + wave*math.Sin(v*math.Pi*4.0)*s
		z += dz
		if math.Abs(twist) > 1e-6 {
			ang := twist * v
			ca, sa := math.Cos(ang), math.Sin(ang)
			x, z = x*ca-z*sa, x*sa+z*ca
		}
		pos[i], pos[i+1], pos[i+2] = float32(x), float32(y), float32(z)
	}
	// Recompute per-triangle normals preserving original facing sign.
	for i := 0; i+2 < len(md.Indices); i += 3 {
		i0, i1, i2 := int(md.Indices[i])*3, int(md.Indices[i+1])*3, int(md.Indices[i+2])*3
		e1 := [3]float64{float64(pos[i1] - pos[i0]), float64(pos[i1+1] - pos[i0+1]), float64(pos[i1+2] - pos[i0+2])}
		e2 := [3]float64{float64(pos[i2] - pos[i0]), float64(pos[i2+1] - pos[i0+1]), float64(pos[i2+2] - pos[i0+2])}
		cx := e1[1]*e2[2] - e1[2]*e2[1]
		cy := e1[2]*e2[0] - e1[0]*e2[2]
		cz := e1[0]*e2[1] - e1[1]*e2[0]
		cl := math.Sqrt(cx*cx + cy*cy + cz*cz)
		if cl > 1e-9 {
			ox, oy, oz := float64(md.Normals[i0]), float64(md.Normals[i0+1]), float64(md.Normals[i0+2])
			if cx*ox+cy*oy+cz*oz < 0 {
				cx, cy, cz = -cx, -cy, -cz
			}
			nf := [3]float32{float32(cx / cl), float32(cy / cl), float32(cz / cl)}
			for _, off := range [3]int{i0, i1, i2} {
				nrm[off], nrm[off+1], nrm[off+2] = nf[0], nf[1], nf[2]
			}
		}
	}
	out := MeshData3D{Positions: pos, Normals: nrm, UVs: md.UVs, Indices: md.Indices}
	out.MinPos, out.MaxPos = computeMeshBounds3D(pos)
	return out
}

// BuildSurfaceMeshData builds a smooth freeform 3D UV surface mesh from paired (x, y), (z, 0) rows.
// Works for drooping foliage, crumpled cloth, drapes, waves, pillows, and terrain.
func BuildSurfaceMeshData(rowsPacked [][]Vec2) MeshData3D {
	rows := len(rowsPacked)
	if rows < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	cols := len(rowsPacked[0]) / 2
	if cols < 2 {
		return BuildBoxMeshData(0.1, 0.1, 0.1)
	}
	for _, r := range rowsPacked[1:] {
		if len(r)/2 < cols {
			cols = len(r) / 2
		}
	}
	grid := make([]Vec3, rows*cols)
	for iy := range rows {
		r := rowsPacked[iy]
		for ix := range cols {
			grid[iy*cols+ix] = Vec3{X: r[ix*2].X, Y: r[ix*2].Y, Z: r[ix*2+1].X}
		}
	}
	var m MeshData3D
	for iy := range rows {
		v := float32(iy) / float32(rows-1)
		for ix := range cols {
			u := float32(ix) / float32(cols-1)
			p := grid[iy*cols+ix]
			ix0 := max(0, ix-1)
			ix1 := min(cols-1, ix+1)
			iy0 := max(0, iy-1)
			iy1 := min(rows-1, iy+1)
			pu := Vec3{grid[iy*cols+ix1].X - grid[iy*cols+ix0].X, grid[iy*cols+ix1].Y - grid[iy*cols+ix0].Y, grid[iy*cols+ix1].Z - grid[iy*cols+ix0].Z}
			pv := Vec3{grid[iy1*cols+ix].X - grid[iy0*cols+ix].X, grid[iy1*cols+ix].Y - grid[iy0*cols+ix].Y, grid[iy1*cols+ix].Z - grid[iy0*cols+ix].Z}
			nm := vecCross(pu, pv)
			l := math.Sqrt(vecDot(nm, nm))
			n3 := [3]float32{0, 0, 1}
			if l > 1e-9 {
				n3 = [3]float32{float32(nm.X / l), float32(nm.Y / l), float32(nm.Z / l)}
			}
			appendMeshVert(&m, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, n3, [2]float32{u, v})
		}
	}
	stride := uint32(cols)
	for iy := range uint32(rows - 1) {
		for ix := range uint32(cols - 1) {
			a := iy*stride + ix
			b := a + 1
			c := (iy+1)*stride + ix
			d := c + 1
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds3D(m.Positions)
	return m
}
