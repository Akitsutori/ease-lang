//go:build linux

package desktop

import (
	"errors"
	"image"
)

// RenderWorldPreview renders either a 2x2 studio contact sheet or a single close-up view
// configured via PreviewOptions offscreen using a hidden GLX OpenGL 3.3 Core window on Linux.
func RenderWorldPreview(world *World3D, textures map[uint32]PreviewTexture, opts PreviewOptions) (*image.NRGBA, error) {
	if world == nil || len(world.Props) == 0 {
		return nil, errors.New("no 3D props captured in World3D")
	}
	opts.TileSize = clampPreviewTileSize(opts.TileSize)
	win, gl, err := openGLXWindowWithVisibility(WindowConfig{
		Width:  opts.TileSize,
		Height: opts.TileSize,
		Title:  "EasePreviewOffscreen",
	}, false)
	if err != nil {
		return nil, err
	}
	defer func() {
		gl.Close()
		win.Close()
	}()
	return renderPreviewWithRenderer(gl, world, textures, opts)
}

// RenderWorldPreviewSheet renders a 2x2 studio contact sheet (Front, Right, Back, 3/4 Iso)
// offscreen using a hidden GLX OpenGL 3.3 Core window on Linux (compatible with Xvfb/Mesa).
func RenderWorldPreviewSheet(world *World3D, textures map[uint32]PreviewTexture, tileSize int, zoom float64) (*image.NRGBA, error) {
	return RenderWorldPreview(world, textures, PreviewOptions{TileSize: tileSize, Zoom: zoom})
}
