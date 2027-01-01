package ease

import (
	"testing"

	"ease-lang/internal/desktop"
)

// glTF normal maps are +Y up in image space, i.e. toward decreasing V, so
// cross(N, T) * w must point against dP/dV. On a lathe V grows upward.
func TestGLBTangentHandednessMatchesGLTFNormalMaps(t *testing.T) {
	part := desktop.Prop3D{
		Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}, MeshKind: desktop.WorldPrimLathe, MeshSegments: 24,
		MeshProfile: []desktop.Vec2{{X: 0.3, Y: 0}, {X: 0.3, Y: 0.5}, {X: 0.3, Y: 1}},
		Material:    desktop.Material3D{Opacity: 1, NormalMap: 1},
	}
	textures := map[uint32]glbTexture{1: {Width: 1, Height: 1, RGBA: []byte{128, 128, 255, 255}}}
	raw, err := encodeWorld3DToGLB(glbScene{Props: []desktop.Prop3D{part}}, textures)
	if err != nil {
		t.Fatal(err)
	}
	d := decodeGLB(t, raw)
	prim := d.doc.Meshes[0].Primitives[0]
	pos := d.read(t, prim.Attributes["POSITION"])
	normals := d.read(t, prim.Attributes["NORMAL"])
	tangents := d.read(t, prim.Attributes["TANGENT"])
	for v, tg := range tangents {
		if pos[v][1] != 0.5 {
			continue // caps use planar UVs
		}
		n := normals[v]
		if bitangentY := (n[2]*tg[0] - n[0]*tg[2]) * tg[3]; bitangentY > -0.99 {
			t.Fatalf("vertex %d: bitangent y = %v, want -1 (toward decreasing V)", v, bitangentY)
		}
	}
}
