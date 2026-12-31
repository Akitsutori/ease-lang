package main

import (
	"ease-lang/internal/desktop"
	"encoding/binary"
	"errors"
	"math"
	"strings"
)

type rgba = desktop.RGBA

var namedColors = map[string]rgba{
	"slate":    {R: 0x1e, G: 0x29, B: 0x3b, A: 0xff},
	"midnight": {R: 0x0f, G: 0x17, B: 0x2a, A: 0xff},
	"navy":     {R: 0x0f, G: 0x17, B: 0x2a, A: 0xff},
	"amber":    {R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff},
	"emerald":  {R: 0x10, G: 0xb9, B: 0x81, A: 0xff},
	"crimson":  {R: 0xef, G: 0x44, B: 0x44, A: 0xff},
	"red":      {R: 0xef, G: 0x44, B: 0x44, A: 0xff},
	"blue":     {R: 0x3b, G: 0x82, B: 0xf6, A: 0xff},
	"green":    {R: 0x22, G: 0xc5, B: 0x5e, A: 0xff},
	"cyan":     {R: 0x06, G: 0xb6, B: 0xd4, A: 0xff},
	"purple":   {R: 0xa8, G: 0x55, B: 0xf7, A: 0xff},
	"violet":   {R: 0xa8, G: 0x55, B: 0xf7, A: 0xff},
	"silver":   {R: 0xcb, G: 0xd5, B: 0xe1, A: 0xff},
	"gray":     {R: 0x6b, G: 0x72, B: 0x80, A: 0xff},
	"grey":     {R: 0x6b, G: 0x72, B: 0x80, A: 0xff},
	"cream":    {R: 0xfe, G: 0xf3, B: 0xc7, A: 0xff},
	"indigo":   {R: 0x31, G: 0x2e, B: 0x81, A: 0xff},
	"gold":     {R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff},
	"orange":   {R: 0xf9, G: 0x73, B: 0x16, A: 0xff},
	"yellow":   {R: 0xea, G: 0xb3, B: 0x08, A: 0xff},
	"black":    {R: 0x00, G: 0x00, B: 0x00, A: 0xff},
	"white":    {R: 0xff, G: 0xff, B: 0xff, A: 0xff},
}

func hexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func hexByte(hi, lo byte) (uint8, bool) {
	h, ok1 := hexNibble(hi)
	l, ok2 := hexNibble(lo)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (h << 4) | l, true
}

func resolveColor(raw string) rgba {
	s := strings.TrimSpace(raw)
	if s == "" {
		return rgba{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	}
	if col, ok := namedColors[strings.ToLower(s)]; ok {
		return col
	}
	if s[0] == '#' {
		hex := s[1:]
		switch len(hex) {
		case 3:
			r, ok1 := hexNibble(hex[0])
			g, ok2 := hexNibble(hex[1])
			b, ok3 := hexNibble(hex[2])
			if ok1 && ok2 && ok3 {
				return rgba{R: r * 17, G: g * 17, B: b * 17, A: 0xff}
			}
		case 6:
			r, ok1 := hexByte(hex[0], hex[1])
			g, ok2 := hexByte(hex[2], hex[3])
			b, ok3 := hexByte(hex[4], hex[5])
			if ok1 && ok2 && ok3 {
				return rgba{R: r, G: g, B: b, A: 0xff}
			}
		case 8:
			r, ok1 := hexByte(hex[0], hex[1])
			g, ok2 := hexByte(hex[2], hex[3])
			b, ok3 := hexByte(hex[4], hex[5])
			a, ok4 := hexByte(hex[6], hex[7])
			if ok1 && ok2 && ok3 && ok4 {
				return rgba{R: r, G: g, B: b, A: a}
			}
		}
	}
	return rgba{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
}

type canvasTex struct {
	w, h int
	rgba []byte
}

// Canvas is a top-down 32-bit BGRA software framebuffer compatible with Win32 StretchDIBits.
type Canvas struct {
	Width     int
	Height    int
	Pixels    []byte
	blitR     []float64
	blitG     []float64
	blitB     []float64
	textures  map[uint32]canvasTex
	nextTexID uint32
	dirty     bool
	additive  bool
}

// UploadTextureRGBA stores a top-down RGBA8 texture for CPU Sprite rendering.
func (c *Canvas) UploadTextureRGBA(rgbaBytes []byte, w, h int) uint32 {
	if c == nil || w < 1 || h < 1 || len(rgbaBytes) < w*h*4 {
		return 0
	}
	if c.textures == nil {
		c.textures = make(map[uint32]canvasTex)
	}
	cp := make([]byte, w*h*4)
	copy(cp, rgbaBytes[:w*h*4])
	c.nextTexID++
	c.textures[c.nextTexID] = canvasTex{w: w, h: h, rgba: cp}
	return c.nextTexID
}

// UploadGridTexture unpacks an f64 packed RGB grid and stores it for CPU Sprite rendering.
func (c *Canvas) UploadGridTexture(raw []byte, w, h int) uint32 {
	if c == nil || w < 1 || h < 1 || w > len(raw)/8 || len(raw) < w*h*8 {
		return 0
	}
	buf := make([]byte, w*h*4)
	desktop.UnpackBlitRGBA(raw, buf, w*h)
	return c.UploadTextureRGBA(buf, w, h)
}

// DrawSprite draws a textured quad with horizontal sprite-sheet slicing using nearest sampling.
func (c *Canvas) DrawSprite(sp desktop.SpriteQuad) {
	if c == nil || sp.Width <= 0 || sp.Height <= 0 || sp.Texture == 0 || c.textures == nil {
		return
	}
	tex, ok := c.textures[sp.Texture]
	if !ok || tex.w < 1 || tex.h < 1 || len(tex.rgba) < tex.w*tex.h*4 {
		return
	}
	a := sp.Alpha
	if !(a > 0) {
		a = 0
	} else if a > 1 {
		a = 1
	}
	if a <= 0 {
		return
	}
	u0, u1 := desktop.SpriteUVSlice(sp.Frame, sp.Frames)
	x0 := clampNonNeg(int(math.Floor(float64(sp.X))), c.Width)
	y0 := clampNonNeg(int(math.Floor(float64(sp.Y))), c.Height)
	x1 := clampNonNeg(int(math.Ceil(float64(sp.X+sp.Width))), c.Width)
	y1 := clampNonNeg(int(math.Ceil(float64(sp.Y+sp.Height))), c.Height)
	c.additive = sp.Add
	for py := y0; py < y1; py++ {
		v := (float32(py) + 0.5 - sp.Y) / sp.Height
		sy := min(tex.h-1, max(0, int(v*float32(tex.h))))
		for px := x0; px < x1; px++ {
			t := (float32(px) + 0.5 - sp.X) / sp.Width
			u := u0 + t*(u1-u0)
			sx := min(tex.w-1, max(0, int(u*float32(tex.w))))
			si := (sy*tex.w + sx) * 4
			col := rgba{
				R: tex.rgba[si],
				G: tex.rgba[si+1],
				B: tex.rgba[si+2],
				A: uint8(math.Round(float64(tex.rgba[si+3]) * float64(a))),
			}
			c.blendPixel(px, py, col)
		}
	}
	c.additive = false
	c.dirty = true
}

func NewCanvas(width, height int) *Canvas {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	return &Canvas{
		Width:  width,
		Height: height,
		Pixels: make([]byte, width*height*4),
		dirty:  true,
	}
}

const (
	maxScreenDim    = 8192
	maxCanvasPixels = 16_777_216
)

func clampCanvasDims(width, height int) (int, int) {
	if width < 1 {
		width = 1
	} else if width > maxScreenDim {
		width = maxScreenDim
	}
	if height < 1 {
		height = 1
	} else if height > maxScreenDim {
		height = maxScreenDim
	}
	if width > maxCanvasPixels/height {
		height = max(1, maxCanvasPixels/width)
	}
	return width, height
}

func (c *Canvas) Resize(width, height int) {
	width, height = clampCanvasDims(width, height)
	if c.Width == width && c.Height == height && len(c.Pixels) == width*height*4 {
		return
	}
	c.Width = width
	c.Height = height
	c.Pixels = make([]byte, width*height*4)
	c.dirty = true
}

func (c *Canvas) Dirty() bool {
	return c.dirty
}

func (c *Canvas) ClearDirty() {
	c.dirty = false
}

func (c *Canvas) blendPixel(x, y int, col rgba) {
	if x < 0 || x >= c.Width || y < 0 || y >= c.Height || col.A == 0 {
		return
	}
	idx := (y*c.Width + x) * 4
	if c.additive {
		a := uint32(col.A)
		c.Pixels[idx] = uint8(min(255, int(c.Pixels[idx])+int(uint32(col.B)*a/255)))
		c.Pixels[idx+1] = uint8(min(255, int(c.Pixels[idx+1])+int(uint32(col.G)*a/255)))
		c.Pixels[idx+2] = uint8(min(255, int(c.Pixels[idx+2])+int(uint32(col.R)*a/255)))
		c.Pixels[idx+3] = 255
		return
	}
	if col.A == 255 {
		c.Pixels[idx] = col.B
		c.Pixels[idx+1] = col.G
		c.Pixels[idx+2] = col.R
		c.Pixels[idx+3] = 255
		return
	}
	a := uint32(col.A)
	inv := 255 - a
	c.Pixels[idx] = uint8((uint32(col.B)*a + uint32(c.Pixels[idx])*inv + 127) / 255)
	c.Pixels[idx+1] = uint8((uint32(col.G)*a + uint32(c.Pixels[idx+1])*inv + 127) / 255)
	c.Pixels[idx+2] = uint8((uint32(col.R)*a + uint32(c.Pixels[idx+2])*inv + 127) / 255)
	c.Pixels[idx+3] = 255
}

func (c *Canvas) pixelAt(x, y int) rgba {
	if x < 0 || x >= c.Width || y < 0 || y >= c.Height {
		return rgba{}
	}
	idx := (y*c.Width + x) * 4
	return rgba{R: c.Pixels[idx+2], G: c.Pixels[idx+1], B: c.Pixels[idx], A: c.Pixels[idx+3]}
}

func (c *Canvas) Clear(col rgba) {
	for i := 0; i < len(c.Pixels); i += 4 {
		c.Pixels[i] = col.B
		c.Pixels[i+1] = col.G
		c.Pixels[i+2] = col.R
		c.Pixels[i+3] = 255
	}
	c.dirty = true
}

func clampNonNeg(v, hi int) int {
	if v < 0 {
		return 0
	}
	if v > hi {
		return hi
	}
	return v
}

func (c *Canvas) FillRect(x, y, w, h float64, col rgba) {
	if w <= 0 || h <= 0 || col.A == 0 {
		return
	}
	x0 := clampNonNeg(int(math.Floor(x)), c.Width)
	y0 := clampNonNeg(int(math.Floor(y)), c.Height)
	x1 := clampNonNeg(int(math.Ceil(x+w)), c.Width)
	y1 := clampNonNeg(int(math.Ceil(y+h)), c.Height)
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			c.blendPixel(px, py, col)
		}
	}
	c.dirty = true
}

func (c *Canvas) StrokeRect(x, y, w, h, stroke float64, col rgba) {
	if col.A == 0 {
		return
	}
	if stroke <= 0 {
		stroke = 1
	}
	half := stroke * 0.5
	// Top and bottom edges include corners; left and right edges span between them to avoid double alpha.
	c.FillRect(x-half, y-half, w+stroke, stroke, col)
	c.FillRect(x-half, y+h-half, w+stroke, stroke, col)
	innerH := h - stroke
	if innerH > 0 {
		c.FillRect(x-half, y+half, stroke, innerH, col)
		c.FillRect(x+w-half, y+half, stroke, innerH, col)
	}
	c.dirty = true
}

func (c *Canvas) FillCircle(cx, cy, r float64, col rgba) {
	if r <= 0 || col.A == 0 {
		return
	}
	x0 := clampNonNeg(int(math.Floor(cx-r)), c.Width)
	y0 := clampNonNeg(int(math.Floor(cy-r)), c.Height)
	x1 := clampNonNeg(int(math.Ceil(cx+r)), c.Width)
	y1 := clampNonNeg(int(math.Ceil(cy+r)), c.Height)
	r2 := r * r
	for py := y0; py < y1; py++ {
		dy := float64(py) + 0.5 - cy
		dy2 := dy * dy
		for px := x0; px < x1; px++ {
			dx := float64(px) + 0.5 - cx
			if dx*dx+dy2 <= r2 {
				c.blendPixel(px, py, col)
			}
		}
	}
	c.dirty = true
}

func (c *Canvas) StrokeCircle(cx, cy, r, stroke float64, col rgba) {
	if r <= 0 || col.A == 0 {
		return
	}
	if stroke <= 0 {
		stroke = 1
	}
	rOut := r + stroke*0.5
	rIn := r - stroke*0.5
	if rIn < 0 {
		rIn = 0
	}
	rOut2 := rOut * rOut
	rIn2 := rIn * rIn
	x0 := clampNonNeg(int(math.Floor(cx-rOut)), c.Width)
	y0 := clampNonNeg(int(math.Floor(cy-rOut)), c.Height)
	x1 := clampNonNeg(int(math.Ceil(cx+rOut)), c.Width)
	y1 := clampNonNeg(int(math.Ceil(cy+rOut)), c.Height)
	for py := y0; py < y1; py++ {
		dy := float64(py) + 0.5 - cy
		dy2 := dy * dy
		for px := x0; px < x1; px++ {
			dx := float64(px) + 0.5 - cx
			d2 := dx*dx + dy2
			if d2 <= rOut2 && d2 >= rIn2 {
				c.blendPixel(px, py, col)
			}
		}
	}
	c.dirty = true
}

func (c *Canvas) DrawLine(x1, y1, x2, y2, width float64, col rgba) {
	if col.A == 0 {
		return
	}
	if width < 1 {
		width = 1
	}
	half := width * 0.5
	half2 := half * half
	minX := math.Min(x1, x2) - half - 1
	minY := math.Min(y1, y2) - half - 1
	maxX := math.Max(x1, x2) + half + 1
	maxY := math.Max(y1, y2) + half + 1

	x0 := clampNonNeg(int(math.Floor(minX)), c.Width)
	y0 := clampNonNeg(int(math.Floor(minY)), c.Height)
	xEnd := clampNonNeg(int(math.Ceil(maxX)), c.Width)
	yEnd := clampNonNeg(int(math.Ceil(maxY)), c.Height)

	vx := x2 - x1
	vy := y2 - y1
	len2 := vx*vx + vy*vy

	for py := y0; py < yEnd; py++ {
		cy := float64(py) + 0.5
		for px := x0; px < xEnd; px++ {
			cx := float64(px) + 0.5
			var dist2 float64
			if len2 == 0 {
				dx := cx - x1
				dy := cy - y1
				dist2 = dx*dx + dy*dy
			} else {
				t := ((cx-x1)*vx + (cy-y1)*vy) / len2
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				projX := x1 + t*vx
				projY := y1 + t*vy
				dx := cx - projX
				dy := cy - projY
				dist2 = dx*dx + dy*dy
			}
			if dist2 <= half2 {
				c.blendPixel(px, py, col)
			}
		}
	}
	c.dirty = true
}

func edgeFunc(ax, ay, bx, by, px, py float64) float64 {
	return (px-ax)*(by-ay) - (py-ay)*(bx-ax)
}

func (c *Canvas) FillTriangle(x1, y1, x2, y2, x3, y3 float64, col rgba) {
	if col.A == 0 {
		return
	}
	area := edgeFunc(x1, y1, x2, y2, x3, y3)
	if area == 0 {
		return
	}
	minX := math.Min(x1, math.Min(x2, x3))
	minY := math.Min(y1, math.Min(y2, y3))
	maxX := math.Max(x1, math.Max(x2, x3))
	maxY := math.Max(y1, math.Max(y2, y3))

	x0 := clampNonNeg(int(math.Floor(minX)), c.Width)
	y0 := clampNonNeg(int(math.Floor(minY)), c.Height)
	xEnd := clampNonNeg(int(math.Ceil(maxX)), c.Width)
	yEnd := clampNonNeg(int(math.Ceil(maxY)), c.Height)

	for py := y0; py < yEnd; py++ {
		cy := float64(py) + 0.5
		for px := x0; px < xEnd; px++ {
			cx := float64(px) + 0.5
			w0 := edgeFunc(x2, y2, x3, y3, cx, cy)
			w1 := edgeFunc(x3, y3, x1, y1, cx, cy)
			w2 := edgeFunc(x1, y1, x2, y2, cx, cy)
			if area > 0 {
				if w0 >= 0 && w1 >= 0 && w2 >= 0 {
					c.blendPixel(px, py, col)
				}
			} else {
				if w0 <= 0 && w1 <= 0 && w2 <= 0 {
					c.blendPixel(px, py, col)
				}
			}
		}
	}
	c.dirty = true
}

func (c *Canvas) StrokeTriangle(x1, y1, x2, y2, x3, y3, stroke float64, col rgba) {
	if col.A == 0 {
		return
	}
	if stroke <= 0 {
		stroke = 1
	}
	c.DrawLine(x1, y1, x2, y2, stroke, col)
	c.DrawLine(x2, y2, x3, y3, stroke, col)
	c.DrawLine(x3, y3, x1, y1, stroke, col)
}

func (c *Canvas) DrawLabel(x, y, size float64, text string, col rgba) {
	if size <= 0 || text == "" || col.A == 0 {
		return
	}
	scale := size / desktop.FontCellH
	advance := size * (desktop.FontCellW / desktop.FontCellH)
	topY := y + desktop.FontPadTop*scale
	curX := x
	for _, r := range text {
		glyph := desktop.LookupGlyph(r)
		for row := range desktop.GlyphBitmapH {
			bits := glyph[row]
			if bits == 0 {
				continue
			}
			py := topY + float64(row)*scale
			for colIdx := range desktop.GlyphBitmapW {
				if (bits & (1 << (desktop.GlyphBitmapW - 1 - colIdx))) != 0 {
					px := curX + float64(colIdx)*scale
					c.FillRect(px, py, scale, scale, col)
				}
			}
		}
		curX += advance
	}
	c.dirty = true
}

func readF64LE(b []byte, off int) float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(b[off : off+8]))
}

func readShapeBlend(buf []byte, off int) (float64, bool) {
	a := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[off : off+4])))
	return a, buf[off+4] == 1
}

func (c *Canvas) renderShapeOp(buf []byte, off int, readStr func(ptr, length uint32) string) (int, error) {
	if off >= len(buf) {
		return off, errors.New("shape op buffer truncated")
	}
	op := buf[off]
	off++
	switch op {
	case 1: // circle: 4x f64 + 1x u8 + 2x u32 + f32 + u8 = 46 bytes
		if off+46 > len(buf) {
			return off, errors.New("circle op truncated")
		}
		x := readF64LE(buf, off)
		y := readF64LE(buf, off+8)
		size := readF64LE(buf, off+16)
		stroke := readF64LE(buf, off+24)
		filled := buf[off+32] != 0
		cp := binary.LittleEndian.Uint32(buf[off+33 : off+37])
		cl := binary.LittleEndian.Uint32(buf[off+37 : off+41])
		alpha, add := readShapeBlend(buf, off+41)
		off += 46
		col := desktop.ApplyAlpha(resolveColor(readStr(cp, cl)), alpha)
		c.additive = add
		if filled {
			c.FillCircle(x, y, size, col)
		} else {
			c.StrokeCircle(x, y, size, stroke, col)
		}
		c.additive = false
	case 2: // box: 5x f64 + 1x u8 + 2x u32 + f32 + u8 = 54 bytes
		if off+54 > len(buf) {
			return off, errors.New("box op truncated")
		}
		x := readF64LE(buf, off)
		y := readF64LE(buf, off+8)
		w := readF64LE(buf, off+16)
		h := readF64LE(buf, off+24)
		stroke := readF64LE(buf, off+32)
		filled := buf[off+40] != 0
		cp := binary.LittleEndian.Uint32(buf[off+41 : off+45])
		cl := binary.LittleEndian.Uint32(buf[off+45 : off+49])
		alpha, add := readShapeBlend(buf, off+49)
		off += 54
		col := desktop.ApplyAlpha(resolveColor(readStr(cp, cl)), alpha)
		c.additive = add
		if filled {
			c.FillRect(x, y, w, h, col)
		} else {
			c.StrokeRect(x, y, w, h, stroke, col)
		}
		c.additive = false
	case 3: // line: 5x f64 + 2x u32 + f32 + u8 = 53 bytes
		if off+53 > len(buf) {
			return off, errors.New("line op truncated")
		}
		x1 := readF64LE(buf, off)
		y1 := readF64LE(buf, off+8)
		x2 := readF64LE(buf, off+16)
		y2 := readF64LE(buf, off+24)
		w := readF64LE(buf, off+32)
		cp := binary.LittleEndian.Uint32(buf[off+40 : off+44])
		cl := binary.LittleEndian.Uint32(buf[off+44 : off+48])
		alpha, add := readShapeBlend(buf, off+48)
		off += 53
		col := desktop.ApplyAlpha(resolveColor(readStr(cp, cl)), alpha)
		c.additive = add
		c.DrawLine(x1, y1, x2, y2, w, col)
		c.additive = false
	case 4: // triangle: 7x f64 + 1x u8 + 2x u32 + f32 + u8 = 70 bytes
		if off+70 > len(buf) {
			return off, errors.New("triangle op truncated")
		}
		x1 := readF64LE(buf, off)
		y1 := readF64LE(buf, off+8)
		x2 := readF64LE(buf, off+16)
		y2 := readF64LE(buf, off+24)
		x3 := readF64LE(buf, off+32)
		y3 := readF64LE(buf, off+40)
		stroke := readF64LE(buf, off+48)
		filled := buf[off+56] != 0
		cp := binary.LittleEndian.Uint32(buf[off+57 : off+61])
		cl := binary.LittleEndian.Uint32(buf[off+61 : off+65])
		alpha, add := readShapeBlend(buf, off+65)
		off += 70
		col := desktop.ApplyAlpha(resolveColor(readStr(cp, cl)), alpha)
		c.additive = add
		if filled {
			c.FillTriangle(x1, y1, x2, y2, x3, y3, col)
		} else {
			c.StrokeTriangle(x1, y1, x2, y2, x3, y3, stroke, col)
		}
		c.additive = false
	case 5: // label: 3x f64 + 4x u32 + 1x u8 = 41 bytes
		if off+41 > len(buf) {
			return off, errors.New("label op truncated")
		}
		x := readF64LE(buf, off)
		y := readF64LE(buf, off+8)
		size := readF64LE(buf, off+16)
		tp := binary.LittleEndian.Uint32(buf[off+24 : off+28])
		tl := binary.LittleEndian.Uint32(buf[off+28 : off+32])
		cp := binary.LittleEndian.Uint32(buf[off+32 : off+36])
		cl := binary.LittleEndian.Uint32(buf[off+36 : off+40])
		off += 41
		text := readStr(tp, tl)
		col := resolveColor(readStr(cp, cl))
		c.DrawLabel(x, y, size, text, col)
	case 6: // sprite: 4xf32 + u32 + 2xu16 + f32 + u8 = 29 bytes
		if off+29 > len(buf) {
			return off, errors.New("sprite op truncated")
		}
		sp := desktop.SpriteQuad{
			X:       math.Float32frombits(binary.LittleEndian.Uint32(buf[off : off+4])),
			Y:       math.Float32frombits(binary.LittleEndian.Uint32(buf[off+4 : off+8])),
			Width:   math.Float32frombits(binary.LittleEndian.Uint32(buf[off+8 : off+12])),
			Height:  math.Float32frombits(binary.LittleEndian.Uint32(buf[off+12 : off+16])),
			Texture: binary.LittleEndian.Uint32(buf[off+16 : off+20]),
			Frame:   binary.LittleEndian.Uint16(buf[off+20 : off+22]),
			Frames:  binary.LittleEndian.Uint16(buf[off+22 : off+24]),
			Alpha:   math.Float32frombits(binary.LittleEndian.Uint32(buf[off+24 : off+28])),
			Add:     buf[off+28] == 1,
		}
		off += 29
		c.DrawSprite(sp)
	case 7: // polygon: stroke(f64) + style(u8) + color(2xu32) + alpha(f32) + blend(u8) + count(u32) + count*(f64,f64)
		pts, stroke, filled, col, add, nextOff, ok := decodePolygonOp(buf, off, readStr)
		if !ok {
			return nextOff, errors.New("polygon op truncated")
		}
		off = nextOff
		c.additive = add
		if filled && len(pts) >= 3 {
			poly, tris := desktop.TriangulatePolygon2D(pts)
			for _, t := range tris {
				a, b, d := poly[t[0]], poly[t[1]], poly[t[2]]
				c.FillTriangle(a.X, a.Y, b.X, b.Y, d.X, d.Y, col)
			}
		} else if !filled && len(pts) >= 2 {
			for i := range pts {
				a, b := pts[i], pts[(i+1)%len(pts)]
				c.DrawLine(a.X, a.Y, b.X, b.Y, stroke, col)
			}
		}
		c.additive = false
	default:
		return off, errors.New("unknown shape opcode")
	}
	return off, nil
}

func decodePolygonOp(buf []byte, off int, readStr func(ptr, length uint32) string) ([]desktop.Vec2, float64, bool, rgba, bool, int, bool) {
	if off+26 > len(buf) {
		return nil, 0, false, rgba{}, false, off, false
	}
	stroke := readF64LE(buf, off)
	filled := buf[off+8] != 0
	cp := binary.LittleEndian.Uint32(buf[off+9 : off+13])
	cl := binary.LittleEndian.Uint32(buf[off+13 : off+17])
	alpha, add := readShapeBlend(buf, off+17)
	cnt := int(binary.LittleEndian.Uint32(buf[off+22 : off+26]))
	off += 26
	if cnt < 0 || off+cnt*16 > len(buf) {
		return nil, 0, false, rgba{}, false, off, false
	}
	pts := make([]desktop.Vec2, cnt)
	for i := range cnt {
		pts[i] = desktop.Vec2{X: readF64LE(buf, off), Y: readF64LE(buf, off+8)}
		off += 16
	}
	col := desktop.ApplyAlpha(resolveColor(readStr(cp, cl)), alpha)
	return pts, stroke, filled, col, add, off, true
}

// BlitGrid unpacks a flat row-major f64 grid of packed RGB values (r*65536 + g*256 + b,
// ignoring NaN) and scales it with bilinear interpolation into the top-down BGRA framebuffer.
func (c *Canvas) BlitGrid(raw []byte, srcW, srcH int) {
	if c == nil || srcW < 1 || srcH < 1 || c.Width < 1 || c.Height < 1 {
		return
	}
	totalSrc := srcW * srcH
	if srcW > len(raw)/8 || len(raw) < totalSrc*8 {
		return
	}
	if len(c.blitR) < totalSrc {
		c.blitR = make([]float64, totalSrc)
		c.blitG = make([]float64, totalSrc)
		c.blitB = make([]float64, totalSrc)
	}
	for i := range totalSrc {
		fv := math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8 : i*8+8]))
		rgb := 0
		if !math.IsNaN(fv) {
			rgb = int(fv)
		}
		c.blitR[i] = float64((rgb >> 16) & 0xff)
		c.blitG[i] = float64((rgb >> 8) & 0xff)
		c.blitB[i] = float64(rgb & 0xff)
	}

	dstW, dstH := c.Width, c.Height
	x0s := make([]int, dstW)
	x1s := make([]int, dstW)
	txs := make([]float64, dstW)
	for dx := range dstW {
		fx := (float64(dx)+0.5)*float64(srcW)/float64(dstW) - 0.5
		if fx < 0 {
			fx = 0
		} else if fx > float64(srcW-1) {
			fx = float64(srcW - 1)
		}
		x0 := int(fx)
		x1 := min(srcW-1, x0+1)
		x0s[dx] = x0
		x1s[dx] = x1
		txs[dx] = fx - float64(x0)
	}

	for dy := range dstH {
		fy := (float64(dy)+0.5)*float64(srcH)/float64(dstH) - 0.5
		if fy < 0 {
			fy = 0
		} else if fy > float64(srcH-1) {
			fy = float64(srcH - 1)
		}
		y0 := int(fy)
		y1 := min(srcH-1, y0+1)
		ty := fy - float64(y0)
		ity := 1.0 - ty
		row0 := y0 * srcW
		row1 := y1 * srcW
		dstRow := dy * dstW * 4
		for dx := range dstW {
			x0, x1, tx := x0s[dx], x1s[dx], txs[dx]
			itx := 1.0 - tx
			w00 := itx * ity
			w10 := tx * ity
			w01 := itx * ty
			w11 := tx * ty
			i00, i10, i01, i11 := row0+x0, row0+x1, row1+x0, row1+x1
			r := c.blitR[i00]*w00 + c.blitR[i10]*w10 + c.blitR[i01]*w01 + c.blitR[i11]*w11
			g := c.blitG[i00]*w00 + c.blitG[i10]*w10 + c.blitG[i01]*w01 + c.blitG[i11]*w11
			b := c.blitB[i00]*w00 + c.blitB[i10]*w10 + c.blitB[i01]*w01 + c.blitB[i11]*w11
			pi := dstRow + dx*4
			c.Pixels[pi] = byte(b)
			c.Pixels[pi+1] = byte(g)
			c.Pixels[pi+2] = byte(r)
			c.Pixels[pi+3] = 255
		}
	}
	c.dirty = true
}

// DrawShape decodes a single serialized shape op and draws it onto the canvas.
func (c *Canvas) DrawShape(buf []byte, readStr func(ptr, length uint32) string) error {
	_, err := c.renderShapeOp(buf, 0, readStr)
	return err
}
