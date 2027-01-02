// Package main builds a compact, LLM-friendly structural brief from any glTF 2.0 .glb file.
// It extracts overall bounds, PBR materials (with average baseColor/roughness/metalness sampled
// from embedded textures), and the node hierarchy with rounded transforms, Euler degrees,
// triangle counts, and local/world AABBs — avoiding raw binary buffers and verbose JSON.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strings"
)

type gltfDoc struct {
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
		Name                 string `json:"name"`
		AlphaMode            string `json:"alphaMode"`
		DoubleSided          bool   `json:"doubleSided"`
		PBRMetallicRoughness struct {
			BaseColorFactor  []float64 `json:"baseColorFactor"`
			MetallicFactor   *float64  `json:"metallicFactor"`
			RoughnessFactor  *float64  `json:"roughnessFactor"`
			BaseColorTexture *struct {
				Index int `json:"index"`
			} `json:"baseColorTexture"`
			MetallicRoughnessTexture *struct {
				Index int `json:"index"`
			} `json:"metallicRoughnessTexture"`
		} `json:"pbrMetallicRoughness"`
		NormalTexture *struct {
			Index int `json:"index"`
		} `json:"normalTexture"`
	} `json:"materials"`
	Textures []struct {
		Source *int `json:"source"`
	} `json:"textures"`
	Images []struct {
		BufferView *int   `json:"bufferView"`
		MimeType   string `json:"mimeType"`
	} `json:"images"`
	Accessors []struct {
		BufferView    int       `json:"bufferView"`
		ByteOffset    int       `json:"byteOffset"`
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
		ByteStride int `json:"byteStride"`
	} `json:"bufferViews"`
}

func parseGLB(data []byte) (gltfDoc, []byte, error) {
	var doc gltfDoc
	if len(data) < 20 {
		return doc, nil, errors.New("glb too short")
	}
	if string(data[0:4]) != "glTF" {
		return doc, nil, fmt.Errorf("invalid magic %q", string(data[0:4]))
	}
	if ver := binary.LittleEndian.Uint32(data[4:8]); ver != 2 {
		return doc, nil, fmt.Errorf("unsupported glTF version %d", ver)
	}
	totalLen := int(binary.LittleEndian.Uint32(data[8:12]))
	if totalLen > len(data) {
		return doc, nil, errors.New("truncated glb")
	}
	var jsonChunk, binChunk []byte
	for off := 12; off+8 <= totalLen; {
		cLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
		cType := binary.LittleEndian.Uint32(data[off+4 : off+8])
		off += 8
		if off+cLen > totalLen {
			return doc, nil, errors.New("chunk exceeds file length")
		}
		switch cType {
		case 0x4E4F534A:
			jsonChunk = data[off : off+cLen]
		case 0x004E4942:
			binChunk = data[off : off+cLen]
		}
		off += cLen
	}
	if len(jsonChunk) == 0 {
		return doc, nil, errors.New("missing JSON chunk")
	}
	if err := json.Unmarshal(jsonChunk, &doc); err != nil {
		return doc, nil, fmt.Errorf("parse JSON chunk: %w", err)
	}
	return doc, binChunk, nil
}

type vec3 [3]float64

type matBrief struct {
	Index       int
	Name        string
	HexColor    string
	Roughness   float64
	Metalness   float64
	AlphaMode   string
	DoubleSided bool
	HasBaseTex  bool
	HasMRTex    bool
	HasNormTex  bool
}

func sampleImageMean(doc gltfDoc, bin []byte, texIdx int) (r, g, b float64, ok bool) {
	if texIdx < 0 || texIdx >= len(doc.Textures) || doc.Textures[texIdx].Source == nil {
		return 0, 0, 0, false
	}
	imgIdx := *doc.Textures[texIdx].Source
	if imgIdx < 0 || imgIdx >= len(doc.Images) || doc.Images[imgIdx].BufferView == nil {
		return 0, 0, 0, false
	}
	bvIdx := *doc.Images[imgIdx].BufferView
	if bvIdx < 0 || bvIdx >= len(doc.BufferViews) {
		return 0, 0, 0, false
	}
	bv := doc.BufferViews[bvIdx]
	end := bv.ByteOffset + bv.ByteLength
	if bv.ByteOffset < 0 || end > len(bin) {
		return 0, 0, 0, false
	}
	img, _, err := image.Decode(bytes.NewReader(bin[bv.ByteOffset:end]))
	if err != nil {
		return 0, 0, 0, false
	}
	bounds := img.Bounds()
	stepX := max(1, bounds.Dx()/16)
	stepY := max(1, bounds.Dy()/16)
	var sumR, sumG, sumB, count float64
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			cr, cg, cb, ca := img.At(x, y).RGBA()
			if ca < 32768 {
				continue
			}
			sumR += float64(cr) / 65535.0
			sumG += float64(cg) / 65535.0
			sumB += float64(cb) / 65535.0
			count++
		}
	}
	if count == 0 {
		return 0, 0, 0, false
	}
	return sumR / count, sumG / count, sumB / count, true
}

func linearOrSRGBHex(r, g, b float64) string {
	clamp := func(v float64) int {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		return int(math.Round(v * 255))
	}
	return fmt.Sprintf("#%02x%02x%02x", clamp(r), clamp(g), clamp(b))
}

func quatToEulerDeg(q []float64) vec3 {
	if len(q) != 4 {
		return vec3{}
	}
	x, y, z, w := q[0], q[1], q[2], q[3]
	sinr := 2 * (w*x + y*z)
	cosr := 1 - 2*(x*x+y*y)
	roll := math.Atan2(sinr, cosr)

	sinp := 2 * (w*y - z*x)
	var pitch float64
	if math.Abs(sinp) >= 1 {
		pitch = math.Copysign(math.Pi/2, sinp)
	} else {
		pitch = math.Asin(sinp)
	}

	siny := 2 * (w*z + x*y)
	cosy := 1 - 2*(y*y+z*z)
	yaw := math.Atan2(siny, cosy)

	rad := 180.0 / math.Pi
	return vec3{roll * rad, pitch * rad, yaw * rad}
}

func quatRotate(q [4]float64, v vec3) vec3 {
	qx, qy, qz, qw := q[0], q[1], q[2], q[3]
	tx := 2 * (qy*v[2] - qz*v[1])
	ty := 2 * (qz*v[0] - qx*v[2])
	tz := 2 * (qx*v[1] - qy*v[0])
	return vec3{
		v[0] + qw*tx + (qy*tz - qz*ty),
		v[1] + qw*ty + (qz*tx - qx*tz),
		v[2] + qw*tz + (qx*ty - qy*tx),
	}
}

func quatMul(a, b [4]float64) [4]float64 {
	return [4]float64{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}

type transform struct {
	t vec3
	r [4]float64
	s vec3
}

func identityTransform() transform {
	return transform{r: [4]float64{0, 0, 0, 1}, s: vec3{1, 1, 1}}
}

func (p transform) apply(local transform) transform {
	scaled := vec3{local.t[0] * p.s[0], local.t[1] * p.s[1], local.t[2] * p.s[2]}
	rot := quatRotate(p.r, scaled)
	return transform{
		t: vec3{p.t[0] + rot[0], p.t[1] + rot[1], p.t[2] + rot[2]},
		r: quatMul(p.r, local.r),
		s: vec3{p.s[0] * local.s[0], p.s[1] * local.s[1], p.s[2] * local.s[2]},
	}
}

func (p transform) point(v vec3) vec3 {
	scaled := vec3{v[0] * p.s[0], v[1] * p.s[1], v[2] * p.s[2]}
	rot := quatRotate(p.r, scaled)
	return vec3{p.t[0] + rot[0], p.t[1] + rot[1], p.t[2] + rot[2]}
}

func nodeLocalTransform(t, r, s []float64) transform {
	out := identityTransform()
	if len(t) == 3 {
		out.t = vec3{t[0], t[1], t[2]}
	}
	if len(r) == 4 {
		out.r = [4]float64{r[0], r[1], r[2], r[3]}
	}
	if len(s) == 3 {
		out.s = vec3{s[0], s[1], s[2]}
	}
	return out
}

func meshBoundsAndTris(doc gltfDoc, meshIdx int) (minP, maxP vec3, tris int, matName string, hasBounds bool) {
	if meshIdx < 0 || meshIdx >= len(doc.Meshes) {
		return minP, maxP, 0, "", false
	}
	mesh := doc.Meshes[meshIdx]
	for _, prim := range mesh.Primitives {
		if prim.Indices != nil && *prim.Indices >= 0 && *prim.Indices < len(doc.Accessors) {
			tris += doc.Accessors[*prim.Indices].Count / 3
		} else if posIdx, ok := prim.Attributes["POSITION"]; ok && posIdx >= 0 && posIdx < len(doc.Accessors) {
			tris += doc.Accessors[posIdx].Count / 3
		}
		if matName == "" && prim.Material != nil && *prim.Material >= 0 && *prim.Material < len(doc.Materials) {
			matName = doc.Materials[*prim.Material].Name
		}
		if posIdx, ok := prim.Attributes["POSITION"]; ok && posIdx >= 0 && posIdx < len(doc.Accessors) {
			acc := doc.Accessors[posIdx]
			if len(acc.Min) == 3 && len(acc.Max) == 3 {
				if !hasBounds {
					minP = vec3{acc.Min[0], acc.Min[1], acc.Min[2]}
					maxP = vec3{acc.Max[0], acc.Max[1], acc.Max[2]}
					hasBounds = true
				} else {
					for i := range 3 {
						minP[i] = math.Min(minP[i], acc.Min[i])
						maxP[i] = math.Max(maxP[i], acc.Max[i])
					}
				}
			}
		}
	}
	return minP, maxP, tris, matName, hasBounds
}

func transformBox(xf transform, minP, maxP vec3) (vec3, vec3) {
	first := xf.point(minP)
	wMin, wMax := first, first
	for ix := range 2 {
		for iy := range 2 {
			for iz := range 2 {
				cx, cy, cz := minP[0], minP[1], minP[2]
				if ix == 1 {
					cx = maxP[0]
				}
				if iy == 1 {
					cy = maxP[1]
				}
				if iz == 1 {
					cz = maxP[2]
				}
				p := xf.point(vec3{cx, cy, cz})
				for i := range 3 {
					wMin[i] = math.Min(wMin[i], p[i])
					wMax[i] = math.Max(wMax[i], p[i])
				}
			}
		}
	}
	return wMin, wMax
}

func fmtV(v vec3) string {
	return fmt.Sprintf("(%.3f,%.3f,%.3f)", v[0], v[1], v[2])
}

func isNearZero(v vec3, eps float64) bool {
	return math.Abs(v[0]) < eps && math.Abs(v[1]) < eps && math.Abs(v[2]) < eps
}

func isNearOne(v vec3, eps float64) bool {
	return math.Abs(v[0]-1) < eps && math.Abs(v[1]-1) < eps && math.Abs(v[2]-1) < eps
}

func buildMaterialBriefs(doc gltfDoc, bin []byte) []matBrief {
	mats := make([]matBrief, 0, len(doc.Materials))
	for i, m := range doc.Materials {
		mb := matBrief{
			Index:       i,
			Name:        m.Name,
			HexColor:    "#ffffff",
			Roughness:   1.0,
			Metalness:   1.0,
			AlphaMode:   m.AlphaMode,
			DoubleSided: m.DoubleSided,
			HasBaseTex:  m.PBRMetallicRoughness.BaseColorTexture != nil,
			HasMRTex:    m.PBRMetallicRoughness.MetallicRoughnessTexture != nil,
			HasNormTex:  m.NormalTexture != nil,
		}
		if mb.AlphaMode == "" {
			mb.AlphaMode = "OPAQUE"
		}
		if m.PBRMetallicRoughness.RoughnessFactor != nil {
			mb.Roughness = *m.PBRMetallicRoughness.RoughnessFactor
		}
		if m.PBRMetallicRoughness.MetallicFactor != nil {
			mb.Metalness = *m.PBRMetallicRoughness.MetallicFactor
		}
		if len(m.PBRMetallicRoughness.BaseColorFactor) >= 3 {
			f := m.PBRMetallicRoughness.BaseColorFactor
			mb.HexColor = linearOrSRGBHex(f[0], f[1], f[2])
		}
		if mb.HasBaseTex {
			if r, g, b, ok := sampleImageMean(doc, bin, m.PBRMetallicRoughness.BaseColorTexture.Index); ok {
				mb.HexColor = linearOrSRGBHex(r, g, b)
			}
		}
		if mb.HasMRTex {
			if _, g, b, ok := sampleImageMean(doc, bin, m.PBRMetallicRoughness.MetallicRoughnessTexture.Index); ok {
				mb.Roughness = g
				mb.Metalness = b
			}
		}
		mats = append(mats, mb)
	}
	return mats
}

func collectSceneRoots(doc gltfDoc) []int {
	if doc.Scene >= 0 && doc.Scene < len(doc.Scenes) {
		return doc.Scenes[doc.Scene].Nodes
	}
	isChild := make(map[int]bool)
	for _, n := range doc.Nodes {
		for _, ch := range n.Children {
			isChild[ch] = true
		}
	}
	var roots []int
	for i := range doc.Nodes {
		if !isChild[i] {
			roots = append(roots, i)
		}
	}
	sort.Ints(roots)
	return roots
}

type briefWalker struct {
	doc       gltfDoc
	totalTris int
	gMin      vec3
	gMax      vec3
	hasGlobal bool
	treeLines []string
}

func (w *briefWalker) expandGlobal(wMin, wMax vec3) {
	if !w.hasGlobal {
		w.gMin, w.gMax = wMin, wMax
		w.hasGlobal = true
		return
	}
	for i := range 3 {
		w.gMin[i] = math.Min(w.gMin[i], wMin[i])
		w.gMax[i] = math.Max(w.gMax[i], wMax[i])
	}
}

func (w *briefWalker) describeNode(idx int, local, world transform) string {
	n := w.doc.Nodes[idx]
	name := n.Name
	if name == "" {
		name = fmt.Sprintf("node_%d", idx)
	}
	euler := quatToEulerDeg(n.Rotation)
	var parts []string
	if !isNearZero(local.t, 0.0005) {
		parts = append(parts, "pos="+fmtV(local.t))
	}
	if !isNearZero(euler, 0.1) {
		parts = append(parts, fmt.Sprintf("rot=(%.1f,%.1f,%.1f)deg", euler[0], euler[1], euler[2]))
	}
	if !isNearOne(local.s, 0.0005) {
		parts = append(parts, "scale="+fmtV(local.s))
	}
	if n.Mesh == nil {
		parts = append(parts, "group")
		return fmt.Sprintf("%s: %s", name, strings.Join(parts, " "))
	}
	lMin, lMax, tris, matName, ok := meshBoundsAndTris(w.doc, *n.Mesh)
	w.totalTris += tris
	if matName != "" {
		parts = append(parts, "mat="+matName)
	}
	parts = append(parts, fmt.Sprintf("tris=%d", tris))
	if ok {
		size := vec3{lMax[0] - lMin[0], lMax[1] - lMin[1], lMax[2] - lMin[2]}
		wMin, wMax := transformBox(world, lMin, lMax)
		parts = append(parts, "size="+fmtV(size))
		parts = append(parts, fmt.Sprintf("wbox=[%s..%s]", fmtV(wMin), fmtV(wMax)))
		w.expandGlobal(wMin, wMax)
	}
	return fmt.Sprintf("%s: %s", name, strings.Join(parts, " "))
}

func (w *briefWalker) walk(idx, depth int, parentXF transform) {
	if idx < 0 || idx >= len(w.doc.Nodes) {
		return
	}
	n := w.doc.Nodes[idx]
	local := nodeLocalTransform(n.Translation, n.Rotation, n.Scale)
	world := parentXF.apply(local)
	indent := strings.Repeat("  ", depth)
	w.treeLines = append(w.treeLines, fmt.Sprintf("%s- %s", indent, w.describeNode(idx, local, world)))
	for _, ch := range n.Children {
		w.walk(ch, depth+1, world)
	}
}

func formatMaterialLine(m matBrief) string {
	flags := []string{}
	if m.AlphaMode != "OPAQUE" {
		flags = append(flags, "alpha="+m.AlphaMode)
	}
	if m.DoubleSided {
		flags = append(flags, "doubleSided")
	}
	maps := []string{}
	if m.HasBaseTex {
		maps = append(maps, "base")
	}
	if m.HasMRTex {
		maps = append(maps, "mr")
	}
	if m.HasNormTex {
		maps = append(maps, "norm")
	}
	extra := ""
	if len(flags) > 0 {
		extra += " " + strings.Join(flags, " ")
	}
	if len(maps) > 0 {
		extra += " maps=[" + strings.Join(maps, ",") + "]"
	}
	return fmt.Sprintf("- %s: color=%s roughness=%.2f metalness=%.2f%s\n",
		m.Name, m.HexColor, m.Roughness, m.Metalness, extra)
}

// BuildBrief converts a raw .glb byte slice into a compact Markdown structural brief.
func BuildBrief(data []byte, sourceName string) (string, error) {
	doc, bin, err := parseGLB(data)
	if err != nil {
		return "", err
	}
	mats := buildMaterialBriefs(doc, bin)
	walker := &briefWalker{doc: doc}
	for _, r := range collectSceneRoots(doc) {
		walker.walk(r, 0, identityTransform())
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# GLB Structural Brief: %s\n", sourceName)
	fmt.Fprintf(&sb, "- Nodes: %d | Meshes: %d | Materials: %d | Triangles: %d\n",
		len(doc.Nodes), len(doc.Meshes), len(doc.Materials), walker.totalTris)
	if walker.hasGlobal {
		span := vec3{walker.gMax[0] - walker.gMin[0], walker.gMax[1] - walker.gMin[1], walker.gMax[2] - walker.gMin[2]}
		fmt.Fprintf(&sb, "- World bounds: min=%s max=%s size=%s (1 unit = 1 m, +Y up, ground y=0)\n",
			fmtV(walker.gMin), fmtV(walker.gMax), fmtV(span))
	}
	sb.WriteString("\n## Materials (mean sampled from embedded textures where present)\n")
	for _, m := range mats {
		sb.WriteString(formatMaterialLine(m))
	}
	sb.WriteString("\n## Scene Hierarchy\n")
	for _, line := range walker.treeLines {
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}
