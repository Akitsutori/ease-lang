package ease

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWasmExeBuildAndRun(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	cases := []struct {
		name    string
		relPath string
		wantOut string
	}{
		{
			name:    "hello_world",
			relPath: filepath.Join("..", "..", "examples", "00_hello_world.ease"),
			wantOut: "Hallo Welt, willkommen bei ease!!",
		},
		{
			name:    "fibonacci",
			relPath: filepath.Join("..", "..", "examples", "fibonacci.ease"),
			wantOut: "fib(10) = 55",
		},
	}

	tmpDir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile(tc.relPath)
			if err != nil {
				t.Fatalf("read %s: %v", tc.relPath, err)
			}
			outExe := filepath.Join(tmpDir, tc.name+ext)
			if err := BuildWasmExeFromFile(string(src), tc.relPath, outExe); err != nil {
				t.Fatalf("BuildWasmExeFromFile failed: %v", err)
			}
			info, err := os.Stat(outExe)
			if err != nil {
				t.Fatalf("stat %s: %v", outExe, err)
			}
			sizeMB := float64(info.Size()) / (1024 * 1024)
			t.Logf("%s wasm-exe size: %d bytes (%.2f MB)", tc.name, info.Size(), sizeMB)
			if info.Size() > 6*1024*1024 {
				t.Fatalf("expected wasm-exe <= 6 MiB, got %d bytes (%.2f MB)", info.Size(), sizeMB)
			}

			var stdout, stderr bytes.Buffer
			cmd := exec.Command(outExe)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("running %s failed: %v\nstderr:\n%s", outExe, err, stderr.String())
			}
			got := strings.TrimSpace(stdout.String())
			if got != tc.wantOut {
				t.Fatalf("unexpected stdout: got %q, want %q", got, tc.wantOut)
			}
		})
	}

	t.Run("runtime_error_reports_stderr_and_nonzero_exit", func(t *testing.T) {
		badSrc := `
to parse_num s returns number
  -> s as number
end

say parse_num "abc"
`
		outExe := filepath.Join(tmpDir, "bad_cast"+ext)
		if err := BuildWasmExeFromFile(badSrc, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatalf("expected non-zero exit code on runtime error, got nil (stdout=%q)", stdout.String())
		}
		if !strings.Contains(stderr.String(), "RuntimeError:") {
			t.Fatalf("expected RuntimeError on stderr, got:\n%s", stderr.String())
		}
	})
}

func TestWasmExeCOWAndUTF8Parity(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("cow_aliasing_and_linear_scaling", func(t *testing.T) {
		src := `
base = sequence 10, 20
b1 = append base 30
b2 = append base 40

r = range 1 3
r1 = append r 99
s = slice r1 1 2
s1 = append s 77

xs = sequence of number
for each in (range 1 5000)
  xs = append xs it
end

say "{size base}|{last base}|{size b1}|{last b1}|{size b2}|{last b2}"
say "{size r}|{last r}|{size r1}|{last r1}|{size s}|{last s}|{size s1}|{last s1}"
say "{size xs}|{first xs}|{last xs}|{sum xs}"
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "cow_test"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}

		want := "2|20|3|30|3|40\n3|3|4|99|2|2|3|77\n5000|1|5000|12502500\n"
		gotInterp := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotInterp != want {
			t.Fatalf("interpreter mismatch:\ngot:\n%s\nwant:\n%s", gotInterp, want)
		}
		if gotWasm != gotInterp {
			t.Fatalf("wasm vs interpreter mismatch:\nwasm:\n%s\ninterp:\n%s", gotWasm, gotInterp)
		}
	})

	t.Run("utf8_runes_parity", func(t *testing.T) {
		src := `
txt = "äöü€👍!"
empty = ""
fb1 = get txt 99 or "?"
fb2 = first empty or "empty"
say "{size txt}|{first txt}|{last txt}|{get txt 4}|{get txt 5}"
say "{fb1}|{fb2}"
say "{slice txt 2 5}|{slice txt -3 2}|{slice txt 5 99}|{slice txt 4 2}"
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "utf8_test"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}

		want := "6|ä|!|€|👍\n?|empty\nöü€👍|äö|👍!|\n"
		gotInterp := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotInterp != want {
			t.Fatalf("interpreter mismatch:\ngot:\n%s\nwant:\n%s", gotInterp, want)
		}
		if gotWasm != gotInterp {
			t.Fatalf("wasm vs interpreter mismatch:\nwasm:\n%s\ninterp:\n%s", gotWasm, gotInterp)
		}
	})

	t.Run("utf8_lookup_traps", func(t *testing.T) {
		trapCases := []struct {
			name string
			src  string
		}{
			{
				name: "oob_without_or",
				src:  "txt = \"äöü\"\nsay (get txt 0)\n",
			},
			{
				name: "non_integer_with_or",
				src:  "txt = \"äöü\"\nsay (get txt 1.5 or \"?\")\n",
			},
		}
		for _, tc := range trapCases {
			t.Run(tc.name, func(t *testing.T) {
				outExe := filepath.Join(tmpDir, tc.name+ext)
				if err := BuildWasmExeFromFile(tc.src, "", outExe); err != nil {
					t.Fatalf("BuildWasmExeFromFile failed: %v", err)
				}
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(outExe)
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				if err := cmd.Run(); err == nil {
					t.Fatalf("expected non-zero exit on runtime error, got nil (stdout=%q)", stdout.String())
				}
				if !strings.Contains(stderr.String(), "RuntimeError:") {
					t.Fatalf("expected RuntimeError on stderr, got:\n%s", stderr.String())
				}
			})
		}
	})
}

func TestWasmExeSystemFileIOAndMaps(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("system_args_and_environment", func(t *testing.T) {
		src := `
import system

raw_port = get system.environment "APP_PORT" or "8080"
port = raw_port as number or 8080
region = get system.environment "REGION" or "none"
filtered = filter system.environment where it.key is "REGION"
joined = join system.arguments ","
say "{size system.arguments}|{joined}|{port}|{region}|{size filtered}"
`
		outExe := filepath.Join(tmpDir, "sys_args_env"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe, "--port", "8080", "alpha")
		cmd.Env = append(os.Environ(), "APP_PORT=9090", "REGION=eu")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		want := "3|--port,8080,alpha|9090|eu|1"
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("system_exit_codes_and_messages", func(t *testing.T) {
		cases := []struct {
			name       string
			src        string
			wantCode   int
			wantStderr string
		}{
			{
				name:     "exit_ok",
				src:      "import system\nsystem:exit system.ok\n",
				wantCode: 0,
			},
			{
				name:     "exit_code_2",
				src:      "import system\nsystem:exit 2\n",
				wantCode: 2,
			},
			{
				name:       "exit_msg",
				src:        "import system\nsystem:exit \"Konfiguration fehlt\"\n",
				wantCode:   1,
				wantStderr: "Konfiguration fehlt",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				outExe := filepath.Join(tmpDir, tc.name+ext)
				if err := BuildWasmExeFromFile(tc.src, "", outExe); err != nil {
					t.Fatalf("BuildWasmExeFromFile failed: %v", err)
				}
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(outExe)
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				err := cmd.Run()
				gotCode := 0
				if err != nil {
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) {
						t.Fatalf("unexpected error: %v", err)
					}
					gotCode = exitErr.ExitCode()
				}
				if gotCode != tc.wantCode {
					t.Fatalf("exit code: got %d, want %d (stderr=%q)", gotCode, tc.wantCode, stderr.String())
				}
				gotErr := strings.TrimSpace(stderr.String())
				if tc.wantStderr == "" {
					if gotErr != "" {
						t.Fatalf("expected empty stderr, got %q", gotErr)
					}
				} else {
					if gotErr != tc.wantStderr || strings.Contains(gotErr, "RuntimeError:") {
						t.Fatalf("got stderr %q, want exact %q without RuntimeError prefix", gotErr, tc.wantStderr)
					}
				}
			})
		}
	})

	t.Run("system_run_with_stdin_and_env", func(t *testing.T) {
		childSrc := `
import system
line = ask ""
val = get system.environment "CHILD_VAR" or "missing"
say "{line}:{val}"
`
		childExe := filepath.Join(tmpDir, "child_echo"+ext)
		if err := BuildWasmExeFromFile(childSrc, "", childExe); err != nil {
			t.Fatalf("build child failed: %v", err)
		}

		parentSrc := `
import system

prog = get system.arguments 1
env_m = map of text by text
  "CHILD_VAR" -> "from_parent"
end
cmd = system.command with program = prog, stdin = "ping\n", env = env_m
rep = system:run cmd
say "{rep.code}|{trim rep.stdout}|{rep.stderr}"
`
		parentExe := filepath.Join(tmpDir, "parent_runner"+ext)
		if err := BuildWasmExeFromFile(parentSrc, "", parentExe); err != nil {
			t.Fatalf("build parent failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(parentExe, childExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("parent run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "0|ping:from_parent|" {
			t.Fatalf("got %q, want %q", got, "0|ping:from_parent|")
		}
	})

	t.Run("load_save_remove_and_ask", func(t *testing.T) {
		txtPath := filepath.ToSlash(filepath.Join(tmpDir, "note.txt"))
		binPath := filepath.ToSlash(filepath.Join(tmpDir, "blob.bin"))
		missingPath := filepath.ToSlash(filepath.Join(tmpDir, "does_not_exist.txt"))
		dirPath := filepath.ToSlash(tmpDir)

		src := `
import system

name = ask "Name?"
save "` + txtPath + `" "hello {name}"
loaded_txt = load "` + txtPath + `"

raw_bytes = sequence 65, 66, 67
save "` + binPath + `" raw_bytes as bytes
loaded_bytes = load "` + binPath + `" as bytes

fb_missing = load "` + missingPath + `" or "fallback_missing"
fb_dir = load "` + dirPath + `" or "fallback_dir"

system:remove "` + txtPath + `"
system:remove "` + txtPath + `"
after_remove = load "` + txtPath + `" or "removed"

say "{loaded_txt}|{size loaded_bytes}|{first loaded_bytes}|{last loaded_bytes}|{fb_missing}|{fb_dir}|{after_remove}"
`
		outExe := filepath.Join(tmpDir, "file_io_ask"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdin = strings.NewReader("Ease\n")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		want := "Name? hello Ease|3|65|67|fallback_missing|fallback_dir|removed"
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}

		// Safety guard: system:remove "." must fail with RuntimeError
		unsafeSrc := "import system\nsystem:remove \".\"\n"
		unsafeExe := filepath.Join(tmpDir, "unsafe_rm"+ext)
		if err := BuildWasmExeFromFile(unsafeSrc, "", unsafeExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var uOut, uErr bytes.Buffer
		uCmd := exec.Command(unsafeExe)
		uCmd.Stdout = &uOut
		uCmd.Stderr = &uErr
		if err := uCmd.Run(); err == nil || !strings.Contains(uErr.String(), "RuntimeError:") {
			t.Fatalf("expected RuntimeError for system:remove \".\", err=%v, stderr=%q", err, uErr.String())
		}
	})

	t.Run("map_operations_and_loops", func(t *testing.T) {
		src := `
m = map of number by text
  "a" -> 1
  "b" -> 2
end
m2 = insert m "c" 3
m3 = update m2 "b" 20
m4 = exclude m3 "a"
extra = map of number by text
  "d" -> 4
end
m5 = merge m4 extra

total = 0
for each in m5
  total = total + it.value
end

ks = keys m5
has_c = 0
if contains m5 "c"
  has_c = 1
end
has_a = 0
if contains m5 "a"
  has_a = 1
end

vb = get m5 "b"
say "{size m5}|{vb}|{total}|{size ks}|{has_c}|{has_a}"
`
		outExe := filepath.Join(tmpDir, "map_ops"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "3|20|27|3|1|0" {
			t.Fatalf("got %q, want %q", got, "3|20|27|3|1|0")
		}
	})
}
