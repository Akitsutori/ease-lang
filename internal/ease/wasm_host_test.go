package ease

import (
	"bytes"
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
