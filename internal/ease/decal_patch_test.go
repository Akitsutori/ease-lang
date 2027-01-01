package ease

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// A decal must stay outside the faceted lathe it covers, face outward, and keep
// the exporter from adding vertex AO that the underlying surface does not share.
func TestGLBDecalPatchHugsLatheProfile(t *testing.T) {
	dir := t.TempDir()
	source := func(out string) string {
		return `import screen
import math

to run
    prof = sequence (screen.Point2D with x = 0.29, y = 0.0)
    prof = append prof (screen.Point2D with x = 0.29, y = 0.27)
    prof = append prof (screen.Point2D with x = 0.296, y = 0.285)
    prof = append prof (screen.Point2D with x = 0.302, y = 0.30)
    prof = append prof (screen.Point2D with x = 0.296, y = 0.315)
    prof = append prof (screen.Point2D with x = 0.29, y = 0.33)
    prof = append prof (screen.Point2D with x = 0.29, y = 0.80)
    prof = append prof (screen.Point2D with x = 0.26, y = 0.79)
    win = screen.Screen with width = 64, height = 64, title = "t", fps = 60
    cut = swarm over (grid 4 4 of screen.Color) -> screen.Color with r = 200, g = 160, b = 40, a = (max 0 (min 255 ((it.x - 2) * 255)))
    mat = screen.Material3D with texture = (screen:texture win cut)
    body = screen.Prop3D with name = "body", mesh = (screen:lathe prof 48), material = mat
    part = screen.Prop3D with name = "decal", mesh = (screen:decal_patch prof 0.2 0.5 0.4 1.2 0.0015), material = mat
    ring = screen.Prop3D with name = "ring", mesh = (screen:decal_patch prof 0.28 0.32 0.0 math.tau 0.0015), material = mat
    n = screen:exportGlb (screen.World3D with props = (sequence body, part, ring)) "` + out + `"
    say n
end

run
`
	}
	goPath := filepath.ToSlash(filepath.Join(dir, "go.glb"))
	if _, err := EvalProgramWithOptions(source(goPath), "", EvalOptions{Out: &bytes.Buffer{}, Headless: true, Policy: CapabilityPolicy{AllowAllWrite: true}}); err != nil {
		t.Fatalf("eval: %v", err)
	}
	raw, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatal(err)
	}
	d := decodeGLB(t, raw)

	profile := [][2]float64{{0.29, 0}, {0.29, 0.27}, {0.296, 0.285}, {0.302, 0.30}, {0.296, 0.315}, {0.29, 0.33}, {0.29, 0.80}}
	wall := func(y float64) float64 {
		for i := 1; i < len(profile); i++ {
			a, b := profile[i-1], profile[i]
			if y <= b[1]+1e-6 {
				return a[0] + (b[0]-a[0])*(y-a[1])/(b[1]-a[1])
			}
		}
		t.Fatalf("height %v above wall", y)
		return 0
	}
	bounds := map[string][2]float64{"decal": {0.2, 0.5}, "ring": {0.28, 0.32}}
	seen := 0
	for _, mesh := range d.doc.Meshes {
		want, isDecal := bounds[mesh.Name]
		if !isDecal {
			continue
		}
		seen++
		prim := mesh.Primitives[0]
		if _, ok := prim.Attributes["COLOR_0"]; ok {
			t.Fatalf("%s: cutout decal must not carry its own vertex AO", mesh.Name)
		}
		pos := d.read(t, prim.Attributes["POSITION"])
		normals := d.read(t, prim.Attributes["NORMAL"])
		indices := d.read(t, prim.Indices)
		low, high := math.Inf(1), math.Inf(-1)
		for v, p := range pos {
			low, high = min(low, p[1]), max(high, p[1])
			radius := math.Hypot(p[0], p[2])
			if gap := radius - wall(p[1]); gap < 0.0008 || gap > 0.0025 {
				t.Fatalf("%s: vertex %v sits %v above the wall", mesh.Name, p, gap)
			}
			if normals[v][0]*p[0]+normals[v][2]*p[2] <= 0 {
				t.Fatalf("%s: inward normal at %v", mesh.Name, p)
			}
			for _, uv := range d.read(t, prim.Attributes["TEXCOORD_0"])[v] {
				if uv < 0 || uv > 1 {
					t.Fatalf("%s: uv %v", mesh.Name, uv)
				}
			}
		}
		// Texture rows follow real height, so artwork is not stretched by profile point spacing.
		for v, uv := range d.read(t, prim.Attributes["TEXCOORD_0"]) {
			if math.Abs(uv[1]-(pos[v][1]-low)/(high-low)) > 0.005 {
				t.Fatalf("%s: v=%v at height %v", mesh.Name, uv[1], pos[v][1])
			}
		}
		if math.Abs(low-want[0]) > 1e-3 || math.Abs(high-want[1]) > 1e-3 {
			t.Fatalf("%s spans %v..%v, want %v", mesh.Name, low, high, want)
		}
		// Chord midpoints must clear the body's outermost facet as well.
		for i := 0; i+2 < len(indices); i += 3 {
			for e := range 3 {
				a, b := pos[int(indices[i+e][0])], pos[int(indices[i+(e+1)%3][0])]
				mid := math.Hypot((a[0]+b[0])/2, (a[2]+b[2])/2)
				if mid <= wall((a[1]+b[1])/2) {
					t.Fatalf("%s: edge dips into the body at %v", mesh.Name, a)
				}
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d decals, want 2", seen)
	}

	wasmPath := filepath.ToSlash(filepath.Join(dir, "wasm.glb"))
	wasm, err := CompileProgramToWasmForHost(source(wasmPath), "")
	if err != nil {
		t.Fatalf("compile wasm: %v", err)
	}
	var out, errOut bytes.Buffer
	if code, runErr := runWasmBytesDesktop(wasm, &out, &errOut, 1); runErr != nil || code != 0 {
		t.Fatalf("wasm run: code=%d err=%v %s", code, runErr, errOut.String())
	}
	wasmRaw, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, wasmRaw) {
		t.Fatalf("Go and WASM GLB differ: %d vs %d bytes", len(raw), len(wasmRaw))
	}
}
