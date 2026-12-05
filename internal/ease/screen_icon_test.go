package ease

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowIcons(t *testing.T) {
	icons, err := loadWindowIcons()
	if err != nil {
		t.Fatalf("loadWindowIcons error: %v", err)
	}
	wantSizes := []int{128, 48, 32, 16}
	if len(icons) != len(wantSizes) {
		t.Fatalf("expected %d icons, got %d", len(wantSizes), len(icons))
	}
	for i, want := range wantSizes {
		b := icons[i].Bounds()
		if b.Dx() != want || b.Dy() != want {
			t.Fatalf("icon[%d]: expected %dx%d, got %dx%d", i, want, want, b.Dx(), b.Dy())
		}
	}

	img128 := icons[0]
	nrgbaAt := func(x, y int) color.NRGBA {
		return color.NRGBAModel.Convert(img128.At(x, y)).(color.NRGBA)
	}

	// Outer corner (0,0) should be transparent because of rx=28.
	if c := nrgbaAt(0, 0); c.A != 0 {
		t.Fatalf("expected transparent corner at (0,0), got %+v", c)
	}

	// Background pixel should be #0A192F.
	if c := nrgbaAt(16, 64); c.R != 0x0A || c.G != 0x19 || c.B != 0x2F || c.A != 0xFF {
		t.Fatalf("expected #0A192F background at (16,64), got %+v", c)
	}

	// Top bar pixel should be #38BDF8.
	if c := nrgbaAt(50, 38); c.R != 0x38 || c.G != 0xBD || c.B != 0xF8 || c.A != 0xFF {
		t.Fatalf("expected #38BDF8 top bar at (50,38), got %+v", c)
	}

	// Middle bar pixel should be #34D399.
	if c := nrgbaAt(50, 64); c.R != 0x34 || c.G != 0xD3 || c.B != 0x99 || c.A != 0xFF {
		t.Fatalf("expected #34D399 middle bar at (50,64), got %+v", c)
	}

	asset128, err := os.ReadFile(filepath.Join("assets", "logo_128.png"))
	if err != nil {
		t.Fatalf("read assets/logo_128.png: %v", err)
	}
	vscodeIcon, err := os.ReadFile(filepath.Join("..", "..", "editors", "vscode", "images", "icon.png"))
	if err != nil {
		t.Fatalf("read editors/vscode/images/icon.png: %v", err)
	}
	if !bytes.Equal(asset128, vscodeIcon) {
		t.Fatalf("editors/vscode/images/icon.png (%d bytes) is not byte-identical to internal/ease/assets/logo_128.png (%d bytes)", len(vscodeIcon), len(asset128))
	}
}
