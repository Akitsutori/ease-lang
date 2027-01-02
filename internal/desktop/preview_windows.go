//go:build windows

package desktop

import (
	"errors"
	"image"
	"unsafe"
)

// RenderWorldPreview renders either a 2x2 studio contact sheet or a single close-up view
// configured via PreviewOptions offscreen using a hidden Win32 OpenGL window. Must be called on the main OS thread.
func RenderWorldPreview(world *World3D, textures map[uint32]PreviewTexture, opts PreviewOptions) (*image.NRGBA, error) {
	if world == nil || len(world.Props) == 0 {
		return nil, errors.New("no 3D props captured in World3D")
	}
	opts.TileSize = clampPreviewTileSize(opts.TileSize)
	if err := ensureWinClass(); err != nil {
		return nil, err
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		winClassAtom,
		uintptr(unsafe.Pointer(utf16Ptr("EasePreviewOffscreen"))),
		wsOverlapped,
		0, 0, uintptr(opts.TileSize+32), uintptr(opts.TileSize+48),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil, errors.New("CreateWindowExW failed for offscreen OpenGL context")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, opts.TileSize, opts.TileSize)
	if g == nil {
		return nil, errors.New("NewGLRenderer failed for offscreen preview")
	}
	defer g.Close()

	return renderPreviewWithRenderer(g, world, textures, opts)
}

// RenderWorldPreviewSheet renders a 2x2 studio contact sheet (Front, Right, Back, 3/4 Iso)
// offscreen using a hidden Win32 OpenGL window. Must be called on the main OS thread.
func RenderWorldPreviewSheet(world *World3D, textures map[uint32]PreviewTexture, tileSize int, zoom float64) (*image.NRGBA, error) {
	return RenderWorldPreview(world, textures, PreviewOptions{TileSize: tileSize, Zoom: zoom})
}
