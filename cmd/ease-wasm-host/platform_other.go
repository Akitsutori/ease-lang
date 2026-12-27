//go:build !windows

package main

func initPlatformConsole() bool {
	return true
}

func showPlatformErrorDialog(title, msg string) {}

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
