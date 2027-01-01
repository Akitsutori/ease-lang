package ease

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
)

// Property tests for GLB export. They read accessors through any legal glTF
// component type, so they constrain the decoded content rather than the encoding.

type glbDecoded struct {
	doc glbTestDoc
	bin []byte
	// accessor index -> normalized flag
	normalized []bool
}

func decodeGLB(t *testing.T, raw []byte) glbDecoded {
	t.Helper()
	doc := validateGLBBytes(t, raw)
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	var extra struct {
		Accessors []struct {
			Normalized bool `json:"normalized"`
		} `json:"accessors"`
	}
	if err := json.Unmarshal(raw[20:20+jsonLen], &extra); err != nil {
		t.Fatalf("unmarshal accessors: %v", err)
	}
	d := glbDecoded{doc: doc, bin: raw[28+jsonLen:]}
	for _, a := range extra.Accessors {
		d.normalized = append(d.normalized, a.Normalized)
	}
	return d
}

var glbTypeWidth = map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4}

// read returns an accessor as float64 tuples of its declared width.
func (d glbDecoded) read(t *testing.T, idx int) [][]float64 {
	t.Helper()
	acc := d.doc.Accessors[idx]
	bv := d.doc.BufferViews[acc.BufferView]
	size := map[int]int{5121: 1, 5123: 2, 5125: 4, 5126: 4}[acc.ComponentType]
	width := glbTypeWidth[acc.Type]
	if size == 0 || width == 0 {
		t.Fatalf("accessor %d: unsupported component type %d / %q", idx, acc.ComponentType, acc.Type)
	}
	stride := (size*width + 3) &^ 3
	if acc.Type == "SCALAR" {
		stride = size
	}
	if bv.ByteOffset%4 != 0 || (acc.Count-1)*stride+size*width > bv.ByteLength {
		t.Fatalf("accessor %d: misaligned or out of bounds", idx)
	}
	out := make([][]float64, acc.Count)
	for i := range out {
		for c := range width {
			b := d.bin[bv.ByteOffset+i*stride+c*size:]
			var v float64
			switch acc.ComponentType {
			case 5121:
				v = float64(b[0])
				if d.normalized[idx] {
					v /= 255
				}
			case 5123:
				v = float64(binary.LittleEndian.Uint16(b))
				if d.normalized[idx] {
					v /= 65535
				}
			case 5125:
				v = float64(binary.LittleEndian.Uint32(b))
			case 5126:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
			}
			out[i] = append(out[i], v)
		}
	}
	return out
}

func (d glbDecoded) image(t *testing.T, texture int) image.Image {
	t.Helper()
	bv := d.doc.BufferViews[d.doc.Images[d.doc.Textures[texture].Source].BufferView]
	img, err := png.Decode(bytes.NewReader(d.bin[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]))
	if err != nil {
		t.Fatalf("decode image: %v", err)
	}
	return img
}

func assertSameFloats(t *testing.T, name string, got [][]float64, want []float32, tolerance float64) {
	t.Helper()
	i := 0
	for _, tuple := range got {
		for _, v := range tuple {
			if i >= len(want) || math.Abs(v-float64(want[i])) > tolerance {
				t.Fatalf("%s differs at component %d", name, i)
			}
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("%s: got %d components, want %d", name, i, len(want))
	}
}

func randomRGBA(r *rand.Rand, w, h int) []byte {
	pix := make([]byte, w*h*4)
	for i := range pix {
		pix[i] = byte(r.IntN(256))
		if i%4 == 3 {
			pix[i] = 255
		}
	}
	return pix
}

func randomModelPart(r *rand.Rand) desktop.Prop3D {
	p := desktop.Prop3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}}
	switch r.IntN(3) {
	case 0:
		p.MeshKind = desktop.WorldPrimLathe
		p.MeshSegments = 3 + r.IntN(60)
		y := 0.0
		for range 2 + r.IntN(40) {
			p.MeshProfile = append(p.MeshProfile, desktop.Vec2{X: 0.02 + r.Float64()*0.3, Y: y})
			y += 0.002 + r.Float64()*0.03
		}
	case 1:
		p.MeshKind = desktop.WorldPrimCylinder
		p.MeshSize = desktop.Vec3{X: 0.01 + r.Float64(), Y: 0.001 + r.Float64()}
	case 2:
		p.MeshKind = desktop.WorldPrimTorus
		p.MeshSize = desktop.Vec3{X: 0.02 + r.Float64(), Y: 0.002 + r.Float64()*0.1}
	}
	return p
}

func TestGLBExportPreservesMeshAndTextureData(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 60 {
		w, h := 1+r.IntN(24), 1+r.IntN(24)
		textures := map[uint32]glbTexture{}
		for handle := range uint32(4) {
			textures[handle+1] = glbTexture{Width: w, Height: h, RGBA: randomRGBA(r, w, h)}
		}
		var parts []desktop.Prop3D
		for range 1 + r.IntN(4) {
			p := randomModelPart(r)
			p.Material = desktop.Material3D{Roughness: r.Float64(), Metalness: r.Float64(), Opacity: 1, Texture: 1, RoughnessMap: 2, MetalnessMap: 3, NormalMap: 4}
			// Repeated geometry must survive any buffer sharing.
			parts = append(parts, p, p)
		}
		raw, err := encodeWorld3DToGLB(glbScene{Props: parts}, textures)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		d := decodeGLB(t, raw)
		if len(d.doc.Meshes) != len(parts) {
			t.Fatalf("got %d meshes, want %d", len(d.doc.Meshes), len(parts))
		}
		for i, p := range parts {
			want, err := buildGLTFMeshForProp(normalizeProp3DF32(p))
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			prim := d.doc.Meshes[i].Primitives[0]
			assertSameFloats(t, "POSITION", d.read(t, prim.Attributes["POSITION"]), want.Positions, 0)
			assertSameFloats(t, "NORMAL", d.read(t, prim.Attributes["NORMAL"]), want.Normals, 0)
			assertSameFloats(t, "TEXCOORD_0", d.read(t, prim.Attributes["TEXCOORD_0"]), want.UVs, 0)
			assertSameFloats(t, "TANGENT", d.read(t, prim.Attributes["TANGENT"]), computeMeshTangents(want), 0)
			colors := d.read(t, prim.Attributes["COLOR_0"])
			for v := range colors {
				if len(colors[v]) == 4 && colors[v][3] != 1 {
					t.Fatalf("vertex color alpha %v, want 1", colors[v][3])
				}
				colors[v] = colors[v][:3]
			}
			assertSameFloats(t, "COLOR_0", colors, computeMeshVertexAO(want), 0.5/255+1e-7)
			var indices []float32
			for _, v := range want.Indices {
				indices = append(indices, float32(v))
			}
			assertSameFloats(t, "indices", d.read(t, prim.Indices), indices, 0)
		}
		img := d.image(t, d.doc.Materials[0].PbrMetallicRoughness.BaseColorTexture.Index)
		for y := range h {
			for x := range w {
				off := (y*w + x) * 4
				px := textures[1].RGBA[off : off+4]
				if color.NRGBAModel.Convert(img.At(x, y)) != (color.NRGBA{px[0], px[1], px[2], px[3]}) {
					t.Fatalf("base color texel (%d,%d) changed", x, y)
				}
			}
		}
	}
}

func TestGLBOilDrumModelProperties(t *testing.T) {
	const model = "../../tests/benchmark_3d/submissions/oil_drum/oil_drum.ease"
	source, err := os.ReadFile(model)
	if os.IsNotExist(err) {
		t.Skip("oil drum model not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.ToSlash(filepath.Join(t.TempDir(), "drum.glb"))
	head, _, ok := strings.Cut(strings.ReplaceAll(string(source), "\r\n", "\n"), "to main\n")
	if !ok {
		t.Fatal("model has no main")
	}
	src := head + `to main
    win = screen.Screen with width = 320, height = 240, title = "t", fps = 60
    d = build_drums win 32
    n = screen:exportGlb (studio_world (sequence d.hero, d.olive)) "` + out + `"
    say n
end

main
`
	if _, evalErr := EvalProgramWithOptions(src, model, EvalOptions{Out: &bytes.Buffer{}, Headless: true, Policy: CapabilityPolicy{AllowAllWrite: true}}); evalErr != nil {
		t.Fatalf("eval: %v", evalErr)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	d := decodeGLB(t, raw)

	var names []string
	triangles := 0
	for _, mesh := range d.doc.Meshes {
		names = append(names, mesh.Name)
		prim := mesh.Primitives[0]
		pos := d.read(t, prim.Attributes["POSITION"])
		normals := d.read(t, prim.Attributes["NORMAL"])
		indices := d.read(t, prim.Indices)
		triangles += len(indices) / 3
		for _, i := range indices {
			if int(i[0]) >= len(pos) {
				t.Fatalf("%s: index %v out of range", mesh.Name, i[0])
			}
		}
		for v, n := range normals {
			if math.Abs(math.Hypot(math.Hypot(n[0], n[1]), n[2])-1) > 1e-4 {
				t.Fatalf("%s: non-unit normal at %d", mesh.Name, v)
			}
		}
		for _, uv := range d.read(t, prim.Attributes["TEXCOORD_0"]) {
			if min(uv[0], uv[1]) < 0 || max(uv[0], uv[1]) > 1 {
				t.Fatalf("%s: uv %v outside [0,1]", mesh.Name, uv)
			}
		}
		if acc, ok := prim.Attributes["TANGENT"]; ok {
			for v, tg := range d.read(t, acc) {
				n := normals[v]
				if math.Abs(tg[0]*n[0]+tg[1]*n[1]+tg[2]*n[2]) > 1e-4 || math.Abs(tg[3]) != 1 {
					t.Fatalf("%s: bad tangent at %d", mesh.Name, v)
				}
			}
		}
		colorAccessor, hasColor := prim.Attributes["COLOR_0"]
		if !hasColor {
			t.Fatalf("%s: vertex AO present = %v", mesh.Name, hasColor)
		}
		var colors [][]float64
		if hasColor {
			colors = d.read(t, colorAccessor)
		}
		for _, c := range colors {
			if c[0] < 0.53 || c[0] > 1 || c[0] != c[1] || c[1] != c[2] {
				t.Fatalf("%s: vertex AO %v", mesh.Name, c)
			}
		}
		if mesh.Name == "drum_body" {
			maxR := 0.0
			for v, p := range pos {
				radius := math.Hypot(p[0], p[2])
				maxR = max(maxR, radius)
				if p[1] < 0 || p[1] > 0.8801 {
					t.Fatalf("body vertex height %v", p[1])
				}
				// Outer wall (hoops included) faces outward.
				if p[1] > 0.05 && p[1] < 0.83 && radius > 0.27 && normals[v][0]*p[0]+normals[v][2]*p[2] <= 0 {
					t.Fatalf("inward wall normal at %v", p)
				}
			}
			if maxR < 0.3015 || maxR > 0.3021 {
				t.Fatalf("hoop radius %v, want ~0.302", maxR)
			}
		}
	}
	want := []string{"drum_body", "drum_lid", "bung_neck", "bung_hole"}
	if !slices.Equal(names, append(slices.Clone(want), want...)) {
		t.Fatalf("meshes = %v, want base geometry only: %v per drum", names, want)
	}
	if triangles >= 2*6500 {
		t.Fatalf("triangles = %d for two drums, budget is below 6500 each", triangles)
	}
	for _, m := range d.doc.Materials {
		if m.AlphaMode != "" {
			t.Fatalf("material %q is %s, want opaque only", m.Name, m.AlphaMode)
		}
	}
	// Per drum a wall and a lid set, plus one shared bung set.
	if len(d.doc.Images) != 15 {
		t.Fatalf("images = %d, want 15", len(d.doc.Images))
	}
}
func TestGLBExportUsesCompactEncodings(t *testing.T) {
	lathe := func(points, segments int) desktop.Prop3D {
		p := desktop.Prop3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}, MeshKind: desktop.WorldPrimLathe, MeshSegments: segments}
		for i := range points {
			p.MeshProfile = append(p.MeshProfile, desktop.Vec2{X: 0.1, Y: float64(i) * 0.001})
		}
		return p
	}
	small, large := lathe(4, 16), lathe(600, 128)
	raw, err := encodeWorld3DToGLB(glbScene{Props: []desktop.Prop3D{small, small, large}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := decodeGLB(t, raw)
	first, second, third := d.doc.Meshes[0].Primitives[0], d.doc.Meshes[1].Primitives[0], d.doc.Meshes[2].Primitives[0]
	if first.Indices != second.Indices || first.Attributes["POSITION"] != second.Attributes["POSITION"] {
		t.Fatal("identical geometry is not shared")
	}
	if got := d.doc.Accessors[first.Indices].ComponentType; got != 5123 {
		t.Fatalf("small mesh index type %d, want UNSIGNED_SHORT", got)
	}
	if got := d.doc.Accessors[third.Indices].ComponentType; got != 5125 {
		t.Fatalf("large mesh index type %d, want UNSIGNED_INT", got)
	}
	want, err := buildGLTFMeshForProp(normalizeProp3DF32(large))
	if err != nil {
		t.Fatal(err)
	}
	for i, idx := range d.read(t, third.Indices) {
		if uint32(idx[0]) != want.Indices[i] {
			t.Fatalf("index %d changed", i)
		}
	}
}
