package main

import (
	"encoding/binary"
	"math"
)

type hostVec3 struct {
	x, y, z float64
}

type hostLight struct {
	pos       hostVec3
	r, g, b   float64
	intensity float64
}

func hostVecSub(a, b hostVec3) hostVec3 {
	return hostVec3{a.x - b.x, a.y - b.y, a.z - b.z}
}

func hostVecCross(a, b hostVec3) hostVec3 {
	return hostVec3{
		a.y*b.z - a.z*b.y,
		a.z*b.x - a.x*b.z,
		a.x*b.y - a.y*b.x,
	}
}

func hostVecDot(a, b hostVec3) float64 {
	return a.x*b.x + a.y*b.y + a.z*b.z
}

func hostVecNorm(a hostVec3) hostVec3 {
	l := math.Sqrt(hostVecDot(a, a))
	if l < 1e-9 {
		return hostVec3{0, 1, 0}
	}
	return hostVec3{a.x / l, a.y / l, a.z / l}
}

func readF32LE(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4])))
}

func readU32LE(b []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}

func hostWorldToCamera(p, camPos hostVec3, cy, sy, cp, sp, cr, sr float64) hostVec3 {
	dx := p.x - camPos.x
	dy := p.y - camPos.y
	dz := p.z - camPos.z

	x1 := dx*cy - dz*sy
	z1 := dx*sy + dz*cy
	y1 := dy

	y2 := y1*cp - z1*sp
	z2 := y1*sp + z1*cp
	x2 := x1

	x3 := x2*cr - y2*sr
	y3 := x2*sr + y2*cr
	return hostVec3{x3, y3, z2}
}

func hostClipNearPlane(a, b, c hostVec3, nearZ float64) []hostVec3 {
	in := [3]hostVec3{a, b, c}
	out := make([]hostVec3, 0, 4)
	prev := in[2]
	prevIn := prev.z >= nearZ
	for _, cur := range in {
		curIn := cur.z >= nearZ
		if curIn != prevIn {
			t := (nearZ - prev.z) / (cur.z - prev.z)
			out = append(out, hostVec3{
				x: prev.x + (cur.x-prev.x)*t,
				y: prev.y + (cur.y-prev.y)*t,
				z: nearZ,
			})
		}
		if curIn {
			out = append(out, cur)
		}
		prev = cur
		prevIn = curIn
	}
	return out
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

func (c *Canvas) rasterizeHostTri(focal float64, va, vb, vc hostVec3, litR, litG, litB, baseR, baseG, baseB float64) {
	fbW, fbH := c.Width, c.Height
	ax := float64(fbW)*0.5 + (va.x/va.z)*focal
	ay := float64(fbH)*0.5 - (va.y/va.z)*focal
	bx := float64(fbW)*0.5 + (vb.x/vb.z)*focal
	by := float64(fbH)*0.5 - (vb.y/vb.z)*focal
	cx := float64(fbW)*0.5 + (vc.x/vc.z)*focal
	cyS := float64(fbH)*0.5 - (vc.y/vc.z)*focal

	area := (bx-ax)*(cyS-ay) - (by-ay)*(cx-ax)
	if math.Abs(area) < 1e-4 {
		return
	}
	minX := max(0, int(math.Floor(math.Min(ax, math.Min(bx, cx)))))
	maxX := min(fbW-1, int(math.Ceil(math.Max(ax, math.Max(bx, cx)))))
	minY := max(0, int(math.Floor(math.Min(ay, math.Min(by, cyS)))))
	maxY := min(fbH-1, int(math.Ceil(math.Max(ay, math.Max(by, cyS)))))

	const edgeEps = -1e-4
	invArea := 1.0 / area
	invZa, invZb, invZc := 1.0/va.z, 1.0/vb.z, 1.0/vc.z

	for py := minY; py <= maxY; py++ {
		fy := float64(py) + 0.5
		rowOff := py * fbW
		for px := minX; px <= maxX; px++ {
			fx := float64(px) + 0.5
			w0 := ((bx-fx)*(cyS-fy) - (by-fy)*(cx-fx)) * invArea
			w1 := ((cx-fx)*(ay-fy) - (cyS-fy)*(ax-fx)) * invArea
			w2 := 1.0 - w0 - w1
			if w0 < edgeEps || w1 < edgeEps || w2 < edgeEps {
				continue
			}
			invZ := w0*invZa + w1*invZb + w2*invZc
			if invZ <= 0 {
				continue
			}
			z := 1.0 / invZ
			idx := rowOff + px
			if z >= c.zbuf[idx] {
				continue
			}
			c.zbuf[idx] = z
			fog := math.Exp(-z * 0.055)
			rr := min(1.0, 0.04*(1-fog)+(baseR*litR)*fog)
			gg := min(1.0, 0.055*(1-fog)+(baseG*litG)*fog)
			bb := min(1.0, 0.095*(1-fog)+(baseB*litB)*fog)
			pi := idx * 4
			c.Pixels[pi] = byte(bb * 255)
			c.Pixels[pi+1] = byte(gg * 255)
			c.Pixels[pi+2] = byte(rr * 255)
			c.Pixels[pi+3] = 255
		}
	}
}

func decodeHostLights(buf []byte, off, lightCount int, readStr func(ptr, length uint32) string) []hostLight {
	lights := make([]hostLight, 0, lightCount)
	for range lightCount {
		if off+24 > len(buf) {
			break
		}
		l := hostLight{
			pos:       hostVec3{readF32LE(buf, off), readF32LE(buf, off+4), readF32LE(buf, off+8)},
			intensity: readF32LE(buf, off+12),
			r:         1, g: 1, b: 1,
		}
		clr := resolveColor(readStr(readU32LE(buf, off+16), readU32LE(buf, off+20)))
		l.r, l.g, l.b = float64(clr.R)/255.0, float64(clr.G)/255.0, float64(clr.B)/255.0
		lights = append(lights, l)
		off += 24
	}
	return lights
}

// RasterMesh decodes the compact wire format emitted by emitRasterMeshHelper and rasterizes
// triangles into the desktop BGRA framebuffer using the exact camera, lighting, and fog model
// of internal/ease/screen_mesh3d.go.
func (c *Canvas) RasterMesh(buf []byte, readStr func(ptr, length uint32) string) {
	if c == nil || len(buf) < 36 || c.Width < 1 || c.Height < 1 {
		return
	}
	camPos := hostVec3{readF32LE(buf, 0), readF32LE(buf, 4), readF32LE(buf, 8)}
	yaw := readF32LE(buf, 12)
	pitch := readF32LE(buf, 16)
	roll := readF32LE(buf, 20)
	fovDeg := readF32LE(buf, 24)
	if fovDeg <= 1 || fovDeg >= 179 {
		fovDeg = 70
	}
	triCount := int(readU32LE(buf, 28))
	lightCount := int(readU32LE(buf, 32))
	if triCount < 0 || lightCount < 0 || 36+triCount*44+lightCount*24 > len(buf) {
		return
	}

	totalPix := c.Width * c.Height
	if len(c.zbuf) < totalPix {
		c.zbuf = make([]float64, totalPix)
	}
	for i := range totalPix {
		c.zbuf[i] = math.MaxFloat64
	}

	focal := (float64(c.Height) * 0.5) / math.Tan((fovDeg*math.Pi/180.0)*0.5)
	cy, sy := math.Cos(yaw), math.Sin(yaw)
	cp, sp := math.Cos(pitch), math.Sin(pitch)
	cr, sr := math.Cos(roll), math.Sin(roll)
	sunDir := hostVecNorm(hostVec3{0.45, 0.80, 0.35})
	const nearZ = 0.15

	lightsOff := 36 + triCount*44
	lights := decodeHostLights(buf, lightsOff, lightCount, readStr)

	off := 36
	for range triCount {
		a := hostVec3{readF32LE(buf, off), readF32LE(buf, off+4), readF32LE(buf, off+8)}
		b := hostVec3{readF32LE(buf, off+12), readF32LE(buf, off+16), readF32LE(buf, off+20)}
		cv := hostVec3{readF32LE(buf, off+24), readF32LE(buf, off+28), readF32LE(buf, off+32)}
		clr := resolveColor(readStr(readU32LE(buf, off+36), readU32LE(buf, off+40)))
		off += 44

		ca := hostWorldToCamera(a, camPos, cy, sy, cp, sp, cr, sr)
		cb := hostWorldToCamera(b, camPos, cy, sy, cp, sp, cr, sr)
		cc := hostWorldToCamera(cv, camPos, cy, sy, cp, sp, cr, sr)
		if ca.z < nearZ && cb.z < nearZ && cc.z < nearZ {
			continue
		}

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

		poly := hostClipNearPlane(ca, cb, cc, nearZ)
		for ti := 1; ti+1 < len(poly); ti++ {
			c.rasterizeHostTri(focal, poly[0], poly[ti], poly[ti+1], litR, litG, litB, baseR, baseG, baseB)
		}
	}
	c.dirty = true
}
