package ease

import "math"

const (
	camInvPio2 = 6.36619772367581382433e-01
	camPio2Hi  = 1.57079632673412561417e+00
	camPio2Lo  = 6.07710050650619224932e-11

	camS1 = -1.66666666666666324348e-01
	camS2 = 8.33333333332248946124e-03
	camS3 = -1.98412698298579493134e-04
	camS4 = 2.75573137070700676789e-06
	camS5 = -2.50507602534068634195e-08
	camS6 = 1.58969099521155010221e-10

	camC1 = 4.16666666666666019037e-02
	camC2 = -1.38888888888741095749e-03
	camC3 = 2.48015872894767294178e-05
	camC4 = -2.75573143513906633035e-07
	camC5 = 2.08757232129817482790e-09
	camC6 = -1.13596475577881948265e-11
)

func camKSin(x float64) float64 {
	z := x * x
	v := z * x
	r := camS2 + float64(z*(camS3+float64(z*(camS4+float64(z*(camS5+float64(z*camS6)))))))
	return x + float64(v*(camS1+float64(z*r)))
}

func camKCos(x float64) float64 {
	z := x * x
	r := z * (camC1 + float64(z*(camC2+float64(z*(camC3+float64(z*(camC4+float64(z*(camC5+float64(z*camC6))))))))))
	hz := 0.5 * z
	w := 1.0 - hz
	return w + (((1.0 - w) - hz) + float64(z*r))
}

func camTrig(x float64, wantCos bool) float64 {
	k := math.RoundToEven(x * camInvPio2)
	r := (x - float64(k*camPio2Hi)) - float64(k*camPio2Lo)
	q := k - float64(4.0*math.Floor(k*0.25))
	if wantCos {
		q = q + 1.0
		if q == 4.0 {
			q = 0.0
		}
	}
	switch q {
	case 0.0:
		return camKSin(r)
	case 1.0:
		return camKCos(r)
	case 2.0:
		return -camKSin(r)
	case 3.0:
		return -camKCos(r)
	default:
		return math.NaN()
	}
}

func screenAimVec(yaw, pitch float64) (float64, float64, float64) {
	sy, cy := camTrig(yaw, false), camTrig(yaw, true)
	sp, cp := camTrig(pitch, false), camTrig(pitch, true)
	return -sy * cp, sp, -cy * cp
}

func screenProjectXY(camPos [3]float64, yaw, pitch, roll, fov, w, h float64, p [3]float64) (float64, float64) {
	sy, cy := camTrig(yaw, false), camTrig(yaw, true)
	sp, cp := camTrig(pitch, false), camTrig(pitch, true)
	sr, cr := camTrig(roll, false), camTrig(roll, true)

	dx := p[0] - camPos[0]
	dy := p[1] - camPos[1]
	dz := p[2] - camPos[2]

	x1 := float64(dx*cy) - float64(dz*sy)
	z1 := float64(dx*sy) + float64(dz*cy)
	y1 := dy

	y2 := float64(y1*cp) + float64(z1*sp)
	z2 := -float64(y1*sp) + float64(z1*cp)

	x3 := float64(x1*cr) + float64(y2*sr)
	y3 := -float64(x1*sr) + float64(y2*cr)

	depth := -z2
	if !(depth > 0.15) {
		return -10000, -10000
	}
	half := ((fov * math.Pi) / 180.0) * 0.5
	focal := (h * 0.5) / (camTrig(half, false) / camTrig(half, true))
	return w*0.5 + float64((x3/depth)*focal), h*0.5 - float64((y3/depth)*focal)
}

func readPoint3DArr(rec *RecordValue) [3]float64 {
	if rec == nil {
		return [3]float64{}
	}
	x, _ := rec.Fields["x"].(float64)
	y, _ := rec.Fields["y"].(float64)
	z, _ := rec.Fields["z"].(float64)
	return [3]float64{x, y, z}
}

func readCamera3DParams(camRec *RecordValue) (pos [3]float64, yaw, pitch, roll, fov float64) {
	fov = 70
	if posRec, ok := camRec.Fields["position"].(*RecordValue); ok {
		pos = readPoint3DArr(posRec)
	}
	yaw, _ = camRec.Fields["yaw"].(float64)
	pitch, _ = camRec.Fields["pitch"].(float64)
	roll, _ = camRec.Fields["roll"].(float64)
	if fv, ok := camRec.Fields["fov"].(float64); ok && fv > 0 {
		fov = fv
	}
	return pos, yaw, pitch, roll, fov
}

func (ev *Evaluator) execScreenCamera(name string, args []Value, line, col int) (Value, bool, error) {
	if name == "screen_aim" {
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_aim takes 1 argument (Camera3D)", "")
		}
		camRec, ok := args[0].(*RecordValue)
		if !ok {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_aim expects a Camera3D record", "")
		}
		_, yaw, pitch, _, _ := readCamera3DParams(camRec)
		ax, ay, az := screenAimVec(yaw, pitch)
		return &RecordValue{
			TypeName: "Point3D",
			Fields:   map[string]Value{"x": ax, "y": ay, "z": az},
			Order:    []string{"x", "y", "z"},
		}, true, nil
	}
	if len(args) != 3 {
		return nil, true, newError("RuntimeError", line, col, ev.source, "screen_project takes 3 arguments (Camera3D, Screen, Point3D)", "")
	}
	camRec, ok1 := args[0].(*RecordValue)
	scrRec, ok2 := args[1].(*RecordValue)
	ptRec, ok3 := args[2].(*RecordValue)
	if !ok1 || !ok2 || !ok3 {
		return nil, true, newError("RuntimeError", line, col, ev.source, "screen_project expects (Camera3D, Screen, Point3D) records", "")
	}
	pos, yaw, pitch, roll, fov := readCamera3DParams(camRec)
	w, h := 800.0, 600.0
	if wv, ok := scrRec.Fields["width"].(float64); ok && wv > 0 {
		w = wv
	}
	if hv, ok := scrRec.Fields["height"].(float64); ok && hv > 0 {
		h = hv
	}
	px, py := screenProjectXY(pos, yaw, pitch, roll, fov, w, h, readPoint3DArr(ptRec))
	return &RecordValue{
		TypeName: "Point2D",
		Fields:   map[string]Value{"x": px, "y": py},
		Order:    []string{"x", "y"},
	}, true, nil
}
