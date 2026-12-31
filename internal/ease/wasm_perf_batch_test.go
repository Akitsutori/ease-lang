package ease

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func runWasmWithWazeroBench(t *testing.T, src string, hostCLI bool, runs int) (medianMs float64, peakMemMB float64, output string) {
	t.Helper()
	var wasmBytes []byte
	var err error
	if hostCLI {
		wasmBytes, err = CompileProgramToWasmForHost(src, "")
	} else {
		wasmBytes, err = CompileProgramToWasm(src, "")
	}
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(4096))
	defer func() { _ = rt.Close(ctx) }()

	var prints []string
	readStr := func(mem api.Memory, ptr, l uint32) string {
		if l == 0 {
			return ""
		}
		b, ok := mem.Read(ptr, l)
		if !ok {
			return ""
		}
		return string(b)
	}
	b := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		prints = append(prints, readStr(m.Memory(), ptr, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		panic("WASM panic: " + readStr(m.Memory(), ptr, l))
	}).Export("panic").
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
		NewFunctionBuilder().WithFunc(func(min, max int64) int64 { return (min + max) / 2 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := []byte(strconv.FormatFloat(val, 'f', -1, 64))
		n := min(len(s), int(bufCap))
		if n > 0 {
			m.Memory().Write(bufPtr, s[:n])
		}
		return uint32(n)
	}).Export("f64_to_text")
	if hostCLI {
		b = b.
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
			NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_now").
			NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
			NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
			NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
			NewFunctionBuilder().WithFunc(func(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
			if fn := mod.ExportedFunction("__ease_gp_" + strconv.Itoa(int(kernelIdx))); fn != nil {
				_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
			}
		}).Export("grid_proj_dispatch")
	}
	if _, instErr := b.Instantiate(ctx); instErr != nil {
		t.Fatalf("host init failed: %v", instErr)
	}
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("wazero compile failed: %v", err)
	}
	var samples []float64
	var peak uint32
	for i := range runs + 1 {
		prints = prints[:0]
		mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("m"+strconv.Itoa(i)))
		if err != nil {
			t.Fatalf("instantiate failed: %v", err)
		}
		t0 := time.Now()
		_, err = mod.ExportedFunction("ease_init").Call(ctx)
		ms := float64(time.Since(t0).Nanoseconds()) / 1e6
		if err != nil {
			_ = mod.Close(ctx)
			t.Fatalf("ease_init failed: %v", err)
		}
		if mod.Memory().Size() > peak {
			peak = mod.Memory().Size()
		}
		output = strings.TrimSpace(strings.Join(prints, "\n"))
		_ = mod.Close(ctx)
		if i > 0 {
			samples = append(samples, ms)
		}
	}
	// insertion sort
	for i := 1; i < len(samples); i++ {
		v := samples[i]
		j := i - 1
		for j >= 0 && samples[j] > v {
			samples[j+1] = samples[j]
			j--
		}
		samples[j+1] = v
	}
	return samples[len(samples)/2], float64(peak) / (1024 * 1024), output
}

func assertWasmMatchesGoHost(t *testing.T, src string) string {
	t.Helper()
	var buf bytes.Buffer
	if _, err := EvalProgram(src, &buf); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	goOut := strings.TrimSpace(buf.String())
	_, _, wasmOut := runWasmWithWazeroBench(t, src, true, 1)
	if wasmOut != goOut {
		t.Fatalf("Go vs WASM mismatch:\n  Go:   %q\n  WASM: %q", goOut, wasmOut)
	}
	return wasmOut
}

func TestWasmPerfBatchBench(t *testing.T) {
	if os.Getenv("EASE_RUN_PERF_BATCH") != "1" {
		t.Skip("set EASE_RUN_PERF_BATCH=1 to run WASM perf batch measurements")
	}
	workloads := []struct {
		id      string
		hostCLI bool
		src     string
	}{
		{
			id: "fib35",
			src: `to fib n returns number
  if n < 2
    -> n
  end
  -> (fib (n - 1)) + (fib (n - 2))
end
to start
  say fib 35
end
start
`,
		},
		{
			id: "grid_simd_project",
			src: `to start
  g = grid 200 200 of number with 1
  other = grid 200 200 of number with 2
  i = 0
  loop
    if i >= 100
      -> stop
    end
    tmp = g * 2 + other
    g = loop over tmp -> (it.value % 97) + 1
    i = i + 1
  end
  say sum g
end
start
`,
		},
		{
			id: "grid_point_updates",
			src: `to start
  g = grid 100 100 of number with 0
  i = 0
  loop
    if i >= 2000
      -> stop
    end
    x = ((i * 37) % 100) + 1
    y = ((i * 73) % 100) + 1
    val = ((i * 17) % 997) + 1
    g = update g x y val
    i = i + 1
  end
  say sum g
end
start
`,
		},
		{
			id:      "map_lookups",
			hostCLI: true,
			src: `to start
  m = map of number by text
  i = 1
  loop
    if i > 5000
      -> stop
    end
    k = "k_{i}"
    v = (i * 31) % 1000
    m = insert m k v
    i = i + 1
  end
  acc = 0
  j = 1
  loop
    if j > 20000
      -> stop
    end
    idx = ((j * 97) % 6500) + 1
    k = "k_{idx}"
    v = get m k or 0
    acc = acc + v
    j = j + 1
  end
  say acc
end
start
`,
		},
		{
			id: "set_lookups",
			src: `to start
  s = set of text
  i = 1
  loop
    if i > 5000
      -> stop
    end
    s = include s "k_{i}"
    i = i + 1
  end
  hits = 0
  j = 1
  loop
    if j > 20000
      -> stop
    end
    idx = ((j * 97) % 6500) + 1
    if contains s "k_{idx}"
      hits = hits + 1
    end
    j = j + 1
  end
  say hits
end
start
`,
		},
	}
	for _, w := range workloads {
		ms, memMB, out := runWasmWithWazeroBench(t, w.src, w.hostCLI, 5)
		t.Logf("%-20s %8.2f ms | wasm %6.1f MB | out=%s", w.id, ms, memMB, out)
	}
}

func TestWasmGridInPlaceAndIntermediateParity(t *testing.T) {
	src := `to start
  # Unaliased local in-place update loop
  g = grid 8 8 of number with 1
  i = 0
  loop
    if i >= 20
      -> stop
    end
    x = (i % 8) + 1
    y = ((i * 3) % 8) + 1
    g = update g x y (i + 10)
    i = i + 1
  end

  # Aliased grid must stay immutable
  orig = grid 4 4 of number with 5
  copy_g = orig
  copy_g = update copy_g 2 3 99

  # Self-referencing update must read before mutating
  sref = grid 3 1 of number with 1
  sref = update sref 2 1 42
  sref = update sref 1 1 (get sref 2 1)

  # Anonymous grid arithmetic intermediates
  a = grid 4 4 of number with 2
  b = grid 4 4 of number with 3
  c = (a * 2 + b) + (b * 3 - a)
  d = (update a 1 1 10) + b

  say "g={sum g}|orig={get orig 2 3}|copy={get copy_g 2 3}|sref={get sref 1 1},{get sref 2 1}|c={sum c}|d={sum d}"
end
start
`
	assertWasmMatchesGoHost(t, src)
}

func TestWasmGridInPlaceOutOfBoundsPanics(t *testing.T) {
	src := `to start
  g = grid 4 4 of number with 0
  g = update g 5 1 99
  say sum g
end
start
`
	wasmBytes, err := CompileProgramToWasm(src, "")
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(4096))
	defer func() { _ = rt.Close(ctx) }()
	panicked := false
	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(context.Context, api.Module, uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(context.Context, api.Module, uint32, uint32) {
		panicked = true
	}).Export("panic").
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
		NewFunctionBuilder().WithFunc(func(min, max int64) int64 { return min }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(context.Context, api.Module, float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
		Instantiate(ctx)
	if err != nil {
		t.Fatalf("host init failed: %v", err)
	}
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate failed: %v", err)
	}
	_, err = mod.ExportedFunction("ease_init").Call(ctx)
	if err == nil && !panicked {
		t.Fatalf("expected OOB panic on in-place grid update, but call succeeded")
	}
}

func TestWasmSetHashIndexParity(t *testing.T) {
	src := `def Point
  x = 0
  y = 0
end

to start
  # Text set: include, dup, exclude, merge, contains, CoW branching
  s0 = set of text
  s0 = include s0 "alpha"
  s0 = include s0 "beta"
  s0 = include s0 "alpha"
  s1 = include s0 "gamma"
  s2 = include s0 "delta"
  s3 = exclude s1 "beta"
  s4 = merge s3 s2
  eq1 = "n"
  if s4 is (merge s2 s3)
    eq1 = "y"
  end
  f1 = "n"
  if contains s1 "delta"
    f1 = "y"
  end
  f2 = "n"
  if contains s2 "gamma"
    f2 = "y"
  end
  f3 = "n"
  if contains s3 "beta"
    f3 = "y"
  end
  say "txt={size s0},{size s1},{size s2},{f1},{f2},{f3},{size s4},{eq1}"

  # Numeric set with -0.0 normalization
  ns = set of number
  ns = include ns 0
  ns = include ns -0
  ns = include ns 3
  ns = include ns 1
  n0 = "n"
  if contains ns 0
    n0 = "y"
  end
  nm0 = "n"
  if contains ns -0
    nm0 = "y"
  end
  say "num={size ns},{n0},{nm0},{sum ns}"

  # Sequence cast & set iteration (deterministic sorted order)
  xs = sequence "c", "a", "b", "a"
  cs = xs as set
  out = ""
  loop over cs
    out = out + it
  end
  say "cast={size cs},{out}"

  # Record set (linear fallback)
  rs = set of Point
  rs = include rs (Point with x = 1, y = 2)
  rs = include rs (Point with x = 1, y = 2)
  rs = include rs (Point with x = 3, y = 4)
  rh = "n"
  if contains rs (Point with x = 1, y = 2)
    rh = "y"
  end
  rm = "n"
  if contains rs (Point with x = 9, y = 9)
    rm = "y"
  end
  say "rec={size rs},{rh},{rm}"

  # keys(map) returned as wkSet with CoW safety
  m = map of number by text
  m = insert m "one" 1
  m = insert m "two" 2
  ks = keys m
  ks2 = include ks "three"
  k1 = "n"
  if contains ks "one"
    k1 = "y"
  end
  k2 = "n"
  if contains ks "three"
    k2 = "y"
  end
  k3 = "n"
  if contains ks2 "three"
    k3 = "y"
  end
  say "keys={size ks},{k1},{k2},{size ks2},{k3}"
end
start
`
	assertWasmMatchesGoHost(t, src)
}

func TestWasmSwarmGridParCaptureAndParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import math

to cell_fn x y n bias returns number
    v = math:pnoise (x / 8.0) (y / 8.0) 4 4
    -> round ((v * 200.0) + bias + (x + y) / n)
end

to main
    n = 16
    bias = 17.5
    g_loop = loop over (grid n n of number) -> cell_fn it.x it.y n bias
    g_swarm = swarm over (grid n n of number) -> cell_fn it.x it.y n bias
    if g_loop is g_swarm
        say "eq=yes"
    else
        say "eq=no"
    end
    say "sum={sum g_swarm}"
    say "c11={get g_swarm 1 1},c89={get g_swarm 8 9},c1616={get g_swarm 16 16}"
end
main
`
	var goOut bytes.Buffer
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()

	var prints []string
	var dispatchCount int
	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		b, _ := m.Memory().Read(ptr, l)
		prints = append(prints, string(b))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		b, _ := m.Memory().Read(ptr, l)
		t.Fatalf("WASM panic: %s", string(b))
	}).Export("panic").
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
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := []byte(strconv.FormatFloat(val, 'f', -1, 64))
		n := min(len(s), int(bufCap))
		if n > 0 {
			m.Memory().Write(bufPtr, s[:n])
		}
		return uint32(n)
	}).Export("f64_to_text").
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
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
		dispatchCount++
		if fn := mod.ExportedFunction("__ease_gp_" + strconv.Itoa(int(kernelIdx))); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
	}).Export("grid_proj_dispatch").
		Instantiate(ctx)
	if err != nil {
		t.Fatalf("instantiate env: %v", err)
	}
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm: %v", err)
	}
	if fn := mod.ExportedFunction("ease_init"); fn != nil {
		if _, err := fn.Call(ctx); err != nil {
			t.Fatalf("ease_init error: %v", err)
		}
	}
	if dispatchCount != 2 {
		t.Fatalf("expected 2 grid_proj_dispatch calls (loop + swarm), got %d", dispatchCount)
	}
	wasmStr := strings.Join(prints, "\n")
	goStr := strings.TrimSpace(goOut.String())
	if wasmStr != goStr {
		t.Fatalf("Go vs WASM mismatch:\nGo:\n%s\nWASM:\n%s", goStr, wasmStr)
	}
	if !strings.Contains(wasmStr, "eq=yes") {
		t.Fatalf("expected eq=yes, got:\n%s", wasmStr)
	}
}
