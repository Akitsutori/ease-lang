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

	// 2b. Concave L-shaped Polygon (solid) readback: arms lit, concave notch stays black
	g.Clear(RGBA{0, 0, 0, 255})
	lPoly := []Vec2{{8, 8}, {56, 8}, {56, 22}, {22, 22}, {22, 56}, {8, 56}}
	polyOv := AppendOverlayPolygon(nil, lPoly, true, 0, RGBA{240, 80, 180, 255})
	g.SetOverlayVerts(polyOv)
	g.FlushAndSwap()
	for _, pt := range [][2]int{{15, 15}, {48, 15}, {15, 48}} {
		ppx, pErr := g.ReadPixelsRGBA(pt[0], 64-pt[1], 1, 1)
		if pErr != 0 || ppx[0] < 180 || ppx[2] < 120 {
			t.Fatalf("expected lit concave polygon arm at %v, got %v (err=%#x)", pt, ppx, pErr)
		}
	}
	notchPx, nErr := g.ReadPixelsRGBA(42, 64-42, 1, 1)
	if nErr != 0 || notchPx[0] > 20 || notchPx[1] > 20 || notchPx[2] > 20 {
		t.Fatalf("expected black concave notch at (42,42), got %v (err=%#x)", notchPx, nErr)
	}

	// 3. 48px gomono.TTF GL_LINEAR text readback (bright interior + anti-aliased edges)
	g.Clear(RGBA{0, 0, 0, 255})
	fv := AppendFontLabel(nil, g.FontUVsFor(FontMono), 4, 4, 32, "#", RGBA{255, 255, 255, 255})
	g.SetFontVertsFor(FontMono, fv)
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

	// 4. 3D World3D Z-buffered occlusion (near red box occludes far blue box)
	g.Clear(RGBA{0, 0, 0, 255})
	wOcc := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 0}, FOVDeg: 70},
		Sun: Sun3D{Dir: Vec3{0, 0, -1}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.2, Shadows: 0},
		Env: Environment3D{Sky: RGBA{30, 30, 30, 255}, Horizon: RGBA{10, 10, 10, 255}, Ambient: 0.4, Fog: 0, Bloom: 0, Exposure: 1, Tonemap: 1},
		Props: []Prop3D{
			{MeshKind: WorldPrimBox, MeshSize: Vec3{6, 6, 0.5}, Pos: Vec3{0, 0, -5}, Scale: Vec3{1, 1, 1}, Material: Material3D{Color: RGBA{0, 60, 255, 255}, Roughness: 0.7, Opacity: 1}},
			{MeshKind: WorldPrimBox, MeshSize: Vec3{6, 6, 0.5}, Pos: Vec3{0, 0, -2}, Scale: Vec3{1, 1, 1}, Material: Material3D{Color: RGBA{255, 30, 30, 255}, Roughness: 0.7, Opacity: 1}},
		},
	}
	g.RenderWorld(wOcc)
	px, glErr = g.ReadPixelsRGBA(32, 32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after 3D RenderWorld: %#x", glErr)
	}
	if px[0] <= px[2] {
		t.Fatalf("expected near red box to occlude far blue box, got %v", px)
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

func TestDesktopLiveGPUWorld3D(t *testing.T) {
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
		0, winClassAtom, uintptr(unsafe.Pointer(utf16Ptr("EaseDesktopWorld3DVerify"))),
		wsOverlapped, 0, 0, 160, 160, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, 96, 96)
	if g == nil {
		t.Fatal("NewGLRenderer returned nil")
	}
	defer g.Close()

	// 1. Shiny sphere (roughness = 0.1) produces non-uniform lit pixels (shading/specular gradient)
	g.Clear(RGBA{0, 0, 0, 255})
	sphereWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 4}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{-0.5, -0.7, -0.5}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.8, Shadows: 1},
		Env: Environment3D{Sky: RGBA{40, 60, 100, 255}, Horizon: RGBA{10, 15, 25, 255}, Ambient: 0.25, Fog: 0.0, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimSphere,
				MeshSize: Vec3{1.5, 1.5, 1.5},
				Pos:      Vec3{0, 0, 0},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{200, 220, 255, 255}, Roughness: 0.1, Metalness: 0.6, Opacity: 1.0},
			},
		},
	}
	g.RenderWorld(sphereWorld)
	g.FlushAndSwap()
	spherePixels, glErr := g.ReadPixelsRGBA(24, 24, 48, 48)
	if glErr != 0 {
		t.Fatalf("glGetError after shiny sphere RenderWorld: %#x", glErr)
	}
	distinctSphere := map[[3]uint8]bool{}
	for i := 0; i < len(spherePixels); i += 4 {
		c := [3]uint8{spherePixels[i], spherePixels[i+1], spherePixels[i+2]}
		if c[0] > 0 || c[1] > 0 || c[2] > 0 {
			distinctSphere[c] = true
		}
	}
	if len(distinctSphere) < 4 {
		t.Fatalf("expected shiny sphere to produce shading/specular gradient (>=4 distinct lit colors), got %d", len(distinctSphere))
	}

	// 2. Floor with pattern = "grid" produces at least 2 distinct pixel colors
	g.Clear(RGBA{0, 0, 0, 255})
	gridWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 4, -6}, Pitch: -0.45, FOVDeg: 65},
		Sun: Sun3D{Dir: Vec3{-0.45, -0.8, -0.35}, Color: RGBA{255, 247, 237, 255}, Intensity: 1.4, Shadows: 1},
		Env: Environment3D{Sky: RGBA{15, 23, 42, 255}, Horizon: RGBA{30, 41, 59, 255}, Ambient: 0.3, Fog: 0.01, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimBox,
				MeshSize: Vec3{30, 0.5, 30},
				Pos:      Vec3{0, -0.25, 4},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{30, 60, 100, 255}, Emissive: RGBA{8, 145, 178, 255}, Glow: 0.9, Roughness: 0.4, Opacity: 1.0, Pattern: 1},
			},
		},
	}
	g.RenderWorld(gridWorld)
	g.FlushAndSwap()
	gridPixels, glErr := g.ReadPixelsRGBA(16, 8, 64, 48)
	if glErr != 0 {
		t.Fatalf("glGetError after grid floor RenderWorld: %#x", glErr)
	}
	distinctGrid := map[[3]uint8]bool{}
	for i := 0; i < len(gridPixels); i += 4 {
		c := [3]uint8{gridPixels[i], gridPixels[i+1], gridPixels[i+2]}
		if c[0] > 0 || c[1] > 0 || c[2] > 0 {
			distinctGrid[c] = true
		}
	}
	if len(distinctGrid) < 2 {
		t.Fatalf("expected grid floor to produce >=2 distinct lit colors, got %d", len(distinctGrid))
	}
}

func TestDesktopLiveGPUShadowAndBloom(t *testing.T) {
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
		0, winClassAtom, uintptr(unsafe.Pointer(utf16Ptr("EaseDesktopPhase3Verify"))),
		wsOverlapped, 0, 0, 192, 192, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, 128, 128)
	if g == nil {
		t.Fatal("NewGLRenderer returned nil")
	}
	defer g.Close()

	// 1. Directional Shadow Map verification: floor beneath floating box is darker with Shadows=1 vs Shadows=0.
	buildShadowWorld := func(shadows uint8) *World3D {
		return &World3D{
			Cam: Camera3D{Pos: Vec3{0, 6, 6}, Pitch: -0.78, FOVDeg: 65},
			Sun: Sun3D{Dir: Vec3{0, -1, 0.05}, Color: RGBA{255, 255, 255, 255}, Intensity: 2.0, Shadows: shadows},
			Env: Environment3D{Sky: RGBA{30, 35, 45, 255}, Horizon: RGBA{10, 12, 18, 255}, Ambient: 0.15, Fog: 0.0, Bloom: 0.0, Exposure: 1.0, Tonemap: 1},
			Props: []Prop3D{
				{
					MeshKind: WorldPrimBox,
					MeshSize: Vec3{24, 0.5, 24},
					Pos:      Vec3{0, -0.25, 0},
					Scale:    Vec3{1, 1, 1},
					Material: Material3D{Color: RGBA{200, 200, 200, 255}, Roughness: 0.8, Opacity: 1.0},
				},
				{
					MeshKind: WorldPrimBox,
					MeshSize: Vec3{3, 0.5, 3},
					Pos:      Vec3{0, 3.0, 0},
					Scale:    Vec3{1, 1, 1},
					Material: Material3D{Color: RGBA{80, 80, 90, 255}, Roughness: 0.8, Opacity: 1.0},
				},
			},
		}
	}
	avgRegion := func(px []byte) float64 {
		sum := 0.0
		n := 0
		for i := 0; i < len(px); i += 4 {
			sum += float64(px[i]) + float64(px[i+1]) + float64(px[i+2])
			n += 3
		}
		return sum / float64(max(1, n))
	}

	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(buildShadowWorld(0))
	g.FlushAndSwap()
	unshadowed, err0 := g.ReadPixelsRGBA(56, 48, 16, 16)
	if err0 != 0 {
		t.Fatalf("glGetError shadow=none: %#x", err0)
	}

	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(buildShadowWorld(1))
	g.FlushAndSwap()
	shadowed, err1 := g.ReadPixelsRGBA(56, 48, 16, 16)
	if err1 != 0 {
		t.Fatalf("glGetError shadow=soft: %#x", err1)
	}

	lumNoSh := avgRegion(unshadowed)
	lumSh := avgRegion(shadowed)
	if lumSh >= lumNoSh-10 {
		t.Fatalf("expected floor beneath floating box to be darker with shadows=soft: none=%.2f soft=%.2f", lumNoSh, lumSh)
	}

	// 2. HDR Bloom verification: pixels ~4 px outside a bright glowing pillar are brighter with Bloom=0.8 vs Bloom=0.
	buildBloomWorld := func(bloom float64) *World3D {
		return &World3D{
			Cam: Camera3D{Pos: Vec3{0, 0, 8}, FOVDeg: 60},
			Sun: Sun3D{Dir: Vec3{0, -1, 0}, Color: RGBA{0, 0, 0, 255}, Intensity: 0.0, Shadows: 0},
			Env: Environment3D{Sky: RGBA{0, 0, 0, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.0, Fog: 0.0, Bloom: bloom, Exposure: 1.0, Tonemap: 1},
			Props: []Prop3D{
				{
					MeshKind: WorldPrimBox,
					MeshSize: Vec3{1.0, 6.0, 1.0},
					Pos:      Vec3{0, 0, 0},
					Scale:    Vec3{1, 1, 1},
					Material: Material3D{Color: RGBA{56, 189, 248, 255}, Emissive: RGBA{56, 189, 248, 255}, Glow: 2.5, Roughness: 0.3, Opacity: 1.0},
				},
			},
		}
	}

	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(buildBloomWorld(0))
	g.FlushAndSwap()
	row0, bErr0 := g.ReadPixelsRGBA(0, 64, 128, 1)
	if bErr0 != 0 {
		t.Fatalf("glGetError bloom=0: %#x", bErr0)
	}
	// Find right silhouette edge of pillar (first lit pixel going left from x=127)
	edgeX := -1
	for x := 127; x >= 0; x-- {
		if row0[x*4+2] > 100 {
			edgeX = x
			break
		}
	}
	if edgeX < 0 || edgeX+8 >= 128 {
		t.Fatalf("could not locate glowing pillar edge in row0 (edgeX=%d)", edgeX)
	}
	haloNoBloom := float64(row0[(edgeX+4)*4+2])

	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(buildBloomWorld(0.8))
	g.FlushAndSwap()
	row1, bErr1 := g.ReadPixelsRGBA(0, 64, 128, 1)
	if bErr1 != 0 {
		t.Fatalf("glGetError bloom=0.8: %#x", bErr1)
	}
	haloWithBloom := float64(row1[(edgeX+4)*4+2])
	if haloWithBloom <= haloNoBloom+5 {
		t.Fatalf("expected halo ~4px outside glowing pillar to be brighter with bloom=0.8 (edgeX=%d): bloom0=%.1f bloom0.8=%.1f", edgeX, haloNoBloom, haloWithBloom)
	}
	// 4-level bloom pyramid verification: wide halo ~14 px outside the glowing pillar is also lit.
	if edgeX+14 < 128 {
		wideNoBloom := float64(row0[(edgeX+14)*4+2])
		wideWithBloom := float64(row1[(edgeX+14)*4+2])
		if wideWithBloom <= wideNoBloom+2 {
			t.Fatalf("expected 4-level wide bloom halo ~14px outside pillar (edgeX=%d): bloom0=%.1f bloom0.8=%.1f", edgeX, wideNoBloom, wideWithBloom)
		}
	}

	// 3. Additive 3D Fresnel beam verification (Material3D.Blend = 1 renders with zero glGetError and brightens overlapping background).
	beamWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 6}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0, -1, 0}, Color: RGBA{0, 0, 0, 255}, Intensity: 0.0, Shadows: 0},
		Env: Environment3D{Sky: RGBA{0, 0, 0, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.0, Fog: 0.0, Bloom: 0.0, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimBox,
				MeshSize: Vec3{6.0, 6.0, 0.5},
				Pos:      Vec3{0, 0, -2.0},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{40, 20, 60, 255}, Roughness: 0.5, Opacity: 1.0},
			},
			{
				MeshKind: WorldPrimCylinder,
				MeshSize: Vec3{1.5, 5.0, 1.5},
				Pos:      Vec3{0, 0, 0},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{14, 165, 233, 255}, Emissive: RGBA{56, 189, 248, 255}, Glow: 1.8, Opacity: 0.45, Blend: 1},
			},
		},
	}
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(beamWorld)
	g.FlushAndSwap()
	beamPx, beamErr := g.ReadPixelsRGBA(64, 64, 1, 1)
	if beamErr != 0 {
		t.Fatalf("glGetError additive 3D Fresnel beam: %#x", beamErr)
	}
	if beamPx[2] <= 80 {
		t.Fatalf("expected additive cyan Fresnel beam to brighten center pixel blue channel, got %v", beamPx)
	}

	// 4. Torus primitive (WorldPrimTorus = 5) and edge pattern (Pattern = 4) render non-black pixels with zero glGetError.
	torusWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 5}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0, -1, 0.2}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.0, Shadows: 0},
		Env: Environment3D{Sky: RGBA{0, 0, 0, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.05, Fog: 0.0, Bloom: 0.4, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimTorus,
				MeshSize: Vec3{1.8, 0.14, 1.8},
				Pos:      Vec3{0, 0, 0},
				Rot:      Vec3{1.57, 0, 0},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{240, 171, 252, 255}, Emissive: RGBA{217, 70, 239, 255}, Glow: 2.8, Opacity: 1.0},
			},
			{
				MeshKind: WorldPrimBox,
				MeshSize: Vec3{1.2, 1.2, 1.2},
				Pos:      Vec3{0, 0, 0},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{7, 11, 24, 255}, Emissive: RGBA{34, 211, 238, 255}, Glow: 2.4, Pattern: 4, Opacity: 1.0},
			},
		},
	}
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(torusWorld)
	g.FlushAndSwap()
	torusImg, torusErr := g.ReadPixelsRGBA(0, 0, 128, 128)
	if torusErr != 0 {
		t.Fatalf("glGetError torus+edge render: %#x", torusErr)
	}
	var litMag, litCyan int
	for i := 0; i < len(torusImg); i += 4 {
		r, gr, b := torusImg[i], torusImg[i+1], torusImg[i+2]
		if r > 120 && b > 120 && gr < 120 {
			litMag++
		}
		if b > 120 && gr > 120 && r < 100 {
			litCyan++
		}
	}
	if litMag == 0 {
		t.Fatal("expected glowing magenta torus pixels, found none")
	}
	if litCyan == 0 {
		t.Fatal("expected glowing cyan pattern=edge crate border pixels, found none")
	}

	// 5. Bevel (WorldPrimBevel = 6) and Lathe (WorldPrimLathe = 7) primitives render non-black pixels with zero glGetError.
	bevelLatheWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 4}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0, -0.6, -0.8}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.4, Shadows: 0},
		Env: Environment3D{Sky: RGBA{0, 0, 0, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.35, Fog: 0.0, Bloom: 0.2, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind:   WorldPrimBevel,
				MeshSize:   Vec3{1.1, 0.9, 0.8},
				MeshRadius: 0.08,
				Pos:        Vec3{-0.85, 0, 0},
				Scale:      Vec3{1, 1, 1},
				Material:   Material3D{Color: RGBA{230, 120, 40, 255}, Roughness: 0.5, Opacity: 1.0},
			},
			{
				MeshKind:     WorldPrimLathe,
				MeshSegments: 16,
				MeshProfile:  []Vec2{{0, -0.5}, {0.45, -0.5}, {0.35, 0.0}, {0.5, 0.5}, {0, 0.5}},
				Pos:          Vec3{0.85, 0, 0},
				Scale:        Vec3{1, 1, 1},
				Material:     Material3D{Color: RGBA{60, 190, 220, 255}, Roughness: 0.4, Opacity: 1.0},
			},
		},
	}
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(bevelLatheWorld)
	g.FlushAndSwap()
	blImg, blErr := g.ReadPixelsRGBA(0, 0, 128, 128)
	if blErr != 0 {
		t.Fatalf("glGetError bevel+lathe render: %#x", blErr)
	}
	var litBevel, litLathe int
	for i := 0; i < len(blImg); i += 4 {
		r, _, b := blImg[i], blImg[i+1], blImg[i+2]
		if r > 80 && r > b+30 {
			litBevel++
		}
		if b > 80 && b > r+30 {
			litLathe++
		}
	}
	if litBevel == 0 {
		t.Fatal("expected lit bevel pixels, found none")
	}
	if litLathe == 0 {
		t.Fatal("expected lit lathe pixels, found none")
	}

	// 6. Extrude (WorldPrimExtrude = 8) renders non-black pixels with zero glGetError.
	extrudeWorld := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 3.2}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0, -0.5, -0.85}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.4, Shadows: 0},
		Env: Environment3D{Sky: RGBA{0, 0, 0, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.35, Fog: 0.0, Bloom: 0.2, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind:    WorldPrimExtrude,
				MeshSize:    Vec3{1, 1, 0.3},
				MeshProfile: []Vec2{{-0.8, -0.8}, {0.8, -0.8}, {0.8, 0.8}, {-0.8, 0.8}},
				MeshHoles:   [][]Vec2{{{-0.3, -0.3}, {0.3, -0.3}, {0.3, 0.3}, {-0.3, 0.3}}},
				Scale:       Vec3{1, 1, 1},
				Material:    Material3D{Color: RGBA{90, 220, 120, 255}, Roughness: 0.4, Opacity: 1.0},
			},
		},
	}
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(extrudeWorld)
	g.FlushAndSwap()
	exImg, exErr := g.ReadPixelsRGBA(0, 0, 128, 128)
	if exErr != 0 {
		t.Fatalf("glGetError extrude render: %#x", exErr)
	}
	var litExtrude int
	for i := 0; i < len(exImg); i += 4 {
		r, gCol, b := exImg[i], exImg[i+1], exImg[i+2]
		if gCol > 80 && gCol > r+20 && gCol > b+20 {
			litExtrude++
		}
	}
	if litExtrude == 0 {
		t.Fatal("expected lit extrude pixels, found none")
	}

	// 7. PBR normal_map + roughness_map + metalness_map produce spatial lighting variation with zero glGetError.
	const mw, mh = 16, 16
	rPix := make([]byte, mw*mh*4)
	mPix := make([]byte, mw*mh*4)
	nPix := make([]byte, mw*mh*4)
	for y := range mh {
		for x := range mw {
			off := (y*mw + x) * 4
			rv := byte(240)
			mv := byte(10)
			nx := byte(60)
			if x >= mw/2 {
				rv = 30
				mv = 230
				nx = 200
			}
			rPix[off], rPix[off+1], rPix[off+2], rPix[off+3] = rv, rv, rv, 255
			mPix[off], mPix[off+1], mPix[off+2], mPix[off+3] = mv, mv, mv, 255
			nPix[off], nPix[off+1], nPix[off+2], nPix[off+3] = nx, 128, 220, 255
		}
	}
	g.UploadTexture(10, rPix, mw, mh)
	g.UploadTexture(11, mPix, mw, mh)
	g.UploadTexture(12, nPix, mw, mh)
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(&World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 2.4}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0.6, -0.3, -0.75}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.8, Shadows: 0},
		Env: Environment3D{Sky: RGBA{10, 10, 15, 255}, Horizon: RGBA{0, 0, 0, 255}, Ambient: 0.25, Fog: 0.0, Bloom: 0.0, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimBox,
				MeshSize: Vec3{1.8, 1.8, 0.2},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{
					Color:        RGBA{200, 210, 220, 255},
					Opacity:      1.0,
					RoughnessMap: 10,
					MetalnessMap: 11,
					NormalMap:    12,
				},
			},
		},
	})
	g.FlushAndSwap()
	pbrImg, pbrErr := g.ReadPixelsRGBA(0, 0, 128, 128)
	if pbrErr != 0 {
		t.Fatalf("glGetError PBR map render: %#x", pbrErr)
	}
	minLuma, maxLuma := 255, 0
	for y := 48; y < 80; y++ {
		for x := 48; x < 80; x++ {
			off := (y*128 + x) * 4
			luma := int(pbrImg[off])
			if luma < minLuma {
				minLuma = luma
			}
			if luma > maxLuma {
				maxLuma = luma
			}
		}
	}
	if maxLuma-minLuma <= 10 {
		t.Fatalf("expected PBR normal/roughness/metalness variation across center quad, got min=%d max=%d", minLuma, maxLuma)
	}
}

func TestDesktopLiveGPUTextureAndMultiFont(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live GPU texture and multi-font readback test")
	}
	win, err := OpenWindowErr(WindowConfig{Width: 128, Height: 128, Title: "Ease GL TexFont Verify", TargetFPS: 60})
	if err != nil {
		t.Fatalf("OpenWindowErr failed: %v", err)
	}
	defer win.Close()
	g := win.GL()
	if g == nil {
		t.Fatal("expected active OpenGL 3.3 Core renderer")
	}

	// 1. Procedural 2x2 colored texture (all green) applied to a white Prop3D cube
	texRGBA := []byte{
		0, 255, 0, 255, 0, 255, 0, 255,
		0, 255, 0, 255, 0, 255, 0, 255,
	}
	g.UploadTexture(1, texRGBA, 2, 2)
	g.Clear(RGBA{0, 0, 0, 255})
	g.RenderWorld(&World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 4}, FOVDeg: 60},
		Sun: Sun3D{Dir: Vec3{0, -0.2, -1}, Color: RGBA{255, 255, 255, 255}, Intensity: 1.5, Shadows: 0},
		Env: Environment3D{Sky: RGBA{200, 200, 200, 255}, Horizon: RGBA{120, 120, 120, 255}, Ambient: 0.6, Fog: 0, Bloom: 0, Exposure: 1, Tonemap: 1},
		Props: []Prop3D{
			{MeshKind: WorldPrimBox, MeshSize: Vec3{3, 3, 1}, Pos: Vec3{0, 0, 0}, Scale: Vec3{1, 1, 1}, Material: Material3D{Color: RGBA{255, 255, 255, 255}, Roughness: 0.6, Opacity: 1, Texture: 1}},
		},
	})
	g.FlushAndSwap()
	px, glErr := g.ReadPixelsRGBA(64, 64, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after procedural texture render: %#x", glErr)
	}
	if px[1] <= px[0]+30 || px[1] <= px[2]+30 {
		t.Fatalf("expected green-textured cube pixel at center, got %v", px)
	}

	// 1b. Semi-transparent RGBA texture (a=128) rendered as a Sprite over black
	semiRGBA := []byte{
		255, 0, 0, 128, 255, 0, 0, 128,
		255, 0, 0, 128, 255, 0, 0, 128,
	}
	g.UploadTexture(2, semiRGBA, 2, 2)
	g.Clear(RGBA{0, 0, 0, 255})
	g.SetSprites([]SpriteQuad{{X: 32, Y: 32, Width: 64, Height: 64, Texture: 2, Frame: 1, Frames: 1, Alpha: 1.0}})
	g.FlushAndSwap()
	spx, sErr := g.ReadPixelsRGBA(64, 64, 1, 1)
	if sErr != 0 {
		t.Fatalf("glGetError after semi-transparent sprite render: %#x", sErr)
	}
	if spx[0] < 90 || spx[0] > 170 || spx[1] > 10 || spx[2] > 10 {
		t.Fatalf("expected ~50%% blended red sprite pixel (90..170, <=10, <=10), got %v", spx)
	}

	// 2. Multi-font labels: mono, sans, serif
	for _, fam := range []uint8{FontMono, FontSans, FontSerif} {
		g.Clear(RGBA{0, 0, 0, 255})
		g.SetFontVertsFor(fam, AppendFontLabel(nil, g.FontUVsFor(fam), 10, 20, 28, "Ag", RGBA{255, 255, 255, 255}))
		g.FlushAndSwap()
		buf, fErr := g.ReadPixelsRGBA(10, 128-64, 64, 48)
		if fErr != 0 {
			t.Fatalf("glGetError for font family %d: %#x", fam, fErr)
		}
		lit := 0
		for i := 0; i < len(buf); i += 4 {
			if buf[i] > 180 {
				lit++
			}
		}
		if lit == 0 {
			t.Fatalf("expected non-empty rendered pixels for font family %d", fam)
		}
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

func TestDesktopLiveSpriteFrameSlicing(t *testing.T) {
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseSpriteVerify"))),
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

	// 2-frame horizontal texture (2x1): frame 1 = red, frame 2 = green.
	texRGBA := []byte{
		255, 0, 0, 255,
		0, 255, 0, 255,
	}
	g.UploadTexture(1, texRGBA, 2, 1)
	g.Clear(RGBA{0, 0, 0, 255})
	g.SetSprites([]SpriteQuad{
		{X: 8, Y: 8, Width: 48, Height: 48, Texture: 1, Frame: 2, Frames: 2, Alpha: 1.0},
	})
	g.FlushAndSwap()

	// Sample at exact center of frame 2 (x=32, y=32 -> u=0.75, glY=32) — strictly green (0,255,0,255).
	px, glErr := g.ReadPixelsRGBA(32, 64-32, 1, 1)
	if glErr != 0 {
		t.Fatalf("glGetError after Sprite render: %#x", glErr)
	}
	if px[1] < 240 || px[0] > 10 || px[2] > 10 {
		t.Fatalf("expected green frame-2 sprite pixel at (32,32), got %v", px)
	}
}

func TestDesktopLiveGPUProceduralIBL(t *testing.T) {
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseIBLVerify"))),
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

	renderMetalSphere := func(sky RGBA) []byte {
		g.Clear(RGBA{0, 0, 0, 255})
		g.RenderWorld(&World3D{
			Cam: Camera3D{Pos: Vec3{0, 0, 2.2}, FOVDeg: 60},
			Sun: Sun3D{Dir: Vec3{0, -1, 0}, Color: RGBA{255, 255, 255, 255}, Intensity: 0, Shadows: 0},
			Env: Environment3D{Sky: sky, Horizon: RGBA{20, 20, 20, 255}, Ambient: 0.35, Fog: 0, Bloom: 0, Exposure: 1.0, Tonemap: 1},
			Props: []Prop3D{
				{
					MeshKind: WorldPrimSphere,
					MeshSize: Vec3{1.0, 1.0, 1.0},
					Scale:    Vec3{1, 1, 1},
					Material: Material3D{Color: RGBA{255, 255, 255, 255}, Metalness: 0.9, Roughness: 0.1, Opacity: 1},
				},
			},
		})
		g.FlushAndSwap()
		px, glErr := g.ReadPixelsRGBA(32, 46, 1, 1) // upper hemisphere reflecting sky
		if glErr != 0 {
			t.Fatalf("glGetError after IBL render: %#x", glErr)
		}
		return px
	}

	bluePx := renderMetalSphere(RGBA{30, 150, 255, 255})
	if bluePx[2] <= bluePx[0]+40 || bluePx[2] <= 90 {
		t.Fatalf("expected metallic sphere upper hemisphere to reflect blue sky, got %v", bluePx)
	}

	redPx := renderMetalSphere(RGBA{255, 40, 30, 255})
	if redPx[0] <= redPx[2]+40 || redPx[0] <= 90 {
		t.Fatalf("expected metallic sphere upper hemisphere to reflect red sky, got %v", redPx)
	}
}

func TestWindowsGLContract(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live Windows OpenGL 3.3 Core contract test")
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseContractVerify"))),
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

	runGLRendererContract(t, g, 64)
}
