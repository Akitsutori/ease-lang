package ease

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"golang.org/x/text/unicode/norm"
)

func compileEaseToWasmBytes(t testing.TB, src string) []byte {
	t.Helper()
	wasmBytes, err := CompileProgramToWasmForHost(src, "adversarial.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	return wasmBytes
}

func runCompiledWasmWithAskInput(wasmBytes []byte, askInput string) (stdout string, trapMsg string, err error) {
	ctx := context.Background()
	rtCfg := wazero.NewRuntimeConfigCompiler().WithMemoryLimitPages(4096)
	rt := wazero.NewRuntimeWithConfig(ctx, rtCfg)
	defer func() { _ = rt.Close(ctx) }()

	var out bytes.Buffer
	var activeMod api.Module
	hostTrapped := false
	noopVoid := func() {}

	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			if mem := mod.Memory(); mem != nil {
				if buf, ok := mem.Read(ptr, length); ok {
					out.Write(buf)
					out.WriteByte('\n')
				}
			}
		}).
		Export("log").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			if mem := mod.Memory(); mem != nil {
				if buf, ok := mem.Read(ptr, length); ok {
					trapMsg = string(buf)
				}
			}
			hostTrapped = true
			if activeMod != nil {
				_ = activeMod.CloseWithExitCode(ctx, 1)
			}
		}).
		Export("panic").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ float64, _, _ uint32, _ float64, _ uint32) { noopVoid() }).
		Export("open_screen").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("clear_screen").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("draw_shape").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _ uint32) { noopVoid() }).
		Export("blit_grid").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _ uint32) uint32 { return 1 }).
		Export("upload_texture").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _ uint32) uint32 { return 1 }).
		Export("upload_rgba").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32) uint32 { return 1 }).
		Export("upload_image_bytes").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("render_world").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).
		Export("export_glb").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).
		Export("export_png").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _ uint32) uint32 { return 0 }).
		Export("poll_event").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) uint32 { return 0 }).
		Export("poll_keys").
		NewFunctionBuilder().
		WithFunc(func(low, _ int64) int64 { return low }).
		Export("random_int").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, val float64, bufPtr, bufCap uint32) uint32 {
			s := FormatValue(val)
			b := []byte(s)
			if uint32(len(b)) > bufCap {
				b = b[:bufCap]
			}
			if mem := mod.Memory(); mem != nil {
				mem.Write(bufPtr, b)
			}
			return uint32(len(b))
		}).
		Export("f64_to_text").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _ uint32, _ float64, _, _ uint32, _ float64, _ uint32) {
			noopVoid()
		}).
		Export("play_melody").
		NewFunctionBuilder().
		WithFunc(noopVoid).
		Export("stop_melody").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, _, _ uint32) uint64 {
			data := []byte(askInput)
			if len(data) == 0 {
				return 0
			}
			allocFn := mod.ExportedFunction("ease_alloc")
			res, aErr := allocFn.Call(ctx, uint64(len(data)))
			if aErr != nil || len(res) == 0 {
				return 0
			}
			ptr := uint32(res[0])
			if !mod.Memory().Write(ptr, data) {
				return 0
			}
			return (uint64(ptr) << 32) | uint64(len(data))
		}).
		Export("ask").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _ uint32) uint64 { return 0 }).
		Export("load_file").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32, _ uint64, _ uint32) { noopVoid() }).
		Export("save_file").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module) uint32 { return 0 }).
		Export("sys_args").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module) uint32 { return 0 }).
		Export("sys_env").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("sys_run").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("sys_remove").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _ uint32) { noopVoid() }).
		Export("sys_stat").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) uint32 { return 0 }).
		Export("sys_list").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("sys_mkdir").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _ uint32) { noopVoid() }).
		Export("sys_move").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _ uint32) { noopVoid() }).
		Export("sys_copy").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _ uint32) { noopVoid() }).
		Export("sys_append").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module) uint64 { return 0 }).
		Export("sys_cwd").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ float64) { noopVoid() }).
		Export("sys_sleep").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _ float64) { noopVoid() }).
		Export("sys_exit_code").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) { noopVoid() }).
		Export("sys_exit_msg").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module) uint64 { return 0 }).
		Export("sys_now").
		NewFunctionBuilder().
		WithFunc(func() float64 { return 0 }).
		Export("sys_clock").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _, _ uint32) { noopVoid() }).
		Export("step_begin").
		NewFunctionBuilder().
		WithFunc(noopVoid).
		Export("step_end").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, _ api.Module, _, _, _, _, _, _, _ uint32) { noopVoid() }).
		Export("step_fail").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
			if fn := mod.ExportedFunction(fmt.Sprintf("__ease_gp_%d", kernelIdx)); fn != nil {
				_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
			}
		}).
		Export("grid_proj_dispatch").
		Instantiate(ctx)
	if err != nil {
		return "", "", fmt.Errorf("instantiate host env: %w", err)
	}

	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		return "", "", fmt.Errorf("instantiate wasm: %w", err)
	}
	activeMod = mod
	defer func() { _ = mod.Close(ctx) }()

	mainFn := mod.ExportedFunction("ease_init")
	if mainFn == nil {
		return "", "", fmt.Errorf("missing ease_init export")
	}
	_, callErr := mainFn.Call(ctx)
	if hostTrapped || callErr != nil {
		if trapMsg == "" && callErr != nil {
			trapMsg = callErr.Error()
		}
		return out.String(), trapMsg, nil
	}
	return out.String(), "", nil
}

func FuzzLexerAndParser(f *testing.F) {
	f.Add([]byte("to start\n  say \"hi\"\nend\nstart\n"))
	f.Add([]byte(strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300)))
	f.Add([]byte("to f\n  s = \"unclosed {x + \x00\xff\nend\n"))
	f.Add([]byte("to m s\n  res = match s\n    \"{a}-{b: 3}-{c as number}\" -> \"{a}:{b}:{c}\"\n    else -> \"none\"\n  end\n  -> res\nend\n"))

	f.Fuzz(func(_ *testing.T, data []byte) {
		if len(data) > 64*1024 {
			data = data[:64*1024]
		}
		src := string(data)
		_, _ = NewLexer(src).Tokenize()
		_, _ = ParseProgram(src)
	})
}

func FuzzMatchRuntimeAndWasmParity(f *testing.F) {
	const matchProgramSrc = `
def Code = "AB" | "CD"

to start
    s = ask ""
    res = match s
        "{a}-{b}-{c}-{d}-END" -> "multi:{a}|{b}|{c}|{d}"
        "{tag: 3}:{rest}" -> "fw:{tag}|{rest}"
        "{code as Code}#{n as number}" -> "dom:{code}|{n}"
        else -> "else"
    end
    say res
end
start
`
	wasmBytes := compileEaseToWasmBytes(f, matchProgramSrc)

	f.Add("alpha-beta-gamma-delta-END")
	f.Add("ä😀-rest")
	f.Add("AB#42.5")
	f.Add("CD#-7")
	f.Add(strings.Repeat("x-", 30) + "NOPE")
	f.Add("")

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			raw = raw[:2048]
		}
		clean := strings.ToValidUTF8(raw, "")
		clean = strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(clean)
		clean = norm.NFC.String(clean)

		var goOut bytes.Buffer
		_, goErr := EvalProgramWithInput(matchProgramSrc, strings.NewReader(clean+"\n"), &goOut)
		wasmOut, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, clean)
		if err != nil {
			t.Fatalf("wasm runtime error for %q: %v", clean, err)
		}

		goTrapped := goErr != nil
		wasmTrapped := wasmTrap != ""
		if goTrapped != wasmTrapped {
			t.Fatalf("trap mismatch for %q: goErr=%v wasmTrap=%q", clean, goErr, wasmTrap)
		}
		if !goTrapped && strings.TrimSpace(goOut.String()) != strings.TrimSpace(wasmOut) {
			t.Fatalf("output mismatch for %q:\ngo:   %q\nwasm: %q", clean, goOut.String(), wasmOut)
		}
	})
}

func FuzzJSONAndCSVBoundaries(f *testing.F) {
	f.Add(`{"a": [1, true, "x"], "b": {"c": -3.5}}`)
	f.Add(strings.Repeat("[", 200) + "1" + strings.Repeat("]", 200))
	f.Add("name,score\nAda,10\nBob,20\n")
	f.Add("h1,h2\n\"unclosed,1\n\x00\xff")

	f.Fuzz(func(_ *testing.T, raw string) {
		if len(raw) > 64*1024 {
			raw = raw[:64*1024]
		}
		ev := NewEvaluator("", nil, &bytes.Buffer{})
		_, _ = ev.parseJSONValue(raw, 1, 1)
		_, _ = ev.parseCSVText(raw, "fuzz.csv", 1, 1)
	})
}

func TestAdversarialMatchBacktrackingBombGoAndWasm(t *testing.T) {
	src := `
to start
    s = ask ""
    res = match s
        "{a}-{b}-{c}-{d}-END" -> "{a}:{b}:{c}:{d}"
        else -> "ok"
    end
    say res
end
start
`
	wasmBytes := compileEaseToWasmBytes(t, src)
	bomb := strings.Repeat("x-", 40) + "NOPE"

	_, goErr := EvalProgramWithInput(src, strings.NewReader(bomb+"\n"), &bytes.Buffer{})
	if goErr == nil || !strings.Contains(goErr.Error(), "Pattern match exceeded step limit") {
		t.Fatalf("expected Go step-limit error on backtracking bomb, got: %v", goErr)
	}

	_, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, bomb)
	if err != nil {
		t.Fatalf("wasm runtime error: %v", err)
	}
	if !strings.Contains(wasmTrap, "Pattern match exceeded step limit") {
		t.Fatalf("expected WASM step-limit trap on backtracking bomb, got: %q", wasmTrap)
	}
}

func TestAdversarialMultiByteUTF8MatchGoAndWasm(t *testing.T) {
	src := `
to start
    s = ask ""
    res = match s
        "{head: 2}-{tail}" -> "{head}|{tail}"
        else -> "miss"
    end
    say res
end
start
`
	wasmBytes := compileEaseToWasmBytes(t, src)
	for _, sample := range []string{"ä😀-ok", "🚀🔥-💧", "a-b", "x"} {
		var goOut bytes.Buffer
		if _, err := EvalProgramWithInput(src, strings.NewReader(sample+"\n"), &goOut); err != nil {
			t.Fatalf("Go eval failed for %q: %v", sample, err)
		}
		wasmOut, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, sample)
		if err != nil || wasmTrap != "" {
			t.Fatalf("WASM failed for %q: err=%v trap=%q", sample, err, wasmTrap)
		}
		if strings.TrimSpace(goOut.String()) != strings.TrimSpace(wasmOut) {
			t.Fatalf("UTF-8 fixed-width mismatch for %q: go=%q wasm=%q", sample, goOut.String(), wasmOut)
		}
	}
}

func TestAdversarialMatchOver64CaptureSlotsGoAndWasm(t *testing.T) {
	const numSlots = 70
	var patParts []string
	var outParts []string
	var inParts []string
	for i := range numSlots {
		name := fmt.Sprintf("v%02d", i)
		patParts = append(patParts, fmt.Sprintf("{%s: 1}", name))
		outParts = append(outParts, fmt.Sprintf("{%s}", name))
		inParts = append(inParts, string(rune('a'+(i%26))))
	}
	src := fmt.Sprintf(`
to start
    s = ask ""
    res = match s
        %q -> %q
        else -> "miss"
    end
    say res
end
start
`, strings.Join(patParts, ""), strings.Join(outParts, ""))

	wasmBytes := compileEaseToWasmBytes(t, src)
	sample := strings.Join(inParts, "")

	var goOut bytes.Buffer
	if _, err := EvalProgramWithInput(src, strings.NewReader(sample+"\n"), &goOut); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	wasmOut, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, sample)
	if err != nil || wasmTrap != "" {
		t.Fatalf("WASM failed: err=%v trap=%q", err, wasmTrap)
	}
	if strings.TrimSpace(goOut.String()) != sample || strings.TrimSpace(wasmOut) != sample {
		t.Fatalf("70-slot parity failed: want=%q go=%q wasm=%q", sample, goOut.String(), wasmOut)
	}
}

func TestAdversarialParserDepthAndInvalidUTF8(t *testing.T) {
	deepSrc := "to start\n  x = " + strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300) + "\n  say x\nend\n"
	if _, err := ParseProgram(deepSrc); err == nil {
		t.Fatalf("expected SyntaxError for >maxParseDepth nesting")
	}

	for _, bad := range []string{"\xff\xfe\x00", "\"unclosed\xff", "to f\n  x = 1\x00\nend\n"} {
		_, _ = NewLexer(bad).Tokenize()
		_, _ = ParseProgram(bad)
		ev := NewEvaluator("", nil, &bytes.Buffer{})
		_, _ = ev.parseJSONValue(bad, 1, 1)
		_, _ = ev.parseCSVText(bad, "bad.csv", 1, 1)
	}
}
