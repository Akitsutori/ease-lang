//go:build windows

package desktop

import (
	"image"
	"image/color"
	"os"
	"runtime"
	"testing"
	"unsafe"
)

func TestDesktopLiveGPUReadbackAndTelemetry(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live Windows OpenGL 3.3 Core GPU verification")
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseDesktopVerify"))),
		wsOverlapped,
		0, 0, 128, 128,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, 64, 64)
	if g == nil {
		t.Fatal("NewGLRenderer returned nil")
	}
	defer g.Close()

	// 1. Clear color readback
	g.Clear(RGBA{10, 20, 30, 255})
	px, glErr := g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after Clear: %#x", glErr)
	}
	if px[0] != 10 || px[1] != 20 || px[2] != 30 {
		t.Fatalf("expected clear (10,20,30), got %v", px)
	}

	// 2. 2D shapes + 4x MSAA readback (Box, Circle, diagonal Line, Triangle)
	g.Clear(RGBA{0, 0, 0, 255})
	ov := AppendOverlayBox(nil, 4, 4, 16, 16, true, 0, RGBA{255, 64, 32, 255})
	ov = AppendOverlayCircle(ov, 44, 14, 10, true, 0, RGBA{32, 220, 96, 255})
	ov = AppendOverlayLine(ov, 4, 28, 28, 56, 3, RGBA{64, 160, 255, 255})
	ov = AppendOverlayTriangle(ov, 36, 56, 58, 56, 47, 30, true, 0, RGBA{250, 220, 40, 255})
	g.SetOverlayVerts(ov)
	g.FlushAndSwap()
	// Box center (12, 12) -> glY = 64-12 = 52
	px, glErr = g.ReadPixelsRGBA(12, 64-12, 1, 1)
	if glErr != 0 || px[0] < 220 || px[1] > 100 {
		t.Fatalf("expected orange-red 2D box at (12,12), got %v (err=%#x)", px, glErr)
	}
	// Circle center (44, 14) -> glY = 64-14 = 50
	px, glErr = g.ReadPixelsRGBA(44, 64-14, 1, 1)
	if glErr != 0 || px[1] < 180 || px[0] > 80 {
		t.Fatalf("expected green 2D circle at (44,14), got %v (err=%#x)", px, glErr)
	}
	// Diagonal line midpoint (16, 42) -> glY = 64-42 = 22
	px, glErr = g.ReadPixelsRGBA(16, 64-42, 1, 1)
	if glErr != 0 || px[2] < 200 || px[0] > 100 {
		t.Fatalf("expected blue diagonal 2D line at (16,42), got %v (err=%#x)", px, glErr)
	}
	// Triangle interior (47, 46) -> glY = 64-46 = 18
	px, glErr = g.ReadPixelsRGBA(47, 64-46, 1, 1)
	if glErr != 0 || px[0] < 200 || px[1] < 180 || px[2] > 80 {
		t.Fatalf("expected yellow 2D triangle at (47,46), got %v (err=%#x)", px, glErr)
	}

	// 3. 48px gomono.TTF GL_LINEAR text readback (bright interior + anti-aliased edges)
	g.Clear(RGBA{0, 0, 0, 255})
	fv := AppendFontLabel(nil, g.FontUVs(), 4, 4, 32, "#", RGBA{255, 255, 255, 255})
	g.SetFontVerts(fv)
	g.FlushAndSwap()
	region, glErr := g.ReadPixelsRGBA(4, 64-40, 28, 36)
	if glErr != 0 {
		t.Fatalf("glGetError after Font render: %#x", glErr)
	}
	bright, aa := 0, 0
	for i := 0; i < len(region); i += 4 {
		if region[i] > 200 {
			bright++
		} else if region[i] > 10 {
			aa++
		}
	}
	if bright == 0 || aa == 0 {
		t.Fatalf("expected both bright (%d) and anti-aliased (%d) font pixels", bright, aa)
	}

	// 4. 3D Z-buffered occlusion (near red triangle occludes far blue triangle)
	g.Clear(RGBA{0, 0, 0, 255})
	tris := []Mesh3DTri{
		{
			A: Vec3{-4, -4, 5}, B: Vec3{4, -4, 5}, C: Vec3{0, 4, 5},
			Color: RGBA{0, 60, 255, 255},
		},
		{
			A: Vec3{-4, -4, 2}, B: Vec3{4, -4, 2}, C: Vec3{0, 4, 2},
			Color: RGBA{255, 30, 30, 255},
		},
	}
	g.RasterTriangles(tris, nil, Camera3D{Pos: Vec3{0, 0, 0}, FOVDeg: 70})
	px, glErr = g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after 3D RasterTriangles: %#x", glErr)
	}
	if px[0] <= px[2] {
		t.Fatalf("expected near red triangle to occlude far blue triangle, got %v", px)
	}

	// 5. BlitRGBA readback
	g.Clear(RGBA{0, 0, 0, 255})
	blit := []byte{
		0, 220, 255, 255, 0, 220, 255, 255,
		0, 220, 255, 255, 0, 220, 255, 255,
	}
	g.BlitRGBA(blit, 2, 2)
	px, glErr = g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 || px[1] < 180 || px[2] < 220 {
		t.Fatalf("expected bright cyan BlitRGBA pixel, got %v (err=%#x)", px, glErr)
	}
	g.FlushAndSwap()

	tel := g.LastTelemetry()
	if tel.LastFrameNs <= 0 {
		t.Fatalf("expected positive frame telemetry duration, got %+v", tel)
	}
}

func TestDesktopLiveGPUAdditiveBlend(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live Windows OpenGL 3.3 Core GPU verification")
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseDesktopAdditiveVerify"))),
		wsOverlapped,
		0, 0, 128, 128,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, 64, 64)
	if g == nil {
		t.Fatal("NewGLRenderer returned nil")
	}
	defer g.Close()

	col := ApplyAlpha(RGBA{255, 0, 0, 255}, 0.5)

	// Frame A: one red circle at alpha=0.5 with additive blend
	g.Clear(RGBA{0, 0, 0, 255})
	ovA := AppendOverlayCircle(nil, 32, 32, 16, true, 0, col)
	runsA := AppendAddRun(nil, 0, len(ovA)/6)
	g.SetOverlayVerts(ovA)
	g.SetOverlayAddRuns(runsA)
	g.FlushAndSwap()
	pxA, glErr := g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after Frame A: %#x", glErr)
	}

	// Frame B: two overlapping red circles at alpha=0.5 with additive blend
	g.Clear(RGBA{0, 0, 0, 255})
	ovB := AppendOverlayCircle(nil, 32, 32, 16, true, 0, col)
	ovB = AppendOverlayCircle(ovB, 32, 32, 16, true, 0, col)
	runsB := AppendAddRun(nil, 0, len(ovB)/6)
	g.SetOverlayVerts(ovB)
	g.SetOverlayAddRuns(runsB)
	g.FlushAndSwap()
	pxB, glErr := g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after Frame B: %#x", glErr)
	}

	if int(pxB[0]) <= int(pxA[0])+60 {
		t.Fatalf("expected two additive red circles to be brighter than one: frameA=%v frameB=%v", pxA, pxB)
	}
	if pxB[1] > 20 || pxB[2] > 20 {
		t.Fatalf("expected green and blue to stay small in red additive test, got %v", pxB)
	}
}

func TestDesktopCreateHICONFromImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetNRGBA(x, y, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
		}
	}
	hicon, err := CreateHICONFromImage(img)
	if err != nil {
		t.Fatalf("CreateHICONFromImage failed: %v", err)
	}
	if hicon == 0 {
		t.Fatal("expected non-zero HICON")
	}
	DestroyHICON(hicon)
}
