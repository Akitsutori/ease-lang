//go:build linux

package main

import (
	"fmt"
	"os"

	"ease-lang/internal/desktop"
)

func initPlatformConsole() bool {
	return true
}

func showPlatformErrorDialog(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
}

func newNativePlatformHost() platformHost {
	return &linuxPlatformHost{}
}

type linuxPlatformHost struct {
	win       *desktop.Window
	targetFps float64
	queue     []screenEvent
	openErr   error
	rgbaBuf   []byte
}

func (h *linuxPlatformHost) OpenScreen(width, height int, title string, targetFps float64, cursorLocked bool, canvas *Canvas) {
	if canvas != nil {
		canvas.Resize(width, height)
	}
	if targetFps <= 0 {
		targetFps = 60
	}
	h.targetFps = targetFps
	if h.win != nil {
		h.win.Close()
		h.win = nil
	}
	win, err := desktop.OpenWindowErr(desktop.WindowConfig{
		Width:        width,
		Height:       height,
		Title:        title,
		TargetFPS:    targetFps,
		CursorLocked: cursorLocked,
	})
	if err != nil {
		h.openErr = err
		fmt.Fprintf(os.Stderr, "RuntimeError: screen:open failed: %v\n", err)
		fmt.Fprintln(os.Stderr, "Hint: Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
		os.Exit(1)
	}
	h.win = win
}

func (h *linuxPlatformHost) PresentIfDirty(canvas *Canvas) {
	if h.win == nil || canvas == nil || !canvas.Dirty() {
		return
	}
	gl := h.win.GL()
	if gl != nil && canvas.Width > 0 && canvas.Height > 0 && len(canvas.Pixels) >= canvas.Width*canvas.Height*4 {
		need := canvas.Width * canvas.Height * 4
		if len(h.rgbaBuf) < need {
			h.rgbaBuf = make([]byte, need)
		}
		src := canvas.Pixels
		dst := h.rgbaBuf[:need]
		for i := 0; i < need; i += 4 {
			dst[i] = src[i+2]
			dst[i+1] = src[i+1]
			dst[i+2] = src[i]
			dst[i+3] = 255
		}
		gl.Resize(canvas.Width, canvas.Height)
		gl.BlitRGBA(dst, canvas.Width, canvas.Height)
		gl.SetOverlayVerts(nil)
		gl.SetFontVertsFor(desktop.FontMono, nil)
		gl.FlushAndSwap()
	}
	canvas.ClearDirty()
}

func (h *linuxPlatformHost) PumpEvents() {
	if h.win == nil {
		return
	}
	h.win.PumpEvents()
	for _, ev := range h.win.DrainEvents() {
		var kind uint8
		switch ev.Kind {
		case "close":
			kind = 1
		case "key", "key_down":
			kind = 2
		case "click":
			kind = 3
		case "wheel":
			kind = 5
		default:
			continue
		}
		h.queue = append(h.queue, screenEvent{
			kind: kind,
			key:  ev.Key,
			x:    float64(ev.X),
			y:    float64(ev.Y),
		})
	}
}

func (h *linuxPlatformHost) PollEvent() (screenEvent, bool) {
	if len(h.queue) == 0 {
		return screenEvent{}, false
	}
	ev := h.queue[0]
	h.queue = h.queue[1:]
	return ev, true
}

func (h *linuxPlatformHost) MouseState() (float64, float64, bool) {
	if h.win == nil {
		return 0, 0, false
	}
	snap := h.win.Snapshot()
	return float64(snap.MouseX), float64(snap.MouseY), snap.MouseDown != 0
}

func (h *linuxPlatformHost) PollKeys(maxKeys int) []string {
	if h.win == nil {
		return nil
	}
	snap := h.win.Snapshot()
	if maxKeys > 0 && len(snap.Keys) > maxKeys {
		return snap.Keys[:maxKeys]
	}
	return snap.Keys
}

func (h *linuxPlatformHost) TargetFps() float64 {
	if h.targetFps <= 0 {
		return 60
	}
	return h.targetFps
}

func (h *linuxPlatformHost) IsOpen() bool {
	if h.win == nil {
		return false
	}
	return h.win.Snapshot().Status == "open"
}

func (h *linuxPlatformHost) Close() {
	if h.win != nil {
		h.win.Close()
		h.win = nil
	}
}

func (h *linuxPlatformHost) PlayAudio(mixer *Mixer) {}
func (h *linuxPlatformHost) StopAudio()             {}
