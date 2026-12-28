package ease

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type computeProfile struct {
	wasmBytes      int
	memBytes       uint32
	parseDur       time.Duration
	compileWasmDur time.Duration
	jitCompileDur  time.Duration
	initDur        time.Duration
	steadyDur      time.Duration
	frames         int
}

func runIsolatedComputeProfile(t testing.TB, relExample string, frames int) computeProfile {
	t.Helper()
	path := filepath.Join("..", "..", "examples", relExample)
	srcBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	src := string(srcBytes)

	t0 := time.Now()
	prog, err := ParseProgramFromFile(src, path)
	if err != nil {
		t.Fatalf("parse %s: %v", relExample, err)
	}
	parseDur := time.Since(t0)

	t1 := time.Now()
	wasmBytes, err := compileParsedProgramToWasmForHost(prog, src, path)
	if err != nil {
		t.Fatalf("compile %s: %v", relExample, err)
	}
	compileWasmDur := time.Since(t1)

	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler().WithMemoryLimitPages(wasmRunMaxMemoryPages))
	defer func() { _ = rt.Close(ctx) }()

	s := &wasmJITState{
		ctx:            ctx,
		headlessFrames: frames,
		startMono:      time.Now(),
		rt:             rt,
	}
	if regErr := s.registerEnv(rt); regErr != nil {
		t.Fatalf("registerEnv: %v", regErr)
	}

	t2 := time.Now()
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("CompileModule: %v", err)
	}
	s.compiledMod = compiled
	jitCompileDur := time.Since(t2)

	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		t.Fatalf("InstantiateModule: %v", err)
	}

	t3 := time.Now()
	initFn := mod.ExportedFunction("ease_init")
	res, err := initFn.Call(ctx)
	if err != nil || len(res) == 0 || res[0] == 0 {
		t.Fatalf("ease_init failed: res=%v err=%v", res, err)
	}
	initDur := time.Since(t3)

	// Measure pure steady-state frame computation isolated from compile/JIT startup.
	stepFn := mod.ExportedFunction("ease_step")
	t4 := time.Now()
	ran := 0
	for {
		sRes, sErr := stepFn.Call(ctx)
		if sErr != nil {
			t.Fatalf("ease_step frame %d failed: %v", ran, sErr)
		}
		ran++
		if len(sRes) == 0 || sRes[0] == 0 {
			break
		}
	}
	steadyDur := time.Since(t4)

	var memSize uint32
	if mem := api.Module(mod).Memory(); mem != nil {
		memSize = mem.Size()
	}

	return computeProfile{
		wasmBytes:      len(wasmBytes),
		memBytes:       memSize,
		parseDur:       parseDur,
		compileWasmDur: compileWasmDur,
		jitCompileDur:  jitCompileDur,
		initDur:        initDur,
		steadyDur:      steadyDur,
		frames:         ran,
	}
}

// TestWasmComputePerformanceSeparated measures Layer A (pure algorithm/compute mechanics)
// completely isolated from cold compile/JIT startup and GPU rendering hardware.
// The unrelaxed outer-boundary end-to-end gate remains locked in wasm_run_jit_test.go.
func TestWasmComputePerformanceSeparated(t *testing.T) {
	cases := []struct {
		example      string
		frames       int
		steadyBudget time.Duration
		maxWasmBytes int
		maxMemBytes  uint32
	}{
		{
			example:      "25_ink_fluid.ease",
			frames:       60,
			steadyBudget: 1000 * time.Millisecond,
			maxWasmBytes: 64 * 1024,
			maxMemBytes:  16 * 1024 * 1024,
		},
		{
			example:      "19_arena3d.ease",
			frames:       60,
			steadyBudget: 1000 * time.Millisecond,
			maxWasmBytes: 128 * 1024,
			maxMemBytes:  16 * 1024 * 1024,
		},
		{
			example:      "26_grid_studio.ease",
			frames:       60,
			steadyBudget: 1000 * time.Millisecond,
			maxWasmBytes: 128 * 1024,
			maxMemBytes:  16 * 1024 * 1024,
		},
	}

	for _, tc := range cases {
		t.Run(tc.example, func(t *testing.T) {
			p := runIsolatedComputeProfile(t, tc.example, tc.frames)
			msPerFrame := float64(p.steadyDur.Microseconds()) / 1000.0 / float64(p.frames)
			computeFPS := 1000.0 / max(msPerFrame, 0.001)
			coldTotal := p.parseDur + p.compileWasmDur + p.jitCompileDur + p.initDur

			t.Logf("[Layer A compute] %s: steady=%v (%.2f ms/frame, %.0f FPS) | cold=%v (parse=%v compile=%v jit=%v init=%v) | wasm=%dB mem=%dB",
				tc.example, p.steadyDur, msPerFrame, computeFPS,
				coldTotal, p.parseDur, p.compileWasmDur, p.jitCompileDur, p.initDur,
				p.wasmBytes, p.memBytes)

			if p.frames != tc.frames {
				t.Fatalf("ran %d frames, want %d", p.frames, tc.frames)
			}
			if p.wasmBytes > tc.maxWasmBytes {
				t.Fatalf("wasm binary size %d bytes exceeds deterministic limit %d bytes", p.wasmBytes, tc.maxWasmBytes)
			}
			if p.memBytes > tc.maxMemBytes {
				t.Fatalf("linear memory %d bytes exceeds bound %d bytes", p.memBytes, tc.maxMemBytes)
			}
			if raceDetectorEnabled {
				t.Logf("skipping wall-clock steady-state budget (%v) under -race", tc.steadyBudget)
				return
			}
			if p.steadyDur > tc.steadyBudget {
				t.Fatalf("steady-state compute for %d frames took %v (budget < %v)", tc.frames, p.steadyDur, tc.steadyBudget)
			}
		})
	}
}

// BenchmarkWasmCompute25InkFluidStep benchmarks a single steady-state compute frame
// of 25_ink_fluid.ease with zero GPU hardware dependency.
func BenchmarkWasmCompute25InkFluidStep(b *testing.B) {
	path := filepath.Join("..", "..", "examples", "25_ink_fluid.ease")
	srcBytes, err := os.ReadFile(path)
	if err != nil {
		b.Fatalf("read %s: %v", path, err)
	}
	src := string(srcBytes)
	prog, err := ParseProgramFromFile(src, path)
	if err != nil {
		b.Fatalf("parse: %v", err)
	}
	wasmBytes, err := compileParsedProgramToWasmForHost(prog, src, path)
	if err != nil {
		b.Fatalf("compile: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler().WithMemoryLimitPages(wasmRunMaxMemoryPages))
	defer func() { _ = rt.Close(ctx) }()
	s := &wasmJITState{
		ctx:            ctx,
		headlessFrames: b.N + 10,
		startMono:      time.Now(),
		rt:             rt,
	}
	if regErr := s.registerEnv(rt); regErr != nil {
		b.Fatalf("registerEnv: %v", regErr)
	}
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		b.Fatalf("CompileModule: %v", err)
	}
	s.compiledMod = compiled
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		b.Fatalf("InstantiateModule: %v", err)
	}
	if _, initErr := mod.ExportedFunction("ease_init").Call(ctx); initErr != nil {
		b.Fatalf("ease_init: %v", initErr)
	}
	stepFn := mod.ExportedFunction("ease_step")
	b.ResetTimer()
	for range b.N {
		if _, stepErr := stepFn.Call(ctx); stepErr != nil {
			b.Fatalf("ease_step: %v", stepErr)
		}
	}
}
