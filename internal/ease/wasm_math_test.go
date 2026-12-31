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
