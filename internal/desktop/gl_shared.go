package desktop

import (
	"encoding/binary"
	"image"
	"math"
	"slices"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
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

	glRasterVS = "#version 330 core\n" +
		"layout(location=0) in vec3 aPos;\n" +
		"layout(location=1) in vec3 aCol;\n" +
		"uniform vec3 uCamPos;\n" +
		"uniform vec2 uYaw;\n" +
		"uniform vec2 uPitch;\n" +
		"uniform vec2 uRoll;\n" +
		"uniform vec2 uScale;\n" +
		"uniform float uNear;\n" +
		"uniform float uFar;\n" +
		"out vec3 vColor;\n" +
		"out float vCamZ;\n" +
		"void main() {\n" +
		"  vec3 d = aPos - uCamPos;\n" +
		"  float x1 = d.x * uYaw.x - d.z * uYaw.y;\n" +
		"  float z1 = d.x * uYaw.y + d.z * uYaw.x;\n" +
		"  float y2 = d.y * uPitch.x - z1 * uPitch.y;\n" +
		"  float z2 = d.y * uPitch.y + z1 * uPitch.x;\n" +
		"  float x3 = x1 * uRoll.x - y2 * uRoll.y;\n" +
		"  float y3 = x1 * uRoll.y + y2 * uRoll.x;\n" +
		"  float cz = z2;\n" +
		"  float clipX = x3 * uScale.x;\n" +
		"  float clipY = y3 * uScale.y;\n" +
		"  float A = (uFar + uNear) / (uFar - uNear);\n" +
		"  float B = (-2.0 * uFar * uNear) / (uFar - uNear);\n" +
		"  gl_Position = vec4(clipX, clipY, A * cz + B, cz);\n" +
		"  vColor = aCol;\n" +
		"  vCamZ = cz;\n" +
		"}\n\x00"

	glRasterFS = "#version 330 core\n" +
		"in vec3 vColor;\n" +
		"in float vCamZ;\n" +
		"out vec4 outColor;\n" +
		"void main() {\n" +
		"  float fog = exp(-max(vCamZ, 0.0) * 0.055);\n" +
		"  vec3 fogCol = vec3(0.04, 0.055, 0.095);\n" +
		"  vec3 c = min(vec3(1.0), fogCol * (1.0 - fog) + vColor * fog);\n" +
		"  outColor = vec4(c, 1.0);\n" +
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

func buildTTFFontAtlas(atlas []byte, runes []rune) (map[rune]GlyphUV, bool) {
	ttFont, err := opentype.Parse(gomono.TTF)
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

// BuildFontAtlas rasterizes gomono.TTF at 48px into a shelf-packed GL_R8 grayscale atlas.
func BuildFontAtlas() ([]byte, map[rune]GlyphUV) {
	atlas := make([]byte, FontAtlasW*FontAtlasH)
	runes := make([]rune, 0, len(fontGlyphs))
	for r := range fontGlyphs {
		runes = append(runes, r)
	}
	slices.Sort(runes)
	if uvs, ok := buildTTFFontAtlas(atlas, runes); ok {
		return atlas, uvs
	}
	return atlas, buildBitmapFontAtlas(atlas, runes)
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

// BuildRasterVertices computes flat world-space lighting (ambient + sun + up to 16 point lights).
func BuildRasterVertices(tris []Mesh3DTri, lights []Mesh3DLight, dst []float32) []float32 {
	needed := len(tris) * 18
	if cap(dst) < needed {
		dst = make([]float32, needed)
	} else {
		dst = dst[:needed]
	}
	if len(tris) == 0 {
		return dst[:0]
	}
	if len(lights) > 16 {
		lights = lights[:16]
	}
	sunDir := vecNorm(Vec3{0.45, 0.80, 0.35})
	f := 0
	for _, tr := range tris {
		baseR, baseG, baseB := float64(tr.Color.R)/255.0, float64(tr.Color.G)/255.0, float64(tr.Color.B)/255.0
		n := vecNorm(vecCross(vecSub(tr.B, tr.A), vecSub(tr.C, tr.A)))
		center := Vec3{(tr.A.X + tr.B.X + tr.C.X) / 3.0, (tr.A.Y + tr.B.Y + tr.C.Y) / 3.0, (tr.A.Z + tr.B.Z + tr.C.Z) / 3.0}
		ndotl := math.Abs(vecDot(n, sunDir))
		litR := 0.22 + 0.55*ndotl
		litG := 0.24 + 0.55*ndotl
		litB := 0.30 + 0.55*ndotl
		for _, l := range lights {
			dv := vecSub(l.Pos, center)
			d2 := vecDot(dv, dv)
			if d2 < 250.0 {
				d := math.Sqrt(d2)
				att := l.Intensity / (1.0 + d2*0.18)
				if d > 1e-5 {
					lDir := Vec3{dv.X / d, dv.Y / d, dv.Z / d}
					att *= (0.35 + 0.65*math.Abs(vecDot(n, lDir)))
				}
				litR += l.R * att
				litG += l.G * att
				litB += l.B * att
			}
		}
		cr, cg, cb := float32(baseR*litR), float32(baseG*litG), float32(baseB*litB)
		dst[f], dst[f+1], dst[f+2], dst[f+3], dst[f+4], dst[f+5] = float32(tr.A.X), float32(tr.A.Y), float32(tr.A.Z), cr, cg, cb
		dst[f+6], dst[f+7], dst[f+8], dst[f+9], dst[f+10], dst[f+11] = float32(tr.B.X), float32(tr.B.Y), float32(tr.B.Z), cr, cg, cb
		dst[f+12], dst[f+13], dst[f+14], dst[f+15], dst[f+16], dst[f+17] = float32(tr.C.X), float32(tr.C.Y), float32(tr.C.Z), cr, cg, cb
		f += 18
	}
	return dst[:f]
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
