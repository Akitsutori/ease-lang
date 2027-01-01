package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func buildTestEaseBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ease-test.exe")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build ease binary: %v\n%s", err, out)
	}
	return bin
}

func TestCLISystemArgumentsAndExitCodes(t *testing.T) {
	bin := buildTestEaseBinary(t)
	tmpDir := t.TempDir()

	argsScript := filepath.Join(tmpDir, "args.ease")
	argsSrc := `import system
to start
    say size system.arguments
    loop over system.arguments
        say "{it.index}:{it}"
    end
end
start
`
	if err := os.WriteFile(argsScript, []byte(argsSrc), 0o644); err != nil {
		t.Fatalf("write args.ease: %v", err)
	}

	// 1. `ease run <file> -- --check --port 8080` forwards flags after `--` untouched.
	cmd := exec.Command(bin, "run", argsScript, "--", "--check", "--port", "8080")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run with -- failed: %v\n%s", err, out)
	}
	wantOut := "3\n1:--check\n2:--port\n3:8080"
	if got := strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n")); got != wantOut {
		t.Fatalf("unexpected args output after --:\ngot:\n%s\nwant:\n%s", got, wantOut)
	}

	// 2. `ease <file> --port 8080 alpha` forwards unknown flags & positional args without `--`.
	cmd2 := exec.Command(bin, argsScript, "--port", "8080", "alpha")
	out2, err2 := cmd2.CombinedOutput()
	if err2 != nil {
		t.Fatalf("direct ease <file> with args failed: %v\n%s", err2, out2)
	}
	wantOut2 := "3\n1:--port\n2:8080\n3:alpha"
	if got := strings.TrimSpace(strings.ReplaceAll(string(out2), "\r\n", "\n")); got != wantOut2 {
		t.Fatalf("unexpected args output for direct file invocation:\ngot:\n%s\nwant:\n%s", got, wantOut2)
	}

	// 3. `system:exit system.ok` exits with 0 and no extra stderr.
	okScript := filepath.Join(tmpDir, "exit_ok.ease")
	if err := os.WriteFile(okScript, []byte("import system\nsystem:exit system.ok\nsay \"unreachable\"\n"), 0o644); err != nil {
		t.Fatalf("write exit_ok.ease: %v", err)
	}
	var stdout, stderr bytes.Buffer
	cmdOk := exec.Command(bin, "run", okScript)
	cmdOk.Stdout = &stdout
	cmdOk.Stderr = &stderr
	if err := cmdOk.Run(); err != nil {
		t.Fatalf("expected exit code 0 for system.ok, got err=%v stderr=%q", err, stderr.String())
	}
	if stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("expected empty stdout/stderr for system.ok, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	// 4. `system:exit 2` exits with exact code 2 and empty stderr.
	codeScript := filepath.Join(tmpDir, "exit_code.ease")
	if err := os.WriteFile(codeScript, []byte("import system\nsystem:exit 2\n"), 0o644); err != nil {
		t.Fatalf("write exit_code.ease: %v", err)
	}
	stderr.Reset()
	cmdCode := exec.Command(bin, "run", codeScript)
	cmdCode.Stderr = &stderr
	errCode := cmdCode.Run()
	exitErr, ok := errCode.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 2 {
		t.Fatalf("expected exit code 2, got err=%v", errCode)
	}
	if stderr.String() != "" {
		t.Fatalf("expected empty stderr for numeric exit code, got %q", stderr.String())
	}

	// 5. `system:exit "Konfiguration fehlt"` prints message to stderr (no RuntimeError prefix) and exits with 1.
	msgScript := filepath.Join(tmpDir, "exit_msg.ease")
	if err := os.WriteFile(msgScript, []byte("import system\nsystem:exit \"Konfiguration fehlt\"\n"), 0o644); err != nil {
		t.Fatalf("write exit_msg.ease: %v", err)
	}
	stderr.Reset()
	cmdMsg := exec.Command(bin, "run", msgScript)
	cmdMsg.Stderr = &stderr
	errMsg := cmdMsg.Run()
	exitMsgErr, ok := errMsg.(*exec.ExitError)
	if !ok || exitMsgErr.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got err=%v", errMsg)
	}
	if got := strings.TrimSpace(stderr.String()); got != "Konfiguration fehlt" {
		t.Fatalf("expected stderr %q, got %q", "Konfiguration fehlt", got)
	}
}

func TestCLIRunCIFlagAndSystemRunSubprocess(t *testing.T) {
	bin := buildTestEaseBinary(t)
	tmpDir := t.TempDir()

	// 1. `ease run <file> --ci` runs tests then headless program (ask EOF exits cleanly).
	ciScript := filepath.Join(tmpDir, "ci_demo.ease")
	ciSrc := `to dbl x returns number
    -> x * 2
end

test "dbl"
    expect dbl 4 is 8
end

to start
    say "before-ask"
    name = ask "Name?"
    say "hi:{name}"
end

start
`
	if err := os.WriteFile(ciScript, []byte(ciSrc), 0o644); err != nil {
		t.Fatalf("write ci_demo.ease: %v", err)
	}
	outCI, errCI := exec.Command(bin, "run", ciScript, "--ci").CombinedOutput()
	if errCI != nil {
		t.Fatalf("ease run --ci failed: %v\n%s", errCI, outCI)
	}
	gotCI := string(outCI)
	if !strings.Contains(gotCI, "1 passed, 0 failed") || !strings.Contains(gotCI, "before-ask") {
		t.Fatalf("unexpected --ci output:\n%s", gotCI)
	}

	// 2. Removed top-level `--check` flag is rejected cleanly.
	errOld := exec.Command(bin, "--check", ciScript).Run()
	if exitErr, ok := errOld.(*exec.ExitError); !ok || exitErr.ExitCode() != 2 {
		t.Fatalf("expected exit code 2 for removed --check flag, got: %v", errOld)
	}

	// 3. `system:run` invoking the built ease binary captures non-zero exit code 2 as process_report.
	childScript := filepath.Join(tmpDir, "child_exit2.ease")
	if err := os.WriteFile(childScript, []byte("import system\nsay \"child-out\"\nsystem:exit 2\n"), 0o644); err != nil {
		t.Fatalf("write child_exit2.ease: %v", err)
	}
	parentScript := filepath.Join(tmpDir, "parent_run.ease")
	parentSrc := "import system\nto start\n    cmd = system.command with\n        program = '" + bin + "'\n        args    = sequence 'run', '" + childScript + "'\n    end\n    rep = system:run cmd\n    say \"code={rep.code}|out={trim rep.stdout}\"\nend\nstart\n"
	if err := os.WriteFile(parentScript, []byte(parentSrc), 0o644); err != nil {
		t.Fatalf("write parent_run.ease: %v", err)
	}
	outRun, errRun := exec.Command(bin, "run", parentScript).CombinedOutput()
	if errRun != nil {
		t.Fatalf("parent system:run failed: %v\n%s", errRun, outRun)
	}
	if got := strings.TrimSpace(string(outRun)); got != "code=2|out=child-out" {
		t.Fatalf("unexpected system:run subprocess output: got %q, want %q", got, "code=2|out=child-out")
	}
}

func TestReplParityAndTestBlocks(t *testing.T) {
	input := strings.Join([]string{
		"k = sequence 12, 13, 14",
		"k",
		"test \"t\"",
		"  expect contains k 13",
		"end",
		"test \"fail\"",
		"  expect 1 is 2",
		"end",
		"10 > 5",
		"contains k 13",
		"xs = sequence \"a\", \"b\"",
		"if contains xs 32",
		"  say \"no\"",
		"end",
		"s_repl = set \"go\", \"ease\", \"go\"",
		"s_repl = include s_repl \"rust\"",
		"size s_repl",
		"b_repl = bag \"coin\", \"coin\"",
		"size b_repl \"coin\"",
		"if 1 is 1",
		":reset",
		"40 + 2",
		"exit",
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	code := runRepl(strings.NewReader(input), &out, &errOut)
	if code != 0 {
		t.Fatalf("runRepl returned %d, errOut=%s", code, errOut.String())
	}

	outStr := out.String()
	errStr := errOut.String()

	if !strings.Contains(outStr, "[12, 13, 14]") {
		t.Fatalf("expected REPL to print list k, got out:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Summary: 1 passed, 0 failed (1 assertions in 1 test blocks)") {
		t.Fatalf("expected passing test block summary in REPL, got out:\n%s", outStr)
	}
	if !strings.Contains(outStr, "FAIL") || !strings.Contains(outStr, "Summary: 0 passed, 1 failed (1 assertions in 1 test blocks)") {
		t.Fatalf("expected failing test block report and continued session, got out:\n%s", outStr)
	}
	if !strings.Contains(outStr, "42") {
		t.Fatalf("expected :reset + 40 + 2 to print 42, got out:\n%s", outStr)
	}
	if !strings.Contains(outStr, "3") || !strings.Contains(outStr, "2") {
		t.Fatalf("expected REPL set/bag counts (3 and 2), got out:\n%s", outStr)
	}
	if strings.Count(errStr, "Standalone condition has no effect") != 2 {
		t.Fatalf("expected 2 standalone condition errors (10 > 5 and contains k 13), got errOut:\n%s", errStr)
	}
	if !strings.Contains(errStr, "Cannot check 'contains' for number in sequence of text") {
		t.Fatalf("expected cross-line static TypeError for contains xs 32, got errOut:\n%s", errStr)
	}
}

func TestReplKeepsDeclarationsAcrossTurns(t *testing.T) {
	input := strings.Join([]string{
		"to double x returns number -> x * 2",
		"double 21",
		"to quad x returns number -> double (double x)",
		"quad 5",
		"def Mode = \"on\" | \"off\"",
		"to keep m returns Mode -> m",
		"keep \"off\"",
		"import math",
		"to root n returns number -> math:sqrt n",
		"root 81",
		"def xs = sequence 5, 6, 7",
		"1",
		"xs",
		"x = 10",
		"to f returns number -> x",
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	if code := runRepl(strings.NewReader(input), &out, &errOut); code != 0 {
		t.Fatalf("runRepl returned %d, errOut=%s", code, errOut.String())
	}

	var got []string
	_, session, _ := strings.Cut(out.String(), "\n")
	for v := range strings.SplitSeq(session, "ease> ") {
		if v = strings.TrimSpace(v); v != "" {
			got = append(got, v)
		}
	}
	want := []string{"42", "20", "off", "9", "[5, 6, 7]", "1", "[5, 6, 7]", "10"}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected REPL values: got %q, want %q\nerrOut:\n%s", got, want, errOut.String())
	}

	errStr := errOut.String()
	if !strings.Contains(errStr, `Cannot access top-level variable "x" inside 'to f'`) || strings.Count(errStr, "Error") != 1 {
		t.Fatalf("expected only the isolation error for 'to f', got errOut:\n%s", errStr)
	}
}

func TestCLIRejectsEmptyAndCommentOnlyFiles(t *testing.T) {
	bin := buildTestEaseBinary(t)
	tmpDir := t.TempDir()

	emptyPath := filepath.Join(tmpDir, "empty.ease")
	if err := os.WriteFile(emptyPath, []byte(""), 0o644); err != nil {
		t.Fatalf("write empty.ease: %v", err)
	}
	commentPath := filepath.Join(tmpDir, "comment_only.ease")
	if err := os.WriteFile(commentPath, []byte("# comment only\n"), 0o644); err != nil {
		t.Fatalf("write comment_only.ease: %v", err)
	}

	files := []struct {
		name string
		path string
	}{
		{"empty", emptyPath},
		{"comment_only", commentPath},
	}

	for _, f := range files {
		for _, sub := range [][]string{
			{"check", f.path},
			{"run", f.path},
			{"run", f.path, "--json"},
			{"test", f.path},
		} {
			cmd := exec.Command(bin, sub...)
			out, err := cmd.CombinedOutput()
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("%s %v: expected exit code 1, got err=%v\n%s", f.name, sub, err, out)
			}
			if !strings.Contains(string(out), "File contains no Ease code") {
				t.Fatalf("%s %v: expected 'File contains no Ease code', got:\n%s", f.name, sub, out)
			}
		}
	}
}

func TestBuildRoutingOutputMessages(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "ease")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build ease binary: %v\n%s", err, out)
	}

	tmpDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	cliSrc := filepath.Join(tmpDir, "cli.ease")
	if err := os.WriteFile(cliSrc, []byte("import system\nsay \"ok\"\n"), 0o644); err != nil {
		t.Fatalf("write cli.ease: %v", err)
	}
	bagSrc := filepath.Join(tmpDir, "bag.ease")
	if err := os.WriteFile(bagSrc, []byte("to start\n    b = bag \"a\", \"a\"\n    say size b\nend\nstart\n"), 0o644); err != nil {
		t.Fatalf("write bag.ease: %v", err)
	}

	outWasmExe := filepath.Join(tmpDir, "cli_default"+ext)
	out, err := exec.Command(bin, "build", cliSrc, "-o", outWasmExe).CombinedOutput()
	if err != nil {
		t.Fatalf("build cli default failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "Built standalone executable (wazero host): "+outWasmExe) {
		t.Fatalf("expected wazero host build message, got:\n%s", out)
	}

	for _, removed := range []string{"bundle", "wasm-exe", "wasm"} {
		outBad, errBad := exec.Command(bin, "build", "--target", removed, cliSrc, "-o", filepath.Join(tmpDir, "bad_"+removed+ext)).CombinedOutput()
		if errBad == nil {
			t.Fatalf("expected removed target %q to fail, got:\n%s", removed, outBad)
		}
		if !strings.Contains(string(outBad), "Unknown build target") {
			t.Fatalf("expected Unknown build target for %q, got:\n%s", removed, outBad)
		}
	}

	outBagBundle := filepath.Join(tmpDir, "bag_default"+ext)
	out, err = exec.Command(bin, "build", bagSrc, "-o", outBagBundle).CombinedOutput()
	if err != nil {
		t.Fatalf("build bag default failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "Built standalone executable (full runtime,") || !strings.Contains(string(out), "): "+outBagBundle) {
		t.Fatalf("expected full runtime fallback message with reason, got:\n%s", out)
	}
}

func TestRunbookJSONOutput(t *testing.T) {
	tmp := t.TempDir()
	okFile := filepath.Join(tmp, "ok_runbook.ease")
	okSrc := `import system
step "First"
    t0 = system:clock
    expect t0 >= 0
end
step "Second"
    expect (system:clock) >= 0
end
`
	if err := os.WriteFile(okFile, []byte(okSrc), 0o644); err != nil {
		t.Fatalf("write ok_runbook: %v", err)
	}
	var out, errOut bytes.Buffer
	code := cmdRunWithWriters([]string{"--json", okFile}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d, stderr=%s", code, errOut.String())
	}
	var res jsonRunResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid JSON on happy path: %v\nraw:\n%s", err, out.String())
	}
	if !res.OK || len(res.Steps) != 2 || !res.Steps[0].OK || !res.Steps[1].OK {
		t.Fatalf("unexpected jsonRunResult: %+v", res)
	}

	failFile := filepath.Join(tmp, "fail_runbook.ease")
	failSrc := `step "Will fail"
    n = 10
    expect n < 5
end
step "Skipped"
    say "NO"
end
`
	if err := os.WriteFile(failFile, []byte(failSrc), 0o644); err != nil {
		t.Fatalf("write fail_runbook: %v", err)
	}
	out.Reset()
	errOut.Reset()
	code = cmdRunWithWriters([]string{"--json", failFile}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	var errRes jsonErrorResponse
	if err := json.Unmarshal(out.Bytes(), &errRes); err != nil {
		t.Fatalf("invalid JSON on failure: %v\nraw:\n%s", err, out.String())
	}
	if errRes.OK || errRes.Error == nil || errRes.Error.Stage != "ExitError" || len(errRes.Steps) != 1 || errRes.Steps[0].OK {
		t.Fatalf("unexpected jsonErrorResponse: %+v", errRes)
	}
}

func TestCLIRunCrossModuleErrorTextAndJSON(t *testing.T) {
	tmp := t.TempDir()
	helperSrc := "to bad_div a b returns number\n    x = a + 1\n    -> x / b\nend\n"
	if err := os.WriteFile(filepath.Join(tmp, "helper.ease"), []byte(helperSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(tmp, "main.ease")
	mainSrc := "import \"./helper.ease\" as h\nto start\n    say (h:bad_div 10 0)\nend\nstart\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := cmdRunWithWriters([]string{mainPath}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	if !strings.Contains(errOut.String(), "RuntimeError at helper.ease:3, col ") ||
		!strings.Contains(errOut.String(), "-> x / b") {
		t.Fatalf("expected helper.ease:3 and source line in stderr, got:\n%s", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = cmdRunWithWriters([]string{"--json", mainPath}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 in --json mode, got %d", code)
	}
	var res jsonErrorResponse
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\nraw:\n%s", err, out.String())
	}
	if res.OK || res.Error == nil || res.Error.File != "helper.ease" || res.Error.Line != 3 {
		t.Fatalf("expected error.file=helper.ease and error.line=3, got: %+v", res.Error)
	}
}

func TestParseCapabilityFlagsAndSandboxRun(t *testing.T) {
	// Default without flags: Enforce=false (Option A).
	pDefault, rem := parseCapabilityFlags([]string{"app.ease", "--", "--sandbox"})
	if pDefault.Enforce || len(rem) != 3 || rem[2] != "--sandbox" {
		t.Fatalf("unexpected default policy/remaining: %+v %v", pDefault, rem)
	}

	// Explicit --sandbox + selective allows.
	pSand, rem := parseCapabilityFlags([]string{
		"--sandbox", "--allow-read=./a,./b", "--allow-read=./c",
		"--allow-write", "--allow-net=127.0.0.1", "--allow-run=go",
		"--allow-env", "--allow-ui", "--allow-media", "app.ease",
	})
	if !pSand.Enforce || len(pSand.AllowRead) != 3 || !pSand.AllowAllWrite ||
		len(pSand.AllowNet) != 1 || len(pSand.AllowRun) != 1 ||
		!pSand.AllowEnv || !pSand.AllowUI || !pSand.AllowMedia {
		t.Fatalf("unexpected parsed sandbox policy: %+v", pSand)
	}
	if len(rem) != 1 || rem[0] != "app.ease" {
		t.Fatalf("unexpected remaining args: %v", rem)
	}

	// --allow-all disables enforcement unless --sandbox is also set.
	pAll, _ := parseCapabilityFlags([]string{"--allow-all", "app.ease"})
	if pAll.Enforce {
		t.Fatalf("expected --allow-all without --sandbox to leave Enforce=false")
	}

	// End-to-end cmdRunWithWriters with --sandbox denying `load`.
	dir := t.TempDir()
	script := filepath.Join(dir, "deny.ease")
	if err := os.WriteFile(script, []byte("import system\nto start\n    say system:load \"x.txt\"\nend\nstart\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := cmdRunWithWriters([]string{"--sandbox", "--allow-env", script}, &out, &errOut)
	if code == 0 || !strings.Contains(errOut.String(), "capability fs-read denied") {
		t.Fatalf("expected sandboxed cmdRunWithWriters to deny load, code=%d stderr=%q", code, errOut.String())
	}
}

func TestCmdTestPropertyFlags(t *testing.T) {
	dir := t.TempDir()
	passFile := filepath.Join(dir, "prop_pass.ease")
	passSrc := `
def Small = number >= 1 and <= 4

test "small range"
  given x is Small
  expect x >= 1 and x <= 4
end
`
	if err := os.WriteFile(passFile, []byte(passSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := cmdTestWithWriters([]string{"--verbose", "--trace", passFile}, &out, &errOut); code != 0 {
		t.Fatalf("expected exit 0, got %d; out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "passed 4 cases") {
		t.Fatalf("expected verbose output to include 'passed 4 cases', got %q", out.String())
	}
	if !strings.Contains(errOut.String(), "4 generated case(s)") {
		t.Fatalf("expected trace output to include '4 generated case(s)', got %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := cmdTestWithWriters([]string{"--json", passFile}, &out, &errOut); code != 0 {
		t.Fatalf("expected exit 0 for --json pass, got %d", code)
	}
	var passRes jsonTestResult
	if err := json.Unmarshal(out.Bytes(), &passRes); err != nil {
		t.Fatalf("unmarshal pass json: %v\n%s", err, out.String())
	}
	if !passRes.OK || passRes.Passed != 1 || passRes.Failed != 0 {
		t.Fatalf("unexpected passRes: %+v", passRes)
	}

	failFile := filepath.Join(dir, "prop_fail.ease")
	failSrc := `
test "shrinks json"
  given x is number >= 0 and <= 1000
  expect x < 25
end
`
	if err := os.WriteFile(failFile, []byte(failSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := cmdTestWithWriters([]string{"--json", failFile}, &out, &errOut); code != 1 {
		t.Fatalf("expected exit 1 for --json fail, got %d", code)
	}
	var failRes jsonTestResult
	if err := json.Unmarshal(out.Bytes(), &failRes); err != nil {
		t.Fatalf("unmarshal fail json: %v\n%s", err, out.String())
	}
	if failRes.OK || failRes.Failed != 1 || len(failRes.Failures) != 1 {
		t.Fatalf("unexpected failRes: %+v", failRes)
	}
	if failRes.Failures[0].Given["x"] != "25" || failRes.Failures[0].CasesRun == 0 {
		t.Fatalf("expected shrunk given x=25 and cases_run>0, got %+v", failRes.Failures[0])
	}
}

func TestCmdTestPropertyBFSFlags(t *testing.T) {
	dir := t.TempDir()
	failFile := filepath.Join(dir, "bfs_fail.ease")
	failSrc := `
def S = "a" | "b" | "c"
def E = "ab" | "bc"

to step_s s e returns S
  if s is "a" and e is "ab"
    -> "b"
  end
  if s is "b" and e is "bc"
    -> "c"
  end
  -> s
end

test "reaches c"
  given steps is sequence of E
  cur = "a"
  loop over steps
    cur = step_s cur it
    expect cur is not "c"
  end
end
`
	if err := os.WriteFile(failFile, []byte(failSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := cmdTestWithWriters([]string{"--json", "--trace", failFile}, &out, &errOut); code != 1 {
		t.Fatalf("expected exit 1 for BFS failure, got %d", code)
	}
	var res jsonTestResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal json: %v\n%s", err, out.String())
	}
	if res.OK || res.Failed != 1 || len(res.Failures) != 1 {
		t.Fatalf("unexpected res: %+v", res)
	}
	if res.Failures[0].Given["steps"] != `["ab", "bc"]` {
		t.Fatalf("expected shortest prefix [\"ab\", \"bc\"], got %+v", res.Failures[0].Given)
	}
	if !strings.Contains(errOut.String(), "state-BFS found shortest failing prefix") {
		t.Fatalf("expected BFS trace output, got %q", errOut.String())
	}
}
