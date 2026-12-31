package ease

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func runEaseWasmStdoutForTest(t *testing.T, src string) string {
	t.Helper()
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer func() { _ = r.Close(ctx) }()

	var lines []string
	_, err = r.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, p, l uint32) {
		lines = append(lines, jitReadStr(m, p, l))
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
	return strings.Join(lines, "\n")
}

func TestDomainFieldDefaultGoAndWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import screen

def Channel = number >= 0 and <= 255
def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def CardLast4 = "{Digit: 4}"
def BlendMode = "normal" | "add"
def PortOrAuto = number >= 1024 and <= 65535 | "auto"

def Color
    r = Channel
    g = Channel with 0
    b = Channel with 0
    a = Channel with 255
    blend = BlendMode with "normal"
    code = CardLast4 with "0000"
    port = PortOrAuto with "auto"
    scr_blend = screen.BlendMode with "add"
end

to main
    c1 = Color with r = 200
    c2 = c1 with b = 135, port = 8080, blend = "add", code = "4242"
    p1 = "num"
    if c1.port is "auto"
        p1 = "auto"
    end
    p2 = "other"
    if c2.port is number
        p2 = "8080"
    end
    say "{c1.r},{c1.g},{c1.b},{c1.a},{c1.blend},{c1.code},{p1},{c1.scr_blend}"
    say "{c2.r},{c2.g},{c2.b},{c2.a},{c2.blend},{c2.code},{p2},{c2.scr_blend}"
    m = screen.Material3D with color = "#ffffff"
    say "{m.pattern},{m.blend}"
end

main
`
	var goBuf bytes.Buffer
	if _, err := EvalProgram(src, &goBuf); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	goOut := strings.TrimSpace(strings.ReplaceAll(goBuf.String(), "\r\n", "\n"))
	wasmOut := strings.TrimSpace(runEaseWasmStdoutForTest(t, src))
	if goOut != wasmOut {
		t.Fatalf("Go vs WASM parity mismatch:\nGo:\n%s\nWASM:\n%s", goOut, wasmOut)
	}
	want := "200,0,0,255,normal,0000,auto,add\n200,0,135,255,add,4242,8080,add\nsolid,normal"
	if goOut != want {
		t.Fatalf("unexpected output:\ngot:\n%s\nwant:\n%s", goOut, want)
	}
}

func TestDomainFieldDefaultPropertyGenExploresDomain(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `def Channel = number >= 0 and <= 255

def Color
    r = Channel
    g = Channel with 0
    b = Channel with 0
    a = Channel with 255
end

test "given c is Color explores full Channel domain"
    given c is Color
    expect c.r >= 0 and c.r <= 255
    expect c.a >= 0 and c.a <= 255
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
	colorVal, ok := ev.global.SnapshotBindings()["Color"]
	if !ok {
		t.Fatal("missing Color prototype")
	}
	rec := colorVal.(*RecordValue)
	if rec.Required["a"] {
		t.Fatal("expected Color.a to have Required=false")
	}
	dom, domErr := buildPropDomainForValue(rec, "c", harvestedConstants{}, nil, map[string]bool{})
	if domErr != nil {
		t.Fatalf("buildPropDomainForValue failed: %v", domErr)
	}
	seenNonDefaultA := false
	for _, s := range dom.seeds {
		rv := s.(*RecordValue)
		if av, ok := rv.Fields["a"].(float64); ok && av != 255 {
			seenNonDefaultA = true
			break
		}
	}
	if !seenNonDefaultA {
		t.Fatal("expected propgen seeds for Color.a to explore Channel values beyond default 255")
	}
}

func TestDomainFieldDefaultNegativeAndStrictCast(t *testing.T) {
	t.Setenv("EASE_STD", "")
	badCases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name: "invalid numeric domain default",
			src: `def Channel = number >= 0 and <= 255
def Color
    a = Channel with 300
end
`,
			wantSub: "Channel",
		},
		{
			name: "invalid text pattern default",
			src: `def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def CardLast4 = "{Digit: 4}"
def Card
    code = CardLast4 with "12AB"
end
`,
			wantSub: "CardLast4",
		},
		{
			name: "invalid union default",
			src: `def BlendMode = "normal" | "add"
def Layer
    blend = BlendMode with "multiply"
end
`,
			wantSub: "BlendMode",
		},
		{
			name: "invalid update on instance",
			src: `def Channel = number >= 0 and <= 255
def Color
    a = Channel with 255
end
to main
    c1 = Color
    c2 = c1 with a = 999
    say "{c2.a}"
end
main
`,
			wantSub: "Channel",
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := ParseProgram(tc.src)
			if err == nil {
				err = validateProgramTypesWithMode(prog, tc.src, false)
			}
			if err == nil {
				t.Fatalf("expected TypeError containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSub, err)
			}
		})
	}

	// Strict outer boundary: `raw as Color` must still fail when `a` is missing in JSON!
	castSrc := `def Channel = number >= 0 and <= 255
def Color
    r = Channel
    a = Channel with 255
end
m = '{"r": 100}' as json
c = m as Color
`
	if _, err := EvalProgram(castSrc, &bytes.Buffer{}); err == nil {
		t.Fatal("expected 'm as Color' with missing field 'a' to fail strict cast")
	}
}
