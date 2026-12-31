package ease

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func runWasmInProcess(wasmBytes []byte) (stdout string, trapped bool, err error) {
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler())
	defer func() { _ = rt.Close(ctx) }()

	var out bytes.Buffer
	var activeMod api.Module
	var hostTrapped bool

	noopVoid := func() {}
	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			if mem := mod.Memory(); mem != nil {
				if b, ok := mem.Read(ptr, length); ok {
					out.Write(b)
					out.WriteByte('\n')
				}
			}
		}).
		Export("log").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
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
		WithFunc(func(_ context.Context, _ api.Module, lo, _ int64) int64 { return lo }).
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
		WithFunc(func(_ context.Context, _ api.Module, _, _ uint32) uint64 { return 0 }).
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
		return "", false, fmt.Errorf("instantiate host env: %w", err)
	}

	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		return "", false, fmt.Errorf("instantiate wasm: %w", err)
	}
	activeMod = mod
	defer func() { _ = mod.Close(ctx) }()

	mainFn := mod.ExportedFunction("ease_init")
	if mainFn == nil {
		return "", false, fmt.Errorf("missing ease_init export")
	}
	_, callErr := mainFn.Call(ctx)
	if hostTrapped || callErr != nil {
		return out.String(), true, nil
	}
	return out.String(), false, nil
}

type seedCursor struct {
	data []byte
	pos  int
}

func (c *seedCursor) nextByte() byte {
	if len(c.data) == 0 {
		v := byte(c.pos*31 + 7)
		c.pos++
		return v
	}
	v := c.data[c.pos%len(c.data)]
	c.pos++
	return v
}

func (c *seedCursor) intn(n int) int {
	if n <= 1 {
		return 0
	}
	return int(c.nextByte()) % n
}

func (c *seedCursor) fuzzString() string {
	alphabet := []string{
		"A", "B", "X", "Y", "ä", "b", "c", "0", "1", "9",
		"-", "!", "D", "E", "U", "S", "F", "R", "O",
	}
	length := c.intn(12)
	var sb strings.Builder
	for range length {
		sb.WriteString(alphabet[c.intn(len(alphabet))])
	}
	return sb.String()
}

func (c *seedCursor) fuzzNumberExpr() string {
	switch c.intn(16) {
	case 0:
		return "0"
	case 1:
		return "-0"
	case 2:
		return "1"
	case 3:
		return "-1"
	case 4:
		return "0.5"
	case 5:
		return "-50"
	case 6:
		return "-5"
	case 7:
		return "-4"
	case 8:
		return "9"
	case 9:
		return "10"
	case 10:
		return "11"
	case 11:
		return "99"
	case 12:
		return "100"
	case 13:
		return fmt.Sprintf("%d", int(c.nextByte())-128)
	case 14:
		return fmt.Sprintf("(%d - %d)", int(c.nextByte())%30, int(c.nextByte())%30)
	default:
		return fmt.Sprintf("%d.5", int(c.nextByte())%20-10)
	}
}

type litChoice struct {
	defExpr string
	s1      string
	s2      string
}

type rangeChoice struct {
	defExpr  string
	validNum string
}

func generateParityProgram(seed []byte) (src string, scenario int) {
	c := &seedCursor{data: seed}

	litAChoices := []litChoice{
		{`"A" | "AB"`, "A", "AB"},
		{`"ä" | "äb"`, "ä", "äb"},
		{`"0" | "1" | "9"`, "0", "1"},
		{`"X" | "XY"`, "X", "XY"},
	}
	litBChoices := []litChoice{
		{`"B" | "BB"`, "B", "BB"},
		{`"c" | "bc"`, "c", "bc"},
		{`"0" | "1"`, "0", "1"},
	}
	rangeChoices := []rangeChoice{
		{"number >= 0", "1"},
		{"number > -5 and <= 10", "0"},
		{"number >= 1 and < 100", "5"},
		{"number >= -10 and <= 10", "0"},
	}

	scenario = c.intn(8)
	la := litAChoices[c.intn(len(litAChoices))]
	lb := litBChoices[c.intn(len(litBChoices))]
	rep := 1 + c.intn(3)
	r1 := rangeChoices[c.intn(len(rangeChoices))]

	// Guaranteed-valid examples for every generated pattern type (0% broken fallbacks).
	validInner := strings.Repeat(la.s2, rep) + "B"
	validMidAlt := la.s1 + "-" + lb.s2 + "!"
	validMid := validInner
	if c.intn(2) == 1 {
		validMid = validMidAlt
	}
	validOuter := validMid + validMidAlt + "-" + validInner
	validSuf := la.s1 + "-DE"

	// Helper to pick either a fuzzer-mutated string or a targeted valid/near-miss string.
	pickStr := func() string {
		switch c.intn(8) {
		case 0:
			return validInner
		case 1:
			return validMidAlt
		case 2:
			return validOuter
		case 3:
			return validSuf
		case 4:
			// Ambiguous backtracking torture: e.g. "ABB", "äbB", "XYB"
			return strings.Repeat(la.s1, rep) + "BB"
		case 5:
			// Near-miss prefix/suffix
			return validOuter + "X"
		case 6:
			return ""
		default:
			return c.fuzzString()
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "def LitA = %s\n", la.defExpr)
	fmt.Fprintf(&b, "def LitB = %s\n", lb.defExpr)
	// 3-level nested TextPattern composition exercising contPtr & remRepeat in wasm_rt.go!
	fmt.Fprintf(&b, "def Inner = \"{LitA: %d}B\"\n", rep)
	b.WriteString("def Mid = Inner | \"{LitA}-{LitB}!\"\n")
	b.WriteString("def Outer = \"{Mid: 2}-{Inner}\"\n")
	b.WriteString("def PatSuf = \"{LitA}-DE\" | \"{LitA}-US\"\n")
	b.WriteString("def R1 = ")
	b.WriteString(r1.defExpr)
	b.WriteByte('\n')
	b.WriteString("def Mix = R1 | \"free\"\n")
	b.WriteString("def PrioKey = \"low\" | \"urgent\" | \"routine\"\n")

	b.WriteString("def Item\n")
	b.WriteString("    val  = R1\n")
	b.WriteString("    code = Inner\n")
	b.WriteString("    tag  = LitA\n")
	b.WriteString("end\n")
	b.WriteString("def BoxOrNone = Item | \"none\"\n\n")

	// Runtime barriers: strip static knownVariants so runtime validation in Go & WASM is guaranteed to execute.
	b.WriteString("to hide_txt s returns text\n    -> s\nend\n")
	b.WriteString("to hide_num n returns number\n    -> n\nend\n")
	b.WriteString("to dyn_r1 x returns R1\n    -> x - 5\nend\n")
	b.WriteString("to dyn_mix x flag returns Mix\n    if flag is 1 -> \"free\"\n    -> x - 3\nend\n")
	b.WriteString("to dyn_seq x returns sequence of R1\n    xs = sequence (x - 2), (x + 1)\n    -> xs\nend\n")
	fmt.Fprintf(&b, "to make_box_or_none s flag returns BoxOrNone\n    if flag is 1\n        -> Item with val = %s, code = s, tag = %q\n    end\n    -> \"none\"\nend\n\n", r1.validNum, la.s1)

	b.WriteString("to run_parity\n")
	var sb strings.Builder
	bPtr := &b
	_ = bPtr
	switch scenario {
	case 0:
		// 3-level nested pattern casts, backtracking, is / is not, and strict cast.
		s1 := pickStr()
		s2 := pickStr()
		fmt.Fprintf(&b, "s1 = hide_txt %q\n", s1)
		fmt.Fprintf(&b, "s2 = hide_txt %q\n", s2)
		b.WriteString("if s1 is Inner\n    say \"in:yes\"\nelse\n    say \"in:no\"\nend\n")
		b.WriteString("if s1 is Outer\n    say \"out:yes\"\nelse\n    say \"out:no\"\nend\n")
		b.WriteString("if s2 is not PatSuf\n    say \"suf:no\"\nelse\n    say \"suf:yes\"\nend\n")
		fmt.Fprintf(&b, "c1 = s1 as Outer or %q\n", validOuter)
		fmt.Fprintf(&b, "c2 = s2 as Mid or %q\n", validMid)
		b.WriteString("say \"{c1}|{c2}\"\n")
		if c.intn(2) == 0 {
			b.WriteString("strict_o = s1 as Outer\nsay strict_o\n")
		}
	case 1:
		// Number bounds, +Inf / -Inf, as R1 [or valid_fb].
		n1 := c.fuzzNumberExpr()
		fmt.Fprintf(&b, "n1 = hide_num (%s)\n", n1)
		if c.intn(2) == 0 {
			b.WriteString("inf_v = 1000000000000000\n")
			for range 5 {
				b.WriteString("inf_v = inf_v * inf_v\n")
			}
			if c.intn(2) == 0 {
				b.WriteString("inf_v = -inf_v\n")
			}
			b.WriteString("if inf_v is R1\n    say \"inf:in\"\nelse\n    say \"inf:out\"\nend\n")
			fmt.Fprintf(&b, "safe_inf = inf_v as R1 or %s\nsay safe_inf\n", r1.validNum)
		}
		b.WriteString("if n1 is R1\n    say \"n1:in\"\nelse\n    say \"n1:out\"\nend\n")
		fmt.Fprintf(&b, "c_num = n1 as R1 or %s\nsay c_num\n", r1.validNum)
		b.WriteString("gd = grid 2 2 of number with c_num\ngs = gd as sequence\ngr = gs as grid 2 2\nsay \"{gr.x}:{gr.y}:{get gr 2 2}\"\n")
		if c.intn(2) == 0 {
			b.WriteString("strict_r = n1 as R1\nsay strict_r\n")
		}
	case 2:
		// Record construction & cloning with dynamic values (tests runtime with-validation).
		n1 := c.fuzzNumberExpr()
		s1 := pickStr()
		fmt.Fprintf(&b, "n1 = hide_num (%s)\n", n1)
		fmt.Fprintf(&b, "s1 = hide_txt %q\n", s1)
		fmt.Fprintf(&b, "it1 = Item with val = (n1 as R1 or %s), code = (s1 as Inner or %q), tag = %q\n", r1.validNum, validInner, la.s1)
		b.WriteString("say \"{it1.val}:{it1.code}:{it1.tag}\"\n")
		delta := []string{"0", "1", "-20"}[c.intn(3)]
		fmt.Fprintf(&b, "it2 = it1 with val = (n1 + %s)\n", delta)
		b.WriteString("say it2.val\n")
	case 3:
		// Return contracts: returns R1, returns Mix, returns sequence of R1.
		n1 := c.fuzzNumberExpr()
		fmt.Fprintf(&b, "n1 = hide_num (%s)\n", n1)
		switch c.intn(3) {
		case 0:
			b.WriteString("r = dyn_r1 n1\nsay r\n")
		case 1:
			fmt.Fprintf(&b, "m = dyn_mix n1 %d\n", c.intn(2))
			b.WriteString("if m is \"free\"\n    say \"free\"\nelse\n    say \"num\"\nend\n")
		case 2:
			b.WriteString("rs = dyn_seq n1\nsay size rs\nsay sum rs\n")
		}
	case 4:
		// Batch sequence casts & vector arithmetic on domain sequences (both number & text sources).
		n1 := c.fuzzNumberExpr()
		n2 := c.fuzzNumberExpr()
		if c.intn(2) == 0 {
			fmt.Fprintf(&b, "a = hide_num (%s)\nb = hide_num (%s)\n", n1, n2)
			b.WriteString("raw_nums = sequence a, b\n")
			fmt.Fprintf(&b, "safe_r = raw_nums as R1 or %s\n", r1.validNum)
			b.WriteString("scaled = safe_r * 2 + 1\n")
			b.WriteString("say sum scaled\n")
			if c.intn(2) == 0 {
				b.WriteString("strict_seq = raw_nums as R1\nsay size strict_seq\n")
			}
		} else {
			numStrs := []string{"-50", "-5", "-1", "0", "0.1", "0.2", "0.5", "3.14", "9", "10", "57", "99", "100", "2.5", "bad", "free"}
			t1 := numStrs[c.intn(len(numStrs))]
			t2 := numStrs[c.intn(len(numStrs))]
			fmt.Fprintf(&b, "t1 = hide_txt %q\nt2 = hide_txt %q\n", t1, t2)
			b.WriteString("lines = sequence t1, t2, \"free\"\n")
			b.WriteString("nums_fb = lines as number or 0\n")
			fmt.Fprintf(&b, "r1_fb = lines as R1 or %s\n", r1.validNum)
			b.WriteString("mix_fb = lines as Mix or \"free\"\n")
			b.WriteString("say \"{sum nums_fb}|{sum r1_fb}|{size mix_fb}\"\n")
			if c.intn(2) == 0 {
				b.WriteString("strict_r1 = (sequence t1) as R1\nsay sum strict_r1\n")
			}
		}
	case 5:
		// Single-text match & sequence match sieve with 3-level Outer pattern.
		s1 := pickStr()
		s2 := pickStr()
		fmt.Fprintf(&b, "s1 = hide_txt %q\n", s1)
		fmt.Fprintf(&b, "s2 = hide_txt %q\n", s2)
		b.WriteString("m1 = match s1\n    \"{p as Outer}\" -> p\n    else -> \"none\"\nend\n")
		b.WriteString("say m1\n")
		fmt.Fprintf(&b, "lines = sequence s1, s2, %q\n", validOuter)
		b.WriteString("kept = match lines\n    \"{p as Outer}\" -> p\n    else -> \"none\"\nend\n")
		b.WriteString("say size kept\n")
	case 6:
		// Mixed record union return & narrowing (with dynamic Item construction).
		s1 := pickStr()
		fmt.Fprintf(&b, "s1 = hide_txt %q\n", s1)
		fmt.Fprintf(&b, "bx = make_box_or_none s1 %d\n", c.intn(2))
		b.WriteString("if bx is Item\n    say bx.code\nelse\n    say \"none\"\nend\n")
	case 7:
		// Map + sort <map> by -it.value across all hashable key kinds with deliberate value collisions.
		n1 := c.fuzzNumberExpr()
		n2 := c.fuzzNumberExpr()
		fmt.Fprintf(&b, "v1 = (hide_num (%s)) as R1 or %s\n", n1, r1.validNum)
		if c.intn(2) == 0 {
			b.WriteString("v2 = v1\n") // force tie-breaker
		} else {
			fmt.Fprintf(&b, "v2 = (hide_num (%s)) as R1 or %s\n", n2, r1.validNum)
		}
		switch c.intn(4) {
		case 0:
			// Closed literal union key (declaration order vs alphabetical)
			b.WriteString("mp = map of R1 by PrioKey\n")
			b.WriteString("mp = insert mp \"routine\" v1\n")
			b.WriteString("mp = insert mp \"low\" v2\n")
			if c.intn(2) == 0 {
				b.WriteString("mp = upsert mp \"routine\" v2\n")
			}
			b.WriteString("ranked = sort mp by -it.value\n")
			b.WriteString("say \"{(first ranked).key}:{(last ranked).key}\"\n")
		case 1:
			// Scalar TextPattern key
			b.WriteString("mp = map of R1 by Inner\n")
			fmt.Fprintf(&b, "mp = insert mp %q v1\n", validInner)
			fmt.Fprintf(&b, "mp = upsert mp %q v2\n", strings.Repeat(la.s1, rep)+"B")
			b.WriteString("ranked = sort mp by -it.value\n")
			b.WriteString("say \"{(first ranked).key}:{(last ranked).value}\"\n")
		case 2:
			// Record key (Item)
			b.WriteString("mp = map of R1 by Item\n")
			fmt.Fprintf(&b, "k1 = Item with val = %s, code = %q, tag = %q\n", r1.validNum, validInner, la.s1)
			fmt.Fprintf(&b, "k2 = Item with val = %s, code = %q, tag = %q\n", r1.validNum, strings.Repeat(la.s1, rep)+"B", la.s1)
			b.WriteString("mp = insert mp k1 v1\n")
			b.WriteString("mp = insert mp k2 v2\n")
			b.WriteString("ranked = sort mp by -it.value\n")
			b.WriteString("say \"{(first ranked).key.code}:{(last ranked).key.code}\"\n")
		default:
			// Mixed union key (R1 | "free")
			b.WriteString("mp = map of R1 by Mix\n")
			b.WriteString("mp = insert mp \"free\" v1\n")
			fmt.Fprintf(&b, "mp = insert mp %s v2\n", r1.validNum)
			b.WriteString("ranked = sort mp by -it.value\n")
			b.WriteString("if (first ranked).key is \"free\"\n    say \"free\"\nelse\n    say \"num\"\nend\n")
		}
	}

	_ = sb
	b.WriteString("end\nrun_parity\n")
	return b.String(), scenario
}

func FuzzWasmInterpreterParity(f *testing.F) {
	// 24 curated seeds covering all 8 scenarios (0..7) x 3 variants each.
	for i := range byte(24) {
		f.Add([]byte{i % 8, i, i*3 + 1, i*5 + 2, i*7 + 3, i*11 + 4, i*13 + 5, i*17 + 6, i*19 + 7, i*23 + 8})
	}

	f.Fuzz(func(t *testing.T, seed []byte) {
		src, scen := generateParityProgram(seed)

		// 1. Parse & typecheck.
		if _, err := ParseProgram(src); err != nil {
			return
		}

		// 2. Law A: valid program must compile to WASM.
		var wasmBytes []byte
		var err error
		if scen == 7 {
			wasmBytes, err = CompileProgramToWasmForHost(src, "")
		} else {
			wasmBytes, err = CompileProgramToWasm(src, "")
		}
		if err != nil {
			t.Fatalf("CompileProgramToWasm failed for valid Ease program:\n%s\nerr: %v", src, err)
		}

		// 3. Run Go evaluator & in-process WASM.
		var goBuf bytes.Buffer
		_, goErr := EvalProgram(src, &goBuf)
		wasmOut, wasmTrapped, wasmErr := runWasmInProcess(wasmBytes)
		if wasmErr != nil {
			t.Fatalf("runWasmInProcess host/instantiate error:\n%s\nerr: %v", src, wasmErr)
		}

		goTrapped := goErr != nil
		// Law B: Trap parity.
		if goTrapped != wasmTrapped {
			t.Fatalf("Trap parity mismatch (goTrapped=%v, wasmTrapped=%v)\ngoErr: %v\ngoOut: %q\nwasmOut: %q\nProgram:\n%s",
				goTrapped, wasmTrapped, goErr, goBuf.String(), wasmOut, src)
		}

		// Law C: Byte-for-byte stdout parity when neither trapped.
		if !goTrapped {
			goOut := strings.ReplaceAll(goBuf.String(), "\r\n", "\n")
			wOut := strings.ReplaceAll(wasmOut, "\r\n", "\n")
			if goOut != wOut {
				t.Fatalf("Output parity mismatch!\nGo stdout:\n%q\nWASM stdout:\n%q\nProgram:\n%s", goOut, wOut, src)
			}
		}
	})
}

func TestParityGeneratorQuality(t *testing.T) {
	const total = 500
	var parsedOK int
	var wasmExecs [8]int
	var trapCount, nonTrapCount int

	for i := range total {
		seed := []byte{
			byte(i % 8),
			byte(i / 8),
			byte(i*7 + 3),
			byte(i*13 + 5),
			byte(i*17 + 11),
			byte(i*23 + 19),
			byte(i*31 + 29),
			byte(i*37 + 41),
			byte(i*43 + 53),
			byte(i*59 + 61),
		}
		src, scen := generateParityProgram(seed)
		if _, err := ParseProgram(src); err != nil {
			t.Logf("seed %d (scenario %d) failed ParseProgram: %v", i, scen, err)
			continue
		}
		parsedOK++

		var wasmBytes []byte
		var err error
		if scen == 7 {
			wasmBytes, err = CompileProgramToWasmForHost(src, "")
		} else {
			wasmBytes, err = CompileProgramToWasm(src, "")
		}
		if err != nil {
			t.Fatalf("seed %d (scenario %d) CompileProgramToWasm failed: %v\n%s", i, scen, err, src)
		}
		var goBuf bytes.Buffer
		_, goErr := EvalProgram(src, &goBuf)
		wasmOut, wasmTrapped, wasmErr := runWasmInProcess(wasmBytes)
		if wasmErr != nil {
			t.Fatalf("seed %d (scenario %d) runWasmInProcess error: %v\n%s", i, scen, wasmErr, src)
		}
		wasmExecs[scen]++

		goTrapped := goErr != nil
		if goTrapped != wasmTrapped {
			t.Fatalf("seed %d (scenario %d) trap mismatch (go=%v, wasm=%v)\ngoErr=%v\n%s", i, scen, goTrapped, wasmTrapped, goErr, src)
		}
		if goTrapped {
			trapCount++
		} else {
			nonTrapCount++
			if strings.ReplaceAll(goBuf.String(), "\r\n", "\n") != strings.ReplaceAll(wasmOut, "\r\n", "\n") {
				t.Fatalf("seed %d (scenario %d) stdout mismatch:\ngo=%q\nwasm=%q\n%s", i, scen, goBuf.String(), wasmOut, src)
			}
		}
	}

	t.Logf("Generator quality: parsedOK=%d/%d (%.1f%%), nonTrap=%d, trap=%d, perScenario=%v",
		parsedOK, total, float64(parsedOK)*100/float64(total), nonTrapCount, trapCount, wasmExecs)

	if parsedOK*100/total < 95 {
		t.Fatalf("expected >= 95%% of generated programs to pass ParseProgram, got %d/%d", parsedOK, total)
	}
	for s := range 8 {
		if wasmExecs[s] < 50 {
			t.Fatalf("scenario %d only reached WASM execution %d times (want >= 50)", s, wasmExecs[s])
		}
	}
	if nonTrapCount == 0 || trapCount == 0 {
		t.Fatalf("expected both non-trap (%d) and trap (%d) executions", nonTrapCount, trapCount)
	}
}

func TestMetamorphicLiteralIndirection(t *testing.T) {
	// 1. Verify all negative conformance tests fail statically as expected.
	negFiles, err := filepath.Glob(filepath.Join("..", "..", "tests", "conformance", "negative", "*.ease"))
	if err != nil {
		t.Fatalf("glob negative conformance: %v", err)
	}
	if len(negFiles) == 0 {
		t.Fatalf("no negative conformance files found")
	}
	for _, nf := range negFiles {
		raw, err := os.ReadFile(nf)
		if err != nil {
			t.Fatalf("read %s: %v", nf, err)
		}
		src := string(raw)
		firstLine, _, _ := strings.Cut(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
		spec := strings.TrimSpace(strings.TrimPrefix(firstLine, "# expect:"))
		parts := strings.SplitN(spec, ":", 2)
		if !strings.HasPrefix(firstLine, "# expect:") || len(parts) != 2 {
			t.Fatalf("%s line 1 must be `# expect: <ErrorKind>: <substring>`, got %q", nf, firstLine)
		}
		wantKind := strings.TrimSpace(parts[0])
		wantSub := strings.TrimSpace(parts[1])
		_, err = ParseProgram(src)
		if err == nil {
			t.Fatalf("expected negative conformance test %s to fail statically, but it passed", nf)
		}
		if !strings.Contains(err.Error(), wantKind) || !strings.Contains(err.Error(), wantSub) {
			t.Fatalf("%s: expected error containing %q and %q, got:\n%v", nf, wantKind, wantSub, err)
		}
	}

	// 2. Metamorphic Law of Literal Indirection:
	// Any literal rejected statically with TypeError MUST still be rejected statically
	// when bound to a local variable (`_lit = <literal>`), passed to a helper (`_sink <literal>`),
	// or used in a record clone update (`r2 = r with field = _lit`).
	cases := []struct {
		name     string
		preamble string
		lit      string
		useExpr  string // uses "{VAL}"
		cloneUse string // optional clone update using "{VAL}"
	}{
		{
			name:     "negative_literal_for_cents_with",
			preamble: "def Cents = number >= 0\ndef Money\n    cents = Cents\nend\n",
			lit:      "-50",
			useExpr:  "m = Money with cents = {VAL}\nsay m.cents\n",
			cloneUse: "m0 = Money with cents = 10\nm1 = m0 with cents = {VAL}\nsay m1.cents\n",
		},
		{
			name:     "zero_literal_for_port_with",
			preamble: "def Port = number >= 1 and <= 65535\ndef Svc\n    port = Port\nend\n",
			lit:      "0",
			useExpr:  "s = Svc with port = {VAL}\nsay s.port\n",
			cloneUse: "s0 = Svc with port = 80\ns1 = s0 with port = {VAL}\nsay s1.port\n",
		},
		{
			name:     "too_high_literal_for_port_with",
			preamble: "def Port = number >= 1 and <= 65535\ndef Svc\n    port = Port\nend\n",
			lit:      "65536",
			useExpr:  "s = Svc with port = {VAL}\nsay s.port\n",
			cloneUse: "s0 = Svc with port = 80\ns1 = s0 with port = {VAL}\nsay s1.port\n",
		},
		{
			name:     "invalid_pattern_literal_in_with",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\ndef Card\n    last4 = CardLast4\nend\n",
			lit:      `"0O42"`,
			useExpr:  "c = Card with last4 = {VAL}\nsay c.last4\n",
			cloneUse: "c0 = Card with last4 = \"0042\"\nc1 = c0 with last4 = {VAL}\nsay c1.last4\n",
		},
		{
			name:     "invalid_country_pattern_in_with",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef Country = \"DE\" | \"AT\"\ndef Postal = \"{Country}-{Digit: 5}\"\ndef Addr\n    zip = Postal\nend\n",
			lit:      `"FR-38100"`,
			useExpr:  "a = Addr with zip = {VAL}\nsay a.zip\n",
			cloneUse: "a0 = Addr with zip = \"DE-38100\"\na1 = a0 with zip = {VAL}\nsay a1.zip\n",
		},
		{
			name:     "invalid_closed_union_literal_in_with",
			preamble: "def Mode = \"fast\" | \"safe\"\ndef Cfg\n    mode = Mode\nend\n",
			lit:      `"typo"`,
			useExpr:  "c = Cfg with mode = {VAL}\nsay c.mode\n",
			cloneUse: "c0 = Cfg with mode = \"fast\"\nc1 = c0 with mode = {VAL}\nsay c1.mode\n",
		},
		{
			name:     "invalid_map_key_domain_literal",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef BoxId = \"BX-{Digit: 4}\"\ndef Cents = number >= 0\n",
			lit:      `"BAD"`,
			useExpr:  "m = map of Cents by BoxId with\n    \"BX-0001\" -> 10\nend\nv = get m {VAL} or 0\nsay v\n",
		},
		{
			name:     "invalid_set_domain_literal",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef BoxId = \"BX-{Digit: 4}\"\n",
			lit:      `"BAD"`,
			useExpr:  "s = set of BoxId\ns2 = include s {VAL}\nsay size s2\n",
		},
		{
			name:     "invalid_return_cents_literal",
			preamble: "def Cents = number >= 0\n",
			lit:      "-1",
			useExpr:  "to f v returns Cents\n    -> v\nend\nsay f {VAL}\n",
		},
		{
			name:     "invalid_return_pattern_literal",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\n",
			lit:      `"ABCD"`,
			useExpr:  "to f v returns CardLast4\n    -> v\nend\nsay f {VAL}\n",
		},
		{
			name:     "wrong_type_number_in_text_pattern",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\ndef Card\n    last4 = CardLast4\nend\n",
			lit:      "42",
			useExpr:  "c = Card with last4 = {VAL}\nsay c.last4\n",
			cloneUse: "c0 = Card with last4 = \"0042\"\nc1 = c0 with last4 = {VAL}\nsay c1.last4\n",
		},
		{
			name:     "wrong_type_text_in_number_range",
			preamble: "def Cents = number >= 0\ndef Money\n    cents = Cents\nend\n",
			lit:      `"42"`,
			useExpr:  "m = Money with cents = {VAL}\nsay m.cents\n",
			cloneUse: "m0 = Money with cents = 10\nm1 = m0 with cents = {VAL}\nsay m1.cents\n",
		},
		{
			name:     "invalid_grid_fill_cents_literal",
			preamble: "def Cents = number >= 0\n",
			lit:      "-1",
			useExpr:  "g = grid 2 2 of Cents with {VAL}\nsay size g\n",
		},
		{
			name:     "invalid_grid_fill_pattern_literal",
			preamble: "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\n",
			lit:      `"ABCD"`,
			useExpr:  "g = grid 2 2 of CardLast4 with {VAL}\nsay size g\n",
		},
	}

	assertTypeError := func(label, src string) {
		t.Helper()
		_, err := ParseProgram(src)
		if err == nil {
			t.Fatalf("%s: expected static TypeError, got nil\nProgram:\n%s", label, src)
		}
		if !strings.Contains(err.Error(), "TypeError") {
			t.Fatalf("%s: expected TypeError, got %v\nProgram:\n%s", label, err, src)
		}
	}

	wrapProbe := func(preamble, body string) string {
		if fIdx := strings.Index(body, "to f "); fIdx >= 0 {
			prefix := strings.TrimSpace(body[:fIdx])
			afterF := body[fIdx:]
			if endIdx := strings.Index(afterF, "\nend\n"); endIdx >= 0 {
				fnPart := afterF[:endIdx+5]
				rest := strings.TrimSpace(afterF[endIdx+5:])
				inner := rest
				if prefix != "" {
					inner = prefix + "\n" + rest
				}
				return preamble + fnPart + "to run_probe\n    " + strings.ReplaceAll(inner, "\n", "\n    ") + "\nend\nrun_probe\n"
			}
		}
		return preamble + "to run_probe\n    " + strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n    ") + "\nend\nrun_probe\n"
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			direct := wrapProbe(tc.preamble, strings.ReplaceAll(tc.useExpr, "{VAL}", tc.lit))
			assertTypeError("direct", direct)

			varIndir := wrapProbe(tc.preamble, fmt.Sprintf("_lit = %s\n", tc.lit)+strings.ReplaceAll(tc.useExpr, "{VAL}", "_lit"))
			assertTypeError("var_indirection", varIndir)

			if !strings.Contains(tc.useExpr, "to f ") {
				callIndir := tc.preamble + "to _sink _arg\n    " + strings.ReplaceAll(strings.TrimSpace(tc.useExpr), "\n", "\n    ") + "\nend\n_sink " + tc.lit + "\n"
				callIndir = strings.ReplaceAll(callIndir, "{VAL}", "_arg")
				assertTypeError("call_indirection", callIndir)
			}

			if tc.cloneUse != "" {
				cloneVar := wrapProbe(tc.preamble, fmt.Sprintf("_lit = %s\n", tc.lit)+strings.ReplaceAll(tc.cloneUse, "{VAL}", "_lit"))
				assertTypeError("clone_var_indirection", cloneVar)
			}
		})
	}
}
