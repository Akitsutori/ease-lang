//go:build linux

package desktop

import (
	"os"
	"runtime"
	"testing"
)

func TestLinuxGLContract(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live Linux OpenGL 3.3 Core contract test (e.g. under xvfb-run)")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	win, gl, err := openGLXWindowWithVisibility(WindowConfig{
		Width:  64,
		Height: 64,
		Title:  "EaseContractVerify",
	}, false)
	if err != nil {
		t.Fatalf("openGLXWindowWithVisibility failed: %v", err)
	}
	defer func() {
		gl.Close()
		win.Close()
	}()

	runGLRendererContract(t, gl, 64)
}
