//go:build !windows && !linux

package desktop

import (
	"errors"
	"image"
)

// RenderWorldPreviewSheet is supported on Windows (WGL) and Linux (GLX/EGL) OpenGL hosts.
func RenderWorldPreviewSheet(_ *World3D, _ map[uint32]PreviewTexture, _ int, _ float64) (*image.NRGBA, error) {
	return nil, errors.New("ease preview requires Windows or Linux OpenGL")
}
