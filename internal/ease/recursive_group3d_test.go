package ease

import (
	"bytes"
	"context"
	"ease-lang/internal/desktop"
	"math"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func TestRecursiveDefAndUnionGoVsWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `def Leaf
    val = 0
end

def Branch
    label = ""
    children = sequence of Node
end

def Node = Leaf | Branch

to sum_tree n returns number
    if n is Leaf
        -> n.val
    end
    if n is Branch
        acc = 0
        loop over n.children
            acc = acc + (sum_tree it)
        end
        -> acc
    end
    -> 0
end

to main
    l1 = Leaf with val = 10
    l2 = Leaf with val = 25
    b1_kids = sequence of Node
    b1_kids = append b1_kids l1
    b1_kids = append b1_kids l2
    b1 = Branch with label = "sub", children = b1_kids
    l3 = Leaf with val = 7
    root_kids = sequence of Node
    root_kids = append root_kids b1
    root_kids = append root_kids l3
    root = Branch with label = "root", children = root_kids
    say "{sum_tree root}"
end

main
`
	var goBuf bytes.Buffer
	if _, err := EvalProgram(src, &goBuf); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	goOut := strings.TrimSpace(goBuf.String())
	wasmOut := strings.TrimSpace(runEaseWasmStdoutForTest(t, src))
	if goOut != "42" || wasmOut != "42" {
		t.Fatalf("expected 42 in Go and WASM, got go=%q wasm=%q", goOut, wasmOut)
	}
}

func TestRecursiveMandatoryCyclesRejected(t *testing.T) {
	t.Setenv("EASE_STD", "")
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "direct self cycle",
			src: `def Node
    next = Node
end
`,
		},
		{
			name: "mutual two-record cycle",
			src: `def A
    b = B
end
def B
    a = A
end
`,
		},
		{
			name: "mandatory cycle through union",
			src: `def Leaf
    v = 0
end
def Bad
    child = Part
end
def Part = Leaf | Bad
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseProgram(tc.src); err == nil {
				t.Fatalf("expected cyclic TypeError for %s, got nil", tc.name)
			}
		})
	}
}

func TestRecursivePropGenTerminates(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `def Leaf
    v = 1
end
def Tree
    items = sequence of Node
end
def Node = Leaf | Tree

test "recursive propgen terminates"
    given n is Node
    expect n is Node
end
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	if err := ev.RegisterDeclarations(prog); err != nil {
		t.Fatalf("RegisterDeclarations failed: %v", err)
	}
	nodeVal, ok := ev.global.SnapshotBindings()["Node"]
	if !ok {
		t.Fatal("missing Node union")
	}
	dom, domErr := buildPropDomainForValue(nodeVal, "n", harvestedConstants{}, nil, map[string]bool{})
	if domErr != nil {
		t.Fatalf("buildPropDomainForValue failed: %v", domErr)
	}
	if len(dom.seeds) == 0 {
		t.Fatal("expected non-empty propgen seeds for recursive Node union")
	}
}

func TestScreenGroup3DHierarchyGoAndWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import math
import screen

to main
    win = screen.Screen with width = 640, height = 360, title = "grp", fps = 60
    cam = screen.Camera3D with position = (screen.Point3D with x = 0, y = 1, z = -5)
    mat = screen.Material3D with color = "#ffffff"
    door_prop = screen.Prop3D with mesh = (screen:box 0.6 1.0 0.04), material = mat, position = (screen.Point3D with x = 0.3, y = 0, z = 0)
    hinge_grp = screen.Group3D with position = (screen.Point3D with x = -0.6, y = 0.5, z = 0), rotation = (screen.Point3D with x = 0, y = 1.0, z = 0), props = (sequence door_prop)
    cab_grp = screen.Group3D with rotation = (screen.Point3D with x = 0, y = (30 * math.pi / 180), z = 0), groups = (sequence hinge_grp)
    world = screen.World3D with camera = cam, groups = (sequence cab_grp)
    screen:clear win "#000000"
    screen:render win world
    st = screen:show win
    say "{st.status}"
end

main
`
	// 1. Go EvalProgram (headless, matching Linux CI without a display)
	if _, evalErr := EvalProgramWithOptions(src, "", EvalOptions{Headless: true, Out: &bytes.Buffer{}}); evalErr != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", evalErr)
	}
	// Evaluate World3D directly via a pure helper check:
	// Verify WASM render_world receives 1 flattened Prop3D with composed position & rotation!
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()

	var gotCount int
	var px, py, pz, ry float64
	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
		buf, ok := mod.Memory().Read(ptr, length)
		if !ok || len(buf) < 104 {
			return
		}
		w, scene, okDec := jitDecodeWorld3D(mod, buf)
		if !okDec {
			return
		}
		w.Props = append(w.Props, scene.Props...)
		flattenGlbGroupsToProps(scene.Groups, desktop.Transform3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}}, &w.Props)
		gotCount = len(w.Props)
		if gotCount == 1 {
			px, py, pz, ry = w.Props[0].Pos.X, w.Props[0].Pos.Y, w.Props[0].Pos.Z, w.Props[0].Rot.Y
		}
	}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("grid_proj_dispatch").
		Instantiate(ctx)
	if err != nil {
		t.Fatalf("instantiate env: %v", err)
	}
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm: %v", err)
	}
	if _, err := mod.ExportedFunction("ease_init").Call(ctx); err != nil {
		t.Fatalf("ease_init failed: %v", err)
	}

	// Verify against Go composeTransform3D
	cabRot := 30.0 * math.Pi / 180.0
	zero := desktop.Vec3{}
	one := desktop.Vec3{X: 1, Y: 1, Z: 1}
	wantHPos, wantHRot, wantHScale := composeTransform3D(
		zero, desktop.Vec3{Y: cabRot}, one,
		desktop.Vec3{X: -0.6, Y: 0.5, Z: 0}, desktop.Vec3{Y: 1.0}, one,
	)
	wantPos, wantRot, _ := composeTransform3D(
		wantHPos, wantHRot, wantHScale,
		desktop.Vec3{X: 0.3, Y: 0, Z: 0}, zero, one,
	)
	if gotCount != 1 {
		t.Fatalf("expected 1 flattened Prop3D, got %d", gotCount)
	}
	if math.Abs(px-wantPos.X) > 1e-4 || math.Abs(py-wantPos.Y) > 1e-4 || math.Abs(pz-wantPos.Z) > 1e-4 || math.Abs(ry-wantRot.Y) > 1e-4 {
		t.Fatalf("WASM Group3D transform mismatch: got (%.4f,%.4f,%.4f) ry=%.4f, want (%.4f,%.4f,%.4f) ry=%.4f",
			px, py, pz, ry, wantPos.X, wantPos.Y, wantPos.Z, wantRot.Y)
	}
}
