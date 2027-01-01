package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
)

// materialScene exports four decals, one per alpha mode, plus a lathe body whose
// material carries `extra` fields.
func materialScene(out, extra string) string {
	return weightedScene(out, extra, "255")
}

// weightedScene also sets the alpha of the normal map, Ease's detail weight.
func weightedScene(out, extra, weight string) string {
	return strings.Replace(materialTemplate(out, extra), "WEIGHT", weight, 1)
}

func materialTemplate(out, extra string) string {
	return `import screen
import math

to run
    prof = sequence (screen.Point2D with x = 0.3, y = 0.0)
    prof = append prof (screen.Point2D with x = 0.3, y = 1.0)
    win = screen.Screen with width = 64, height = 64, title = "t", fps = 60
    soft = swarm over (grid 4 4 of screen.Color) -> screen.Color with r = 200, g = 160, b = 40, a = (max 0 (min 255 (it.x * 60)))
    tex = screen:texture win soft
    flat = swarm over (grid 4 4 of screen.Color) -> screen.Color with r = 128, g = 128, b = 255, a = WEIGHT
    nmap = screen:texture win flat
    body_mat = screen.Material3D with name = "body", normal_map = nmap` + extra + `
    body = screen.Prop3D with mesh = (screen:lathe prof 24), material = body_mat
    a = screen.Prop3D with mesh = (screen:decal_patch prof 0.1 0.3 0.0 1.0 0.002), material = (screen.Material3D with name = "auto", texture = tex)
    o = screen.Prop3D with mesh = (screen:decal_patch prof 0.3 0.5 0.0 1.0 0.002), material = (screen.Material3D with name = "opaque", texture = tex, alpha_mode = "opaque")
    m = screen.Prop3D with mesh = (screen:decal_patch prof 0.5 0.7 0.0 1.0 0.002), material = (screen.Material3D with name = "mask", texture = tex, alpha_mode = "mask")
    b = screen.Prop3D with mesh = (screen:decal_patch prof 0.7 0.9 0.0 1.0 0.002), material = (screen.Material3D with name = "blend", texture = tex, alpha_mode = "blend")
    n = screen:exportGlb (screen.World3D with props = (sequence body, a, o, m, b)) "` + out + `"
    say n
end

run
`
}

const easeOnlyFields = `, detail_normal_map = nmap, detail_roughness_map = nmap, detail_scale = 12.0, height_map = nmap, parallax_depth = 0.004`

func exportGo(t *testing.T, source string, path string) ([]byte, []desktop.Material3D) {
	t.Helper()
	var mats []desktop.Material3D
	opts := EvalOptions{Out: &bytes.Buffer{}, Headless: true, Policy: CapabilityPolicy{AllowAllWrite: true},
		CaptureWorld3D: func(w *desktop.World3D, _ map[uint32]desktop.PreviewTexture) {
			for _, p := range w.Props {
				mats = append(mats, p.Material)
			}
		}}
	if _, err := EvalProgramWithOptions(source, "", opts); err != nil {
		t.Fatalf("eval: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw, mats
}

func TestGLBAlphaModes(t *testing.T) {
	path := filepath.ToSlash(filepath.Join(t.TempDir(), "a.glb"))
	raw, _ := exportGo(t, materialScene(path, ""), path)
	got := map[string]string{}
	for _, m := range decodeGLB(t, raw).doc.Materials {
		got[m.Name] = m.AlphaMode
	}
	want := map[string]string{"body": "", "auto": "MASK", "opaque": "", "mask": "MASK", "blend": "BLEND"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("alpha modes = %v, want %v", got, want)
	}
}

func TestGLBWritesNormalMapsOpaque(t *testing.T) {
	dir := t.TempDir()
	fullPath := filepath.ToSlash(filepath.Join(dir, "full.glb"))
	maskedPath := filepath.ToSlash(filepath.Join(dir, "masked.glb"))
	full, _ := exportGo(t, weightedScene(fullPath, "", "255"), fullPath)
	masked, _ := exportGo(t, weightedScene(maskedPath, "", "30"), maskedPath)
	if !bytes.Equal(full, masked) {
		t.Fatalf("the detail weight leaked into the GLB: %d vs %d bytes", len(full), len(masked))
	}
}

// glTF has no detail or height maps, so they must leave no trace in the file.
func TestGLBIgnoresEaseOnlyMaterialFields(t *testing.T) {
	dir := t.TempDir()
	plainPath := filepath.ToSlash(filepath.Join(dir, "plain.glb"))
	extPath := filepath.ToSlash(filepath.Join(dir, "ext.glb"))
	plain, _ := exportGo(t, materialScene(plainPath, ""), plainPath)
	ext, mats := exportGo(t, materialScene(extPath, easeOnlyFields), extPath)
	if !bytes.Equal(plain, ext) {
		t.Fatalf("Ease-only fields changed the GLB: %d vs %d bytes", len(plain), len(ext))
	}
	body := mats[0]
	if body.DetailNormalMap == 0 || body.DetailRoughnessMap == 0 || body.HeightMap == 0 || body.DetailScale != 12 || body.ParallaxDepth == 0 {
		t.Fatalf("renderer material lost the fields: %+v", body)
	}
}

func TestMaterialExtensionsGoAndWasmParity(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.ToSlash(filepath.Join(dir, "go.glb"))
	wasmPath := filepath.ToSlash(filepath.Join(dir, "wasm.glb"))
	goRaw, goMats := exportGo(t, materialScene(goPath, easeOnlyFields), goPath)

	wasm, err := CompileProgramToWasmForHost(materialScene(wasmPath, easeOnlyFields), "")
	if err != nil {
		t.Fatalf("compile wasm: %v", err)
	}
	var wasmMats []desktop.Material3D
	exportSceneProbe = func(s glbScene) {
		for _, p := range s.Props {
			wasmMats = append(wasmMats, p.Material)
		}
	}
	defer func() { exportSceneProbe = nil }()
	var out, errOut bytes.Buffer
	if code, runErr := runWasmBytesDesktop(wasm, &out, &errOut, 1); runErr != nil || code != 0 {
		t.Fatalf("wasm run: code=%d err=%v %s", code, runErr, errOut.String())
	}
	wasmRaw, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(goRaw, wasmRaw) {
		t.Fatalf("Go and WASM GLB differ: %d vs %d bytes", len(goRaw), len(wasmRaw))
	}
	// The wire format carries scalars as f32.
	view := func(mats []desktop.Material3D) string {
		var b strings.Builder
		for _, m := range mats {
			for _, v := range []float64{float64(m.AlphaMode), float64(m.DetailNormalMap), float64(m.DetailRoughnessMap), m.DetailScale, float64(m.HeightMap), m.ParallaxDepth} {
				b.WriteString(strconv.FormatFloat(v, 'g', -1, 32))
				b.WriteByte(' ')
			}
			b.WriteString(m.Name)
			b.WriteByte('\n')
		}
		return b.String()
	}
	if g, w := view(goMats), view(wasmMats); g != w {
		t.Fatalf("material mismatch\nGo:\n%sWASM:\n%s", g, w)
	}
}
