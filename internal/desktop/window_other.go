//go:build !windows && !linux

package desktop

import (
	"fmt"
	"image"
	"runtime"
)

// GLRenderer is a stub on non-Windows platforms.
type GLRenderer struct{}

// NewGLRenderer returns nil on non-Windows platforms.
func NewGLRenderer(_ uintptr, _, _ int) *GLRenderer { return nil }

// FontUVs returns nil on non-Windows platforms.
func (g *GLRenderer) FontUVs() map[rune]GlyphUV { return nil }

// Resize is a no-op on non-Windows platforms.
func (g *GLRenderer) Resize(_, _ int) {}

// Clear is a no-op on non-Windows platforms.
func (g *GLRenderer) Clear(_ RGBA) {}

// BlitRGBA is a no-op on non-Windows platforms.
func (g *GLRenderer) BlitRGBA(_ []byte, _, _ int) {}

// RasterTriangles is a no-op on non-Windows platforms.
func (g *GLRenderer) RasterTriangles(_ []Mesh3DTri, _ []Mesh3DLight, _ Camera3D) {}

// RenderWorld is a no-op on non-Windows platforms.
func (g *GLRenderer) RenderWorld(_ *World3D) {}

// SetOverlayVerts is a no-op on non-Windows platforms.
func (g *GLRenderer) SetOverlayVerts(_ []float32) {}

// SetOverlayAddRuns is a no-op on non-Windows platforms.
func (g *GLRenderer) SetOverlayAddRuns(_ []OverlayRun) {}

// SetFontVerts is a no-op on non-Windows platforms.
func (g *GLRenderer) SetFontVerts(_ []float32) {}

// FlushAndSwap is a no-op on non-Windows platforms.
func (g *GLRenderer) FlushAndSwap() {}

// ReadPixelsRGBA returns nil on non-Windows platforms.
func (g *GLRenderer) ReadPixelsRGBA(_, _, _, _ int) ([]byte, uint32) { return nil, 0 }

// LastTelemetry returns zero telemetry on non-Windows platforms.
func (g *GLRenderer) LastTelemetry() FrameTelemetry { return FrameTelemetry{} }

// Close is a no-op on non-Windows platforms.
func (g *GLRenderer) Close() {}

// Window is a stub on non-Windows platforms.
type Window struct{}

// OpenWindow returns nil on unsupported desktop platforms.
func OpenWindow(cfg WindowConfig) *Window {
	win, _ := OpenWindowErr(cfg)
	return win
}

// OpenWindowErr returns a clear error on unsupported desktop platforms.
func OpenWindowErr(_ WindowConfig) (*Window, error) {
	return nil, fmt.Errorf("desktop window backend is not available on %s/%s (build for browser with --target web)", runtime.GOOS, runtime.GOARCH)
}

// SetIcons is a no-op on non-Windows platforms.
func (w *Window) SetIcons(_ []image.Image) {}

// GL returns nil on non-Windows platforms.
func (w *Window) GL() *GLRenderer { return nil }

// PumpEvents is a no-op on non-Windows platforms.
func (w *Window) PumpEvents() {}

// DrainEvents returns nil on non-Windows platforms.
func (w *Window) DrainEvents() []InputEvent { return nil }

// Snapshot returns a closed snapshot on non-Windows platforms.
func (w *Window) Snapshot() FrameSnapshot { return FrameSnapshot{Status: "closed", Keys: []string{}} }

// Close is a no-op on non-Windows platforms.
func (w *Window) Close() {}
