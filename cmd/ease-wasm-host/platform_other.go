//go:build !windows && !linux

package main

import (
	"fmt"
	"os"
	"runtime"
)

func initPlatformConsole() bool {
	return true
}

func showPlatformErrorDialog(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
}

func newNativePlatformHost() platformHost {
	return &noopPlatformHost{}
}

type noopPlatformHost struct {
	targetFps float64
}

func (h *noopPlatformHost) OpenScreen(width, height int, title string, targetFps float64, _ bool, canvas *Canvas) {
	if canvas != nil {
		canvas.Resize(width, height)
	}
	h.targetFps = targetFps
	fmt.Fprintf(os.Stderr, "Error: desktop window backend is not available on %s/%s (build for the browser with --target web)\n", runtime.GOOS, runtime.GOARCH)
}

func (h *noopPlatformHost) PresentIfDirty(canvas *Canvas) {
	if canvas != nil {
		canvas.ClearDirty()
	}
}

func (h *noopPlatformHost) PumpEvents() {}

func (h *noopPlatformHost) PollEvent() (screenEvent, bool) {
	return screenEvent{}, false
}

func (h *noopPlatformHost) PollKeys(maxKeys int) []string {
	return nil
}

func (h *noopPlatformHost) TargetFps() float64 {
	if h.targetFps <= 0 {
		return 60
	}
	return h.targetFps
}

func (h *noopPlatformHost) IsOpen() bool { return false }
func (h *noopPlatformHost) Close()       {}

func (h *noopPlatformHost) PlayAudio(mixer *Mixer) {}
func (h *noopPlatformHost) StopAudio()             {}
