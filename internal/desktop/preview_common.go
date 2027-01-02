package desktop

import (
	"errors"
	"image"
	"image/color"
	"math"
)

// previewRenderer is the minimal rendering contract needed to produce a 2x2 studio preview sheet.
type previewRenderer interface {
	UploadTexture(handle uint32, rgba []byte, width, height int)
	Clear(c RGBA)
	RenderWorld(w *World3D)
	ReadPixelsRGBA(x, y, w, h int) ([]byte, uint32)
}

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

// PreviewOptions configures headless studio preview rendering (2x2 contact sheet or targeted close-up).
type PreviewOptions struct {
	TileSize  int
	Zoom      float64
	Cull      bool   // enable backface culling for glTF 2.0 parity
	Single    bool   // render a single view instead of a 2x2 contact sheet
	HasYaw    bool
	YawDeg    float64
	HasPitch  bool
	PitchDeg  float64
	HasDist   bool
	Dist      float64
	HasTarget bool
	Target    Vec3
}

func propLocalBounds(prop Prop3D) (Vec3, Vec3) {
	if prop.CustomMesh != nil {
		return Vec3{float64(prop.CustomMesh.MinPos[0]), float64(prop.CustomMesh.MinPos[1]), float64(prop.CustomMesh.MinPos[2])},
			Vec3{float64(prop.CustomMesh.MaxPos[0]), float64(prop.CustomMesh.MaxPos[1]), float64(prop.CustomMesh.MaxPos[2])}
	}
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
	case WorldPrimSweepProfile:
		md := BuildSweepProfileMeshData(prop.MeshProfile, prop.MeshHoles)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	case WorldPrimLoft:
		md := ApplyMeshDeform(BuildLoftMeshData(prop.MeshHoles, prop.MeshProfile), prop.MeshDeform)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	case WorldPrimPatch:
		md := ApplyMeshDeform(BuildPatchMeshData(prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSegments, prop.MeshProfile), prop.MeshDeform)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	case WorldPrimSurface:
		md := ApplyMeshDeform(BuildSurfaceMeshData(prop.MeshHoles), prop.MeshDeform)
		return Vec3{float64(md.MinPos[0]), float64(md.MinPos[1]), float64(md.MinPos[2])},
			Vec3{float64(md.MaxPos[0]), float64(md.MaxPos[1]), float64(md.MaxPos[2])}
	default:
		return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
	}
}

func expandPropWorldBounds(prop Prop3D, wMin, wMax *Vec3) {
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
				wMin.X = math.Min(wMin.X, wp.X)
				wMin.Y = math.Min(wMin.Y, wp.Y)
				wMin.Z = math.Min(wMin.Z, wp.Z)
				wMax.X = math.Max(wMax.X, wp.X)
				wMax.Y = math.Max(wMax.Y, wp.Y)
				wMax.Z = math.Max(wMax.Z, wp.Z)
			}
		}
	}
}

func computeWorldBounds(props []Prop3D) (Vec3, Vec3) {
	if len(props) == 0 {
		return Vec3{-0.5, 0, -0.5}, Vec3{0.5, 1.0, 0.5}
	}
	wMin := Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	wMax := Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, prop := range props {
		expandPropWorldBounds(prop, &wMin, &wMax)
	}
	return wMin, wMax
}

func clampPreviewTileSize(tileSize int) int {
	if tileSize < 128 {
		return 128
	}
	if tileSize > 1024 {
		return 1024
	}
	return tileSize
}

func renderPreviewSheetWithRenderer(r previewRenderer, world *World3D, textures map[uint32]PreviewTexture, tileSize int, zoom float64) (*image.NRGBA, error) {
	return renderPreviewWithRenderer(r, world, textures, PreviewOptions{TileSize: tileSize, Zoom: zoom})
}

func renderPreviewWithRenderer(r previewRenderer, world *World3D, textures map[uint32]PreviewTexture, opts PreviewOptions) (*image.NRGBA, error) {
	if r == nil {
		return nil, errors.New("preview renderer is nil")
	}
	if world == nil || len(world.Props) == 0 {
		return nil, errors.New("no 3D props captured in World3D")
	}
	tileSize := clampPreviewTileSize(opts.TileSize)

	for id, tex := range textures {
		if tex.Width > 0 && tex.Height > 0 && len(tex.RGBA) >= tex.Width*tex.Height*4 {
			r.UploadTexture(id, tex.RGBA, tex.Width, tex.Height)
		}
	}

	bMin, bMax := computeWorldBounds(world.Props)
	center := Vec3{
		X: (bMin.X + bMax.X) * 0.5,
		Y: (bMin.Y + bMax.Y) * 0.5,
		Z: (bMin.Z + bMax.Z) * 0.5,
	}
	if opts.HasTarget {
		center = opts.Target
	}
	dx, dy, dz := bMax.X-bMin.X, bMax.Y-bMin.Y, bMax.Z-bMin.Z
	radius := math.Max(0.05, 0.5*math.Sqrt(dx*dx+dy*dy+dz*dz))
	fovDeg := 45.0
	dist := math.Max(0.3, (radius/math.Sin((fovDeg*math.Pi/180.0)*0.5))*1.28)
	if opts.HasDist && opts.Dist > 0 {
		dist = opts.Dist
	} else if opts.Zoom > 0 {
		dist /= opts.Zoom
	}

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

	renderOne := func(yaw, pitch float64) ([]byte, error) {
		cp := math.Cos(pitch)
		camPos := Vec3{
			X: center.X + dist*math.Sin(yaw)*cp,
			Y: center.Y - dist*math.Sin(pitch),
			Z: center.Z + dist*math.Cos(yaw)*cp,
		}
		viewWorld := *world
		viewWorld.Env = studioEnv
		viewWorld.Sun = studioSun
		viewWorld.CullBackfaces = opts.Cull || world.CullBackfaces
		viewWorld.Cam = Camera3D{
			Pos:    camPos,
			Yaw:    yaw,
			Pitch:  pitch,
			Roll:   0,
			FOVDeg: fovDeg,
		}
		r.Clear(RGBA{200, 208, 218, 255})
		r.RenderWorld(&viewWorld)
		pix, glErr := r.ReadPixelsRGBA(0, 0, tileSize, tileSize)
		if glErr != 0 || len(pix) < tileSize*tileSize*4 {
			return nil, errors.New("ReadPixelsRGBA failed during preview render")
		}
		return pix, nil
	}

	useSingle := opts.Single || opts.HasYaw || opts.HasPitch || opts.HasDist || opts.HasTarget
	if useSingle {
		yaw := math.Pi * 0.20
		if opts.HasYaw {
			yaw = opts.YawDeg * math.Pi / 180.0
		}
		pitch := -0.22
		if opts.HasPitch {
			pitch = opts.PitchDeg * math.Pi / 180.0
		}
		pix, err := renderOne(yaw, pitch)
		if err != nil {
			return nil, err
		}
		img := image.NewNRGBA(image.Rect(0, 0, tileSize, tileSize))
		blitTileFlippedY(img, 0, 0, tileSize, pix)
		return img, nil
	}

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
	for _, v := range views {
		pix, err := renderOne(v.yaw, v.pitch)
		if err != nil {
			return nil, err
		}
		blitTileFlippedY(sheet, v.qx*tileSize, v.qy*tileSize, tileSize, pix)
	}
	drawPreviewDividers(sheet, tileSize)
	return sheet, nil
}

func blitTileFlippedY(sheet *image.NRGBA, ox, oy, tileSize int, pix []byte) {
	for y := range tileSize {
		srcRow := (tileSize - 1 - y) * tileSize * 4
		for x := range tileSize {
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

func drawPreviewDividers(sheet *image.NRGBA, tileSize int) {
	divider := color.NRGBA{R: 52, G: 60, B: 72, A: 255}
	for i := 0; i < tileSize*2; i++ {
		sheet.SetNRGBA(tileSize, i, divider)
		sheet.SetNRGBA(tileSize-1, i, divider)
		sheet.SetNRGBA(i, tileSize, divider)
		sheet.SetNRGBA(i, tileSize-1, divider)
	}
}
