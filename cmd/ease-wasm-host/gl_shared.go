package main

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

// OpenGL 3.3 Core shaders matching internal/ease/wasm_assets.go (WebGL2) and
// internal/ease/screen_mesh3d.go identically.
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
	fontAtlasW      = 1024
	fontAtlasH      = 512
	fontAtlasPad    = 3
	fontAtlasSizePx = 48.0
)

type glyphUV struct {
	u0, v0, u1, v1 float32
	// Metrics normalized to font size = 1.0 (multiply by requested Label size).
	offX, offY, w, h, adv float32
}

func blitGlyphMaskToAtlas(atlas []byte, mask image.Image, maskp image.Point, curX, curY, gw, gh int) {
	for py := range gh {
		my := maskp.Y + py
		rowOff := (curY + py) * fontAtlasW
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

func buildTTFFontAtlas(atlas []byte, runes []rune) (map[rune]glyphUV, bool) {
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

	uvs := make(map[rune]glyphUV, len(runes))
	metrics := face.Metrics()
	ascent := float32(metrics.Ascent) / 64.0
	curX, curY, rowH := fontAtlasPad, fontAtlasPad, 0
	for _, r := range runes {
		dr, mask, maskp, advFix, ok := face.Glyph(fixed.P(0, 0), r)
		adv := float32(advFix) / 64.0 / fontAtlasSizePx
		if !ok || mask == nil || dr.Empty() {
			if curX+2+fontAtlasPad > fontAtlasW {
				curX = fontAtlasPad
				curY += rowH + fontAtlasPad
				rowH = 0
			}
			uvs[r] = glyphUV{
				u0: float32(curX) / float32(fontAtlasW), v0: float32(curY) / float32(fontAtlasH),
				u1: float32(curX+1) / float32(fontAtlasW), v1: float32(curY+1) / float32(fontAtlasH),
				adv: adv,
			}
			curX += 1 + fontAtlasPad
			rowH = max(rowH, 1)
			continue
		}
		gw, gh := dr.Dx(), dr.Dy()
		if curX+gw+fontAtlasPad > fontAtlasW {
			curX = fontAtlasPad
			curY += rowH + fontAtlasPad
			rowH = 0
		}
		if curY+gh+fontAtlasPad > fontAtlasH {
			break
		}
		blitGlyphMaskToAtlas(atlas, mask, maskp, curX, curY, gw, gh)
		uvs[r] = glyphUV{
			u0:   float32(curX) / float32(fontAtlasW),
			v0:   float32(curY) / float32(fontAtlasH),
			u1:   float32(curX+gw) / float32(fontAtlasW),
			v1:   float32(curY+gh) / float32(fontAtlasH),
			offX: float32(dr.Min.X) / fontAtlasSizePx,
			offY: (ascent + float32(dr.Min.Y)) / fontAtlasSizePx,
			w:    float32(gw) / fontAtlasSizePx,
			h:    float32(gh) / fontAtlasSizePx,
			adv:  adv,
		}
		curX += gw + fontAtlasPad
		rowH = max(rowH, gh)
	}
	return uvs, true
}

func buildBitmapFontAtlas(atlas []byte, runes []rune) map[rune]glyphUV {
	const cols = 16
	const cellW, cellH = 8, 12
	uvs := make(map[rune]glyphUV, len(runes))
	for idx, r := range runes {
		col := idx % cols
		row := idx / cols
		if row*cellH+glyphBitmapH > fontAtlasH {
			break
		}
		ox := col * cellW
		oy := row * cellH
		bm := fontGlyphs[r]
		for gy := range glyphBitmapH {
			bits := bm[gy]
			for gx := range glyphBitmapW {
				if (bits & (1 << (glyphBitmapW - 1 - gx))) != 0 {
					atlas[(oy+gy)*fontAtlasW+(ox+gx)] = 255
				}
			}
		}
		uvs[r] = glyphUV{
			u0:   float32(ox) / float32(fontAtlasW),
			v0:   float32(oy) / float32(fontAtlasH),
			u1:   float32(ox+glyphBitmapW) / float32(fontAtlasW),
			v1:   float32(oy+glyphBitmapH) / float32(fontAtlasH),
			offX: 0,
			offY: float32(fontPadTop / fontCellH),
			w:    float32(glyphBitmapW / fontCellH),
			h:    float32(glyphBitmapH / fontCellH),
			adv:  float32(fontCellW / fontCellH),
		}
	}
	return uvs
}

// buildFontAtlas rasterizes gomono.TTF at 48px into a shelf-packed GL_R8 grayscale atlas
// for crisp anti-aliased GPU text rendering up to 4K, with bitmap fallback if parsing fails.
func buildFontAtlas() ([]byte, map[rune]glyphUV) {
	atlas := make([]byte, fontAtlasW*fontAtlasH)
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

// unpackBlitRGBA unpacks a flat row-major f64 grid of packed RGB values (r*65536 + g*256 + b,
// ignoring NaN) directly into an RGBA8 buffer suitable for glTexSubImage2D.
func unpackBlitRGBA(raw []byte, dst []byte, total int) {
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

type glRasterHeader struct {
	camPos             hostVec3
	yaw, pitch, roll   float64
	fovDeg             float64
	triCount, lightCnt int
	valid              bool
}

func decodeRasterHeader(buf []byte) glRasterHeader {
	if len(buf) < 36 {
		return glRasterHeader{}
	}
	fov := readF32LE(buf, 24)
	if fov <= 1 || fov >= 179 {
		fov = 70
	}
	triCount := int(readU32LE(buf, 28))
	lightCount := int(readU32LE(buf, 32))
	if triCount < 0 || lightCount < 0 || 36+triCount*44+lightCount*24 > len(buf) {
		return glRasterHeader{}
	}
	return glRasterHeader{
		camPos:   hostVec3{readF32LE(buf, 0), readF32LE(buf, 4), readF32LE(buf, 8)},
		yaw:      readF32LE(buf, 12),
		pitch:    readF32LE(buf, 16),
		roll:     readF32LE(buf, 20),
		fovDeg:   fov,
		triCount: triCount,
		lightCnt: lightCount,
		valid:    true,
	}
}

// buildRasterVertexData decodes the emitRasterMeshHelper wire format and computes flat
// world-space lighting (ambient + sun + up to 16 point lights) matching wasm_assets.go.
func buildRasterVertexData(buf []byte, hdr glRasterHeader, dst []float32, readStr func(ptr, length uint32) string) []float32 {
	needed := hdr.triCount * 18
	if cap(dst) < needed {
		dst = make([]float32, needed)
	} else {
		dst = dst[:needed]
	}
	if hdr.triCount == 0 {
		return dst[:0]
	}

	maxLights := min(hdr.lightCnt, 16)
	lights := decodeHostLights(buf, 36+hdr.triCount*44, maxLights, readStr)
	sunDir := hostVecNorm(hostVec3{0.45, 0.80, 0.35})

	off := 36
	f := 0
	var lastCP, lastCL uint32
	var lastClr rgba
	hasLastClr := false
	for range hdr.triCount {
		a := hostVec3{readF32LE(buf, off), readF32LE(buf, off+4), readF32LE(buf, off+8)}
		b := hostVec3{readF32LE(buf, off+12), readF32LE(buf, off+16), readF32LE(buf, off+20)}
		cv := hostVec3{readF32LE(buf, off+24), readF32LE(buf, off+28), readF32LE(buf, off+32)}
		cp, cl := readU32LE(buf, off+36), readU32LE(buf, off+40)
		var clr rgba
		if hasLastClr && cp == lastCP && cl == lastCL {
			clr = lastClr
		} else {
			clr = resolveColor(readStr(cp, cl))
			lastCP, lastCL, lastClr, hasLastClr = cp, cl, clr, true
		}
		off += 44

		baseR, baseG, baseB := float64(clr.R)/255.0, float64(clr.G)/255.0, float64(clr.B)/255.0
		n := hostVecNorm(hostVecCross(hostVecSub(b, a), hostVecSub(cv, a)))
		center := hostVec3{(a.x + b.x + cv.x) / 3.0, (a.y + b.y + cv.y) / 3.0, (a.z + b.z + cv.z) / 3.0}
		ndotl := math.Abs(hostVecDot(n, sunDir))
		litR := 0.22 + 0.55*ndotl
		litG := 0.24 + 0.55*ndotl
		litB := 0.30 + 0.55*ndotl
		for _, l := range lights {
			dv := hostVecSub(l.pos, center)
			d2 := hostVecDot(dv, dv)
			if d2 < 250.0 {
				d := math.Sqrt(d2)
				att := l.intensity / (1.0 + d2*0.18)
				if d > 1e-5 {
					lDir := hostVec3{dv.x / d, dv.y / d, dv.z / d}
					att *= (0.35 + 0.65*math.Abs(hostVecDot(n, lDir)))
				}
				litR += l.r * att
				litG += l.g * att
				litB += l.b * att
			}
		}
		cr, cg, cb := float32(baseR*litR), float32(baseG*litG), float32(baseB*litB)
		dst[f], dst[f+1], dst[f+2], dst[f+3], dst[f+4], dst[f+5] = float32(a.x), float32(a.y), float32(a.z), cr, cg, cb
		dst[f+6], dst[f+7], dst[f+8], dst[f+9], dst[f+10], dst[f+11] = float32(b.x), float32(b.y), float32(b.z), cr, cg, cb
		dst[f+12], dst[f+13], dst[f+14], dst[f+15], dst[f+16], dst[f+17] = float32(cv.x), float32(cv.y), float32(cv.z), cr, cg, cb
		f += 18
	}
	return dst[:f]
}

type overlayRun struct {
	start int
	end   int
}

func appendAddRun(runs []overlayRun, start, end int) []overlayRun {
	if end <= start {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].end == start {
		runs[n-1].end = end
		return runs
	}
	return append(runs, overlayRun{start: start, end: end})
}

func applyAlpha(col rgba, alpha float64) rgba {
	if !(alpha > 0) {
		alpha = 0
	} else if alpha > 1 {
		alpha = 1
	}
	col.A = uint8(math.Round(float64(col.A) * alpha))
	return col
}

// 2D overlay geometry helpers (x, y, r, g, b, a — 6 float32 per vertex)
func appendOverlayTri(dst []float32, x1, y1, x2, y2, x3, y3 float32, col rgba) []float32 {
	r, g, b, a := float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, float32(col.A)/255
	return append(dst,
		x1, y1, r, g, b, a,
		x2, y2, r, g, b, a,
		x3, y3, r, g, b, a,
	)
}

func appendOverlayQuad(dst []float32, x, y, w, h float32, col rgba) []float32 {
	x2, y2 := x+w, y+h
	dst = appendOverlayTri(dst, x, y, x2, y, x2, y2, col)
	return appendOverlayTri(dst, x, y, x2, y2, x, y2, col)
}

func appendOverlayLine(dst []float32, x1, y1, x2, y2, width float32, col rgba) []float32 {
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
	dst = appendOverlayTri(dst, x1+nx, y1+ny, x2+nx, y2+ny, x2-nx, y2-ny, col)
	return appendOverlayTri(dst, x1+nx, y1+ny, x2-nx, y2-ny, x1-nx, y1-ny, col)
}

func appendOverlayCircle(dst []float32, cx, cy, r float32, filled bool, stroke float32, col rgba) []float32 {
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
			dst = appendOverlayTri(dst, cx, cy, x0, y0, x1, y1, col)
		}
		return dst
	}
	for i := range segs {
		a0 := float64(i) * 2 * math.Pi / float64(segs)
		a1 := float64(i+1) * 2 * math.Pi / float64(segs)
		x0, y0 := cx+r*float32(math.Cos(a0)), cy+r*float32(math.Sin(a0))
		x1, y1 := cx+r*float32(math.Cos(a1)), cy+r*float32(math.Sin(a1))
		dst = appendOverlayLine(dst, x0, y0, x1, y1, stroke, col)
	}
	return dst
}

// Font vertex layout: x, y, u, v, r, g, b, a (8 float32 per vertex)
func appendFontLabel(dst []float32, uvs map[rune]glyphUV, x, y, size float64, text string, col rgba) []float32 {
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
		x0 := curX + uv.offX*sz
		y0 := baseY + uv.offY*sz
		x1 := x0 + uv.w*sz
		y1 := y0 + uv.h*sz
		dst = append(dst,
			x0, y0, uv.u0, uv.v0, cr, cg, cb, ca,
			x1, y0, uv.u1, uv.v0, cr, cg, cb, ca,
			x1, y1, uv.u1, uv.v1, cr, cg, cb, ca,
			x0, y0, uv.u0, uv.v0, cr, cg, cb, ca,
			x1, y1, uv.u1, uv.v1, cr, cg, cb, ca,
			x0, y1, uv.u0, uv.v1, cr, cg, cb, ca,
		)
		curX += uv.adv * sz
	}
	return dst
}
