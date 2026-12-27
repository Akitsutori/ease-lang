package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTryRunWasmGUI25InkFluid60Frames(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "25_ink_fluid.ease")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var out, errOut bytes.Buffer
	start := time.Now()
	handled, code, runErr := TryRunWasmGUI(string(src), path, &out, &errOut, 60)
	elapsed := time.Since(start)
	if runErr != nil {
		t.Fatalf("TryRunWasmGUI error: %v (stderr=%s)", runErr, errOut.String())
	}
	if !handled {
		t.Fatal("expected TryRunWasmGUI to handle 25_ink_fluid.ease")
	}
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d (stderr=%s)", code, errOut.String())
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("60 frames of 25_ink_fluid took %v (expected < 1.5s)", elapsed)
	}
	t.Logf("TryRunWasmGUI 25_ink_fluid 60 frames: %v", elapsed)
}
