package ease

import (
	"math"
	"testing"
)

func TestCamTrigMatchesMath(t *testing.T) {
	if got := camTrig(0, false); got != 0 {
		t.Fatalf("camTrig(0, false) = %v, want 0", got)
	}
	if got := camTrig(0, true); got != 1 {
		t.Fatalf("camTrig(0, true) = %v, want 1", got)
	}

	for x := -50.0; x <= 50.0; x += 0.0137 {
		wantSin := math.Sin(x)
		gotSin := camTrig(x, false)
		tolSin := 4e-16 * math.Max(1, math.Abs(wantSin))
		if math.Abs(gotSin-wantSin) > tolSin {
			t.Fatalf("sin(%v): got %v, want %v (diff=%g > tol=%g)", x, gotSin, wantSin, math.Abs(gotSin-wantSin), tolSin)
		}

		wantCos := math.Cos(x)
		gotCos := camTrig(x, true)
		tolCos := 4e-16 * math.Max(1, math.Abs(wantCos))
		if math.Abs(gotCos-wantCos) > tolCos {
			t.Fatalf("cos(%v): got %v, want %v (diff=%g > tol=%g)", x, gotCos, wantCos, math.Abs(gotCos-wantCos), tolCos)
		}
	}
}

func TestScreenAimMatchesWorldToCamera(t *testing.T) {
	cases := []struct {
		pos              [3]float64
		yaw, pitch, roll float64
	}{
		{[3]float64{0, 0, 0}, 0, 0, 0},
		{[3]float64{1, 2, -3}, 0.7, -0.3, 0.25},
		{[3]float64{-4, 5, 6}, -2.1, 0.85, -1.1},
		{[3]float64{10, -2, 0.5}, 3.14159, -0.45, 0.9},
	}

	for _, tc := range cases {
		ax, ay, az := screenAimVec(tc.yaw, tc.pitch)
		target := meshVec3{tc.pos[0] + ax, tc.pos[1] + ay, tc.pos[2] + az}
		camPos := meshVec3{tc.pos[0], tc.pos[1], tc.pos[2]}
		got := worldToCamera(target, camPos,
			math.Cos(tc.yaw), math.Sin(tc.yaw),
			math.Cos(tc.pitch), math.Sin(tc.pitch),
			math.Cos(tc.roll), math.Sin(tc.roll),
		)
		if math.Abs(got.x) > 1e-12 || math.Abs(got.y) > 1e-12 || math.Abs(got.z+1.0) > 1e-12 {
			t.Fatalf("worldToCamera(pos+aim) for (%v,%v,%v) = (%v,%v,%v), want (0,0,-1)", tc.yaw, tc.pitch, tc.roll, got.x, got.y, got.z)
		}
	}
}

func TestScreenProjectXY(t *testing.T) {
	// Default camera at origin looking along -Z on 800x600.
	x, y := screenProjectXY([3]float64{0, 0, 0}, 0, 0, 0, 70, 800, 600, [3]float64{0, 0, -10})
	if x != 400 || y != 300 {
		t.Fatalf("center project = (%v, %v), want (400, 300)", x, y)
	}

	// Behind camera or at near plane (depth <= 0.15, i.e. z >= -0.15) -> (-10000, -10000).
	for _, z := range []float64{5, 0, -0.15} {
		bx, by := screenProjectXY([3]float64{0, 0, 0}, 0, 0, 0, 70, 800, 600, [3]float64{1, 2, z})
		if bx != -10000 || by != -10000 {
			t.Fatalf("behind near plane z=%v: got (%v, %v), want (-10000, -10000)", z, bx, by)
		}
	}

	// Off-axis point with non-zero yaw/pitch/roll vs manual worldToCamera + focal.
	pos := [3]float64{1, 2, -3}
	yaw, pitch, roll, fov := 0.7, -0.3, 0.25, 70.0
	w, h := 800.0, 600.0
	pt := [3]float64{-4.5, 0.5, -10.0}
	gx, gy := screenProjectXY(pos, yaw, pitch, roll, fov, w, h, pt)

	camSpace := worldToCamera(
		meshVec3{pt[0], pt[1], pt[2]},
		meshVec3{pos[0], pos[1], pos[2]},
		math.Cos(yaw), math.Sin(yaw),
		math.Cos(pitch), math.Sin(pitch),
		math.Cos(roll), math.Sin(roll),
	)
	depth := -camSpace.z
	if depth <= 0.15 {
		t.Fatalf("test point not in front of camera: depth=%v", depth)
	}
	focal := (h * 0.5) / math.Tan((fov*math.Pi/180.0)*0.5)
	wx := w*0.5 + (camSpace.x/depth)*focal
	wy := h*0.5 - (camSpace.y/depth)*focal
	if math.Abs(gx-wx) > 1e-9 || math.Abs(gy-wy) > 1e-9 {
		t.Fatalf("off-axis project = (%v, %v), want (%v, %v)", gx, gy, wx, wy)
	}
}
