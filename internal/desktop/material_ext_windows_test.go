//go:build windows

package desktop

import (
	"math"
	"os"
	"testing"
)

func TestDesktopLiveGPUParallaxAndAlphaModes(t *testing.T) {
	if os.Getenv("EASE_TEST_GL") != "1" {
		t.Skip("set EASE_TEST_GL=1 to run live GPU material readback test")
	}
	const size = 256
	win, err := OpenWindowErr(WindowConfig{Width: size, Height: size, Title: "Ease GL Material Verify", TargetFPS: 60})
	if err != nil {
		t.Fatalf("OpenWindowErr failed: %v", err)
	}
	defer win.Close()
	g := win.GL()

	const tw = 64
	stripe := make([]byte, tw*tw*4)
	black := make([]byte, tw*tw*4)
	faint := make([]byte, tw*tw*4)
	for i := range tw * tw {
		v := byte(0)
		if x := i % tw; x >= 30 && x < 34 {
			v = 255
		}
		copy(stripe[i*4:], []byte{v, v, v, 255})
		copy(black[i*4:], []byte{0, 0, 0, 255})
		copy(faint[i*4:], []byte{255, 255, 255, 64})
	}
	g.UploadTexture(1, stripe, tw, tw)
	g.UploadTexture(2, black, tw, tw)
	g.UploadTexture(3, faint, tw, tw)

	render := func(yaw float64, props ...Prop3D) []byte {
		g.Clear(RGBA{0, 0, 0, 255})
		g.RenderWorld(&World3D{
			Cam:   Camera3D{Pos: Vec3{2 * math.Sin(yaw), 0, 2 * math.Cos(yaw)}, Yaw: yaw, FOVDeg: 45},
			Sun:   Sun3D{Dir: Vec3{0, 0, -1}, Color: RGBA{255, 255, 255, 255}, Intensity: 1},
			Env:   Environment3D{Exposure: 1},
			Props: props,
		})
		pix, glErr := g.ReadPixelsRGBA(0, 0, size, size)
		if glErr != 0 {
			t.Fatalf("glGetError: %#x", glErr)
		}
		return pix
	}
	box := func(z float64, m Material3D) Prop3D {
		return Prop3D{MeshKind: WorldPrimBox, MeshSize: Vec3{1, 1, 0.01}, Pos: Vec3{0, 0, z}, Scale: Vec3{1, 1, 1}, Material: m}
	}
	white := Material3D{Color: RGBA{255, 255, 255, 255}, Roughness: 1, Opacity: 1}

	// A floor 0.1 m below the surface, seen from the right, appears displaced toward the camera.
	centroid := func(pix []byte) float64 {
		sum, weight := 0.0, 0.0
		for x := range size {
			if v := float64(pix[(size/2*size+x)*4]); v > 60 {
				sum, weight = sum+v*float64(x), weight+v
			}
		}
		if weight == 0 {
			t.Fatal("stripe not visible")
		}
		return sum / weight
	}
	flat := white
	flat.Texture = 1
	deep := flat
	deep.HeightMap, deep.ParallaxDepth = 2, 0.1
	for _, side := range []float64{1, -1} {
		yaw := side * math.Pi / 4
		shift := (centroid(render(yaw, box(0, deep))) - centroid(render(yaw, box(0, flat)))) * side
		// 0.1 m * tan(45) foreshortened by cos(45) at 2 m and 45 degrees FOV is about 11 px.
		if shift < 7 || shift > 16 {
			t.Fatalf("parallax shift toward the camera = %.1f px at yaw %.2f, want ~11", shift, yaw)
		}
	}

	// The normal map's alpha scales the detail maps: 0 switches them off.
	tilted, weightless := make([]byte, tw*tw*4), make([]byte, tw*tw*4)
	for i := range tw * tw {
		copy(tilted[i*4:], []byte{230, 128, 180, 255})
		copy(weightless[i*4:], []byte{128, 128, 255, 0})
	}
	g.UploadTexture(4, tilted, tw, tw)
	g.UploadTexture(5, weightless, tw, tw)
	lit := func(normal, detail uint32) int {
		m := white
		m.NormalMap, m.DetailNormalMap, m.DetailScale = normal, detail, 1
		return int(render(0, box(0, m))[(size/2*size+size/2)*4])
	}
	if plain, full, off := lit(0, 0), lit(0, 4), lit(5, 4); full >= plain-10 || off != plain {
		t.Fatalf("detail weight: plain=%d detail=%d weightless=%d", plain, full, off)
	}

	// Blend mixes by texture alpha; auto cuts the same texel away; opaque ignores it.
	center := func(mode uint8) int {
		back := white
		back.Color = RGBA{0, 0, 0, 255}
		front := white
		front.Texture, front.AlphaMode = 3, mode
		pix := render(0, box(0, back), box(0.1, front))
		return int(pix[(size/2*size+size/2)*4])
	}
	auto, mask, blend, opaque := center(AlphaAuto), center(AlphaMask), center(AlphaBlend), center(AlphaOpaque)
	if blend <= auto+20 || blend >= opaque-20 || mask != auto {
		t.Fatalf("alpha modes: auto=%d mask=%d blend=%d opaque=%d", auto, mask, blend, opaque)
	}
}
