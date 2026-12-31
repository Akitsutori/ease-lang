package desktop

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Font family indices matching std/screen.ease FontFamily.
const (
	FontMono  uint8 = 0
	FontSans  uint8 = 1
	FontSerif uint8 = 2
)

const (
	glBlitVS = "#version 330 core\n" +
		"out vec2 vUV;\n" +
		"void main() {\n" +
		"  vec2 pos = vec2((gl_VertexID == 1) ? 3.0 : -1.0, (gl_VertexID == 2) ? 3.0 : -1.0);\n" +
		"  vUV = pos * 0.5 + 0.5;\n" +
		"  gl_Position = vec4(pos, 0.0, 1.0);\n" +
		"}\n\x00"

	glBlitFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"uniform sampler2D uTex;\n" +
		"out vec4 outColor;\n" +
		"void main() {\n" +
		"  outColor = texture(uTex, vec2(vUV.x, 1.0 - vUV.y));\n" +
		"}\n\x00"

	glOverlay2DVS = "#version 330 core\n" +
		"layout(location=0) in vec2 aPos;\n" +
		"layout(location=1) in vec4 aCol;\n" +
		"uniform vec2 uViewport;\n" +
		"out vec4 vCol;\n" +
		"void main() {\n" +
		"  float nx = (aPos.x / uViewport.x) * 2.0 - 1.0;\n" +
		"  float ny = 1.0 - (aPos.y / uViewport.y) * 2.0;\n" +
		"  gl_Position = vec4(nx, ny, 0.0, 1.0);\n" +
		"  vCol = aCol;\n" +
		"}\n\x00"

	glOverlay2DFS = "#version 330 core\n" +
		"in vec4 vCol;\n" +
		"out vec4 outColor;\n" +
		"void main() {\n" +
		"  outColor = vCol;\n" +
		"}\n\x00"

	glFontVS = "#version 330 core\n" +
		"layout(location=0) in vec2 aPos;\n" +
		"layout(location=1) in vec2 aUV;\n" +
		"layout(location=2) in vec4 aCol;\n" +
		"uniform vec2 uViewport;\n" +
		"out vec2 vUV;\n" +
		"out vec4 vCol;\n" +
		"void main() {\n" +
		"  float nx = (aPos.x / uViewport.x) * 2.0 - 1.0;\n" +
		"  float ny = 1.0 - (aPos.y / uViewport.y) * 2.0;\n" +
		"  gl_Position = vec4(nx, ny, 0.0, 1.0);\n" +
		"  vUV = aUV;\n" +
		"  vCol = aCol;\n" +
		"}\n\x00"

	glFontFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"in vec4 vCol;\n" +
		"uniform sampler2D uAtlas;\n" +
		"out vec4 outColor;\n" +
		"void main() {\n" +
		"  float a = texture(uAtlas, vUV).r * vCol.a;\n" +
		"  if (a < 0.01) discard;\n" +
		"  outColor = vec4(vCol.rgb, a);\n" +
		"}\n\x00"
)

const (
	// FontAtlasW is the width in pixels of the GPU GL_R8 font atlas.
	FontAtlasW = 1024
	// FontAtlasH is the height in pixels of the GPU GL_R8 font atlas.
	FontAtlasH      = 512
	fontAtlasPad    = 3
	fontAtlasSizePx = 48.0
)

func blitGlyphMaskToAtlas(atlas []byte, mask image.Image, maskp image.Point, curX, curY, gw, gh int) {
	for py := range gh {
		my := maskp.Y + py
		rowOff := (curY + py) * FontAtlasW
		for px := range gw {
			mx := maskp.X + px
			var a uint8
			if m, isAlpha := mask.(*image.Alpha); isAlpha {
				a = m.AlphaAt(mx, my).A
			} else {
				_, _, _, ma := mask.At(mx, my).RGBA()
				a = uint8(ma >> 8)
			}
			atlas[rowOff+curX+px] = a
		}
	}
}

func loadSerifTTF() []byte {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		candidates = []string{
			filepath.Join(windir, "Fonts", "georgia.ttf"),
			filepath.Join(windir, "Fonts", "times.ttf"),
		}
	case "darwin":
		candidates = []string{
			"/System/Library/Fonts/Supplemental/Georgia.ttf",
			"/System/Library/Fonts/Supplemental/Times New Roman.ttf",
		}
	default:
		candidates = []string{
			"/usr/share/fonts/truetype/dejavu/DejaVuSerif.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSerif-Regular.ttf",
			"/usr/share/fonts/truetype/freefont/FreeSerif.ttf",
		}
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return data
		}
	}
	return goregular.TTF
}

func fontBytesForFamily(family uint8) []byte {
	switch family {
	case FontSans:
		return goregular.TTF
	case FontSerif:
		return loadSerifTTF()
	default:
		return gomono.TTF
	}
}

func buildTTFFontAtlas(atlas []byte, runes []rune, ttfBytes []byte) (map[rune]GlyphUV, bool) {
	ttFont, err := opentype.Parse(ttfBytes)
	if err != nil {
		return nil, false
	}
	face, fErr := opentype.NewFace(ttFont, &opentype.FaceOptions{
		Size:    fontAtlasSizePx,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if fErr != nil {
		return nil, false
	}
	defer func() { _ = face.Close() }()

	uvs := make(map[rune]GlyphUV, len(runes))
	metrics := face.Metrics()
	ascent := float32(metrics.Ascent) / 64.0
	curX, curY, rowH := fontAtlasPad, fontAtlasPad, 0
	for _, r := range runes {
		dr, mask, maskp, advFix, ok := face.Glyph(fixed.P(0, 0), r)
		adv := float32(advFix) / 64.0 / fontAtlasSizePx
		if !ok || mask == nil || dr.Empty() {
			if curX+2+fontAtlasPad > FontAtlasW {
				curX = fontAtlasPad
				curY += rowH + fontAtlasPad
				rowH = 0
			}
			uvs[r] = GlyphUV{
				U0: float32(curX) / float32(FontAtlasW), V0: float32(curY) / float32(FontAtlasH),
				U1: float32(curX+1) / float32(FontAtlasW), V1: float32(curY+1) / float32(FontAtlasH),
				Adv: adv,
			}
			curX += 1 + fontAtlasPad
			rowH = max(rowH, 1)
			continue
		}
		gw, gh := dr.Dx(), dr.Dy()
		if curX+gw+fontAtlasPad > FontAtlasW {
			curX = fontAtlasPad
			curY += rowH + fontAtlasPad
			rowH = 0
		}
		if curY+gh+fontAtlasPad > FontAtlasH {
			break
		}
		blitGlyphMaskToAtlas(atlas, mask, maskp, curX, curY, gw, gh)
		uvs[r] = GlyphUV{
			U0:   float32(curX) / float32(FontAtlasW),
			V0:   float32(curY) / float32(FontAtlasH),
			U1:   float32(curX+gw) / float32(FontAtlasW),
			V1:   float32(curY+gh) / float32(FontAtlasH),
			OffX: float32(dr.Min.X) / fontAtlasSizePx,
			OffY: (ascent + float32(dr.Min.Y)) / fontAtlasSizePx,
			W:    float32(gw) / fontAtlasSizePx,
			H:    float32(gh) / fontAtlasSizePx,
			Adv:  adv,
		}
		curX += gw + fontAtlasPad
		rowH = max(rowH, gh)
	}
	return uvs, true
}

func buildBitmapFontAtlas(atlas []byte, runes []rune) map[rune]GlyphUV {
	const cols = 16
	const cellW, cellH = 8, 12
	uvs := make(map[rune]GlyphUV, len(runes))
	for idx, r := range runes {
		col := idx % cols
		row := idx / cols
		if row*cellH+glyphBitmapH > FontAtlasH {
			break
		}
		ox := col * cellW
		oy := row * cellH
		bm := fontGlyphs[r]
		for gy := range glyphBitmapH {
			bits := bm[gy]
			for gx := range glyphBitmapW {
				if (bits & (1 << (glyphBitmapW - 1 - gx))) != 0 {
					atlas[(oy+gy)*FontAtlasW+(ox+gx)] = 255
				}
			}
		}
		uvs[r] = GlyphUV{
			U0:   float32(ox) / float32(FontAtlasW),
			V0:   float32(oy) / float32(FontAtlasH),
			U1:   float32(ox+glyphBitmapW) / float32(FontAtlasW),
			V1:   float32(oy+glyphBitmapH) / float32(FontAtlasH),
			OffX: 0,
			OffY: float32(fontPadTop / fontCellH),
			W:    float32(glyphBitmapW / fontCellH),
			H:    float32(glyphBitmapH / fontCellH),
			Adv:  float32(fontCellW / fontCellH),
		}
	}
	return uvs
}

// BuildFontAtlasFamily rasterizes the requested font family at 48px into a shelf-packed GL_R8 atlas.
func BuildFontAtlasFamily(family uint8) ([]byte, map[rune]GlyphUV) {
	atlas := make([]byte, FontAtlasW*FontAtlasH)
	runes := make([]rune, 0, len(fontGlyphs))
	for r := range fontGlyphs {
		runes = append(runes, r)
	}
	slices.Sort(runes)
	if uvs, ok := buildTTFFontAtlas(atlas, runes, fontBytesForFamily(family)); ok {
		return atlas, uvs
	}
	if family != FontMono {
		if uvs, ok := buildTTFFontAtlas(atlas, runes, goregular.TTF); ok {
			return atlas, uvs
		}
	}
	return atlas, buildBitmapFontAtlas(atlas, runes)
}

// DecodeImageBytesRGBA decodes raw PNG or JPEG bytes into top-down straight RGBA8 pixels.
func DecodeImageBytesRGBA(raw []byte) (int, int, []byte, error) {
	if len(raw) == 0 {
		return 0, 0, nil, fmt.Errorf("empty image byte sequence")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("invalid PNG/JPEG image bytes: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || w > 16_777_216/h {
		return 0, 0, nil, fmt.Errorf("decoded image dimensions %dx%d out of range", w, h)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return w, h, dst.Pix, nil
}

// SpriteQuad describes a textured 2D quad with horizontal sprite-sheet UV slicing.
type SpriteQuad struct {
	X       float32
	Y       float32
	Width   float32
	Height  float32
	Texture uint32
	Frame   uint16
	Frames  uint16
	Alpha   float32
	Add     bool
}

// SpriteUVSlice computes horizontal [u0, u1] coordinates for 1-based frame in frames.
func SpriteUVSlice(frame, frames uint16) (float32, float32) {
	if frames < 1 {
		frames = 1
	}
	if frame < 1 {
		frame = 1
	}
	if frame > frames {
		frame = frames
	}
	return float32(frame-1) / float32(frames), float32(frame) / float32(frames)
}

// AppendSpriteQuad appends 6 vertices (8 float32 each: x, y, u, v, r, g, b, a) for a sprite quad.
func AppendSpriteQuad(dst []float32, sp SpriteQuad) []float32 {
	if sp.Width <= 0 || sp.Height <= 0 {
		return dst
	}
	a := sp.Alpha
	if !(a > 0) {
		a = 0
	} else if a > 1 {
		a = 1
	}
	u0, u1 := SpriteUVSlice(sp.Frame, sp.Frames)
	x0, y0 := sp.X, sp.Y
	x1, y1 := sp.X+sp.Width, sp.Y+sp.Height
	return append(dst,
		x0, y0, u0, 0, 1, 1, 1, a,
		x1, y0, u1, 0, 1, 1, 1, a,
		x1, y1, u1, 1, 1, 1, 1, a,
		x0, y0, u0, 0, 1, 1, 1, a,
		x1, y1, u1, 1, 1, 1, 1, a,
		x0, y1, u0, 1, 1, 1, 1, a,
	)
}

// UnpackBlitRGBA unpacks a flat row-major f64 grid of packed RGB values into RGBA8.
func UnpackBlitRGBA(raw []byte, dst []byte, total int) {
	for i := range total {
		fv := math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8 : i*8+8]))
		rgb := 0
		if !math.IsNaN(fv) {
			rgb = int(fv)
		}
		pi := i * 4
		dst[pi] = byte((rgb >> 16) & 0xff)
		dst[pi+1] = byte((rgb >> 8) & 0xff)
		dst[pi+2] = byte(rgb & 0xff)
		dst[pi+3] = 255
	}
}

func vecNorm(a Vec3) Vec3 {
	l := math.Sqrt(vecDot(a, a))
	if l < 1e-9 {
		return Vec3{0, 1, 0}
	}
	return Vec3{a.X / l, a.Y / l, a.Z / l}
}

// OverlayRun is a half-open span [Start, End) of overlay vertices drawn with additive blending.
type OverlayRun struct {
	Start int
	End   int
}

// AppendAddRun records a half-open additive vertex span [start, end), merging adjacent runs.
func AppendAddRun(runs []OverlayRun, start, end int) []OverlayRun {
	if end <= start {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].End == start {
		runs[n-1].End = end
		return runs
	}
	return append(runs, OverlayRun{Start: start, End: end})
}

// ApplyAlpha clamps alpha to [0, 1] (NaN -> 0) and scales col.A accordingly.
func ApplyAlpha(col RGBA, alpha float64) RGBA {
	if !(alpha > 0) {
		alpha = 0
	} else if alpha > 1 {
		alpha = 1
	}
	col.A = uint8(math.Round(float64(col.A) * alpha))
	return col
}

// AppendOverlayTri appends a single 2D colored triangle (6 float32 per vertex).
func AppendOverlayTri(dst []float32, x1, y1, x2, y2, x3, y3 float32, col RGBA) []float32 {
	r, g, b, a := float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, float32(col.A)/255
	return append(dst,
		x1, y1, r, g, b, a,
		x2, y2, r, g, b, a,
		x3, y3, r, g, b, a,
	)
}

// AppendOverlayQuad appends a solid 2D axis-aligned rectangle.
func AppendOverlayQuad(dst []float32, x, y, w, h float32, col RGBA) []float32 {
	x2, y2 := x+w, y+h
	dst = AppendOverlayTri(dst, x, y, x2, y, x2, y2, col)
	return AppendOverlayTri(dst, x, y, x2, y2, x, y2, col)
}

// AppendOverlayBox appends a solid or outlined 2D rectangle.
func AppendOverlayBox(dst []float32, x, y, w, h float32, filled bool, stroke float32, col RGBA) []float32 {
	if filled {
		return AppendOverlayQuad(dst, x, y, w, h, col)
	}
	dst = AppendOverlayLine(dst, x, y, x+w, y, stroke, col)
	dst = AppendOverlayLine(dst, x+w, y, x+w, y+h, stroke, col)
	dst = AppendOverlayLine(dst, x+w, y+h, x, y+h, stroke, col)
	return AppendOverlayLine(dst, x, y+h, x, y, stroke, col)
}

// AppendOverlayLine appends a 2D line segment with thickness.
func AppendOverlayLine(dst []float32, x1, y1, x2, y2, width float32, col RGBA) []float32 {
	dx, dy := x2-x1, y2-y1
	l := float32(math.Hypot(float64(dx), float64(dy)))
	if l < 1e-4 {
		return dst
	}
	hw := width * 0.5
	if hw < 0.5 {
		hw = 0.5
	}
	nx, ny := -dy/l*hw, dx/l*hw
	dst = AppendOverlayTri(dst, x1+nx, y1+ny, x2+nx, y2+ny, x2-nx, y2-ny, col)
	return AppendOverlayTri(dst, x1+nx, y1+ny, x2-nx, y2-ny, x1-nx, y1-ny, col)
}

// AppendOverlayTriangle appends a solid or outlined 2D triangle.
func AppendOverlayTriangle(dst []float32, x1, y1, x2, y2, x3, y3 float32, filled bool, stroke float32, col RGBA) []float32 {
	if filled {
		return AppendOverlayTri(dst, x1, y1, x2, y2, x3, y3, col)
	}
	dst = AppendOverlayLine(dst, x1, y1, x2, y2, stroke, col)
	dst = AppendOverlayLine(dst, x2, y2, x3, y3, stroke, col)
	return AppendOverlayLine(dst, x3, y3, x1, y1, stroke, col)
}

// AppendOverlayPolygon appends a solid (ear-clipped) or outlined 2D polygon.
func AppendOverlayPolygon(dst []float32, pts []Vec2, filled bool, stroke float32, col RGBA) []float32 {
	if len(pts) < 3 {
		return dst
	}
	if filled {
		poly, tris := TriangulatePolygon2D(pts)
		for _, t := range tris {
			a, b, c := poly[t[0]], poly[t[1]], poly[t[2]]
			dst = AppendOverlayTri(dst, float32(a.X), float32(a.Y), float32(b.X), float32(b.Y), float32(c.X), float32(c.Y), col)
		}
		return dst
	}
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		dst = AppendOverlayLine(dst, float32(a.X), float32(a.Y), float32(b.X), float32(b.Y), stroke, col)
	}
	return dst
}

// AppendOverlayCircle appends a solid or outlined 2D circle with adaptive tessellation.
func AppendOverlayCircle(dst []float32, cx, cy, r float32, filled bool, stroke float32, col RGBA) []float32 {
	if r <= 0 {
		return dst
	}
	segs := int(math.Ceil(float64(r) * 0.8))
	if segs < 32 {
		segs = 32
	} else if segs > 96 {
		segs = 96
	}
	if filled {
		for i := range segs {
			a0 := float64(i) * 2 * math.Pi / float64(segs)
			a1 := float64(i+1) * 2 * math.Pi / float64(segs)
			x0, y0 := cx+r*float32(math.Cos(a0)), cy+r*float32(math.Sin(a0))
			x1, y1 := cx+r*float32(math.Cos(a1)), cy+r*float32(math.Sin(a1))
			dst = AppendOverlayTri(dst, cx, cy, x0, y0, x1, y1, col)
		}
		return dst
	}
	for i := range segs {
		a0 := float64(i) * 2 * math.Pi / float64(segs)
		a1 := float64(i+1) * 2 * math.Pi / float64(segs)
		x0, y0 := cx+r*float32(math.Cos(a0)), cy+r*float32(math.Sin(a0))
		x1, y1 := cx+r*float32(math.Cos(a1)), cy+r*float32(math.Sin(a1))
		dst = AppendOverlayLine(dst, x0, y0, x1, y1, stroke, col)
	}
	return dst
}

// AppendFontLabel appends textured glyph quads (8 float32 per vertex) for a text label.
func AppendFontLabel(dst []float32, uvs map[rune]GlyphUV, x, y, size float64, text string, col RGBA) []float32 {
	if size <= 0 || text == "" {
		return dst
	}
	sz := float32(size)
	cr, cg, cb, ca := float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, float32(col.A)/255
	curX := float32(x)
	baseY := float32(y)
	fallback := uvs['?']
	for _, r := range text {
		uv, ok := uvs[r]
		if !ok {
			uv = fallback
		}
		x0 := curX + uv.OffX*sz
		y0 := baseY + uv.OffY*sz
		x1 := x0 + uv.W*sz
		y1 := y0 + uv.H*sz
		dst = append(dst,
			x0, y0, uv.U0, uv.V0, cr, cg, cb, ca,
			x1, y0, uv.U1, uv.V0, cr, cg, cb, ca,
			x1, y1, uv.U1, uv.V1, cr, cg, cb, ca,
			x0, y0, uv.U0, uv.V0, cr, cg, cb, ca,
			x1, y1, uv.U1, uv.V1, cr, cg, cb, ca,
			x0, y1, uv.U0, uv.V1, cr, cg, cb, ca,
		)
		curX += uv.Adv * sz
	}
	return dst
}
