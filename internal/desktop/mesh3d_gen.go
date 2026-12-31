package desktop

import "math"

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

	var m MeshData3D
	// 6 main faces
	addOrientedQuad(&m, [4][3]float32{{-ix, -iy, hz}, {ix, -iy, hz}, {ix, iy, hz}, {-ix, iy, hz}}, [3]float32{0, 0, 1})
	addOrientedQuad(&m, [4][3]float32{{ix, -iy, -hz}, {-ix, -iy, -hz}, {-ix, iy, -hz}, {ix, iy, -hz}}, [3]float32{0, 0, -1})
	addOrientedQuad(&m, [4][3]float32{{hx, -iy, iz}, {hx, -iy, -iz}, {hx, iy, -iz}, {hx, iy, iz}}, [3]float32{1, 0, 0})
	addOrientedQuad(&m, [4][3]float32{{-hx, -iy, -iz}, {-hx, -iy, iz}, {-hx, iy, iz}, {-hx, iy, -iz}}, [3]float32{-1, 0, 0})
	addOrientedQuad(&m, [4][3]float32{{-ix, hy, iz}, {ix, hy, iz}, {ix, hy, -iz}, {-ix, hy, -iz}}, [3]float32{0, 1, 0})
	addOrientedQuad(&m, [4][3]float32{{-ix, -hy, -iz}, {ix, -hy, -iz}, {ix, -hy, iz}, {-ix, -hy, iz}}, [3]float32{0, -1, 0})

	// 12 edge chamfers
	for _, sx := range []float32{-1, 1} {
		for _, sy := range []float32{-1, 1} {
			n := normalizeVec3F32(float64(sx), float64(sy), 0)
			addOrientedQuad(&m, [4][3]float32{{sx * hx, sy * iy, -iz}, {sx * hx, sy * iy, iz}, {sx * ix, sy * hy, iz}, {sx * ix, sy * hy, -iz}}, n)
		}
		for _, sz := range []float32{-1, 1} {
			n := normalizeVec3F32(float64(sx), 0, float64(sz))
			addOrientedQuad(&m, [4][3]float32{{sx * hx, -iy, sz * iz}, {sx * hx, iy, sz * iz}, {sx * ix, iy, sz * hz}, {sx * ix, -iy, sz * hz}}, n)
		}
	}
	for _, sy := range []float32{-1, 1} {
		for _, sz := range []float32{-1, 1} {
			n := normalizeVec3F32(0, float64(sy), float64(sz))
			addOrientedQuad(&m, [4][3]float32{{-ix, sy * hy, sz * iz}, {ix, sy * hy, sz * iz}, {ix, sy * iy, sz * hz}, {-ix, sy * iy, sz * hz}}, n)
		}
	}

	// 8 corner triangles
	for _, sx := range []float32{-1, 1} {
		for _, sy := range []float32{-1, 1} {
			for _, sz := range []float32{-1, 1} {
				n := normalizeVec3F32(float64(sx), float64(sy), float64(sz))
				addOrientedTri(&m,
					[3][3]float32{{sx * hx, sy * iy, sz * iz}, {sx * ix, sy * hy, sz * iz}, {sx * ix, sy * iy, sz * hz}},
					[3][2]float32{{0, 0}, {1, 0}, {0.5, 1}}, n,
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
