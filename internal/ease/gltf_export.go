package ease

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"maps"
	"math"
	"slices"
	"strings"

	"ease-lang/internal/desktop"
)

type glbTexture struct {
	Width  int
	Height int
	RGBA   []byte
}

type glbGroup struct {
	Name   string
	Pos    desktop.Vec3
	Rot    desktop.Vec3
	Scale  desktop.Vec3
	Props  []desktop.Prop3D
	Groups []glbGroup
}

type glbScene struct {
	Props  []desktop.Prop3D
	Groups []glbGroup
}

type gltfMeshData struct {
	Positions []float32
	Normals   []float32
	UVs       []float32
	Indices   []uint32
	MinPos    [3]float64
	MaxPos    [3]float64
}

func srgbToLinear(c uint8) float64 {
	s := float64(c) / 255.0
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

func easeEulerToGLTFQuat(r desktop.Vec3) [4]float64 {
	m := desktop.EulerToMat3(r)

	trace := m[0] + m[4] + m[8]
	var x, y, z, w float64
	if trace > 0 {
		s := math.Sqrt(trace+1.0) * 2.0
		w = 0.25 * s
		x = (m[7] - m[5]) / s
		y = (m[2] - m[6]) / s
		z = (m[3] - m[1]) / s
	} else if m[0] > m[4] && m[0] > m[8] {
		s := math.Sqrt(1.0+m[0]-m[4]-m[8]) * 2.0
		w = (m[7] - m[5]) / s
		x = 0.25 * s
		y = (m[1] + m[3]) / s
		z = (m[2] + m[6]) / s
	} else if m[4] > m[8] {
		s := math.Sqrt(1.0+m[4]-m[0]-m[8]) * 2.0
		w = (m[2] - m[6]) / s
		x = (m[1] + m[3]) / s
		y = 0.25 * s
		z = (m[5] + m[7]) / s
	} else {
		s := math.Sqrt(1.0+m[8]-m[0]-m[4]) * 2.0
		w = (m[3] - m[1]) / s
		x = (m[2] + m[6]) / s
		y = (m[5] + m[7]) / s
		z = 0.25 * s
	}
	norm := math.Sqrt(x*x + y*y + z*z + w*w)
	if norm > 0 {
		x, y, z, w = x/norm, y/norm, z/norm, w/norm
	} else {
		w = 1
	}
	return [4]float64{x, y, z, w}
}

func computeMeshBounds(pos []float32) ([3]float64, [3]float64) {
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

func appendGLTFVert(m *gltfMeshData, px, py, pz, nx, ny, nz, u, v float32) {
	m.Positions = append(m.Positions, px, py, pz)
	m.Normals = append(m.Normals, nx, ny, nz)
	m.UVs = append(m.UVs, u, v)
}

// GLBExportOptions controls optional export-time tessellation LOD and output naming.
// Zero values preserve the exact hero default segment counts and path.
type GLBExportOptions struct {
	// MaxError bounds absolute chordal (sagitta) deviation in meters for curved primitives.
	// 0 disables chordal reduction and keeps full hero precision.
	MaxError float64
	// MaxRelError optionally caps chordal error as a fraction of radius (e.g. 0.015 = 1.5%, >= 19 sides)
	// so small circular features (badges, headset rings, hubs) never collapse into visible hexagons.
	MaxRelError float64
	// ThinRadius sets the world radius threshold (meters) below which cylinders simplify to open 4-sided wires.
	// Defaults to MaxError * 2 when 0.
	ThinRadius float64
	// PathSuffix inserts a suffix before the file extension (e.g. "a.glb" + "_game" -> "a_game.glb").
	PathSuffix string
}

func effectiveChordalError(radius float64, opts GLBExportOptions) float64 {
	errLim := opts.MaxError
	if opts.MaxRelError > 0 && radius > 0 {
		relLim := radius * opts.MaxRelError
		if errLim <= 0 || relLim < errLim {
			errLim = relLim
		}
	}
	return errLim
}

func applyGLBPathSuffix(pathStr, suffix string) string {
	if suffix == "" {
		return pathStr
	}
	if dot := strings.LastIndexByte(pathStr, '.'); dot > strings.LastIndexAny(pathStr, `/\`) {
		return pathStr[:dot] + suffix + pathStr[dot:]
	}
	return pathStr + suffix
}

func chordalSegments(defaultSegs, minSegs int, radius, maxError float64) int {
	if maxError <= 0 || radius <= 0 || defaultSegs <= minSegs {
		return defaultSegs
	}
	if maxError >= radius {
		return minSegs
	}
	ang := math.Acos(1.0 - maxError/radius)
	if ang <= 1e-6 {
		return defaultSegs
	}
	n := int(math.Ceil(math.Pi / ang))
	if n < minSegs {
		return minSegs
	}
	if n > defaultSegs {
		return defaultSegs
	}
	return n
}

func maxPropScale(s desktop.Vec3) float64 {
	m := math.Max(math.Abs(s.X), math.Max(math.Abs(s.Y), math.Abs(s.Z)))
	if m <= 0 {
		return 1.0
	}
	return m
}

func maxProfileRadius(profile []desktop.Vec2) float64 {
	var maxR float64
	for _, pt := range profile {
		if r := math.Abs(pt.X); r > maxR {
			maxR = r
		}
	}
	return maxR
}

func maxSweepRadius(packed []desktop.Vec2) float64 {
	var maxR float64
	for i := 1; i < len(packed); i += 2 {
		if r := math.Abs(packed[i].Y); r > maxR {
			maxR = r
		}
	}
	return maxR
}

type sweepSample struct {
	x, y, z, r float64
}

func sweepSampleError(p, a, b sweepSample) float64 {
	dx, dy, dz := b.x-a.x, b.y-a.y, b.z-a.z
	lenSq := dx*dx + dy*dy + dz*dz
	t := 0.0
	if lenSq > 1e-18 {
		t = ((p.x-a.x)*dx + (p.y-a.y)*dy + (p.z-a.z)*dz) / lenSq
		t = math.Max(0, math.Min(1, t))
	}
	ex := p.x - (a.x + dx*t)
	ey := p.y - (a.y + dy*t)
	ez := p.z - (a.z + dz*t)
	posErr := math.Sqrt(ex*ex + ey*ey + ez*ez)
	radErr := math.Abs(p.r - (a.r + (b.r-a.r)*t))
	return math.Max(posErr, radErr)
}

func rdpSweepMark(pts []sweepSample, start, end int, maxErr float64, keep []bool) {
	if end-start <= 1 {
		return
	}
	bestIdx := -1
	bestErr := -1.0
	for i := start + 1; i < end; i++ {
		if e := sweepSampleError(pts[i], pts[start], pts[end]); e > bestErr {
			bestErr = e
			bestIdx = i
		}
	}
	if bestErr > maxErr && bestIdx > start {
		keep[bestIdx] = true
		rdpSweepMark(pts, start, bestIdx, maxErr, keep)
		rdpSweepMark(pts, bestIdx, end, maxErr, keep)
	}
}

// simplifySweepPacked runs 3D+radius Ramer-Douglas-Peucker simplification on a packed sweep spine.
func simplifySweepPacked(packed []desktop.Vec2, maxError float64) []desktop.Vec2 {
	n := len(packed) / 2
	if maxError <= 0 || n <= 2 {
		return packed
	}
	pts := make([]sweepSample, n)
	for i := range n {
		pts[i] = sweepSample{x: packed[i*2].X, y: packed[i*2].Y, z: packed[i*2+1].X, r: packed[i*2+1].Y}
	}
	keep := make([]bool, n)
	keep[0], keep[n-1] = true, true
	rdpSweepMark(pts, 0, n-1, maxError, keep)
	out := make([]desktop.Vec2, 0, len(packed))
	for i := range n {
		if keep[i] {
			out = append(out, packed[i*2], packed[i*2+1])
		}
	}
	return out
}

func buildGLTFSphereMesh(r float64) gltfMeshData {
	return buildGLTFSphereMeshSegs(r, 32, 22)
}

func buildGLTFSphereMeshSegs(r float64, segs, rings int) gltfMeshData {
	var m gltfMeshData
	for i := 0; i <= rings; i++ {
		v := float64(i) / float64(rings)
		phi := v * math.Pi
		sp, cp := math.Sin(phi), math.Cos(phi)
		for j := 0; j <= segs; j++ {
			u := float64(j) / float64(segs)
			theta := u * 2.0 * math.Pi
			st, ct := math.Sin(theta), math.Cos(theta)
			nx, ny, nz := float32(sp*ct), float32(cp), float32(sp*st)
			appendGLTFVert(&m, nx*float32(r), ny*float32(r), nz*float32(r), nx, ny, nz, float32(u), float32(v))
		}
	}
	stride := uint32(segs + 1)
	for i := range uint32(rings) {
		for j := range uint32(segs) {
			a := i*stride + j
			b := a + stride
			// CCW outward winding.
			m.Indices = append(m.Indices, a, a+1, b, b, a+1, b+1)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds(m.Positions)
	return m
}

func buildGLTFCylinderMesh(r, h float64) gltfMeshData {
	return buildGLTFCylinderMeshSegs(r, h, 20, true)
}

func buildGLTFCylinderMeshSegs(r, h float64, segs int, includeCaps bool) gltfMeshData {
	hy := float32(h * 0.5)
	rf := float32(r)
	var m gltfMeshData
	// Side surface
	for j := 0; j <= segs; j++ {
		u := float64(j) / float64(segs)
		ang := u * 2.0 * math.Pi
		nx, nz := float32(math.Cos(ang)), float32(math.Sin(ang))
		appendGLTFVert(&m, nx*rf, -hy, nz*rf, nx, 0, nz, float32(u), 0)
		appendGLTFVert(&m, nx*rf, hy, nz*rf, nx, 0, nz, float32(u), 1)
	}
	for j := range uint32(segs) {
		a := j * 2
		// CCW outward winding.
		m.Indices = append(m.Indices, a, a+1, a+2, a+1, a+3, a+2)
	}
	if !includeCaps {
		m.MinPos, m.MaxPos = computeMeshBounds(m.Positions)
		return m
	}
	// Top and bottom caps
	topCenter := uint32(len(m.Positions) / 3)
	appendGLTFVert(&m, 0, hy, 0, 0, 1, 0, 0.5, 0.5)
	botCenter := uint32(len(m.Positions) / 3)
	appendGLTFVert(&m, 0, -hy, 0, 0, -1, 0, 0.5, 0.5)
	for j := 0; j <= segs; j++ {
		ang := float64(j) / float64(segs) * 2.0 * math.Pi
		cx, cz := float32(math.Cos(ang)), float32(math.Sin(ang))
		tIdx := uint32(len(m.Positions) / 3)
		appendGLTFVert(&m, cx*rf, hy, cz*rf, 0, 1, 0, cx*0.5+0.5, cz*0.5+0.5)
		bIdx := uint32(len(m.Positions) / 3)
		appendGLTFVert(&m, cx*rf, -hy, cz*rf, 0, -1, 0, cx*0.5+0.5, cz*0.5+0.5)
		if j > 0 {
			m.Indices = append(m.Indices, topCenter, tIdx, tIdx-2)
			m.Indices = append(m.Indices, botCenter, bIdx-2, bIdx)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds(m.Positions)
	return m
}

func buildGLTFCapsuleMesh(r, h float64) gltfMeshData {
	return buildGLTFCapsuleMeshSegs(r, h, 20, 7)
}

func buildGLTFCapsuleMeshSegs(r, h float64, segs, hemiRings int) gltfMeshData {
	hy := float32(h * 0.25)
	rf := float32(r)
	var m gltfMeshData
	totalRings := hemiRings*2 + 1
	for i := 0; i <= totalRings; i++ {
		var ny, ringR, yOff float32
		if i <= hemiRings {
			phi := (float64(i) / float64(hemiRings)) * (math.Pi * 0.5)
			ny = float32(math.Cos(phi))
			ringR = float32(math.Sin(phi)) * rf
			yOff = hy + ny*rf
		} else {
			phi := (float64(i-hemiRings-1) / float64(hemiRings)) * (math.Pi * 0.5)
			ny = -float32(math.Sin(phi))
			ringR = float32(math.Cos(phi)) * rf
			yOff = -hy + ny*rf
		}
		v := float32(i) / float32(totalRings)
		for j := 0; j <= segs; j++ {
			u := float64(j) / float64(segs)
			ang := u * 2.0 * math.Pi
			ct, st := float32(math.Cos(ang)), float32(math.Sin(ang))
			nx, nz := ct*float32(math.Sqrt(math.Max(0, float64(1-ny*ny)))), st*float32(math.Sqrt(math.Max(0, float64(1-ny*ny))))
			appendGLTFVert(&m, ct*ringR, yOff, st*ringR, nx, ny, nz, float32(u), v)
		}
	}
	stride := uint32(segs + 1)
	for i := range uint32(totalRings) {
		for j := range uint32(segs) {
			a := i*stride + j
			b := a + stride
			// CCW outward winding.
			m.Indices = append(m.Indices, a, a+1, b, b, a+1, b+1)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds(m.Positions)
	return m
}

func buildGLTFTorusMesh(majR, minR float64) gltfMeshData {
	return buildGLTFTorusMeshSegs(majR, minR, 48, 20)
}

func buildGLTFTorusMeshSegs(majR, minR float64, majSegs, minSegs int) gltfMeshData {
	var m gltfMeshData
	for i := 0; i <= majSegs; i++ {
		u := float64(i) / float64(majSegs)
		theta := u * 2.0 * math.Pi
		ct, st := math.Cos(theta), math.Sin(theta)
		for j := 0; j <= minSegs; j++ {
			v := float64(j) / float64(minSegs)
			phi := v * 2.0 * math.Pi
			cp, sp := math.Cos(phi), math.Sin(phi)
			rr := majR + minR*cp
			px, py, pz := float32(rr*ct), float32(minR*sp), float32(rr*st)
			nx, ny, nz := float32(cp*ct), float32(sp), float32(cp*st)
			appendGLTFVert(&m, px, py, pz, nx, ny, nz, float32(u), float32(v))
		}
	}
	stride := uint32(minSegs + 1)
	for i := range uint32(majSegs) {
		for j := range uint32(minSegs) {
			a := i*stride + j
			b := a + stride
			m.Indices = append(m.Indices, a, a+1, b, b, a+1, b+1)
		}
	}
	m.MinPos, m.MaxPos = computeMeshBounds(m.Positions)
	return m
}

func buildGLTFMeshForProp(p desktop.Prop3D) (desktop.MeshData3D, error) {
	return buildGLTFMeshForPropOpts(p, GLBExportOptions{})
}

func buildGLTFMeshForPropOpts(p desktop.Prop3D, opts GLBExportOptions) (desktop.MeshData3D, error) {
	md, err := buildGLTFMeshForPropRawOpts(p, opts)
	if err != nil {
		return desktop.MeshData3D{}, err
	}
	return desktop.ApplyMeshDeform(md, p.MeshDeform), nil
}

func buildGLTFMeshForPropRawOpts(p desktop.Prop3D, opts GLBExportOptions) (desktop.MeshData3D, error) {
	sc := maxPropScale(p.Scale)
	switch p.MeshKind {
	case desktop.WorldPrimBox:
		return desktop.BuildBoxMeshData(p.MeshSize.X, p.MeshSize.Y, p.MeshSize.Z), nil
	case desktop.WorldPrimSphere:
		r := math.Max(0.001, p.MeshSize.X)
		errLim := effectiveChordalError(r*sc, opts)
		segs := chordalSegments(32, 8, r*sc, errLim)
		rings := 22
		if errLim > 0 {
			rings = max(6, (segs*22+16)/32)
		}
		m := buildGLTFSphereMeshSegs(r, segs, rings)
		return desktop.MeshData3D{Positions: m.Positions, Normals: m.Normals, UVs: m.UVs, Indices: m.Indices, MinPos: m.MinPos, MaxPos: m.MaxPos}, nil
	case desktop.WorldPrimCylinder:
		r := math.Max(0.001, p.MeshSize.X)
		h := math.Max(0.001, p.MeshSize.Y)
		worldR := r * sc
		thinR := opts.ThinRadius
		if thinR <= 0 && opts.MaxError > 0 {
			thinR = opts.MaxError * 2.0
		}
		thin := thinR > 0 && worldR <= thinR+1e-6
		minSegs := 6
		errLim := effectiveChordalError(worldR, opts)
		if thin {
			minSegs = 4
			errLim = opts.MaxError
			if errLim <= 0 {
				errLim = worldR
			}
		}
		segs := chordalSegments(20, minSegs, worldR, errLim)
		m := buildGLTFCylinderMeshSegs(r, h, segs, !thin)
		return desktop.MeshData3D{Positions: m.Positions, Normals: m.Normals, UVs: m.UVs, Indices: m.Indices, MinPos: m.MinPos, MaxPos: m.MaxPos}, nil
	case desktop.WorldPrimCapsule:
		r := math.Max(0.001, p.MeshSize.X)
		h := math.Max(0.001, p.MeshSize.Y)
		errLim := effectiveChordalError(r*sc, opts)
		segs := chordalSegments(20, 6, r*sc, errLim)
		hemiRings := 7
		if errLim > 0 {
			hemiRings = max(3, (segs*7+10)/20)
		}
		m := buildGLTFCapsuleMeshSegs(r, h, segs, hemiRings)
		return desktop.MeshData3D{Positions: m.Positions, Normals: m.Normals, UVs: m.UVs, Indices: m.Indices, MinPos: m.MinPos, MaxPos: m.MaxPos}, nil
	case desktop.WorldPrimTorus:
		majR := math.Max(0.001, p.MeshSize.X)
		minR := math.Max(0.001, p.MeshSize.Y)
		minTubeSegs := 5
		if opts.MaxError > 0 && minR*sc <= opts.MaxError*1.2 {
			minTubeSegs = 4
		}
		majErr := effectiveChordalError((majR+minR)*sc, opts)
		minErr := opts.MaxError
		majSegs := chordalSegments(48, 8, (majR+minR)*sc, majErr)
		minSegs := chordalSegments(20, minTubeSegs, minR*sc, minErr)
		m := buildGLTFTorusMeshSegs(majR, minR, majSegs, minSegs)
		return desktop.MeshData3D{Positions: m.Positions, Normals: m.Normals, UVs: m.UVs, Indices: m.Indices, MinPos: m.MinPos, MaxPos: m.MaxPos}, nil
	case desktop.WorldPrimBevel:
		rad := p.MeshRadius
		if opts.MaxError > 0 && rad*sc <= opts.MaxError*2.0 {
			rad = 0
		}
		m := desktop.BuildBevelMeshData(p.MeshSize.X, p.MeshSize.Y, p.MeshSize.Z, rad)
		if rad > 1e-6 {
			uOff := float32(p.Pos.X*0.73 + p.Pos.Z*0.47)
			vOff := float32(p.Pos.Y*0.89 + p.Pos.X*0.31 + p.Pos.Z*0.23)
			for i := 0; i+1 < len(m.UVs); i += 2 {
				m.UVs[i] += uOff
				m.UVs[i+1] += vOff
			}
		}
		return m, nil
	case desktop.WorldPrimLathe:
		segs := p.MeshSegments
		if segs > 8 && (opts.MaxError > 0 || opts.MaxRelError > 0) {
			worldR := maxProfileRadius(p.MeshProfile) * sc
			errLim := effectiveChordalError(worldR, opts)
			minSegs := 8
			if opts.MaxError > 0 && opts.MaxRelError == 0 && worldR <= opts.MaxError*5.0 {
				minSegs = 6
			}
			segs = chordalSegments(segs, minSegs, worldR, errLim)
		}
		return desktop.BuildLatheMeshData(p.MeshProfile, segs), nil
	case desktop.WorldPrimExtrude:
		m := desktop.BuildExtrudeMeshDataWithUV(p.MeshProfile, p.MeshHoles, p.MeshSize.Z, p.MeshUVMode == 1)
		if p.MeshUVMode == 0 {
			wallUOff := float32(p.Pos.Z*0.61 + p.Pos.Y*0.37)
			wallVOff := float32(p.Pos.X + p.Pos.Z*0.43)
			capUOff := float32(p.Pos.X*0.67 + p.Pos.Z*0.41)
			capVOff := float32(p.Pos.Y*0.79 + p.Pos.X*0.53)
			vertCount := len(m.UVs) / 2
			for i := range vertCount {
				if i*3+2 < len(m.Normals) && math.Abs(float64(m.Normals[i*3+2])) < 0.5 {
					m.UVs[i*2] += wallUOff
					m.UVs[i*2+1] += wallVOff
				} else {
					m.UVs[i*2] += capUOff
					m.UVs[i*2+1] += capVOff
				}
			}
		}
		return m, nil
	case desktop.WorldPrimSweep:
		segs := p.MeshSegments
		prof := p.MeshProfile
		if opts.MaxError > 0 {
			prof = simplifySweepPacked(prof, opts.MaxError/sc)
			if segs > 6 {
				segs = chordalSegments(segs, 6, maxSweepRadius(prof)*sc, opts.MaxError)
			}
		}
		return desktop.BuildSweepMeshData(prof, segs), nil
	case desktop.WorldPrimSweepProfile:
		return desktop.BuildSweepProfileMeshData(p.MeshProfile, p.MeshHoles), nil
	case desktop.WorldPrimLoft:
		return desktop.BuildLoftMeshData(p.MeshHoles, p.MeshProfile), nil
	case desktop.WorldPrimPatch:
		return desktop.BuildPatchMeshData(p.MeshSize.X, p.MeshSize.Y, p.MeshSegments, p.MeshProfile), nil
	case desktop.WorldPrimSurface:
		return desktop.BuildSurfaceMeshData(p.MeshHoles), nil
	default:
		return desktop.MeshData3D{}, fmt.Errorf("unsupported Mesh3D kind %d in glTF export", p.MeshKind)
	}
}

type gltfDoc struct {
	Asset          map[string]string `json:"asset"`
	ExtensionsUsed []string          `json:"extensionsUsed,omitempty"`
	Scene          int               `json:"scene"`
	Scenes         []map[string]any  `json:"scenes"`
	Nodes          []map[string]any  `json:"nodes"`
	Meshes         []map[string]any  `json:"meshes"`
	Materials      []map[string]any  `json:"materials"`
	Textures       []map[string]any  `json:"textures,omitempty"`
	Samplers       []map[string]any  `json:"samplers,omitempty"`
	Images         []map[string]any  `json:"images,omitempty"`
	Buffers        []map[string]any  `json:"buffers"`
	BufferViews    []map[string]any  `json:"bufferViews"`
	Accessors      []map[string]any  `json:"accessors"`
}

type mrTexKey struct {
	roughHandle uint32
	metalHandle uint32
	defRough    uint8
	defMetal    uint8
}

type gltfAccessorKey struct {
	typ           string
	componentType int
	data          string
}

type glbEncoder struct {
	doc                  gltfDoc
	bin                  bytes.Buffer
	texMap               map[uint32]glbTexture
	texIndex             map[uint32]int
	texHasAlpha          map[uint32]bool
	mrTexIndex           map[mrTexKey]int
	matIndex             map[desktop.Material3D]int
	accIndex             map[gltfAccessorKey]int
	usesTextureTransform bool
	opts                 GLBExportOptions
}

func (e *glbEncoder) textureHasTransparency(handle uint32) bool {
	if handle == 0 {
		return false
	}
	if e.texHasAlpha != nil {
		if v, ok := e.texHasAlpha[handle]; ok {
			return v
		}
	}
	tex, ok := e.texMap[handle]
	hasAlpha := false
	if ok {
		for i := 3; i < len(tex.RGBA); i += 4 {
			if tex.RGBA[i] < 255 {
				hasAlpha = true
				break
			}
		}
	}
	if e.texHasAlpha == nil {
		e.texHasAlpha = make(map[uint32]bool)
	}
	e.texHasAlpha[handle] = hasAlpha
	return hasAlpha
}

func (e *glbEncoder) padBin4() {
	for e.bin.Len()%4 != 0 {
		e.bin.WriteByte(0)
	}
}

func (e *glbEncoder) addBufferView(data []byte, target int) int {
	e.padBin4()
	off := e.bin.Len()
	e.bin.Write(data)
	bv := map[string]any{
		"buffer":     0,
		"byteOffset": off,
		"byteLength": len(data),
	}
	if target != 0 {
		bv["target"] = target
	}
	idx := len(e.doc.BufferViews)
	e.doc.BufferViews = append(e.doc.BufferViews, bv)
	return idx
}

// addAccessor stores data once: identical geometry shares one accessor, and each
// bufferView keeps a single accessor so vertex attributes need no byteStride.
func (e *glbEncoder) addAccessor(data []byte, target, componentType, count int, typ string, extra map[string]any) int {
	key := gltfAccessorKey{typ: typ, componentType: componentType, data: string(data)}
	if idx, ok := e.accIndex[key]; ok {
		return idx
	}
	acc := map[string]any{
		"bufferView":    e.addBufferView(data, target),
		"componentType": componentType,
		"count":         count,
		"type":          typ,
	}
	maps.Copy(acc, extra)
	idx := len(e.doc.Accessors)
	e.doc.Accessors = append(e.doc.Accessors, acc)
	e.accIndex[key] = idx
	return idx
}

func (e *glbEncoder) addImagePNG(w, h int, rgba []byte) (int, bool) {
	img := &image.NRGBA{
		Pix:    rgba[:w*h*4],
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	var pngBuf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&pngBuf, img); err != nil {
		return 0, false
	}
	bvIdx := e.addBufferView(pngBuf.Bytes(), 0)
	imgIdx := len(e.doc.Images)
	e.doc.Images = append(e.doc.Images, map[string]any{
		"bufferView": bvIdx,
		"mimeType":   "image/png",
	})
	texIdx := len(e.doc.Textures)
	if len(e.doc.Samplers) == 0 {
		// Explicit trilinear mipmap sampler prevents shimmering/aliasing on thin meshes during camera orbit.
		e.doc.Samplers = append(e.doc.Samplers, map[string]any{
			"magFilter": 9729,  // LINEAR
			"minFilter": 9987,  // LINEAR_MIPMAP_LINEAR
			"wrapS":     10497, // REPEAT
			"wrapT":     10497, // REPEAT
		})
	}
	e.doc.Textures = append(e.doc.Textures, map[string]any{
		"source":  imgIdx,
		"sampler": 0,
	})
	return texIdx, true
}

func (e *glbEncoder) internTexture(handle uint32) (int, bool) {
	if handle == 0 {
		return 0, false
	}
	if idx, ok := e.texIndex[handle]; ok {
		return idx, true
	}
	tex, ok := e.texMap[handle]
	if !ok || tex.Width <= 0 || tex.Height <= 0 || len(tex.RGBA) < tex.Width*tex.Height*4 {
		return 0, false
	}
	texIdx, ok := e.addImagePNG(tex.Width, tex.Height, tex.RGBA)
	if !ok {
		return 0, false
	}
	e.texIndex[handle] = texIdx
	return texIdx, true
}

// A normal map's alpha is Ease's detail weight. glTF has no use for it, so it is written opaque.
func (e *glbEncoder) internNormalTexture(handle uint32) (int, bool) {
	if idx, ok := e.texIndex[handle]; ok {
		return idx, true
	}
	if !e.textureHasTransparency(handle) {
		return e.internTexture(handle)
	}
	tex := e.texMap[handle]
	opaque := slices.Clone(tex.RGBA)
	for i := 3; i < len(opaque); i += 4 {
		opaque[i] = 255
	}
	idx, ok := e.addImagePNG(tex.Width, tex.Height, opaque)
	if ok {
		e.texIndex[handle] = idx
	}
	return idx, ok
}

func (e *glbEncoder) internMetallicRoughnessTexture(roughHandle, metalHandle uint32, scalarRough, scalarMetal float64) (int, bool) {
	if roughHandle == 0 && metalHandle == 0 {
		return 0, false
	}
	defR := uint8(math.Round(math.Max(0, math.Min(1, scalarRough)) * 255.0))
	defM := uint8(math.Round(math.Max(0, math.Min(1, scalarMetal)) * 255.0))
	key := mrTexKey{roughHandle: roughHandle, metalHandle: metalHandle, defRough: defR, defMetal: defM}
	if e.mrTexIndex != nil {
		if idx, ok := e.mrTexIndex[key]; ok {
			return idx, true
		}
	}
	rTex, hasR := e.texMap[roughHandle]
	if !hasR || rTex.Width <= 0 || rTex.Height <= 0 || len(rTex.RGBA) < rTex.Width*rTex.Height*4 {
		hasR = false
	}
	mTex, hasM := e.texMap[metalHandle]
	if !hasM || mTex.Width <= 0 || mTex.Height <= 0 || len(mTex.RGBA) < mTex.Width*mTex.Height*4 {
		hasM = false
	}
	if !hasR && !hasM {
		return 0, false
	}
	w, h := rTex.Width, rTex.Height
	if !hasR {
		w, h = mTex.Width, mTex.Height
	}
	rgba := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			off := (y*w + x) * 4
			gVal := defR
			if hasR {
				gVal = rTex.RGBA[off+1]
			}
			bVal := defM
			if hasM {
				sx := x * mTex.Width / w
				sy := y * mTex.Height / h
				bVal = mTex.RGBA[(sy*mTex.Width+sx)*4+2]
			}
			rgba[off] = 255
			rgba[off+1] = gVal
			rgba[off+2] = bVal
			rgba[off+3] = 255
		}
	}
	texIdx, ok := e.addImagePNG(w, h, rgba)
	if !ok {
		return 0, false
	}
	if e.mrTexIndex == nil {
		e.mrTexIndex = make(map[mrTexKey]int)
	}
	e.mrTexIndex[key] = texIdx
	return texIdx, true
}

func (e *glbEncoder) internMaterial(mat desktop.Material3D) int {
	// Renderer-only fields must neither split materials nor embed images.
	mat.DetailNormalMap, mat.DetailRoughnessMap, mat.HeightMap = 0, 0, 0
	mat.DetailScale, mat.ParallaxDepth = 0, 0
	mat.Shader = ""
	if idx, ok := e.matIndex[mat]; ok {
		return idx
	}
	roughFactor := math.Max(0, math.Min(1, mat.Roughness))
	metalFactor := math.Max(0, math.Min(1, mat.Metalness))
	pbr := map[string]any{
		"baseColorFactor": []float64{
			srgbToLinear(mat.Color.R),
			srgbToLinear(mat.Color.G),
			srgbToLinear(mat.Color.B),
			math.Max(0, math.Min(1, mat.Opacity)),
		},
		"roughnessFactor": roughFactor,
		"metallicFactor":  metalFactor,
	}
	ux, uy := mat.UVScale.X, mat.UVScale.Y
	if ux == 0 && uy == 0 {
		ux, uy = 1, 1
	}
	hasUVScale := ux != 1.0 || uy != 1.0
	addTexInfo := func(texIdx int) map[string]any {
		info := map[string]any{"index": texIdx}
		if hasUVScale {
			info["extensions"] = map[string]any{
				"KHR_texture_transform": map[string]any{
					"scale": []float64{ux, uy},
				},
			}
			e.usesTextureTransform = true
		}
		return info
	}
	if texIdx, ok := e.internTexture(mat.Texture); ok {
		pbr["baseColorTexture"] = addTexInfo(texIdx)
	}
	if mrIdx, ok := e.internMetallicRoughnessTexture(mat.RoughnessMap, mat.MetalnessMap, mat.Roughness, mat.Metalness); ok {
		pbr["metallicRoughnessTexture"] = addTexInfo(mrIdx)
		pbr["roughnessFactor"] = 1.0
		pbr["metallicFactor"] = 1.0
	}
	m := map[string]any{
		"pbrMetallicRoughness": pbr,
	}
	if normIdx, ok := e.internNormalTexture(mat.NormalMap); ok {
		m["normalTexture"] = addTexInfo(normIdx)
	}
	emIdx, hasEmTex := e.internTexture(mat.EmissiveMap)
	if hasEmTex {
		m["emissiveTexture"] = addTexInfo(emIdx)
	}
	if mat.Name != "" {
		m["name"] = mat.Name
	}
	cutout := mat.AlphaMode == desktop.AlphaMask ||
		(mat.AlphaMode == desktop.AlphaAuto && mat.Opacity >= 1.0 && mat.Texture != 0 && e.textureHasTransparency(mat.Texture))
	switch {
	case cutout:
		m["alphaMode"] = "MASK"
		m["alphaCutoff"] = 0.5
		m["doubleSided"] = true
	case mat.AlphaMode == desktop.AlphaBlend || (mat.AlphaMode == desktop.AlphaAuto && mat.Opacity < 1.0):
		m["alphaMode"] = "BLEND"
	}
	if mat.DoubleSided != 0 {
		m["doubleSided"] = true
	}
	hasEmColor := mat.Emissive.R > 0 || mat.Emissive.G > 0 || mat.Emissive.B > 0
	if mat.Glow > 0 && hasEmColor {
		m["emissiveFactor"] = []float64{
			math.Min(1, srgbToLinear(mat.Emissive.R)*mat.Glow),
			math.Min(1, srgbToLinear(mat.Emissive.G)*mat.Glow),
			math.Min(1, srgbToLinear(mat.Emissive.B)*mat.Glow),
		}
	} else if hasEmTex {
		scale := 1.0
		if mat.Glow > 0 {
			scale = math.Min(1, mat.Glow)
		}
		m["emissiveFactor"] = []float64{scale, scale, scale}
	}
	idx := len(e.doc.Materials)
	e.doc.Materials = append(e.doc.Materials, m)
	e.matIndex[mat] = idx
	return idx
}

func encodeFloat32Slice(vals []float32) []byte {
	buf := make([]byte, len(vals)*4)
	for i, v := range vals {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

func encodeUint32Slice(vals []uint32) []byte {
	buf := make([]byte, len(vals)*4)
	for i, v := range vals {
		binary.LittleEndian.PutUint32(buf[i*4:], v)
	}
	return buf
}

func encodeUint16Slice(vals []uint32) []byte {
	buf := make([]byte, len(vals)*2)
	for i, v := range vals {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
	}
	return buf
}

// encodeUnorm8RGBA packs RGB float triples in [0,1] into opaque RGBA8.
func encodeUnorm8RGBA(rgb []float32) []byte {
	buf := make([]byte, 0, len(rgb)/3*4)
	for i := 0; i+2 < len(rgb); i += 3 {
		for _, v := range rgb[i : i+3] {
			buf = append(buf, uint8(math.Round(math.Max(0, math.Min(1, float64(v)))*255)))
		}
		buf = append(buf, 255)
	}
	return buf
}

func computeMeshTangents(md desktop.MeshData3D) []float32 {
	vCount := len(md.Positions) / 3
	tan1 := make([][3]float64, vCount)
	tan2 := make([][3]float64, vCount)
	for i := 0; i+2 < len(md.Indices); i += 3 {
		i0, i1, i2 := int(md.Indices[i]), int(md.Indices[i+1]), int(md.Indices[i+2])
		if i0 >= vCount || i1 >= vCount || i2 >= vCount {
			continue
		}
		x1 := float64(md.Positions[i1*3] - md.Positions[i0*3])
		x2 := float64(md.Positions[i2*3] - md.Positions[i0*3])
		y1 := float64(md.Positions[i1*3+1] - md.Positions[i0*3+1])
		y2 := float64(md.Positions[i2*3+1] - md.Positions[i0*3+1])
		z1 := float64(md.Positions[i1*3+2] - md.Positions[i0*3+2])
		z2 := float64(md.Positions[i2*3+2] - md.Positions[i0*3+2])

		s1 := float64(md.UVs[i1*2] - md.UVs[i0*2])
		s2 := float64(md.UVs[i2*2] - md.UVs[i0*2])
		t1 := float64(md.UVs[i1*2+1] - md.UVs[i0*2+1])
		t2 := float64(md.UVs[i2*2+1] - md.UVs[i0*2+1])

		det := s1*t2 - s2*t1
		if math.Abs(det) < 1e-12 {
			continue
		}
		r := 1.0 / det
		sx, sy, sz := (t2*x1-t1*x2)*r, (t2*y1-t1*y2)*r, (t2*z1-t1*z2)*r
		tx, ty, tz := (s1*x2-s2*x1)*r, (s1*y2-s2*y1)*r, (s1*z2-s2*z1)*r
		for _, idx := range [3]int{i0, i1, i2} {
			tan1[idx][0] += sx
			tan1[idx][1] += sy
			tan1[idx][2] += sz
			tan2[idx][0] += tx
			tan2[idx][1] += ty
			tan2[idx][2] += tz
		}
	}
	out := make([]float32, vCount*4)
	for i := range vCount {
		nx, ny, nz := float64(md.Normals[i*3]), float64(md.Normals[i*3+1]), float64(md.Normals[i*3+2])
		t := tan1[i]
		// Gram-Schmidt orthogonalize T against N.
		dot := nx*t[0] + ny*t[1] + nz*t[2]
		tx, ty, tz := t[0]-nx*dot, t[1]-ny*dot, t[2]-nz*dot
		tl := math.Sqrt(tx*tx + ty*ty + tz*tz)
		if tl < 1e-9 {
			// Deterministic fallback orthogonal tangent when UVs are degenerate.
			if math.Abs(nx) < 0.9 {
				tx, ty, tz = 0, nz, -ny
			} else {
				tx, ty, tz = -nz, 0, nx
			}
			tl = math.Sqrt(tx*tx + ty*ty + tz*tz)
			if tl < 1e-9 {
				tx, ty, tz, tl = 1, 0, 0, 1
			}
		}
		tx, ty, tz = tx/tl, ty/tl, tz/tl
		// Handedness: glTF normal maps are +Y up (toward decreasing V), so cross(N, T) * w opposes dP/dV.
		cx := ny*tz - nz*ty
		cy := nz*tx - nx*tz
		cz := nx*ty - ny*tx
		w := -1.0
		if cx*tan2[i][0]+cy*tan2[i][1]+cz*tan2[i][2] < 0 {
			w = 1.0
		}
		out[i*4] = float32(tx)
		out[i*4+1] = float32(ty)
		out[i*4+2] = float32(tz)
		out[i*4+3] = float32(w)
	}
	return out
}

// computeMeshVertexAO estimates per-vertex occlusion in [0.64..1.0] from local
// crease concavity (neighbor edges bending toward +N) and subtle hemisphere darkening.
func computeMeshVertexAO(md desktop.MeshData3D) []float32 {
	vCount := len(md.Positions) / 3
	acc := make([]float64, vCount)
	cnt := make([]float64, vCount)
	addEdge := func(a, b int) {
		dx := float64(md.Positions[b*3] - md.Positions[a*3])
		dy := float64(md.Positions[b*3+1] - md.Positions[a*3+1])
		dz := float64(md.Positions[b*3+2] - md.Positions[a*3+2])
		dl := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if dl < 1e-6 {
			return
		}
		nx, ny, nz := float64(md.Normals[a*3]), float64(md.Normals[a*3+1]), float64(md.Normals[a*3+2])
		// Positive dot means neighbor lies in front of the surface (concave crease -> occluded).
		d := (dx*nx + dy*ny + dz*nz) / dl
		if d > 0 {
			acc[a] += d
		}
		cnt[a] += 1.0
	}
	for i := 0; i+2 < len(md.Indices); i += 3 {
		i0, i1, i2 := int(md.Indices[i]), int(md.Indices[i+1]), int(md.Indices[i+2])
		if i0 >= vCount || i1 >= vCount || i2 >= vCount {
			continue
		}
		addEdge(i0, i1)
		addEdge(i0, i2)
		addEdge(i1, i0)
		addEdge(i1, i2)
		addEdge(i2, i0)
		addEdge(i2, i1)
	}
	spanY := math.Max(1e-6, md.MaxPos[1]-md.MinPos[1])
	out := make([]float32, vCount*3)
	for i := range vCount {
		concav := 0.0
		if cnt[i] > 0 {
			concav = math.Min(1.0, (acc[i]/cnt[i])*1.6)
		}
		ny := float64(md.Normals[i*3+1])
		hemi := math.Max(0.0, -ny) * 0.14
		hNorm := math.Max(0.0, math.Min(1.0, (float64(md.Positions[i*3+1])-md.MinPos[1])/spanY))
		baseAO := (1.0 - hNorm) * (1.0 - hNorm) * 0.24
		ao := float32(math.Max(0.54, math.Min(1.0, 1.0-concav*0.28-hemi-baseAO)))
		out[i*3] = ao
		out[i*3+1] = ao
		out[i*3+2] = ao
	}
	return out
}

func (e *glbEncoder) addMesh(p desktop.Prop3D, matIdx int) (int, error) {
	md, err := buildGLTFMeshForPropOpts(p, e.opts)
	if err != nil {
		return 0, err
	}
	vCount := len(md.Positions) / 3

	attrs := map[string]int{
		"POSITION": e.addAccessor(encodeFloat32Slice(md.Positions), 34962, 5126, vCount, "VEC3", map[string]any{
			"min": []float64{md.MinPos[0], md.MinPos[1], md.MinPos[2]},
			"max": []float64{md.MaxPos[0], md.MaxPos[1], md.MaxPos[2]},
		}),
		"NORMAL":     e.addAccessor(encodeFloat32Slice(md.Normals), 34962, 5126, vCount, "VEC3", nil),
		"TEXCOORD_0": e.addAccessor(encodeFloat32Slice(md.UVs), 34962, 5126, vCount, "VEC2", nil),
	}
	if p.Material.NormalMap != 0 {
		attrs["TANGENT"] = e.addAccessor(encodeFloat32Slice(computeMeshTangents(md)), 34962, 5126, vCount, "VEC4", nil)
	}
	// Cutout surfaces are decals: AO from their own small bounds would not match what they cover.
	decal := p.MeshKind == desktop.WorldPrimSurface && e.textureHasTransparency(p.Material.Texture)
	if p.Material.Glow <= 0 && p.Material.EmissiveMap == 0 && !decal {
		// Normalized RGBA8: 4 bytes per vertex, finer than any 8-bit display step.
		attrs["COLOR_0"] = e.addAccessor(encodeUnorm8RGBA(computeMeshVertexAO(md)), 34962, 5121, vCount, "VEC4", map[string]any{"normalized": true})
	}

	// 65535 is the primitive-restart value, so 16-bit indices stop one vertex short of it.
	idxData, idxType := encodeUint32Slice(md.Indices), 5125 // UNSIGNED_INT
	if vCount <= math.MaxUint16 {
		idxData, idxType = encodeUint16Slice(md.Indices), 5123 // UNSIGNED_SHORT
	}
	idxAcc := e.addAccessor(idxData, 34963, idxType, len(md.Indices), "SCALAR", nil)

	meshIdx := len(e.doc.Meshes)
	meshObj := map[string]any{
		"primitives": []map[string]any{
			{
				"attributes": attrs,
				"indices":    idxAcc,
				"material":   matIdx,
			},
		},
	}
	if p.Name != "" {
		meshObj["name"] = p.Name
	}
	e.doc.Meshes = append(e.doc.Meshes, meshObj)
	return meshIdx, nil
}

func normalizeVec3F32(v desktop.Vec3) desktop.Vec3 {
	return desktop.Vec3{
		X: float64(float32(v.X)),
		Y: float64(float32(v.Y)),
		Z: float64(float32(v.Z)),
	}
}

func normalizeProp3DF32(p desktop.Prop3D) desktop.Prop3D {
	p.MeshSize = normalizeVec3F32(p.MeshSize)
	p.MeshRadius = float64(float32(p.MeshRadius))
	if len(p.MeshProfile) > 0 {
		prof := make([]desktop.Vec2, len(p.MeshProfile))
		for i, pt := range p.MeshProfile {
			prof[i] = desktop.Vec2{X: float64(float32(pt.X)), Y: float64(float32(pt.Y))}
		}
		p.MeshProfile = prof
	}
	if len(p.MeshHoles) > 0 {
		holes := make([][]desktop.Vec2, len(p.MeshHoles))
		for hi, h := range p.MeshHoles {
			ring := make([]desktop.Vec2, len(h))
			for i, pt := range h {
				ring[i] = desktop.Vec2{X: float64(float32(pt.X)), Y: float64(float32(pt.Y))}
			}
			holes[hi] = ring
		}
		p.MeshHoles = holes
	}
	p.Pos = normalizeVec3F32(p.Pos)
	p.Rot = normalizeVec3F32(p.Rot)
	p.Scale = normalizeVec3F32(p.Scale)
	p.Material.Roughness = float64(float32(p.Material.Roughness))
	p.Material.Metalness = float64(float32(p.Material.Metalness))
	p.Material.Glow = float64(float32(p.Material.Glow))
	p.Material.Opacity = float64(float32(p.Material.Opacity))
	if p.Material.UVScale.X == 0 && p.Material.UVScale.Y == 0 {
		p.Material.UVScale = desktop.Vec2{X: 1, Y: 1}
	} else {
		p.Material.UVScale = desktop.Vec2{
			X: float64(float32(p.Material.UVScale.X)),
			Y: float64(float32(p.Material.UVScale.Y)),
		}
	}
	return p
}

func (e *glbEncoder) addPropNode(p desktop.Prop3D) (int, error) {
	p = normalizeProp3DF32(p)
	matIdx := e.internMaterial(p.Material)
	meshIdx, err := e.addMesh(p, matIdx)
	if err != nil {
		return 0, err
	}
	q := easeEulerToGLTFQuat(p.Rot)
	node := map[string]any{
		"mesh":        meshIdx,
		"translation": []float64{p.Pos.X, p.Pos.Y, p.Pos.Z},
		"rotation":    []float64{q[0], q[1], q[2], q[3]},
		"scale":       []float64{p.Scale.X, p.Scale.Y, p.Scale.Z},
	}
	if p.Name != "" {
		node["name"] = p.Name
	}
	idx := len(e.doc.Nodes)
	e.doc.Nodes = append(e.doc.Nodes, node)
	return idx, nil
}

func (e *glbEncoder) addGroupNode(g glbGroup) (int, error) {
	g.Pos = normalizeVec3F32(g.Pos)
	g.Rot = normalizeVec3F32(g.Rot)
	g.Scale = normalizeVec3F32(g.Scale)
	q := easeEulerToGLTFQuat(g.Rot)
	var children []int
	for _, p := range g.Props {
		id, err := e.addPropNode(p)
		if err != nil {
			return 0, err
		}
		children = append(children, id)
	}
	for _, sub := range g.Groups {
		id, err := e.addGroupNode(sub)
		if err != nil {
			return 0, err
		}
		children = append(children, id)
	}
	node := map[string]any{
		"translation": []float64{g.Pos.X, g.Pos.Y, g.Pos.Z},
		"rotation":    []float64{q[0], q[1], q[2], q[3]},
		"scale":       []float64{g.Scale.X, g.Scale.Y, g.Scale.Z},
	}
	if g.Name != "" {
		node["name"] = g.Name
	}
	if len(children) > 0 {
		node["children"] = children
	}
	idx := len(e.doc.Nodes)
	e.doc.Nodes = append(e.doc.Nodes, node)
	return idx, nil
}

func encodeWorld3DToGLB(scene glbScene, textures map[uint32]glbTexture) ([]byte, error) {
	return encodeWorld3DToGLBWithOptions(scene, textures, GLBExportOptions{})
}

func encodeWorld3DToGLBWithOptions(scene glbScene, textures map[uint32]glbTexture, opts GLBExportOptions) ([]byte, error) {
	enc := &glbEncoder{
		doc: gltfDoc{
			Asset: map[string]string{"version": "2.0", "generator": "ease-lang"},
			Scene: 0,
		},
		texMap:   textures,
		texIndex: make(map[uint32]int),
		matIndex: make(map[desktop.Material3D]int),
		accIndex: make(map[gltfAccessorKey]int),
		opts:     opts,
	}
	var rootNodes []int
	for _, p := range scene.Props {
		id, err := enc.addPropNode(p)
		if err != nil {
			return nil, err
		}
		rootNodes = append(rootNodes, id)
	}
	for _, g := range scene.Groups {
		id, err := enc.addGroupNode(g)
		if err != nil {
			return nil, err
		}
		rootNodes = append(rootNodes, id)
	}
	if rootNodes == nil {
		rootNodes = []int{}
	}
	enc.doc.Scenes = []map[string]any{{"nodes": rootNodes}}
	enc.padBin4()
	enc.doc.Buffers = []map[string]any{{"byteLength": enc.bin.Len()}}
	if enc.usesTextureTransform {
		enc.doc.ExtensionsUsed = []string{"KHR_texture_transform"}
	}

	jsonBytes, err := json.Marshal(enc.doc)
	if err != nil {
		return nil, err
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}

	totalLen := 12 + 8 + len(jsonBytes) + 8 + enc.bin.Len()
	var out bytes.Buffer
	out.Grow(totalLen)
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x46546C67)) // "glTF"
	_ = binary.Write(&out, binary.LittleEndian, uint32(2))          // version 2
	_ = binary.Write(&out, binary.LittleEndian, uint32(totalLen))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(jsonBytes)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x4E4F534A)) // "JSON"
	out.Write(jsonBytes)
	_ = binary.Write(&out, binary.LittleEndian, uint32(enc.bin.Len()))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x004E4942)) // "BIN\0"
	out.Write(enc.bin.Bytes())
	return out.Bytes(), nil
}

func encodeGridToPNG(g *GridValue) ([]byte, error) {
	w, h := g.Width, g.Height
	if g.Cells != nil && g.Cells.Len() > 0 {
		if _, isRec := g.Cells.At(0).(*RecordValue); isRec {
			_, _, pix := unpackGridRGBA(g)
			img := &image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
			var buf bytes.Buffer
			err := png.Encode(&buf, img)
			return buf.Bytes(), err
		}
	}
	pix := make([]byte, w*h)
	if g.Cells != nil {
		g.Cells.ForEach(func(i int, v Value) bool {
			if i >= w*h {
				return false
			}
			pix[i] = clampByte(v, 0)
			return true
		})
	}
	img := &image.Gray{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func encodeF64GridToGrayPNG(raw []byte, w, h int) ([]byte, error) {
	pix := make([]byte, w*h)
	for i := range w * h {
		v := math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8 : i*8+8]))
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		iv := int(math.Round(v))
		if iv < 0 {
			iv = 0
		} else if iv > 255 {
			iv = 255
		}
		pix[i] = byte(iv)
	}
	img := &image.Gray{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}
