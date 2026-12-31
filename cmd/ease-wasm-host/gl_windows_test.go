//go:build windows

package main

import (
	"ease-lang/internal/desktop"
	"encoding/binary"
	"math"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestGLWindowsContextAndReadPixels(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live Windows OpenGL 3.3 Core GPU smoke test")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ensureWinClass(); err != nil {
		t.Fatalf("ensureWinClass failed: %v", err)
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		winClassAtom,
		uintptr(unsafe.Pointer(utf16Ptr("EaseGLTest"))),
		wsOverlapped, // hidden window
		0, 0, 128, 128,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := newGLRenderer(hwnd, 64, 64)
	if g == nil {
		t.Fatal("newGLRenderer returned nil (OpenGL 3.3 Core unavailable)")
	}
	defer g.Close()

	// 1. Verify glClearBufferfv actually clears the framebuffer to (10, 20, 30)
	g.Clear(mkRGBA(10, 20, 30, 255))
	readPix := loadGLProc("glReadPixels")
	if readPix == 0 {
		t.Fatal("glReadPixels not found")
	}
	var px [4]byte
	_, _, _ = syscall.SyscallN(readPix, 32, 32, 1, 1, glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&px[0])))
	if px[0] != 10 || px[1] != 20 || px[2] != 30 {
		t.Fatalf("expected cleared color (10,20,30), got %v", px)
	}

	// 2. Blit a solid bright cyan pixel grid and read back before SwapBuffers
	raw := make([]byte, 4*8)
	for i := range 4 {
		binary.LittleEndian.PutUint64(raw[i*8:i*8+8], math.Float64bits(float64(0x00d8ff)))
	}
	g.Clear(mkRGBA(0, 0, 0, 255))
	g.BlitGrid(raw, 2, 2)

	_, _, _ = syscall.SyscallN(readPix, 32, 32, 1, 1, glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&px[0])))
	errCode, _, _ := syscall.SyscallN(g.p.glGetError)
	if errCode != 0 {
		t.Fatalf("glGetError returned %#x", errCode)
	}
	if px[1] < 180 || px[2] < 220 {
		t.Fatalf("expected bright cyan GL blit pixel, got %v", px)
	}

	// 3. Verify font rendering (glUniform2fv + GL_R8 atlas + GL_NEAREST) draws bright white glyph pixels
	g.Clear(mkRGBA(0, 0, 0, 255))
	g.ensureFontFamily(desktop.FontMono)
	g.fontVertsArr[desktop.FontMono] = desktop.AppendFontLabel(g.fontVertsArr[desktop.FontMono], g.fontUVsArr[desktop.FontMono], 4, 4, 26, "#", mkRGBA(255, 255, 255, 255))
	g.FlushAndSwap()

	// Sample the 20x28 region where '#' was drawn (top-left of 64x64 -> bottom-left in glReadPixels Y)
	var region [20 * 28 * 4]byte
	_, _, _ = syscall.SyscallN(readPix, 4, 64-32, 20, 28, glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&region[0])))
	whitePixels := 0
	for i := 0; i < len(region); i += 4 {
		if region[i] > 200 && region[i+1] > 200 && region[i+2] > 200 {
			whitePixels++
		}
	}
	if whitePixels == 0 {
		t.Fatal("expected bright white font glyph pixels from glReadPixels, got 0")
	}
	errCode, _, _ = syscall.SyscallN(g.p.glGetError)
	if errCode != 0 {
		t.Fatalf("glGetError after font render returned %#x", errCode)
	}
}
