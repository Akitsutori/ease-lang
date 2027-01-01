//go:build !windows

package desktop

import (
	"errors"
	"image"
)

// RenderWorldPreviewSheet is only supported on Windows OpenGL hosts.
func RenderWorldPreviewSheet(_ *World3D, _ map[uint32]PreviewTexture, _ int) (*image.NRGBA, error) {
	return nil, errors.New("ease preview requires Windows OpenGL")
}
