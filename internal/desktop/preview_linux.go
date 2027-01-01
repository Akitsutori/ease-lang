//go:build linux

package desktop

import (
	"errors"
	"image"
)

// RenderWorldPreviewSheet renders a 2x2 studio contact sheet (Front, Right, Back, 3/4 Iso)
// offscreen using a hidden GLX OpenGL 3.3 Core window on Linux (compatible with Xvfb/Mesa).
func RenderWorldPreviewSheet(world *World3D, textures map[uint32]PreviewTexture, tileSize int, zoom float64) (*image.NRGBA, error) {
	if world == nil || len(world.Props) == 0 {
		return nil, errors.New("no 3D props captured in World3D")
	}
	tileSize = clampPreviewTileSize(tileSize)
	win, gl, err := openGLXWindowWithVisibility(WindowConfig{
		Width:  tileSize,
		Height: tileSize,
		Title:  "EasePreviewOffscreen",
	}, false)
	if err != nil {
		return nil, err
	}
	defer func() {
		gl.Close()
		win.Close()
	}()
	return renderPreviewSheetWithRenderer(gl, world, textures, tileSize, zoom)
}
