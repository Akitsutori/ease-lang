package ease

import (
	"math"

	"ease-lang/internal/desktop"
)

// Generic pure-math 3D triangle rasterizer with per-pixel Z-buffer and point lighting.
// Zero game-specific logic: accepts arbitrary Ease `screen.Mesh3D` and `screen.Camera3D`.

type meshVec3 struct {
	x, y, z float64
}

type meshLight struct {
	pos       meshVec3
	r, g, b   float64
	intensity float64
}

func meshSub(a, b meshVec3) meshVec3 {
	return meshVec3{a.x - b.x, a.y - b.y, a.z - b.z}
}

func meshCross(a, b meshVec3) meshVec3 {
	return meshVec3{
		a.y*b.z - a.z*b.y,
		a.z*b.x - a.x*b.z,
		a.x*b.y - a.y*b.x,
	}
}

func meshDot(a, b meshVec3) float64 {
	return a.x*b.x + a.y*b.y + a.z*b.z
}

func meshNorm(a meshVec3) meshVec3 {
	l := math.Sqrt(meshDot(a, a))
	if l < 1e-9 {
		return meshVec3{0, 1, 0}
	}
	return meshVec3{a.x / l, a.y / l, a.z / l}
}

func readMeshVec3(rec *RecordValue, field string) meshVec3 {
	if pr, ok := rec.Fields[field].(*RecordValue); ok && pr != nil {
		x, _ := pr.Fields["x"].(float64)
		y, _ := pr.Fields["y"].(float64)
		z, _ := pr.Fields["z"].(float64)
		return meshVec3{x, y, z}
	}
	return meshVec3{}
}

func clipTriNearPlane(a, b, c meshVec3, nearZ float64) []meshVec3 {
	in := [3]meshVec3{a, b, c}
	out := make([]meshVec3, 0, 4)
	prev := in[2]
	prevIn := prev.z >= nearZ
	for _, cur := range in {
		curIn := cur.z >= nearZ
		if curIn != prevIn {
			t := (nearZ - prev.z) / (cur.z - prev.z)
			out = append(out, meshVec3{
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

func worldToCamera(p, camPos meshVec3, cy, sy, cp, sp, cr, sr float64) meshVec3 {
	dx := p.x - camPos.x
	dy := p.y - camPos.y
	dz := p.z - camPos.z

	// Yaw around Y axis
	x1 := dx*cy - dz*sy
	z1 := dx*sy + dz*cy
	y1 := dy

	// Pitch around X axis
	y2 := y1*cp - z1*sp
	z2 := y1*sp + z1*cp
	x2 := x1

	// Roll around Z axis
	x3 := x2*cr - y2*sr
	y3 := x2*sr + y2*cr
	return meshVec3{x3, y3, z2}
}

func readMeshLights(meshRec *RecordValue) []meshLight {
	var lights []meshLight
	lv, ok := meshRec.Fields["lights"].(*SequenceValue)
	if !ok {
		return lights
	}
	lv.ForEach(func(_ int, item Value) bool {
		lr, ok := item.(*RecordValue)
		if !ok {
			return true
		}
		l := meshLight{pos: readMeshVec3(lr, "position"), r: 1, g: 1, b: 1, intensity: 1}
		if cs, ok := lr.Fields["color"].(string); ok {
			c := parseColor(cs)
			l.r, l.g, l.b = float64(c.R)/255.0, float64(c.G)/255.0, float64(c.B)/255.0
		}
		if iv, ok := lr.Fields["intensity"].(float64); ok {
			l.intensity = iv
		}
		lights = append(lights, l)
		return true
	})
	return lights
}

func rasterizeClippedTri(pix []byte, zbuf []float64, fbW, fbH int, focal float64, va, vb, vc meshVec3, litR, litG, litB, baseR, baseG, baseB float64) {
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
			idx := py*fbW + px
			if z >= zbuf[idx] {
				continue
			}
			zbuf[idx] = z
			fog := math.Exp(-z * 0.055)
			rr := min(1.0, 0.04*(1-fog)+(baseR*litR)*fog)
			gg := min(1.0, 0.055*(1-fog)+(baseG*litG)*fog)
			bb := min(1.0, 0.095*(1-fog)+(baseB*litB)*fog)
			pi := idx * 4
			pix[pi] = byte(rr * 255)
			pix[pi+1] = byte(gg * 255)
			pix[pi+2] = byte(bb * 255)
			pix[pi+3] = 255
		}
	}
}

func buildDesktopMesh3D(meshRec, camRec *RecordValue) *screenMesh3D {
	camPos := readMeshVec3(camRec, "position")
	yaw, _ := camRec.Fields["yaw"].(float64)
	pitch, _ := camRec.Fields["pitch"].(float64)
	roll, _ := camRec.Fields["roll"].(float64)
	fovDeg, ok := camRec.Fields["fov"].(float64)
	if !ok || fovDeg <= 1 || fovDeg >= 179 {
		fovDeg = 70
	}
	lights := readMeshLights(meshRec)
	dLights := make([]desktop.Mesh3DLight, len(lights))
	for i, l := range lights {
		dLights[i] = desktop.Mesh3DLight{
			Pos:       desktop.Vec3{X: l.pos.x, Y: l.pos.y, Z: l.pos.z},
			R:         l.r,
			G:         l.g,
			B:         l.b,
			Intensity: l.intensity,
		}
	}
	var dTris []desktop.Mesh3DTri
	if tv, ok := meshRec.Fields["triangles"].(*SequenceValue); ok {
		dTris = make([]desktop.Mesh3DTri, 0, tv.Len())
		tv.ForEach(func(_ int, item Value) bool {
			tr, ok := item.(*RecordValue)
			if !ok {
				return true
			}
			a := readMeshVec3(tr, "start")
			b := readMeshVec3(tr, "middle")
			c := readMeshVec3(tr, "finish")
			col := desktop.RGBA{R: 217, G: 217, B: 217, A: 255}
			if cs, ok := tr.Fields["color"].(string); ok {
				clr := parseColor(cs)
				col = desktop.RGBA{R: clr.R, G: clr.G, B: clr.B, A: clr.A}
			}
			dTris = append(dTris, desktop.Mesh3DTri{
				A:     desktop.Vec3{X: a.x, Y: a.y, Z: a.z},
				B:     desktop.Vec3{X: b.x, Y: b.y, Z: b.z},
				C:     desktop.Vec3{X: c.x, Y: c.y, Z: c.z},
				Color: col,
			})
			return true
		})
	}
	return &screenMesh3D{
		Tris:   dTris,
		Lights: dLights,
		Cam: desktop.Camera3D{
			Pos:    desktop.Vec3{X: camPos.x, Y: camPos.y, Z: camPos.z},
			Yaw:    yaw,
			Pitch:  pitch,
			Roll:   roll,
			FOVDeg: fovDeg,
		},
	}
}

func (ev *Evaluator) execScreenRaster(args []Value, line, col int) error {
	winRec, ok1 := args[0].(*RecordValue)
	meshRec, ok2 := args[1].(*RecordValue)
	camRec, ok3 := args[2].(*RecordValue)
	if !ok1 || !ok2 || !ok3 {
		return newError("RuntimeError", line, col, ev.source, "screen:raster requires (Screen, Mesh3D, Camera3D) records", "")
	}
	if ev.headlessScreen && ev.rt.runDebug == nil {
		return nil
	}

	if !ev.headlessScreen && ev.rt.runDebug == nil {
		ev.rt.screenMu.Lock()
		if !ev.rt.hasPendingScene {
			ev.rt.pendingScene = screenScene{Background: "#0a0e18"}
			ev.rt.hasPendingScene = true
		}
		ev.rt.pendingScene.Mesh3D = buildDesktopMesh3D(meshRec, camRec)
		if ev.rt.activeScreen == nil {
			ev.rt.activeScreen = startScreenSession(parseScreenConfig(winRec), ev.rt.screenEvents)
		}
		ev.rt.screenMu.Unlock()
		return nil
	}

	const fbW = 480
	const fbH = 270
	pix := make([]byte, fbW*fbH*4)
	zbuf := make([]float64, fbW*fbH)
	for i := range zbuf {
		zbuf[i] = math.MaxFloat64
	}
	// Deep neutral sky/void background
	for i := 0; i < len(pix); i += 4 {
		pix[i] = 10
		pix[i+1] = 14
		pix[i+2] = 24
		pix[i+3] = 255
	}

	camPos := readMeshVec3(camRec, "position")
	yaw, _ := camRec.Fields["yaw"].(float64)
	pitch, _ := camRec.Fields["pitch"].(float64)
	roll, _ := camRec.Fields["roll"].(float64)
	fovDeg, ok := camRec.Fields["fov"].(float64)
	if !ok || fovDeg <= 1 || fovDeg >= 179 {
		fovDeg = 70
	}
	focal := (float64(fbH) * 0.5) / math.Tan((fovDeg*math.Pi/180.0)*0.5)

	cy, sy := math.Cos(yaw), math.Sin(yaw)
	cp, sp := math.Cos(pitch), math.Sin(pitch)
	cr, sr := math.Cos(roll), math.Sin(roll)

	lights := readMeshLights(meshRec)

	sunDir := meshNorm(meshVec3{0.45, 0.80, 0.35})
	const nearZ = 0.15

	if tv, ok := meshRec.Fields["triangles"].(*SequenceValue); ok {
		tv.ForEach(func(_ int, item Value) bool {
			tr, ok := item.(*RecordValue)
			if !ok {
				return true
			}
			a := readMeshVec3(tr, "start")
			b := readMeshVec3(tr, "middle")
			c := readMeshVec3(tr, "finish")

			ca := worldToCamera(a, camPos, cy, sy, cp, sp, cr, sr)
			cb := worldToCamera(b, camPos, cy, sy, cp, sp, cr, sr)
			cc := worldToCamera(c, camPos, cy, sy, cp, sp, cr, sr)
			if ca.z < nearZ && cb.z < nearZ && cc.z < nearZ {
				return true
			}

			// Base albedo + flat normal lighting (computed in world space before clipping)
			baseR, baseG, baseB := 0.85, 0.85, 0.85
			if cs, ok := tr.Fields["color"].(string); ok {
				clr := parseColor(cs)
				baseR = float64(clr.R) / 255.0
				baseG = float64(clr.G) / 255.0
				baseB = float64(clr.B) / 255.0
			}
			n := meshNorm(meshCross(meshSub(b, a), meshSub(c, a)))
			center := meshVec3{(a.x + b.x + c.x) / 3.0, (a.y + b.y + c.y) / 3.0, (a.z + b.z + c.z) / 3.0}
			ndotl := math.Abs(meshDot(n, sunDir))
			litR := 0.22 + 0.55*ndotl
			litG := 0.24 + 0.55*ndotl
			litB := 0.30 + 0.55*ndotl

			for _, l := range lights {
				dv := meshSub(l.pos, center)
				d2 := meshDot(dv, dv)
				if d2 < 250 {
					d := math.Sqrt(d2)
					att := l.intensity / (1.0 + d2*0.18)
					if d > 1e-5 {
						lDir := meshVec3{dv.x / d, dv.y / d, dv.z / d}
						att *= (0.35 + 0.65*math.Abs(meshDot(n, lDir)))
					}
					litR += l.r * att
					litG += l.g * att
					litB += l.b * att
				}
			}

			poly := clipTriNearPlane(ca, cb, cc, nearZ)
			for ti := 1; ti+1 < len(poly); ti++ {
				rasterizeClippedTri(pix, zbuf, fbW, fbH, focal, poly[0], poly[ti], poly[ti+1], litR, litG, litB, baseR, baseG, baseB)
			}
			return true
		})
	}

	ev.rt.screenMu.Lock()
	if !ev.rt.hasPendingScene {
		ev.rt.pendingScene = screenScene{Background: "#0a0e18"}
		ev.rt.hasPendingScene = true
	}
	ev.rt.pendingScene.Blit = &screenBlit{Width: fbW, Height: fbH, Pixels: pix, Depth: zbuf}
	if !ev.headlessScreen && ev.rt.activeScreen == nil {
		ev.rt.activeScreen = startScreenSession(parseScreenConfig(winRec), ev.rt.screenEvents)
	}
	ev.rt.screenMu.Unlock()
	return nil
}
