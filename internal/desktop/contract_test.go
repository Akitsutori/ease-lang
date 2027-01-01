package desktop

import (
	"math"
	"testing"
)

type fakePreviewRenderer struct {
	uploaded  map[uint32]int
	clears    int
	renders   int
	lastWorld *World3D
	tileSize  int
}

func (f *fakePreviewRenderer) UploadTexture(handle uint32, rgba []byte, width, height int) {
	if f.uploaded == nil {
		f.uploaded = make(map[uint32]int)
	}
	f.uploaded[handle] = len(rgba) + width*0 + height*0
}

func (f *fakePreviewRenderer) Clear(_ RGBA) { f.clears++ }

func (f *fakePreviewRenderer) RenderWorld(w *World3D) {
	f.renders++
	cp := *w
	f.lastWorld = &cp
}

func (f *fakePreviewRenderer) ReadPixelsRGBA(_, _, w, h int) ([]byte, uint32) {
	buf := make([]byte, w*h*4)
	r := byte(40 + f.renders*40)
	for i := 0; i < len(buf); i += 4 {
		buf[i] = r
		buf[i+1] = 120
		buf[i+2] = 180
		buf[i+3] = 255
	}
	return buf, 0
}

func TestPreviewCommonBoundsAndSheetComposition(t *testing.T) {
	props := []Prop3D{
		{
			MeshKind: WorldPrimBox,
			MeshSize: Vec3{X: 1.0, Y: 2.0, Z: 0.5},
			Pos:      Vec3{X: 0, Y: 1.0, Z: 0},
			Scale:    Vec3{X: 1, Y: 1, Z: 1},
		},
	}
	bMin, bMax := computeWorldBounds(props)
	if math.Abs(bMin.Y-0.0) > 1e-6 || math.Abs(bMax.Y-2.0) > 1e-6 {
		t.Fatalf("unexpected Y bounds: min=%v max=%v", bMin, bMax)
	}

	fake := &fakePreviewRenderer{tileSize: 128}
	tex := map[uint32]PreviewTexture{
		1: {Width: 2, Height: 2, RGBA: make([]byte, 16)},
	}
	world := &World3D{Props: props}
	sheet, err := renderPreviewSheetWithRenderer(fake, world, tex, 128, 1)
	if err != nil {
		t.Fatalf("renderPreviewSheetWithRenderer failed: %v", err)
	}
	if sheet.Bounds().Dx() != 256 || sheet.Bounds().Dy() != 256 {
		t.Fatalf("expected 256x256 sheet, got %v", sheet.Bounds())
	}
	if fake.clears != 4 || fake.renders != 4 {
		t.Fatalf("expected 4 clear/render passes, got clears=%d renders=%d", fake.clears, fake.renders)
	}
	if fake.uploaded[1] != 16 {
		t.Fatalf("expected texture handle 1 uploaded with 16 bytes, got %d", fake.uploaded[1])
	}
	// Each quadrant should have distinct red intensity from the fake renderer.
	q0 := sheet.NRGBAAt(20, 20).R
	q1 := sheet.NRGBAAt(148, 20).R
	q2 := sheet.NRGBAAt(20, 148).R
	q3 := sheet.NRGBAAt(148, 148).R
	if q0 == q1 || q1 == q2 || q2 == q3 {
		t.Fatalf("expected 4 distinct quadrant renders, got R=(%d,%d,%d,%d)", q0, q1, q2, q3)
	}
}

// runGLRendererContract verifies the shared behavioral contract for any live GL renderer backend
// (Windows WGL, Linux GLX/EGL, etc.).
func runGLRendererContract(t *testing.T, r previewRenderer, tileSize int) {
	t.Helper()
	// 1. Clear & readback exact color
	r.Clear(RGBA{12, 24, 36, 255})
	px, glErr := r.ReadPixelsRGBA(tileSize/2, tileSize/2, 1, 1)
	if glErr != 0 || len(px) < 4 {
		t.Fatalf("contract Clear/ReadPixelsRGBA failed: err=%#x len=%d", glErr, len(px))
	}
	if px[0] != 12 || px[1] != 24 || px[2] != 36 {
		t.Fatalf("contract Clear mismatch: got (%d,%d,%d), want (12,24,36)", px[0], px[1], px[2])
	}

	// 2. UploadTexture + RenderWorld produces a pixel different from background
	texRGBA := []byte{
		220, 40, 40, 255, 220, 40, 40, 255,
		220, 40, 40, 255, 220, 40, 40, 255,
	}
	r.UploadTexture(9001, texRGBA, 2, 2)
	w := &World3D{
		Cam: Camera3D{Pos: Vec3{0, 0, 2.5}, FOVDeg: 50},
		Sun: Sun3D{Dir: vecNorm(Vec3{-0.3, -0.5, -0.8}), Color: RGBA{255, 255, 255, 255}, Intensity: 1.5},
		Env: Environment3D{Sky: RGBA{20, 25, 35, 255}, Horizon: RGBA{20, 25, 35, 255}, Ambient: 0.5, Exposure: 1.0, Tonemap: 1},
		Props: []Prop3D{
			{
				MeshKind: WorldPrimBox,
				MeshSize: Vec3{1, 1, 1},
				Scale:    Vec3{1, 1, 1},
				Material: Material3D{Color: RGBA{255, 255, 255, 255}, Roughness: 0.7, Opacity: 1.0, Texture: 9001},
			},
		},
	}
	r.Clear(RGBA{0, 0, 0, 255})
	r.RenderWorld(w)
	center, cErr := r.ReadPixelsRGBA(tileSize/2, tileSize/2, 1, 1)
	if cErr != 0 || len(center) < 4 {
		t.Fatalf("contract RenderWorld ReadPixelsRGBA failed: err=%#x", cErr)
	}
	if center[0] <= center[1] || center[0] <= center[2] || center[0] < 80 {
		t.Fatalf("contract textured RenderWorld expected reddish center pixel, got (%d,%d,%d)", center[0], center[1], center[2])
	}
}
