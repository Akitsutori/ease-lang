package ease

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunbookHappyPathAndDeterministicClock(t *testing.T) {
	tmp := t.TempDir()
	docPath := filepath.Join(tmp, "note.txt")
	if err := os.WriteFile(docPath, []byte("hello runbook"), 0o644); err != nil {
		t.Fatalf("write note.txt: %v", err)
	}

	src := `import system

step "Read note"
    started_at = system:now
    t0 = system:clock
    doc = load "` + filepath.ToSlash(docPath) + `" as text
    expect (size doc) < 100
    expect contains doc "runbook"
end

step "Check math"
    total = 0
    for each in range 1 3
        total = total + it
    end
    expect total is 6
    expect total is not 5
end

step "Summary"
    say "[{started_at}] {size doc} chars in {round (system:clock - t0)}ms"
end
`
	var clockTick float64
	clockFn := func() float64 {
		clockTick += 2.0
		return clockTick
	}
	fixedNow := func() time.Time {
		return time.Date(2026, 12, 6, 5, 42, 10, 0, time.UTC)
	}

	var out bytes.Buffer
	tty := false
	var outcomes []StepOutcome
	_, err := EvalProgramWithOptions(src, filepath.Join(tmp, "ci.ease"), EvalOptions{
		In:          strings.NewReader(""),
		Out:         &out,
		Now:         fixedNow,
		Clock:       clockFn,
		StepTTY:     &tty,
		StepResults: &outcomes,
	})
	if err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}

	got := out.String()
	wantLines := []string{
		"==> [1/3] Read note ... ok (4ms)",
		"==> [2/3] Check math ... ok (2ms)",
		"[2026-12-06T05:42:10Z] 13 chars in 10ms",
		"==> [3/3] Summary ... ok (4ms)",
	}
	for _, wl := range wantLines {
		if !strings.Contains(got, wl) {
			t.Fatalf("expected stdout to contain %q, got:\n%s", wl, got)
		}
	}
	if len(outcomes) != 3 || !outcomes[0].OK || !outcomes[1].OK || !outcomes[2].OK {
		t.Fatalf("unexpected outcomes: %+v", outcomes)
	}
}

func TestRunbookFailFastExpectAndRuntimeError(t *testing.T) {
	t.Run("expect failure stops before step 2", func(t *testing.T) {
		src := `step "Check budget"
    n = 16420
    expect n < 16000
end

step "Should not run"
    say "STEP2_RAN"
end
`
		var out bytes.Buffer
		tty := false
		_, err := EvalProgramWithOptions(src, "ci.ease", EvalOptions{
			In:      strings.NewReader(""),
			Out:     &out,
			StepTTY: &tty,
		})
		exitErr, ok := errors.AsType[*ExitError](err)
		if !ok || exitErr.Code != 1 {
			t.Fatalf("expected *ExitError{Code: 1}, got %T: %v", err, err)
		}
		if strings.Contains(out.String(), "STEP2_RAN") {
			t.Fatalf("step 2 must not execute after step 1 failure, stdout:\n%s", out.String())
		}
		if !strings.Contains(out.String(), "==> [1/2] Check budget ... FAILED (") {
			t.Fatalf("expected FAILED line on stdout, got:\n%s", out.String())
		}
		if strings.Contains(exitErr.Message, "RuntimeError:") {
			t.Fatalf("exitErr.Message must not contain RuntimeError: prefix, got:\n%s", exitErr.Message)
		}
		if !strings.Contains(exitErr.Message, "FAIL  step \"Check budget\" (ci.ease:3)") ||
			!strings.Contains(exitErr.Message, "-> n = 16420 (16420 < 16000)") {
			t.Fatalf("unexpected formatted step failure:\n%s", exitErr.Message)
		}
	})

	t.Run("runtime error stops before step 2", func(t *testing.T) {
		tmp := t.TempDir()
		src := `step "Load missing"
    doc = load "does_not_exist.txt" as text
    say doc
end

step "Should not run"
    say "STEP2_RAN"
end
`
		var out bytes.Buffer
		tty := false
		_, err := EvalProgramWithOptions(src, filepath.Join(tmp, "ci.ease"), EvalOptions{
			In:      strings.NewReader(""),
			Out:     &out,
			StepTTY: &tty,
		})
		exitErr, ok := errors.AsType[*ExitError](err)
		if !ok || exitErr.Code != 1 {
			t.Fatalf("expected *ExitError{Code: 1}, got %T: %v", err, err)
		}
		if strings.Contains(out.String(), "STEP2_RAN") {
			t.Fatalf("step 2 must not execute after runtime error, stdout:\n%s", out.String())
		}
		if !strings.Contains(out.String(), "==> [1/2] Load missing ... FAILED (") {
			t.Fatalf("expected FAILED line on stdout, got:\n%s", out.String())
		}
		if !strings.Contains(exitErr.Message, "FAIL  step \"Load missing\" (ci.ease:2)") {
			t.Fatalf("unexpected formatted runtime step failure:\n%s", exitErr.Message)
		}
	})
}

func TestRunbookTTYTickerAndSayRaceFree(t *testing.T) {
	src := `step "TTY ticker step"
    say "hello from inside step"
    expect 1 + 1 is 2
end
`
	var out bytes.Buffer
	tty := true
	_, err := EvalProgramWithOptions(src, "tty.ease", EvalOptions{
		In:               strings.NewReader(""),
		Out:              &out,
		StepTTY:          &tty,
		StepTickInterval: 1 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("TTY step failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "==> [1/1] TTY ticker step ... ") ||
		!strings.Contains(got, "hello from inside step\n") ||
		!strings.Contains(got, "ok (") {
		t.Fatalf("unexpected TTY step output:\n%q", got)
	}
}

func TestRunbookHermeticityAndSystemClock(t *testing.T) {
	src := `import system

step "Failing step skipped by ease test"
    step_var = 42
    expect step_var is 99
end

test "system clock and now work hermetically"
    t0 = system:clock
    now_str = system:now
    t1 = system:clock
    expect t1 >= t0
    expect contains now_str "T"
    expect contains now_str "Z"
    ys = swarm for each in (sequence 1, 2) -> system:clock
    expect size ys is 2
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 4 {
		t.Fatalf("expected 4 passed / 0 failed, got %+v", rep)
	}

	// Verify RFC3339 UTC format from system:now
	nowSrc := `import system
say system:now
`
	var out bytes.Buffer
	if _, err := EvalProgram(nowSrc, &out); err != nil {
		t.Fatalf("EvalProgram system:now failed: %v", err)
	}
	ts := strings.TrimSpace(out.String())
	if _, parseErr := time.Parse(time.RFC3339, ts); parseErr != nil {
		t.Fatalf("system:now %q is not valid RFC3339: %v", ts, parseErr)
	}
}

func TestRunbookNegativeMatrix(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "loose code before step",
			src:  "x = 1\nstep \"s\"\n  say x\nend\n",
			want: "cannot mix loose top-level statements",
		},
		{
			name: "loose code between steps",
			src:  "step \"s1\"\n  x = 1\nend\nsay x\nstep \"s2\"\n  say x\nend\n",
			want: "cannot mix loose top-level statements",
		},
		{
			name: "loose code after step",
			src:  "step \"s1\"\n  x = 1\nend\nsay x\n",
			want: "cannot mix loose top-level statements",
		},
		{
			name: "step SSA same type",
			src:  "step \"s1\"\n  x = 1\nend\nstep \"s2\"\n  x = 2\nend\n",
			want: "Cannot reassign variable \"x\" bound in earlier step \"s1\"",
		},
		{
			name: "step SSA different type",
			src:  "step \"s1\"\n  x = 1\nend\nstep \"s2\"\n  x = \"two\"\nend\n",
			want: "Cannot reassign variable \"x\" bound in earlier step \"s1\"",
		},
		{
			name: "test cannot access step variable",
			src:  "step \"s1\"\n  x = 1\nend\ntest \"t\"\n  expect x is 1\nend\n",
			want: "step variable \"x\" inside a 'test' block",
		},
		{
			name: "expect nested in if inside step",
			src:  "step \"s1\"\n  if 1 is 1\n    expect 1 is 1\n  end\nend\n",
			want: "cannot be nested inside control-flow blocks",
		},
		{
			name: "expect nested in if inside test",
			src:  "test \"t1\"\n  if 1 is 1\n    expect 1 is 1\n  end\nend\n",
			want: "cannot be nested inside control-flow blocks",
		},
		{
			name: "expect nested in for each inside test",
			src:  "test \"t1\"\n  for each in (sequence 1, 2)\n    expect it > 0\n  end\nend\n",
			want: "cannot be nested inside control-flow blocks",
		},
		{
			name: "expect is error in step rejected",
			src:  "step \"s1\"\n  expect (1 / 0) is error\nend\n",
			want: "'expect ... is [not] error' cannot be used inside a 'step' block",
		},
		{
			name: "expect is not error in step rejected",
			src:  "step \"s1\"\n  expect (1 + 1) is not error\nend\n",
			want: "'expect ... is [not] error' cannot be used inside a 'step' block",
		},
		{
			name: "expect error block removed",
			src:  "test \"t1\"\n  expect 1 / 0 ->\n    expect error.type is \"RuntimeError\"\n  end\nend\n",
			want: "removed from Ease",
		},
		{
			name: "step inside to rejected",
			src:  "to f\n  step \"nested\"\n    say 1\n  end\nend\n",
			want: "Nested 'step' blocks are not allowed",
		},
		{
			name: "step inside step rejected",
			src:  "step \"outer\"\n  step \"inner\"\n    say 1\n  end\nend\n",
			want: "Nested 'step' blocks are not allowed",
		},
		{
			name: "arrow expr on step top level",
			src:  "step \"s1\"\n  -> 1\nend\n",
			want: "Cannot use '-> <value>' at top level",
		},
		{
			name: "arrow end on step top level",
			src:  "step \"s1\"\n  -> end\nend\n",
			want: "'-> end' can only be used inside a void 'to' procedure",
		},
		{
			name: "arrow stop on step top level",
			src:  "step \"s1\"\n  -> stop\nend\n",
			want: "'-> stop' can only be used inside a 'loop', 'for each in', or 'take' block",
		},
		{
			name: "step without title",
			src:  "step\n  say 1\nend\n",
			want: "Expected string title after 'step'",
		},
		{
			name: "step with interpolated title",
			src:  "step \"{x}\"\n  say 1\nend\n",
			want: "plain string literal",
		},
		{
			name: "step missing end",
			src:  "step \"s1\"\n  say 1\n",
			want: "'step' block is missing 'end'",
		},
		{
			name: "step empty body",
			src:  "step \"s1\"\nend\n",
			want: "has an empty body",
		},
		{
			name: "step as variable name",
			src:  "step = 1\n",
			want: "Expected string title after 'step'",
		},
		{
			name: "direct sys_now call rejected",
			src:  "say sys_now\n",
			want: "Internal built-in \"sys_now\" cannot be called directly; use system:now instead",
		},
		{
			name: "direct sys_clock call rejected",
			src:  "say sys_clock\n",
			want: "Internal built-in \"sys_clock\" cannot be called directly; use system:clock instead",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(tc.src)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got:\n%s", tc.want, err.Error())
			}
		})
	}

	t.Run("block local in step does not leak at runtime", func(t *testing.T) {
		src := "step \"s1\"\n  if 1 is 1\n    inner = 5\n  end\n  say inner\nend\n"
		_, err := EvalProgram(src, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "Unknown variable") {
			t.Fatalf("expected Unknown variable error, got: %v", err)
		}
	})
}

func TestRunbookLSPSymbolsAndNavigation(t *testing.T) {
	src := `step "First"
    doc = "hello"
end

step "Second"
    say doc
end
`
	syms := DocumentSymbolsForSource(src)
	foundStep1, foundStep2 := false, false
	for _, s := range syms {
		if s.Name == "step: First" {
			foundStep1 = true
		}
		if s.Name == "step: Second" {
			foundStep2 = true
		}
	}
	if !foundStep1 || !foundStep2 {
		t.Fatalf("expected step document symbols, got: %+v", syms)
	}

	sc := collectLSPScope(mustParseLSP(t, src), 6)
	if _, ok := sc.vars["doc"]; !ok {
		t.Fatalf("expected 'doc' from step 1 to be in scope on line 6, got: %+v", sc.vars)
	}

	compSrc := `import system

step "First"
    go_rep = system:run (system.command with program = "go", args = sequence "version")
end

step "Second"
    say go_rep.
end
`
	items := completionLabels(CompletionItemsForURIAt("file:///runbook_comp.ease", compSrc, LSPPosition{Line: 7, Character: 15}))
	for _, field := range []string{"code", "stdout", "stderr"} {
		if _, ok := items[field]; !ok {
			t.Fatalf("expected %q in go_rep. completions inside step 2, got: %+v", field, items)
		}
	}
}

func mustParseLSP(t *testing.T, src string) *Program {
	t.Helper()
	p, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	return p
}

func TestCrossModuleErrorAttribution(t *testing.T) {
	t.Run("stdlib module in step", func(t *testing.T) {
		tmp := t.TempDir()
		src := `import network

step "bad enc"
    n = network.network with url = "http://127.0.0.1:1", encoding = "bogus"
    res = network:fetch n "/"
    say res
end
`
		var out bytes.Buffer
		tty := false
		_, err := EvalProgramWithOptions(src, filepath.Join(tmp, "main.ease"), EvalOptions{
			In:      strings.NewReader(""),
			Out:     &out,
			StepTTY: &tty,
		})
		exitErr, ok := errors.AsType[*ExitError](err)
		if !ok || exitErr.Code != 1 {
			t.Fatalf("expected *ExitError{Code: 1}, got %T: %v", err, err)
		}
		if !strings.Contains(exitErr.Message, `FAIL  step "bad enc" (main.ease:5)`) {
			t.Fatalf("expected main.ease call-site header, got:\n%s", exitErr.Message)
		}
		if !strings.Contains(exitErr.Message, `res = network:fetch n "/"`) {
			t.Fatalf("expected call-site line in main.ease, got:\n%s", exitErr.Message)
		}
		if !strings.Contains(exitErr.Message, "at std/network.ease:") || !strings.Contains(exitErr.Message, "http_call req") {
			t.Fatalf("expected std/network.ease cause + source line, got:\n%s", exitErr.Message)
		}
	})

	t.Run("local file import in step and test", func(t *testing.T) {
		tmp := t.TempDir()
		helperSrc := "to bad_div a b returns number\n    x = a + 1\n    -> x / b\nend\n"
		if err := os.WriteFile(filepath.Join(tmp, "helper.ease"), []byte(helperSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		mainPath := filepath.Join(tmp, "main.ease")
		mainSrc := `import "./helper.ease" as h

step "call helper"
    v = h:bad_div 10 0
    say v
end

test "helper failure"
    expect h:bad_div 10 0 is 11
end
`
		if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		tty := false
		_, err := EvalProgramWithOptions(mainSrc, mainPath, EvalOptions{
			In:      strings.NewReader(""),
			Out:     &out,
			StepTTY: &tty,
		})
		exitErr, ok := errors.AsType[*ExitError](err)
		if !ok || exitErr.Code != 1 {
			t.Fatalf("expected *ExitError{Code: 1}, got %T: %v", err, err)
		}
		if !strings.Contains(exitErr.Message, `FAIL  step "call helper" (main.ease:4)`) ||
			!strings.Contains(exitErr.Message, "v = h:bad_div 10 0") ||
			!strings.Contains(exitErr.Message, "at helper.ease:3") ||
			!strings.Contains(exitErr.Message, "-> x / b") {
			t.Fatalf("unexpected step cross-module failure:\n%s", exitErr.Message)
		}

		rep, checkErr := RunChecksFromFile(mainSrc, mainPath)
		if checkErr != nil {
			t.Fatalf("RunChecksFromFile failed: %v", checkErr)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failed check, got %d", rep.Failed)
		}
		formatted := FormatFailure(rep.Results[0], "main.ease", mainSrc)
		if !strings.Contains(formatted, `FAIL  test "helper failure" (main.ease:9)`) ||
			!strings.Contains(formatted, "at helper.ease:3") ||
			!strings.Contains(formatted, "-> x / b") {
			t.Fatalf("unexpected test cross-module failure:\n%s", formatted)
		}
	})

	t.Run("nested import preserves innermost module", func(t *testing.T) {
		tmp := t.TempDir()
		modBSrc := "to inner_fail x returns number\n    y = x + 1\n    -> y / 0\nend\n"
		modASrc := "import \"./mod_b.ease\" as b\nto outer_call x returns number\n    -> b:inner_fail x\nend\n"
		mainSrc := "import \"./mod_a.ease\" as a\nstep \"nested\"\n    z = a:outer_call 5\n    say z\nend\n"
		if err := os.WriteFile(filepath.Join(tmp, "mod_b.ease"), []byte(modBSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, "mod_a.ease"), []byte(modASrc), 0o644); err != nil {
			t.Fatal(err)
		}
		mainPath := filepath.Join(tmp, "main.ease")
		if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		tty := false
		_, err := EvalProgramWithOptions(mainSrc, mainPath, EvalOptions{
			In:      strings.NewReader(""),
			Out:     &out,
			StepTTY: &tty,
		})
		exitErr, ok := errors.AsType[*ExitError](err)
		if !ok || exitErr.Code != 1 {
			t.Fatalf("expected *ExitError{Code: 1}, got %T: %v", err, err)
		}
		if !strings.Contains(exitErr.Message, `FAIL  step "nested" (main.ease:3)`) ||
			!strings.Contains(exitErr.Message, "at mod_b.ease:3") ||
			!strings.Contains(exitErr.Message, "-> y / 0") {
			t.Fatalf("expected innermost mod_b.ease:3 attribution, got:\n%s", exitErr.Message)
		}
	})
}
