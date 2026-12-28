package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func runOuterBoundaryGUITest(t *testing.T, relExample string, frames int, budget time.Duration) time.Duration {
	t.Helper()
	path := filepath.Join("..", "..", "examples", relExample)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var out, errOut bytes.Buffer
	start := time.Now()
	handled, code, runErr := TryRunWasmGUI(string(src), path, &out, &errOut, frames)
	elapsed := time.Since(start)
	if runErr != nil {
		t.Fatalf("TryRunWasmGUI(%s) error: %v (stderr=%s)", relExample, runErr, errOut.String())
	}
	if !handled {
		t.Fatalf("expected TryRunWasmGUI to handle %s", relExample)
	}
	if code != 0 {
		t.Fatalf("expected exit code 0 for %s, got %d (stderr=%s)", relExample, code, errOut.String())
	}
	if raceDetectorEnabled {
		t.Logf("outer-boundary %s (%d frames): %v (wall-clock budget %v skipped under -race)", relExample, frames, elapsed, budget)
		return elapsed
	}
	if elapsed > budget {
		t.Fatalf("%d frames of %s took %v (outer-boundary budget < %v)", frames, relExample, elapsed, budget)
	}
	t.Logf("outer-boundary %s (%d frames): %v (budget %v)", relExample, frames, elapsed, budget)
	return elapsed
}

// TestTryRunWasmGUI25InkFluid60Frames is the unrelaxed outer-boundary litmus gate
// covering Parse + Validate + Compile + JIT + 60 headless frames of 25_ink_fluid.ease.
func TestTryRunWasmGUI25InkFluid60Frames(t *testing.T) {
	runOuterBoundaryGUITest(t, "25_ink_fluid.ease", 60, 1500*time.Millisecond)
}

// TestTryRunWasmGUIOuterBoundaryPipelines guards the 3D raster and hybrid 2D/3D GUI paths
// at the outer boundary without requiring a hardware GPU in CI.
func TestTryRunWasmGUIOuterBoundaryPipelines(t *testing.T) {
	cases := []struct {
		example string
		frames  int
		budget  time.Duration
	}{
		{example: "19_arena3d.ease", frames: 30, budget: 1500 * time.Millisecond},
		{example: "26_grid_studio.ease", frames: 30, budget: 1500 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.example, func(t *testing.T) {
			runOuterBoundaryGUITest(t, tc.example, tc.frames, tc.budget)
		})
	}
}
