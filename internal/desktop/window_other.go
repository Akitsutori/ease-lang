//go:build !windows

package desktop

import "image"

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

// SetOverlayVerts is a no-op on non-Windows platforms.
func (g *GLRenderer) SetOverlayVerts(_ []float32) {}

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

// OpenWindow returns nil on non-Windows platforms.
func OpenWindow(_ WindowConfig) *Window { return nil }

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
