package desktop

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"slices"
	"strings"
)

// GLBMeshIssue reports normal, winding, or attribute problems found in a glTF mesh primitive.
type GLBMeshIssue struct {
	Node              string  `json:"node"`
	Mesh              int     `json:"mesh"`
	Primitive         int     `json:"primitive"`
	Triangles         int     `json:"triangles"`
	BadNormalDots     int     `json:"bad_normal_dots"`
	ZeroLengthNormals int     `json:"zero_length_normals"`
	MinNormalDot      float64 `json:"min_normal_dot"`
	HasNormals        bool    `json:"has_normals"`
	HasUVs            bool    `json:"has_uvs"`
}

// GLBMaterialInfo summarizes a glTF material for inspection reports.
type GLBMaterialInfo struct {
	Name        string `json:"name"`
	AlphaMode   string `json:"alpha_mode"`
	DoubleSided bool   `json:"double_sided"`
	HasBaseTex  bool   `json:"has_base_tex"`
	HasMRTex    bool   `json:"has_mr_tex"`
	HasNormTex  bool   `json:"has_norm_tex"`
}

// GLBImageInfo summarizes an embedded glTF image.
type GLBImageInfo struct {
	Index  int    `json:"index"`
	Mime   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
}

// GLBNodeTriStat records triangle count for a single glTF mesh primitive instance.
type GLBNodeTriStat struct {
	Node      string `json:"node"`
	Mesh      int    `json:"mesh"`
	Triangles int    `json:"triangles"`
}

// GLBTriGroup aggregates triangle counts across numbered sibling nodes (e.g. *_spoke_*).
type GLBTriGroup struct {
	Key       string `json:"key"`
	Count     int    `json:"count"`
	Triangles int    `json:"triangles"`
}

// GLBBudget defines optional maximum asset complexity limits (0 = unchecked).
type GLBBudget struct {
	MaxTris      int
	MaxMeshes    int
	MaxMaterials int
}

// GLBReport holds deterministic geometry, normal, winding, and material validation results for a .glb file.
type GLBReport struct {
	OK                bool              `json:"ok"`
	Nodes             int               `json:"nodes"`
	Meshes            int               `json:"meshes"`
	Materials         int               `json:"materials"`
	Images            int               `json:"images"`
	Triangles         int               `json:"triangles"`
	BadNormalDots     int               `json:"bad_normal_dots"`
	ZeroLengthNormals int               `json:"zero_length_normals"`
	MinPos            [3]float64        `json:"min_pos"`
	MaxPos            [3]float64        `json:"max_pos"`
	MeshIssues        []GLBMeshIssue    `json:"mesh_issues,omitempty"`
	MaterialsInfo     []GLBMaterialInfo `json:"materials_info,omitempty"`
	ImagesInfo        []GLBImageInfo    `json:"images_info,omitempty"`
	NodeTris          []GLBNodeTriStat  `json:"node_tris,omitempty"`
	TopGroups         []GLBTriGroup     `json:"top_groups,omitempty"`
	Compare           *GLBCompareReport `json:"compare,omitempty"`
	Errors            []string          `json:"errors,omitempty"`
}

func triGroupKey(name string) string {
	idx := strings.LastIndexByte(name, '_')
	if idx <= 0 || idx == len(name)-1 {
		return name
	}
	suffix := name[idx+1:]
	for i := range len(suffix) {
		if suffix[i] < '0' || suffix[i] > '9' {
			return name
		}
	}
	return name[:idx+1] + "*"
}

// TopTriGroups aggregates numbered sibling nodes (e.g. wheel_spoke_1..12 -> wheel_spoke_*)
// sorted descending by total triangles. Pass limit <= 0 for all groups.
func (r GLBReport) TopTriGroups(limit int) []GLBTriGroup {
	byKey := make(map[string]GLBTriGroup)
	for _, nt := range r.NodeTris {
		key := triGroupKey(nt.Node)
		g := byKey[key]
		g.Key = key
		g.Count++
		g.Triangles += nt.Triangles
		byKey[key] = g
	}
	out := make([]GLBTriGroup, 0, len(byKey))
	for _, g := range byKey {
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b GLBTriGroup) int {
		if c := cmp.Compare(b.Triangles, a.Triangles); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})
	if limit > 0 && len(out) > limit {
		return out[:limit]
	}
	return out
}

// ApplyBudget validates r against positive limits in b, appending violations to r.Errors
// and flipping r.OK to false when any limit is exceeded.
func (r *GLBReport) ApplyBudget(b GLBBudget) []string {
	var violations []string
	if b.MaxTris > 0 && r.Triangles > b.MaxTris {
		violations = append(violations, fmt.Sprintf("budget max-tris exceeded: %d > %d", r.Triangles, b.MaxTris))
	}
	if b.MaxMeshes > 0 && r.Meshes > b.MaxMeshes {
		violations = append(violations, fmt.Sprintf("budget max-meshes exceeded: %d > %d", r.Meshes, b.MaxMeshes))
	}
	if b.MaxMaterials > 0 && r.Materials > b.MaxMaterials {
		violations = append(violations, fmt.Sprintf("budget max-materials exceeded: %d > %d", r.Materials, b.MaxMaterials))
	}
	if len(violations) > 0 {
		r.Errors = append(r.Errors, violations...)
		r.OK = false
	}
	return violations
}

type glbNode struct {
	Name        string     `json:"name"`
	Mesh        *int       `json:"mesh"`
	Children    []int      `json:"children"`
	Translation [3]float64 `json:"translation"`
	Rotation    [4]float64 `json:"rotation"`
	Scale       []float64  `json:"scale"`
	Matrix      []float64  `json:"matrix"`
}

type glbPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices"`
	Material   *int           `json:"material"`
	Mode       *int           `json:"mode"`
}

type glbMaterial struct {
	Name        string   `json:"name"`
	AlphaMode   string   `json:"alphaMode"`
	AlphaCutoff *float64 `json:"alphaCutoff"`
	DoubleSided bool     `json:"doubleSided"`
	PBR         struct {
		BaseColorFactor []float64 `json:"baseColorFactor"`
		BaseColorTex    *struct {
			Index      int `json:"index"`
			Extensions struct {
				Transform *struct {
					Scale []float64 `json:"scale"`
				} `json:"KHR_texture_transform"`
			} `json:"extensions"`
		} `json:"baseColorTexture"`
		MetallicFactor  *float64 `json:"metallicFactor"`
		RoughnessFactor *float64 `json:"roughnessFactor"`
		MRTex           *struct {
			Index int `json:"index"`
		} `json:"metallicRoughnessTexture"`
	} `json:"pbrMetallicRoughness"`
	NormalTex *struct {
		Index int `json:"index"`
	} `json:"normalTexture"`
	EmissiveTex *struct {
		Index int `json:"index"`
	} `json:"emissiveTexture"`
	EmissiveFactor []float64 `json:"emissiveFactor"`
}

type glbDoc struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	Scene  int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes  []glbNode `json:"nodes"`
	Meshes []struct {
		Name       string         `json:"name"`
		Primitives []glbPrimitive `json:"primitives"`
	} `json:"meshes"`
	Materials []glbMaterial `json:"materials"`
	Textures  []struct {
		Source *int `json:"source"`
	} `json:"textures"`
	Images []struct {
		BufferView *int   `json:"bufferView"`
		MimeType   string `json:"mimeType"`
	} `json:"images"`
	Accessors []struct {
		BufferView    int    `json:"bufferView"`
		ByteOffset    int    `json:"byteOffset"`
		ComponentType int    `json:"componentType"`
		Count         int    `json:"count"`
		Type          string `json:"type"`
	} `json:"accessors"`
	BufferViews []struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
		ByteStride int `json:"byteStride"`
	} `json:"bufferViews"`
}

func parseGLBChunks(data []byte) (glbDoc, []byte, error) {
	var doc glbDoc
	if len(data) < 20 {
		return doc, nil, errors.New("glb file too short (< 20 bytes)")
	}
	if string(data[0:4]) != "glTF" {
		return doc, nil, fmt.Errorf("invalid glb magic %q (expected \"glTF\")", string(data[0:4]))
	}
	ver := binary.LittleEndian.Uint32(data[4:8])
	if ver != 2 {
		return doc, nil, fmt.Errorf("unsupported glb version %d (expected 2)", ver)
	}
	totalLen := int(binary.LittleEndian.Uint32(data[8:12]))
	if totalLen > len(data) {
		return doc, nil, fmt.Errorf("truncated glb: header says %d bytes, file has %d", totalLen, len(data))
	}
	var jsonChunk, binChunk []byte
	off := 12
	for off+8 <= totalLen {
		cLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
		cType := binary.LittleEndian.Uint32(data[off+4 : off+8])
		off += 8
		if off+cLen > totalLen {
			return doc, nil, errors.New("glb chunk exceeds file length")
		}
		chunk := data[off : off+cLen]
		switch cType {
		case 0x4E4F534A: // JSON
			jsonChunk = chunk
		case 0x004E4942: // BIN
			binChunk = chunk
		}
		off += cLen
	}
	if len(jsonChunk) == 0 {
		return doc, nil, errors.New("glb missing JSON chunk")
	}
	if err := json.Unmarshal(jsonChunk, &doc); err != nil {
		return doc, nil, fmt.Errorf("invalid glb JSON: %w", err)
	}
	return doc, binChunk, nil
}

func readAccessorVec3(doc glbDoc, bin []byte, idx int) ([][3]float32, error) {
	if idx < 0 || idx >= len(doc.Accessors) {
		return nil, fmt.Errorf("accessor %d out of range", idx)
	}
	acc := doc.Accessors[idx]
	if acc.BufferView < 0 || acc.BufferView >= len(doc.BufferViews) {
		return nil, fmt.Errorf("bufferView %d out of range", acc.BufferView)
	}
	if acc.ComponentType != 5126 {
		return nil, fmt.Errorf("expected float32 VEC3 accessor, got componentType %d", acc.ComponentType)
	}
	bv := doc.BufferViews[acc.BufferView]
	stride := bv.ByteStride
	if stride == 0 {
		stride = 12
	}
	base := bv.ByteOffset + acc.ByteOffset
	out := make([][3]float32, acc.Count)
	for i := range acc.Count {
		o := base + i*stride
		if o+12 > len(bin) {
			return nil, fmt.Errorf("accessor %d overflows BIN chunk", idx)
		}
		out[i] = [3]float32{
			math.Float32frombits(binary.LittleEndian.Uint32(bin[o:])),
			math.Float32frombits(binary.LittleEndian.Uint32(bin[o+4:])),
			math.Float32frombits(binary.LittleEndian.Uint32(bin[o+8:])),
		}
	}
	return out, nil
}

func readAccessorVec2(doc glbDoc, bin []byte, idx int) ([][2]float32, error) {
	if idx < 0 || idx >= len(doc.Accessors) {
		return nil, fmt.Errorf("accessor %d out of range", idx)
	}
	acc := doc.Accessors[idx]
	if acc.BufferView < 0 || acc.BufferView >= len(doc.BufferViews) {
		return nil, fmt.Errorf("bufferView %d out of range", acc.BufferView)
	}
	if acc.ComponentType != 5126 {
		return nil, fmt.Errorf("expected float32 VEC2 accessor, got componentType %d", acc.ComponentType)
	}
	bv := doc.BufferViews[acc.BufferView]
	stride := bv.ByteStride
	if stride == 0 {
		stride = 8
	}
	base := bv.ByteOffset + acc.ByteOffset
	out := make([][2]float32, acc.Count)
	for i := range acc.Count {
		o := base + i*stride
		if o+8 > len(bin) {
			return nil, fmt.Errorf("accessor %d overflows BIN chunk", idx)
		}
		out[i] = [2]float32{
			math.Float32frombits(binary.LittleEndian.Uint32(bin[o:])),
			math.Float32frombits(binary.LittleEndian.Uint32(bin[o+4:])),
		}
	}
	return out, nil
}

func readAccessorIndices(doc glbDoc, bin []byte, idx int) ([]uint32, error) {
	if idx < 0 || idx >= len(doc.Accessors) {
		return nil, fmt.Errorf("index accessor %d out of range", idx)
	}
	acc := doc.Accessors[idx]
	if acc.BufferView < 0 || acc.BufferView >= len(doc.BufferViews) {
		return nil, fmt.Errorf("index bufferView %d out of range", acc.BufferView)
	}
	bv := doc.BufferViews[acc.BufferView]
	base := bv.ByteOffset + acc.ByteOffset
	out := make([]uint32, acc.Count)
	for i := range acc.Count {
		switch acc.ComponentType {
		case 5121: // UNSIGNED_BYTE
			if base+i+1 > len(bin) {
				return nil, errors.New("index accessor overflows BIN chunk")
			}
			out[i] = uint32(bin[base+i])
		case 5123: // UNSIGNED_SHORT
			if base+i*2+2 > len(bin) {
				return nil, errors.New("index accessor overflows BIN chunk")
			}
			out[i] = uint32(binary.LittleEndian.Uint16(bin[base+i*2:]))
		case 5125: // UNSIGNED_INT
			if base+i*4+4 > len(bin) {
				return nil, errors.New("index accessor overflows BIN chunk")
			}
			out[i] = binary.LittleEndian.Uint32(bin[base+i*4:])
		default:
			return nil, fmt.Errorf("unsupported index componentType %d", acc.ComponentType)
		}
	}
	return out, nil
}

// Column-major 4x4 matrix helpers for glTF node transforms.
type mat4d [16]float64

func mat4Identity() mat4d {
	return mat4d{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func mat4Mul(a, b mat4d) mat4d {
	var out mat4d
	for col := range 4 {
		for row := range 4 {
			sum := 0.0
			for k := range 4 {
				sum += a[k*4+row] * b[col*4+k]
			}
			out[col*4+row] = sum
		}
	}
	return out
}

func mat4FromTRS(t [3]float64, q [4]float64, s []float64) mat4d {
	sx, sy, sz := 1.0, 1.0, 1.0
	if len(s) == 3 {
		sx, sy, sz = s[0], s[1], s[2]
	}
	qx, qy, qz, qw := q[0], q[1], q[2], q[3]
	if qx == 0 && qy == 0 && qz == 0 && qw == 0 {
		qw = 1
	}
	ql := math.Sqrt(qx*qx + qy*qy + qz*qz + qw*qw)
	if ql > 1e-12 {
		qx, qy, qz, qw = qx/ql, qy/ql, qz/ql, qw/ql
	}
	xx, yy, zz := qx*qx, qy*qy, qz*qz
	xy, xz, yz := qx*qy, qx*qz, qy*qz
	wx, wy, wz := qw*qx, qw*qy, qw*qz
	return mat4d{
		(1 - 2*(yy+zz)) * sx, 2 * (xy + wz) * sx, 2 * (xz - wy) * sx, 0,
		2 * (xy - wz) * sy, (1 - 2*(xx+zz)) * sy, 2 * (yz + wx) * sy, 0,
		2 * (xz + wy) * sz, 2 * (yz - wx) * sz, (1 - 2*(xx+yy)) * sz, 0,
		t[0], t[1], t[2], 1,
	}
}

func mat4TransformPoint(m mat4d, p [3]float32) [3]float32 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return [3]float32{
		float32(m[0]*x + m[4]*y + m[8]*z + m[12]),
		float32(m[1]*x + m[5]*y + m[9]*z + m[13]),
		float32(m[2]*x + m[6]*y + m[10]*z + m[14]),
	}
}

func mat4TransformNormal(m mat4d, n [3]float32) [3]float32 {
	x, y, z := float64(n[0]), float64(n[1]), float64(n[2])
	rx := m[0]*x + m[4]*y + m[8]*z
	ry := m[1]*x + m[5]*y + m[9]*z
	rz := m[2]*x + m[6]*y + m[10]*z
	l := math.Sqrt(rx*rx + ry*ry + rz*rz)
	if l > 1e-9 {
		return [3]float32{float32(rx / l), float32(ry / l), float32(rz / l)}
	}
	return [3]float32{0, 1, 0}
}

func nodeLocalMatrix(doc glbDoc, idx int) mat4d {
	n := doc.Nodes[idx]
	if len(n.Matrix) == 16 {
		var m mat4d
		copy(m[:], n.Matrix)
		return m
	}
	return mat4FromTRS(n.Translation, n.Rotation, n.Scale)
}

func glbNodeWorldMatrices(doc glbDoc) []mat4d {
	worlds := make([]mat4d, len(doc.Nodes))
	for i := range worlds {
		worlds[i] = mat4Identity()
	}
	visited := make([]bool, len(doc.Nodes))
	var walk func(idx int, parent mat4d)
	walk = func(idx int, parent mat4d) {
		if idx < 0 || idx >= len(doc.Nodes) || visited[idx] {
			return
		}
		visited[idx] = true
		w := mat4Mul(parent, nodeLocalMatrix(doc, idx))
		worlds[idx] = w
		for _, ch := range doc.Nodes[idx].Children {
			walk(ch, w)
		}
	}
	roots := []int{}
	if doc.Scene >= 0 && doc.Scene < len(doc.Scenes) {
		roots = doc.Scenes[doc.Scene].Nodes
	}
	if len(roots) == 0 {
		for i := range doc.Nodes {
			if !visited[i] {
				walk(i, mat4Identity())
			}
		}
	} else {
		for _, r := range roots {
			walk(r, mat4Identity())
		}
		for i := range doc.Nodes {
			if !visited[i] {
				walk(i, mat4Identity())
			}
		}
	}
	return worlds
}

func collectGLBMaterialsInfo(doc glbDoc) []GLBMaterialInfo {
	out := make([]GLBMaterialInfo, 0, len(doc.Materials))
	for _, m := range doc.Materials {
		am := m.AlphaMode
		if am == "" {
			am = "OPAQUE"
		}
		out = append(out, GLBMaterialInfo{
			Name:        m.Name,
			AlphaMode:   am,
			DoubleSided: m.DoubleSided,
			HasBaseTex:  m.PBR.BaseColorTex != nil,
			HasMRTex:    m.PBR.MRTex != nil,
			HasNormTex:  m.NormalTex != nil,
		})
	}
	return out
}

func collectGLBImagesInfo(doc glbDoc, bin []byte) []GLBImageInfo {
	out := make([]GLBImageInfo, 0, len(doc.Images))
	for i, img := range doc.Images {
		info := GLBImageInfo{Index: i, Mime: img.MimeType}
		if img.BufferView != nil && *img.BufferView >= 0 && *img.BufferView < len(doc.BufferViews) {
			bv := doc.BufferViews[*img.BufferView]
			if bv.ByteOffset+bv.ByteLength <= len(bin) {
				raw := bin[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]
				info.Bytes = len(raw)
				if cfg, _, decErr := image.DecodeConfig(bytes.NewReader(raw)); decErr == nil {
					info.Width = cfg.Width
					info.Height = cfg.Height
				}
			}
		}
		out = append(out, info)
	}
	return out
}

func expandGLBBounds(rep *GLBReport, hasPos *bool, pos [][3]float32, wm mat4d) {
	for _, p := range pos {
		wp := mat4TransformPoint(wm, p)
		if !*hasPos {
			rep.MinPos = [3]float64{float64(wp[0]), float64(wp[1]), float64(wp[2])}
			rep.MaxPos = rep.MinPos
			*hasPos = true
			continue
		}
		for k := range 3 {
			rep.MinPos[k] = math.Min(rep.MinPos[k], float64(wp[k]))
			rep.MaxPos[k] = math.Max(rep.MaxPos[k], float64(wp[k]))
		}
	}
}

func readGLBIndices(doc glbDoc, bin []byte, prim glbPrimitive, posLen int) ([]uint32, error) {
	if prim.Indices != nil {
		return readAccessorIndices(doc, bin, *prim.Indices)
	}
	indices := make([]uint32, posLen)
	for k := range posLen {
		indices[k] = uint32(k)
	}
	return indices, nil
}

func checkGLBPrimitiveNormals(issue *GLBMeshIssue, pos, nrm [][3]float32, indices []uint32) {
	for _, nv := range nrm {
		l := math.Sqrt(float64(nv[0]*nv[0] + nv[1]*nv[1] + nv[2]*nv[2]))
		if math.IsNaN(l) || l < 1e-5 {
			issue.ZeroLengthNormals++
		}
	}
	for ti := 0; ti+2 < len(indices); ti += 3 {
		ia, ib, ic := int(indices[ti]), int(indices[ti+1]), int(indices[ti+2])
		if ia >= len(pos) || ib >= len(pos) || ic >= len(pos) || ia >= len(nrm) || ib >= len(nrm) || ic >= len(nrm) {
			continue
		}
		pa, pb, pc := pos[ia], pos[ib], pos[ic]
		e1 := Vec3{float64(pb[0] - pa[0]), float64(pb[1] - pa[1]), float64(pb[2] - pa[2])}
		e2 := Vec3{float64(pc[0] - pa[0]), float64(pc[1] - pa[1]), float64(pc[2] - pa[2])}
		fn := vecCross(e1, e2)
		fl := math.Sqrt(vecDot(fn, fn))
		if fl < 1e-10 {
			continue
		}
		fn = Vec3{fn.X / fl, fn.Y / fl, fn.Z / fl}
		for _, iv := range []int{ia, ib, ic} {
			vn := Vec3{float64(nrm[iv][0]), float64(nrm[iv][1]), float64(nrm[iv][2])}
			d := vecDot(fn, vn)
			if d < issue.MinNormalDot {
				issue.MinNormalDot = d
			}
			if d < -0.05 {
				issue.BadNormalDots++
			}
		}
	}
}

func inspectGLBPrimitive(rep *GLBReport, doc glbDoc, bin []byte, node glbNode, pi int, prim glbPrimitive, wm mat4d, hasPos *bool) {
	if prim.Mode != nil && *prim.Mode != 4 {
		return // skip non-triangle primitives
	}
	posAcc, ok := prim.Attributes["POSITION"]
	if !ok {
		rep.Errors = append(rep.Errors, fmt.Sprintf("node %q mesh %d prim %d missing POSITION", node.Name, *node.Mesh, pi))
		rep.OK = false
		return
	}
	pos, pErr := readAccessorVec3(doc, bin, posAcc)
	if pErr != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("node %q: %v", node.Name, pErr))
		rep.OK = false
		return
	}
	expandGLBBounds(rep, hasPos, pos, wm)

	nrmAcc, hasNormals := prim.Attributes["NORMAL"]
	var nrm [][3]float32
	if hasNormals {
		var nErr error
		nrm, nErr = readAccessorVec3(doc, bin, nrmAcc)
		if nErr != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("node %q: %v", node.Name, nErr))
			rep.OK = false
			hasNormals = false
		}
	}
	_, hasUVs := prim.Attributes["TEXCOORD_0"]

	indices, iErr := readGLBIndices(doc, bin, prim, len(pos))
	if iErr != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("node %q: %v", node.Name, iErr))
		rep.OK = false
		return
	}
	tris := len(indices) / 3
	rep.Triangles += tris
	rep.NodeTris = append(rep.NodeTris, GLBNodeTriStat{
		Node:      node.Name,
		Mesh:      *node.Mesh,
		Triangles: tris,
	})
	issue := GLBMeshIssue{
		Node:         node.Name,
		Mesh:         *node.Mesh,
		Primitive:    pi,
		Triangles:    tris,
		MinNormalDot: 1.0,
		HasNormals:   hasNormals,
		HasUVs:       hasUVs,
	}
	if hasNormals {
		checkGLBPrimitiveNormals(&issue, pos, nrm, indices)
	}
	if issue.BadNormalDots > 0 || issue.ZeroLengthNormals > 0 || !hasNormals {
		rep.BadNormalDots += issue.BadNormalDots
		rep.ZeroLengthNormals += issue.ZeroLengthNormals
		rep.MeshIssues = append(rep.MeshIssues, issue)
	}
}

// InspectGLB validates a binary glTF 2.0 (.glb) file and reports triangle counts, bounding box,
// normal-vs-winding mismatches, materials, and embedded texture dimensions.
func InspectGLB(data []byte) (GLBReport, error) {
	doc, bin, err := parseGLBChunks(data)
	if err != nil {
		return GLBReport{OK: false, Errors: []string{err.Error()}}, err
	}
	rep := GLBReport{
		OK:            true,
		Nodes:         len(doc.Nodes),
		Meshes:        len(doc.Meshes),
		Materials:     len(doc.Materials),
		Images:        len(doc.Images),
		MinPos:        [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)},
		MaxPos:        [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
		MaterialsInfo: collectGLBMaterialsInfo(doc),
		ImagesInfo:    collectGLBImagesInfo(doc, bin),
	}
	worlds := glbNodeWorldMatrices(doc)
	hasPos := false
	for ni, node := range doc.Nodes {
		if node.Mesh == nil || *node.Mesh < 0 || *node.Mesh >= len(doc.Meshes) {
			continue
		}
		mesh := doc.Meshes[*node.Mesh]
		for pi, prim := range mesh.Primitives {
			inspectGLBPrimitive(&rep, doc, bin, node, pi, prim, worlds[ni], &hasPos)
		}
	}
	if !hasPos {
		rep.MinPos = [3]float64{0, 0, 0}
		rep.MaxPos = [3]float64{0, 0, 0}
	}
	if rep.BadNormalDots > 0 || rep.ZeroLengthNormals > 0 || len(rep.Errors) > 0 {
		rep.OK = false
	}
	return rep, nil
}

func decodeGLBTextureRGBA(doc glbDoc, bin []byte, texIdx int) (PreviewTexture, bool) {
	if texIdx < 0 || texIdx >= len(doc.Textures) || doc.Textures[texIdx].Source == nil {
		return PreviewTexture{}, false
	}
	srcIdx := *doc.Textures[texIdx].Source
	if srcIdx < 0 || srcIdx >= len(doc.Images) || doc.Images[srcIdx].BufferView == nil {
		return PreviewTexture{}, false
	}
	bvIdx := *doc.Images[srcIdx].BufferView
	if bvIdx < 0 || bvIdx >= len(doc.BufferViews) {
		return PreviewTexture{}, false
	}
	bv := doc.BufferViews[bvIdx]
	if bv.ByteOffset+bv.ByteLength > len(bin) {
		return PreviewTexture{}, false
	}
	img, _, err := image.Decode(bytes.NewReader(bin[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]))
	if err != nil {
		return PreviewTexture{}, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return PreviewTexture{RGBA: dst.Pix, Width: w, Height: h}, true
}

func splitGLBMetallicRoughness(mr PreviewTexture) (rough, metal PreviewTexture) {
	n := mr.Width * mr.Height * 4
	if len(mr.RGBA) < n {
		return PreviewTexture{}, PreviewTexture{}
	}
	rPix := make([]byte, n)
	mPix := make([]byte, n)
	for i := 0; i < n; i += 4 {
		g := mr.RGBA[i+1] // glTF metallicRoughnessTexture: G = roughness, B = metalness
		b := mr.RGBA[i+2]
		rPix[i], rPix[i+1], rPix[i+2], rPix[i+3] = g, g, g, 255
		mPix[i], mPix[i+1], mPix[i+2], mPix[i+3] = b, b, b, 255
	}
	return PreviewTexture{RGBA: rPix, Width: mr.Width, Height: mr.Height},
		PreviewTexture{RGBA: mPix, Width: mr.Width, Height: mr.Height}
}

func colorByte(v float64) byte {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 255
	}
	return byte(math.Round(v * 255))
}

func linearToSRGBByte(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	if v <= 0.0031308 {
		return colorByte(v * 12.92)
	}
	return colorByte(1.055*math.Pow(v, 1.0/2.4) - 0.055)
}

type glbTexLoader struct {
	doc          glbDoc
	bin          []byte
	textures     map[uint32]PreviewTexture
	texCache     map[int]uint32
	mrRoughCache map[int]uint32
	mrMetalCache map[int]uint32
	nextHandle   uint32
}

func newGLBTexLoader(doc glbDoc, bin []byte) *glbTexLoader {
	return &glbTexLoader{
		doc:          doc,
		bin:          bin,
		textures:     make(map[uint32]PreviewTexture),
		texCache:     make(map[int]uint32),
		mrRoughCache: make(map[int]uint32),
		mrMetalCache: make(map[int]uint32),
		nextHandle:   1,
	}
}

func (l *glbTexLoader) upload(pt PreviewTexture) uint32 {
	h := l.nextHandle
	l.nextHandle++
	l.textures[h] = pt
	return h
}

func (l *glbTexLoader) getTex(idx int) uint32 {
	if h, ok := l.texCache[idx]; ok {
		return h
	}
	pt, ok := decodeGLBTextureRGBA(l.doc, l.bin, idx)
	if !ok {
		return 0
	}
	h := l.upload(pt)
	l.texCache[idx] = h
	return h
}

func (l *glbTexLoader) getMR(idx int) (uint32, uint32) {
	if rh, ok := l.mrRoughCache[idx]; ok {
		return rh, l.mrMetalCache[idx]
	}
	pt, ok := decodeGLBTextureRGBA(l.doc, l.bin, idx)
	if !ok {
		return 0, 0
	}
	rPt, mPt := splitGLBMetallicRoughness(pt)
	rh, mh := l.upload(rPt), l.upload(mPt)
	l.mrRoughCache[idx] = rh
	l.mrMetalCache[idx] = mh
	return rh, mh
}

func decodeGLBMaterial(gm glbMaterial, loader *glbTexLoader) Material3D {
	var dblSided uint8
	if gm.DoubleSided {
		dblSided = 1
	}
	m := Material3D{
		Color:       RGBA{255, 255, 255, 255},
		Roughness:   1.0,
		Metalness:   1.0,
		Opacity:     1.0,
		DoubleSided: dblSided,
	}
	if len(gm.PBR.BaseColorFactor) >= 3 {
		m.Color.R = linearToSRGBByte(gm.PBR.BaseColorFactor[0])
		m.Color.G = linearToSRGBByte(gm.PBR.BaseColorFactor[1])
		m.Color.B = linearToSRGBByte(gm.PBR.BaseColorFactor[2])
		if len(gm.PBR.BaseColorFactor) >= 4 {
			m.Opacity = gm.PBR.BaseColorFactor[3]
		}
	}
	if gm.PBR.RoughnessFactor != nil {
		m.Roughness = *gm.PBR.RoughnessFactor
	} else if gm.PBR.MRTex == nil {
		m.Roughness = 0.7
	}
	if gm.PBR.MetallicFactor != nil {
		m.Metalness = *gm.PBR.MetallicFactor
	} else if gm.PBR.MRTex == nil {
		m.Metalness = 0.0
	}
	switch strings.ToUpper(gm.AlphaMode) {
	case "OPAQUE":
		m.AlphaMode = 1
	case "MASK":
		m.AlphaMode = 2
	case "BLEND":
		m.AlphaMode = 3
	}
	applyGLBMaterialTextures(&m, gm, loader)
	return m
}

func applyGLBMaterialTextures(m *Material3D, gm glbMaterial, loader *glbTexLoader) {
	if gm.PBR.BaseColorTex != nil {
		m.Texture = loader.getTex(gm.PBR.BaseColorTex.Index)
		if t := gm.PBR.BaseColorTex.Extensions.Transform; t != nil && len(t.Scale) >= 2 {
			m.UVScale = Vec2{X: t.Scale[0], Y: t.Scale[1]}
		}
	}
	if gm.PBR.MRTex != nil {
		m.RoughnessMap, m.MetalnessMap = loader.getMR(gm.PBR.MRTex.Index)
	}
	if gm.NormalTex != nil {
		m.NormalMap = loader.getTex(gm.NormalTex.Index)
	}
	if gm.EmissiveTex != nil {
		m.EmissiveMap = loader.getTex(gm.EmissiveTex.Index)
	}
	if len(gm.EmissiveFactor) >= 3 {
		ef := math.Max(gm.EmissiveFactor[0], math.Max(gm.EmissiveFactor[1], gm.EmissiveFactor[2]))
		if ef > 0 {
			m.Glow = ef
			m.Emissive = RGBA{
				R: linearToSRGBByte(gm.EmissiveFactor[0] / ef),
				G: linearToSRGBByte(gm.EmissiveFactor[1] / ef),
				B: linearToSRGBByte(gm.EmissiveFactor[2] / ef),
				A: 255,
			}
		}
	}
}

func buildGLBMeshData(doc glbDoc, bin []byte, prim glbPrimitive, wm mat4d) (*MeshData3D, bool, error) {
	if prim.Mode != nil && *prim.Mode != 4 {
		return nil, false, nil
	}
	posAcc, ok := prim.Attributes["POSITION"]
	if !ok {
		return nil, false, nil
	}
	pos, err := readAccessorVec3(doc, bin, posAcc)
	if err != nil {
		return nil, false, err
	}
	var nrm [][3]float32
	if nAcc, hasN := prim.Attributes["NORMAL"]; hasN {
		nrm, _ = readAccessorVec3(doc, bin, nAcc)
	}
	var uv [][2]float32
	if uAcc, hasU := prim.Attributes["TEXCOORD_0"]; hasU {
		uv, _ = readAccessorVec2(doc, bin, uAcc)
	}
	indices, err := readGLBIndices(doc, bin, prim, len(pos))
	if err != nil {
		return nil, false, err
	}
	md := &MeshData3D{
		Positions: make([]float32, len(pos)*3),
		Normals:   make([]float32, len(pos)*3),
		UVs:       make([]float32, len(pos)*2),
		Indices:   indices,
	}
	for i, p := range pos {
		wp := mat4TransformPoint(wm, p)
		md.Positions[i*3], md.Positions[i*3+1], md.Positions[i*3+2] = wp[0], wp[1], wp[2]
		if i < len(nrm) {
			wn := mat4TransformNormal(wm, nrm[i])
			md.Normals[i*3], md.Normals[i*3+1], md.Normals[i*3+2] = wn[0], wn[1], wn[2]
		} else {
			md.Normals[i*3+1] = 1
		}
		if i < len(uv) {
			md.UVs[i*2], md.UVs[i*2+1] = uv[i][0], uv[i][1]
		}
	}
	md.MinPos, md.MaxPos = computeMeshBounds3D(md.Positions)
	return md, true, nil
}

// LoadGLBToWorld3D decodes a binary glTF 2.0 (.glb) file into a renderable desktop.World3D
// and texture map so `ease preview file.glb` renders the exact exported artifact.
func LoadGLBToWorld3D(data []byte) (*World3D, map[uint32]PreviewTexture, error) {
	doc, bin, err := parseGLBChunks(data)
	if err != nil {
		return nil, nil, err
	}
	loader := newGLBTexLoader(doc, bin)
	mats := make([]Material3D, len(doc.Materials))
	for i, gm := range doc.Materials {
		mats[i] = decodeGLBMaterial(gm, loader)
	}
	worlds := glbNodeWorldMatrices(doc)
	world := &World3D{
		Env: Environment3D{
			Sky:      RGBA{218, 226, 236, 255},
			Horizon:  RGBA{188, 198, 212, 255},
			Ambient:  0.44,
			Exposure: 1.0,
			Tonemap:  1,
		},
		Sun: Sun3D{
			Dir:       vecNorm(Vec3{-0.45, -0.75, -0.45}),
			Color:     RGBA{255, 250, 242, 255},
			Intensity: 1.55,
			Shadows:   1,
		},
	}
	for ni, node := range doc.Nodes {
		if node.Mesh == nil || *node.Mesh < 0 || *node.Mesh >= len(doc.Meshes) {
			continue
		}
		mesh := doc.Meshes[*node.Mesh]
		for pi, prim := range mesh.Primitives {
			md, ok, err := buildGLBMeshData(doc, bin, prim, worlds[ni])
			if err != nil {
				return nil, nil, err
			}
			if !ok {
				continue
			}
			mat := Material3D{Color: RGBA{220, 220, 220, 255}, Roughness: 0.7, Opacity: 1.0}
			if prim.Material != nil && *prim.Material >= 0 && *prim.Material < len(mats) {
				mat = mats[*prim.Material]
			}
			world.Props = append(world.Props, Prop3D{
				CustomMesh: md,
				CustomKey:  fmt.Sprintf("glb:%d:%d:%d", ni, *node.Mesh, pi),
				Scale:      Vec3{1, 1, 1},
				Material:   mat,
			})
		}
	}
	if len(world.Props) == 0 {
		return nil, nil, errors.New("glb contains no renderable triangle meshes")
	}
	return world, loader.textures, nil
}
