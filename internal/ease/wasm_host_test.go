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
