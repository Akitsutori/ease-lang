package ease

import (
	"bytes"
	"context"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func TestStdMathGoVsWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import math

to fmt_num v returns text
    r = round (v * 1000000)
    -> "{r}"
end

to main
    say "{fmt_num math.pi}"
    say "{fmt_num math.tau}"
    say "{fmt_num (math:sin 0.7)}"
    say "{fmt_num (math:cos 0.7)}"
    say "{fmt_num (math:tan 0.7)}"
    say "{fmt_num (math:atan2 0.35 -2.4)}"
    say "{fmt_num (math:atan2 -1.2 -0.5)}"
    say "{fmt_num (math:atan2 1.5 0.0)}"
    say "{fmt_num (math:sqrt 2.25)}"
    say "{fmt_num (math:pow 2.5 3.2)}"
    say "{fmt_num (math:pow -2.0 3)}"
    say "{fmt_num (math:exp 1.5)}"
    say "{fmt_num (math:log 4.5)}"
    say "{fmt_num (math:clamp 12 0 10)}"
    say "{fmt_num (math:lerp 10 20 0.25)}"
    say "{fmt_num (math:noise 3.4 7.8)}"
    say "{fmt_num (math:noise -1.25 4.6)}"
    say "{fmt_num (math:pnoise 3.4 7.8 5 3)}"
    say "{fmt_num (math:pnoise -1.25 -4.6 5 3)}"
end

main
`
	// 1. Run in Go evaluator
	var goOut bytes.Buffer
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}

	// 2. Compile & run in WASM
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer func() { _ = r.Close(ctx) }()

	var wasmLines []string
	_, err = r.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, p, l uint32) {
		wasmLines = append(wasmLines, jitReadStr(m, p, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := strconv.FormatFloat(val, 'f', -1, 64)
		b := []byte(s)
		if len(b) > int(bufCap) {
			b = b[:bufCap]
		}
		_ = m.Memory().Write(bufPtr, b)
		return uint32(len(b))
	}).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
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
	mod, err := r.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm: %v", err)
	}
	if fn := mod.ExportedFunction("ease_init"); fn != nil {
		if _, err := fn.Call(ctx); err != nil {
			t.Fatalf("ease_init error: %v", err)
		}
	}

	goLines := strings.Split(strings.TrimSpace(goOut.String()), "\n")
	if len(goLines) != len(wasmLines) {
		t.Fatalf("line count mismatch: go=%d (%v) wasm=%d (%v)", len(goLines), goLines, len(wasmLines), wasmLines)
	}
	for i := range goLines {
		gv, _ := strconv.ParseFloat(strings.TrimSpace(goLines[i]), 64)
		wv, _ := strconv.ParseFloat(strings.TrimSpace(wasmLines[i]), 64)
		if math.Abs(gv-wv) > 1 {
			t.Fatalf("line %d mismatch: go=%q wasm=%q", i, goLines[i], wasmLines[i])
		}
	}
}

func runWasmMathTestSrc(t *testing.T, src string) ([]string, []string) {
	t.Helper()
	t.Setenv("EASE_STD", "")
	var goOut bytes.Buffer
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer func() { _ = r.Close(ctx) }()

	var wasmLines []string
	_, err = r.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, p, l uint32) {
		wasmLines = append(wasmLines, jitReadStr(m, p, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, p, l uint32) {
		t.Fatalf("wasm panic: %s", jitReadStr(m, p, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := strconv.FormatFloat(val, 'f', -1, 64)
		b := []byte(s)
		if len(b) > int(bufCap) {
			b = b[:bufCap]
		}
		_ = m.Memory().Write(bufPtr, b)
		return uint32(len(b))
	}).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(int64, int64) int64 { return 1 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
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
	mod, err := r.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm: %v", err)
	}
	if fn := mod.ExportedFunction("ease_init"); fn != nil {
		if _, err := fn.Call(ctx); err != nil {
			t.Fatalf("ease_init error: %v", err)
		}
	}
	goLines := strings.Split(strings.TrimSpace(goOut.String()), "\n")
	return goLines, wasmLines
}

func TestWasmMathPNoise(t *testing.T) {
	src := `import math

to fmt_num v returns text
    r = round (v * 100000000)
    -> "{r}"
end

to main
    a0 = math:pnoise 3.4 7.8 5 3
    ax = math:pnoise (3.4 + 5) 7.8 5 3
    ay = math:pnoise 3.4 (7.8 + 3) 5 3
    b0 = math:pnoise 0.125 1.875 7 4
    bx = math:pnoise (0.125 + 7) 1.875 7 4
    by = math:pnoise 0.125 (1.875 + 4) 7 4
    c0 = math:pnoise -1.25 -4.6 5 3
    cx = math:pnoise (-1.25 + 5) -4.6 5 3
    cy = math:pnoise -1.25 (-4.6 + 3) 5 3
    cneg = math:pnoise (-1.25 - 5) (-4.6 - 3) 5 3
    d0 = math:pnoise 0.35 0.75 0 -2
    d1 = math:pnoise 1.35 2.75 0 -2
    d2 = math:pnoise 0.35 0.75 1 1

    say "{fmt_num a0}"
    say "{fmt_num ax}"
    say "{fmt_num ay}"
    say "{fmt_num b0}"
    say "{fmt_num bx}"
    say "{fmt_num by}"
    say "{fmt_num c0}"
    say "{fmt_num cx}"
    say "{fmt_num cy}"
    say "{fmt_num cneg}"
    say "{fmt_num d0}"
    say "{fmt_num d1}"
    say "{fmt_num d2}"
end

main
`
	goLines, wasmLines := runWasmMathTestSrc(t, src)
	if len(goLines) != 13 || len(wasmLines) != 13 {
		t.Fatalf("unexpected line counts: go=%d wasm=%d", len(goLines), len(wasmLines))
	}
	vals := make([]float64, 13)
	distinct := map[string]bool{}
	for i := range goLines {
		if strings.TrimSpace(goLines[i]) != strings.TrimSpace(wasmLines[i]) {
			t.Fatalf("Go vs WASM mismatch on line %d: go=%q wasm=%q", i, goLines[i], wasmLines[i])
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(goLines[i]), 64)
		if err != nil {
			t.Fatalf("parse line %d (%q): %v", i, goLines[i], err)
		}
		v /= 100000000.0
		if v < 0.0 || v > 1.0 {
			t.Fatalf("line %d value %v out of [0, 1]", i, v)
		}
		vals[i] = v
		distinct[strings.TrimSpace(goLines[i])] = true
	}
	if vals[0] != vals[1] || vals[0] != vals[2] {
		t.Fatalf("positive periodicity failed: a0=%v ax=%v ay=%v", vals[0], vals[1], vals[2])
	}
	if vals[3] != vals[4] || vals[3] != vals[5] {
		t.Fatalf("fractional non-square periodicity failed: b0=%v bx=%v by=%v", vals[3], vals[4], vals[5])
	}
	if vals[6] != vals[7] || vals[6] != vals[8] || vals[6] != vals[9] {
		t.Fatalf("negative periodicity failed: c0=%v cx=%v cy=%v cneg=%v", vals[6], vals[7], vals[8], vals[9])
	}
	if vals[10] != vals[11] || vals[10] != vals[12] {
		t.Fatalf("period < 1 clamping failed: d0=%v d1=%v d2=%v", vals[10], vals[11], vals[12])
	}
	if len(distinct) < 3 {
		t.Fatalf("pnoise appears constant: distinct=%d (%v)", len(distinct), vals)
	}
}

func TestWasmMathHelpersAndFbm(t *testing.T) {
	src := `import math

to fmt_num v returns text
    r = round (v * 100000000)
    -> "{r}"
end

to main
    a1 = abs -4.25
    a2 = abs 3.5
    f1 = math:fract 3.75
    f2 = math:fract -1.25
    s1 = math:saturate -0.5
    s2 = math:saturate 0.35
    s3 = math:saturate 1.8
    sm1 = math:smoothstep 0.2 0.8 0.1
    sm2 = math:smoothstep 0.2 0.8 0.5
    sm3 = math:smoothstep 0.2 0.8 0.9
    fb0 = math:fbm 1.35 2.75 4 4 3
    fbx = math:fbm (1.35 + 4) 2.75 4 4 3
    fby = math:fbm 1.35 (2.75 + 3) 4 4 3
    fbn = math:fbm 1.35 2.75 4 0 0

    say "{fmt_num a1}"
    say "{fmt_num a2}"
    say "{fmt_num f1}"
    say "{fmt_num f2}"
    say "{fmt_num s1}"
    say "{fmt_num s2}"
    say "{fmt_num s3}"
    say "{fmt_num sm1}"
    say "{fmt_num sm2}"
    say "{fmt_num sm3}"
    say "{fmt_num fb0}"
    say "{fmt_num fbx}"
    say "{fmt_num fby}"
    say "{fmt_num fbn}"
end

main
`
	goLines, wasmLines := runWasmMathTestSrc(t, src)
	if len(goLines) != 14 || len(wasmLines) != 14 {
		t.Fatalf("unexpected line counts: go=%d wasm=%d", len(goLines), len(wasmLines))
	}
	for i := range goLines {
		if strings.TrimSpace(goLines[i]) != strings.TrimSpace(wasmLines[i]) {
			t.Fatalf("Go vs WASM mismatch on line %d: go=%q wasm=%q", i, goLines[i], wasmLines[i])
		}
	}
	if strings.TrimSpace(goLines[10]) != strings.TrimSpace(goLines[11]) || strings.TrimSpace(goLines[10]) != strings.TrimSpace(goLines[12]) {
		t.Fatalf("periodic fbm mismatch: fb0=%q fbx=%q fby=%q", goLines[10], goLines[11], goLines[12])
	}
}
