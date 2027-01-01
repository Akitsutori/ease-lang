//go:build windows

package desktop

import (
	"errors"
	"image"
	"image/color"
	"math"
	"unsafe"
)

func rotateEulerZXY(p Vec3, r Vec3) Vec3 {
	cx, sx := math.Cos(r.X), math.Sin(r.X)
	cy, sy := math.Cos(r.Y), math.Sin(r.Y)
	cz, sz := math.Cos(r.Z), math.Sin(r.Z)
	ax := p.X*cz - p.Y*sz
	ay := p.X*sz + p.Y*cz
	az := p.Z
	bx := ax
	by := ay*cx - az*sx
	bz := ay*sx + az*cx
	return Vec3{
		X: bx*cy + bz*sy,
		Y: by,
		Z: -bx*sy + bz*cy,
	}
}

func propLocalBounds(prop Prop3D) (Vec3, Vec3) {
	switch prop.MeshKind {
	case WorldPrimBox, WorldPrimBevel:
		hx, hy, hz := prop.MeshSize.X*0.5, prop.MeshSize.Y*0.5, prop.MeshSize.Z*0.5
		return Vec3{-hx, -hy, -hz}, Vec3{hx, hy, hz}
	case WorldPrimSphere:
		r := prop.MeshSize.X
		return Vec3{-r, -r, -r}, Vec3{r, r, r}
	case WorldPrimCylinder, WorldPrimCapsule:
		r := prop.MeshSize.X
		hy := prop.MeshSize.Y * 0.5
		return Vec3{-r, -hy, -r}, Vec3{r, hy, r}
	case WorldPrimTorus:
		maj, minR := prop.MeshSize.X, prop.MeshSize.Y
		return Vec3{-maj - minR, -minR, -maj - minR}, Vec3{maj + minR, minR, maj + minR}
	case WorldPrimLathe:
		md := BuildLatheMeshData(prop.MeshProfile, prop.MeshSegments)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	case WorldPrimExtrude:
		md := BuildExtrudeMeshDataWithUV(prop.MeshProfile, prop.MeshHoles, prop.MeshSize.Z, prop.MeshUVMode == 1)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	case WorldPrimSweep:
		md := BuildSweepMeshData(prop.MeshProfile, prop.MeshSegments)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	default:
		return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
	}
}

func computeWorldBounds(props []Prop3D) (Vec3, Vec3) {
	if len(props) == 0 {
		return Vec3{-0.5, 0, -0.5}, Vec3{0.5, 1.0, 0.5}
	}
	wMin := Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	wMax := Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, prop := range props {
		lMin, lMax := propLocalBounds(prop)
		xs := [2]float64{lMin.X, lMax.X}
		ys := [2]float64{lMin.Y, lMax.Y}
		zs := [2]float64{lMin.Z, lMax.Z}
		for _, lx := range xs {
			for _, ly := range ys {
				for _, lz := range zs {
					scaled := Vec3{lx * prop.Scale.X, ly * prop.Scale.Y, lz * prop.Scale.Z}
					wp := rotateEulerZXY(scaled, prop.Rot)
					wp.X += prop.Pos.X
					wp.Y += prop.Pos.Y
					wp.Z += prop.Pos.Z
					if wp.X < wMin.X {
						wMin.X = wp.X
					}
					if wp.Y < wMin.Y {
						wMin.Y = wp.Y
					}
					if wp.Z < wMin.Z {
						wMin.Z = wp.Z
					}
					if wp.X > wMax.X {
						wMax.X = wp.X
					}
					if wp.Y > wMax.Y {
						wMax.Y = wp.Y
					}
					if wp.Z > wMax.Z {
						wMax.Z = wp.Z
					}
				}
			}
		}
	}
	return wMin, wMax
}

// RenderWorldPreviewSheet renders a 2x2 studio contact sheet (Front, Right, Back, 3/4 Iso)
// offscreen using a hidden Win32 OpenGL window. Must be called on the main OS thread.
func RenderWorldPreviewSheet(world *World3D, textures map[uint32]PreviewTexture, tileSize int) (*image.NRGBA, error) {
	if world == nil || len(world.Props) == 0 {
		return nil, errors.New("no 3D props captured in World3D")
	}
	if tileSize < 128 {
		tileSize = 128
	} else if tileSize > 1024 {
		tileSize = 1024
	}
	if err := ensureWinClass(); err != nil {
		return nil, err
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		winClassAtom,
		uintptr(unsafe.Pointer(utf16Ptr("EasePreviewOffscreen"))),
		wsOverlapped,
		0, 0, uintptr(tileSize+32), uintptr(tileSize+48),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil, errors.New("CreateWindowExW failed for offscreen OpenGL context")
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	g := NewGLRenderer(hwnd, tileSize, tileSize)
	if g == nil {
		return nil, errors.New("NewGLRenderer failed for offscreen preview")
	}
	defer g.Close()

	for id, tex := range textures {
		if tex.Width > 0 && tex.Height > 0 && len(tex.RGBA) >= tex.Width*tex.Height*4 {
			g.UploadTexture(id, tex.RGBA, tex.Width, tex.Height)
		}
	}

	bMin, bMax := computeWorldBounds(world.Props)
	center := Vec3{
		X: (bMin.X + bMax.X) * 0.5,
		Y: (bMin.Y + bMax.Y) * 0.5,
		Z: (bMin.Z + bMax.Z) * 0.5,
	}
	dx, dy, dz := bMax.X-bMin.X, bMax.Y-bMin.Y, bMax.Z-bMin.Z
	radius := math.Max(0.05, 0.5*math.Sqrt(dx*dx+dy*dy+dz*dz))
	fovDeg := 45.0
	dist := math.Max(0.3, (radius/math.Sin((fovDeg*math.Pi/180.0)*0.5))*1.28)

	type viewAngle struct {
		yaw   float64
		pitch float64
		qx    int
		qy    int
	}
	views := []viewAngle{
		{yaw: 0.0, pitch: -0.18, qx: 0, qy: 0},            // Front
		{yaw: math.Pi * 0.5, pitch: -0.15, qx: 1, qy: 0},  // Right side
		{yaw: math.Pi, pitch: -0.18, qx: 0, qy: 1},        // Back
		{yaw: math.Pi * 0.25, pitch: -0.32, qx: 1, qy: 1}, // 3/4 Iso
	}

	sheet := image.NewNRGBA(image.Rect(0, 0, tileSize*2, tileSize*2))
	studioEnv := Environment3D{
		Sky:      RGBA{218, 226, 236, 255},
		Horizon:  RGBA{188, 198, 212, 255},
		Ambient:  0.44,
		Fog:      0.0,
		Bloom:    0.0,
		Exposure: 1.0,
		Tonemap:  1,
	}
	studioSun := Sun3D{
		Dir:       vecNorm(Vec3{-0.45, -0.75, -0.45}),
		Color:     RGBA{255, 250, 242, 255},
		Intensity: 1.55,
		Shadows:   1,
	}

	for _, v := range views {
		cp := math.Cos(v.pitch)
		camPos := Vec3{
			X: center.X + dist*math.Sin(v.yaw)*cp,
			Y: center.Y - dist*math.Sin(v.pitch),
			Z: center.Z + dist*math.Cos(v.yaw)*cp,
		}
		viewWorld := *world
		viewWorld.Env = studioEnv
		viewWorld.Sun = studioSun
		viewWorld.Cam = Camera3D{
			Pos:    camPos,
			Yaw:    v.yaw,
			Pitch:  v.pitch,
			Roll:   0,
			FOVDeg: fovDeg,
		}
		g.Clear(RGBA{200, 208, 218, 255})
		g.RenderWorld(&viewWorld)
		pix, glErr := g.ReadPixelsRGBA(0, 0, tileSize, tileSize)
		if glErr != 0 || len(pix) < tileSize*tileSize*4 {
			return nil, errors.New("ReadPixelsRGBA failed during preview render")
		}
		ox, oy := v.qx*tileSize, v.qy*tileSize
		for y := 0; y < tileSize; y++ {
			srcRow := (tileSize - 1 - y) * tileSize * 4
			for x := 0; x < tileSize; x++ {
				si := srcRow + x*4
				sheet.SetNRGBA(ox+x, oy+y, color.NRGBA{
					R: pix[si],
					G: pix[si+1],
					B: pix[si+2],
					A: 255,
				})
			}
		}
	}

	divider := color.NRGBA{R: 52, G: 60, B: 72, A: 255}
	for i := 0; i < tileSize*2; i++ {
		sheet.SetNRGBA(tileSize, i, divider)
		sheet.SetNRGBA(tileSize-1, i, divider)
		sheet.SetNRGBA(i, tileSize, divider)
		sheet.SetNRGBA(i, tileSize-1, divider)
	}
	return sheet, nil
}
