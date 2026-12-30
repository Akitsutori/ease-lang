package ease

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTestingDoublesTimeAndSleep(t *testing.T) {
	src := `
import system
import testing

def CouponStatus = "valid" | "expired"

to check_coupon expires_at returns CouponStatus
  today = slice (system:now) 1 10
  today_num = (replace today "-" "") as number
  exp_num = (replace expires_at "-" "") as number
  if today_num > exp_num
    -> "expired"
  end
  -> "valid"
end

test "pinned now, clock, advance, and sleep"
  testing:now "2026-12-27T10:00:00Z"
  testing:clock 100
  expect check_coupon "2026-12-31" is "valid"
  expect system:clock is 100

  testing:advance 250
  expect system:clock is 350
  expect system:now is "2026-12-27T10:00:00Z"

  system:sleep 50
  expect system:clock is 400

  testing:advance (5 * 86400 * 1000)
  expect check_coupon "2026-12-31" is "expired"
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 6 {
		t.Fatalf("expected 6 passed, 0 failed, got %+v", rep)
	}
}

func TestTestingDoublesPropagateToImportedModules(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "clock_mod.ease")
	modSrc := `
import system

to current_date returns text
  -> slice (system:now) 1 10
end

to read_note path returns text
  -> system:load path as text or "missing"
end
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `
import "./clock_mod.ease" as cm
import system
import testing

test "imported module sees pinned time and memfs"
  testing:now "2030-05-15T12:00:00Z"
  testing:memfs
  expect cm:current_date is "2030-05-15"
  expect cm:read_note "a.txt" is "missing"
  system:save "a.txt" "hello"
  expect cm:read_note "a.txt" is "hello"
end
`
	rep, err := RunChecksFromFile(mainSrc, mainPath)
	if err != nil {
		t.Fatalf("RunChecksFromFile failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 3 {
		t.Fatalf("expected 3 passed, 0 failed, got %+v", rep)
	}
}

func TestTestingDoublesMemFSFullOperationsAndOSParity(t *testing.T) {
	// Run inside a temp working directory to prove zero real files are created on disk.
	tmpDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if chErr := os.Chdir(tmpDir); chErr != nil {
		t.Fatal(chErr)
	}
	defer func() { _ = os.Chdir(origWD) }()

	src := `
import system
import testing

def User
  name = "Ada"
end

test "memfs full operations, binary bytes, json/csv, and path normalization"
  testing:now "2026-12-27T08:00:00Z"
  testing:memfs

  expect system:cwd is "/"
  expect (system:stat "missing.txt").kind is "missing"

  # Both bare load ... or and typed load ... as text or work for missing files & dirs
  bare_missing = system:load "missing.txt" or "fallback"
  typed_missing = system:load "missing.txt" as text or "fallback"
  expect bare_missing is "fallback"
  expect typed_missing is "fallback"

  system:mkdir "sub/nested"
  expect (system:stat "sub/nested").kind is "dir"
  dir_fallback = system:load "sub" as text or "is-dir"
  expect dir_fallback is "is-dir"

  # Cross-platform path normalization (\ vs / vs ./)
  system:save "sub/note.txt" "hello"
  expect system:load "sub\\note.txt" as text is "hello"
  expect system:load "./sub/note.txt" as text is "hello"
  expect (system:stat "/sub/note.txt").modified is "2026-12-27T08:00:00Z"

  # append_file, copy, move, list, remove
  system:append_file "sub/note.txt" " world"
  expect system:load "sub/note.txt" as text is "hello world"
  system:copy "sub/note.txt" "sub/copy.txt"
  system:move "sub/copy.txt" "sub/moved.txt"
  expect system:load "sub/moved.txt" as text is "hello world"
  expect system:list "sub" is sequence "moved.txt", "nested", "note.txt"

  # Binary as bytes round-trip
  raw_bytes = sequence 0, 65, 255
  system:save "bin.dat" raw_bytes as bytes
  loaded_bytes = system:load "bin.dat" as bytes
  expect loaded_bytes is sequence 0, 65, 255

  # JSON and CSV round-trips
  u = User with name = "Grace"
  system:save "user.json" u as json
  loaded_json = system:load "user.json" as json
  expect (loaded_json as User).name is "Grace"

  system:save "users.csv" (sequence u) as csv
  loaded_csv = system:load "users.csv" as csv
  expect size loaded_csv is 1

  # Recursive remove
  system:remove "sub"
  expect (system:stat "sub").kind is "missing"
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 {
		t.Fatalf("expected 0 failures, got %d: %+v", rep.Failed, rep.Results)
	}

	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 real files on disk in %q, found %d", tmpDir, len(entries))
	}

	// Saving into a missing parent directory must fail just like os.WriteFile.
	missingParentSrc := `
import system
import testing

test "missing parent dir fails like OS"
  testing:memfs
  system:save "no_such_dir/file.txt" "x"
  expect 1 is 1
end
`
	rep2, err := RunChecks(missingParentSrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep2.Failed != 1 || !strings.Contains(rep2.Results[0].Message, "parent directory") {
		t.Fatalf("expected missing parent directory failure, got %+v", rep2.Results)
	}
}

func TestTestingDoublesIsolationBetweenTestsAndGivenCases(t *testing.T) {
	src := `
import system
import testing

test "first test mutates time and memfs"
  testing:now "2020-01-01T00:00:00Z"
  testing:clock 42
  testing:memfs
  system:save "leak.txt" "secret"
  expect system:now is "2020-01-01T00:00:00Z"
  expect system:load "leak.txt" as text is "secret"
end

test "second test starts clean"
  testing:memfs
  expect system:now is not "2020-01-01T00:00:00Z"
  expect system:load "leak.txt" as text or "clean" is "clean"
end

test "given cases each reset memfs"
  given n is number >= 1 and <= 4
  testing:memfs
  expect system:load "per_case.txt" as text or "fresh" is "fresh"
  system:save "per_case.txt" "{n}"
  expect system:load "per_case.txt" as text is "{n}"
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 6 {
		t.Fatalf("expected 6 passed, 0 failed, got %+v", rep)
	}
}

func TestTestingDoublesNegativeDiagnostics(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "testing_now_in_to_rejected",
			src: `
import testing
to f
  testing:now "2026-12-27T00:00:00Z"
end
`,
			wantErr: "can only be called inside a 'test ... end' block",
		},
		{
			name: "testing_memfs_at_top_level_rejected",
			src: `
import testing
testing:memfs
`,
			wantErr: "can only be called inside a 'test ... end' block",
		},
		{
			name: "testing_clock_in_step_rejected",
			src: `
import testing
step "s1"
  testing:clock 10
  expect 1 is 1
end
`,
			wantErr: "can only be called inside a 'test ... end' block",
		},
		{
			name: "assign_void_testing_memfs_rejected",
			src: `
import testing
test "void assign"
  x = testing:memfs
  expect x is x
end
`,
			wantErr: "does not return a value",
		},
		{
			name: "direct_internal_builtin_rejected",
			src: `
test "internal"
  test_set_now "2026-12-27T00:00:00Z"
  expect 1 is 1
end
`,
			wantErr: "testing:now",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RunChecks(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}

	runtimeErrCases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "invalid_rfc3339",
			src: `
import testing
test "bad iso"
  testing:now "not-a-date"
  expect 1 is 1
end
`,
			wantErr: "invalid RFC3339 timestamp",
		},
		{
			name: "negative_clock",
			src: `
import testing
test "bad clock"
  testing:clock -5
  expect 1 is 1
end
`,
			wantErr: "non-negative finite number",
		},
		{
			name: "negative_advance",
			src: `
import testing
test "bad advance"
  testing:advance -1
  expect 1 is 1
end
`,
			wantErr: "non-negative finite number",
		},
	}

	for _, tc := range runtimeErrCases {
		t.Run(tc.name, func(t *testing.T) {
			rep, err := RunChecks(tc.src)
			if err != nil {
				t.Fatalf("unexpected parse/typecheck error: %v", err)
			}
			if rep.Failed != 1 || !strings.Contains(rep.Results[0].Message, tc.wantErr) {
				t.Fatalf("expected runtime failure containing %q, got %+v", tc.wantErr, rep.Results)
			}
		})
	}
}

func TestTestingDoublesWasmParityAndLSP(t *testing.T) {
	src := `
import system
import testing

to greet_today returns text
  -> slice (system:now) 1 10
end

test "pinned date"
  testing:now "2026-12-27T00:00:00Z"
  expect greet_today is "2026-12-27"
end

say "ok"
`
	// 1. Both browser WASM (no system call in prog.Body) and host WASM compile cleanly with import testing.
	browserSafeSrc := `
import testing

to double x returns number
  -> x * 2
end

test "with testing"
  testing:clock 10
  expect double 3 is 6
end

say double 4
`
	if _, err := CompileProgramToWasm(browserSafeSrc, "browser_testing.ease"); err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	hostWasm, err := CompileProgramToWasmForHost(src, "host_testing.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	stdout, trapped, err := runWasmInProcess(hostWasm)
	if err != nil || trapped || strings.TrimSpace(stdout) != "ok" {
		t.Fatalf("runWasmInProcess failed: stdout=%q trapped=%v err=%v", stdout, trapped, err)
	}

	// 2. LSP diagnostics, testing: completion, and testing hover
	if diags := DiagnoseSource(src); len(diags) != 0 {
		t.Fatalf("expected 0 LSP diagnostics, got %+v", diags)
	}
	badSrc := `
import testing
to f
  testing:now "2026-12-27T00:00:00Z"
end
`
	if diags := DiagnoseSource(badSrc); len(diags) == 0 {
		t.Fatalf("expected LSP diagnostic when testing:now is called inside 'to'")
	}

	s := NewLSPServer(nil, nil)
	uri := "file:///testing_lsp.ease"
	s.setDoc(uri, src)

	// Line 2 (0-indexed): `import testing` -> hover on `testing`
	hov := s.hoverForURI(uri, LSPPosition{Line: 2, Character: 8})
	if hov == nil || !strings.Contains(hov.Contents.Value, "Deterministic test doubles") {
		t.Fatalf("expected hover on 'testing' module, got %+v", hov)
	}

	withColon := strings.Replace(src, "  testing:now \"2026-12-27T00:00:00Z\"", "  testing:", 1)
	comp := CompletionItemsForURIAt(uri, withColon, LSPPosition{Line: 9, Character: 10})
	labels := make(map[string]bool, len(comp))
	for _, it := range comp {
		labels[it.Label] = true
	}
	for _, want := range []string{"now", "clock", "advance", "memfs"} {
		if !labels[want] {
			t.Fatalf("expected testing: completion %q, got %+v", want, comp)
		}
	}
}
