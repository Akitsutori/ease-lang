//go:build windows

package ease

import (
	"bytes"
	"debug/pe"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsGUIPipeIntegrity(t *testing.T) {
	src := `import screen
import system

say "gui-stdout-ok"
system:exit "gui-stderr-exit"
`
	tmpDir := t.TempDir()
	outExe := filepath.Join(tmpDir, "gui_pipe_test.exe")
	if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
		t.Fatalf("BuildWasmExeFromFile failed: %v", err)
	}

	pf, err := pe.Open(outExe)
	if err != nil {
		t.Fatalf("pe.Open(%s): %v", outExe, err)
	}
	oh, ok := pf.OptionalHeader.(*pe.OptionalHeader64)
	_ = pf.Close()
	if !ok || oh.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Fatalf("expected IMAGE_SUBSYSTEM_WINDOWS_GUI (%d), got %T %v", pe.IMAGE_SUBSYSTEM_WINDOWS_GUI, pf.OptionalHeader, oh)
	}

	cmd := exec.Command(outExe)
	cmd.Env = append(cmd.Environ(), "EASE_WASM_HEADLESS_FRAMES=2")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr == nil {
		t.Fatalf("expected non-zero exit from system:exit, got nil")
	}
	if !strings.Contains(stdout.String(), "gui-stdout-ok") {
		t.Fatalf("expected stdout pipe to receive %q, got %q", "gui-stdout-ok", stdout.String())
	}
	if !strings.Contains(stderr.String(), "gui-stderr-exit") {
		t.Fatalf("expected stderr pipe to receive %q, got %q", "gui-stderr-exit", stderr.String())
	}
}
