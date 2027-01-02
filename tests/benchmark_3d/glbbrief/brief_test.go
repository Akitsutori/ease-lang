package main

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
)

func makeMinimalGLB(t *testing.T) []byte {
	t.Helper()
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"scene":  0,
		"scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes": []any{
			map[string]any{"name": "root", "children": []int{1}},
			map[string]any{
				"name":        "wheel",
				"mesh":        0,
				"translation": []float64{0, 0.25, 0.5},
			},
		},
		"meshes": []any{
			map[string]any{
				"name": "wheel_mesh",
				"primitives": []any{
					map[string]any{
						"attributes": map[string]int{"POSITION": 0},
						"indices":    1,
						"material":   0,
					},
				},
			},
		},
		"materials": []any{
			map[string]any{
				"name": "tire_rubber",
				"pbrMetallicRoughness": map[string]any{
					"baseColorFactor": []float64{0.2, 0.2, 0.2, 1.0},
					"roughnessFactor": 0.85,
					"metallicFactor":  0.05,
				},
			},
		},
		"accessors": []any{
			map[string]any{
				"count": 3,
				"min":   []float64{-0.1, -0.25, -0.25},
				"max":   []float64{0.1, 0.25, 0.25},
			},
			map[string]any{"count": 36},
		},
	}
	jsonBytes, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}
	totalLen := 12 + 8 + len(jsonBytes)
	out := make([]byte, totalLen)
	copy(out[0:4], "glTF")
	binary.LittleEndian.PutUint32(out[4:8], 2)
	binary.LittleEndian.PutUint32(out[8:12], uint32(totalLen))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(jsonBytes)))
	binary.LittleEndian.PutUint32(out[16:20], 0x4E4F534A)
	copy(out[20:], jsonBytes)
	return out
}

func TestBuildBriefExtractsBoundsMaterialsAndHierarchy(t *testing.T) {
	brief, err := BuildBrief(makeMinimalGLB(t), "sample.glb")
	if err != nil {
		t.Fatalf("BuildBrief failed: %v", err)
	}
	for _, want := range []string{
		"# GLB Structural Brief: sample.glb",
		"Nodes: 2 | Meshes: 1 | Materials: 1 | Triangles: 12",
		"tire_rubber: color=#333333 roughness=0.85 metalness=0.05",
		"- root: group",
		"  - wheel: pos=(0.000,0.250,0.500) mat=tire_rubber tris=12",
		"wbox=[(-0.100,0.000,0.250)..(0.100,0.500,0.750)]",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("missing %q in brief:\n%s", want, brief)
		}
	}
}
