package ease

import (
	"bytes"
	"strings"
	"testing"
)

func TestWasmParallelGridProjectParity(t *testing.T) {
	src := `
to shade x y v scale offset returns number
  -> (x * 3 + y * 5 + v) * scale + offset
end

to run_test returns number
  g = grid 80 60 of number with 2
  scale = 1.5
  offset = 7
  out = loop over g -> shade it.x it.y it.value scale offset
  -> sum out
end

say run_test
`
	var goOut bytes.Buffer
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("Go EvalProgram failed: %v", err)
	}
	want := strings.TrimSpace(goOut.String())

	wasmBytes, err := CompileProgramToWasmForHost(src, "par_grid.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	var wasmOut, errOut bytes.Buffer
	code, runErr := runWasmBytesDesktop(wasmBytes, &wasmOut, &errOut, 0)
	if runErr != nil || code != 0 {
		t.Fatalf("runWasmBytesDesktop failed: code=%d err=%v stderr=%s", code, runErr, errOut.String())
	}
	got := strings.TrimSpace(wasmOut.String())
	if got != want {
		t.Fatalf("parallel grid parity mismatch: got %q, want %q", got, want)
	}
	if !bytes.Contains(wasmBytes, []byte("__ease_gp_0")) {
		t.Fatal("expected exported parallel kernel __ease_gp_0 in WASM module")
	}
}
