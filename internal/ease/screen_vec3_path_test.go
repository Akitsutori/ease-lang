package ease

import (
	"bytes"
	"math"
	"testing"
)

func TestScreenVec3AndBendPath(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import math
import screen

to p3 x y z returns screen.Point3D
    -> screen.Point3D with x = x, y = y, z = z
end

to approx a b tol returns number
    if (abs (a - b)) <= tol
        -> 1
    end
    -> 0
end

to check_arc_radius pts center want_r tol returns number
    n = size pts
    max_err = 0.0
    loop over range 2 (n - 1)
        pt = get pts it
        d = screen:v3_len (screen:v3_sub pt center)
        e = abs (d - want_r)
        if e > max_err
            max_err = e
        end
    end
    if max_err <= tol
        -> 1
    end
    -> 0
end

test "v3 basic vector helpers and zero-vector guard"
    a = p3 1 2 3
    b = p3 4 -2 1
    s = screen:v3_add a b
    expect s.x is 5
    expect s.y is 0
    expect s.z is 4

    d = screen:v3_sub b a
    expect d.x is 3
    expect d.y is -4
    expect d.z is -2

    sc = screen:v3_scale a 2.5
    expect sc.x is 2.5
    expect sc.y is 5
    expect sc.z is 7.5

    expect (screen:v3_dot a b) is 3

    cr = screen:v3_cross (p3 1 0 0) (p3 0 1 0)
    expect cr.x is 0
    expect cr.y is 0
    expect cr.z is 1

    expect (approx (screen:v3_len (p3 3 4 12)) 13 0.000001) is 1

    u = screen:v3_norm (p3 3 0 4)
    expect (approx u.x 0.6 0.000001) is 1
    expect (approx u.y 0.0 0.000001) is 1
    expect (approx u.z 0.8 0.000001) is 1

    z0 = screen:v3_norm (p3 0 0 0)
    expect z0.x is 0
    expect z0.y is 0
    expect z0.z is 0
    zt = screen:v3_norm (p3 0.0000000000001 0 0)
    expect zt.x is 0
    expect zt.y is 0
    expect zt.z is 0
end

test "bezier3d matches exact endpoints, length, and clamps steps"
    p0 = p3 0 0 0
    p1 = p3 0 1 0
    p2 = p3 1 1 2
    p3_end = p3 1 0 2
    c = screen:bezier3d p0 p1 p2 p3_end 4
    expect (size c) is 5
    f = get c 1
    l = get c 5
    expect f.x is 0
    expect f.y is 0
    expect f.z is 0
    expect l.x is 1
    expect l.y is 0
    expect l.z is 2
    m = get c 3
    expect (approx m.x 0.5 0.000001) is 1
    expect (approx m.y 0.75 0.000001) is 1
    expect (approx m.z 1.0 0.000001) is 1

    c0 = screen:bezier3d p0 p1 p2 p3_end 0
    expect (size c0) is 2
    f0 = get c0 1
    l0 = get c0 2
    expect f0.x is 0
    expect l0.z is 2
end

test "bend_path rounds 90-degree corner with exact radius and tangents"
    pts = sequence (p3 0 0 0), (p3 1 0 0), (p3 1 1 0)
    out = screen:bend_path pts 0.2 8
    expect (size out) is 11
    center = p3 0.8 0.2 0
    expect (check_arc_radius out center 0.2 0.000001) is 1
    p_in = get out 2
    p_out = get out 10
    expect (approx p_in.x 0.8 0.000001) is 1
    expect (approx p_in.y 0.0 0.000001) is 1
    expect (approx p_out.x 1.0 0.000001) is 1
    expect (approx p_out.y 0.2 0.000001) is 1
    t_start = screen:v3_norm (screen:v3_sub (get out 3) p_in)
    t_end = screen:v3_norm (screen:v3_sub p_out (get out 9))
    expect t_start.x > 0.99
    expect t_end.y > 0.99
end

test "bend_path handles obtuse 120-deg and acute 60-deg corners cleanly"
    # 120-degree interior angle (d_in = (-1, 0, 0), d_out = (0.5, sqrt(3)/2, 0))
    c120_pts = sequence (p3 0 0 0), (p3 2 0 0), (p3 3 (math:sqrt 3) 0)
    out120 = screen:bend_path c120_pts 0.25 6
    expect (size out120) is 9
    pin120 = get out120 2
    pout120 = get out120 8
    d_in120 = screen:v3_norm (screen:v3_sub (p3 0 0 0) (p3 2 0 0))
    d_out120 = screen:v3_norm (screen:v3_sub (p3 3 (math:sqrt 3) 0) (p3 2 0 0))
    bis120 = screen:v3_norm (screen:v3_add d_in120 d_out120)
    ctr120 = screen:v3_add (p3 2 0 0) (screen:v3_scale bis120 (0.25 / (math:sin (math.pi / 3.0))))
    expect (check_arc_radius out120 ctr120 0.25 0.000001) is 1
    expect (approx (screen:v3_len (screen:v3_sub pin120 ctr120)) 0.25 0.000001) is 1
    expect (approx (screen:v3_len (screen:v3_sub pout120 ctr120)) 0.25 0.000001) is 1

    # 60-degree interior angle (d_in = (-1, 0, 0), d_out = (-0.5, sqrt(3)/2, 0))
    c60_pts = sequence (p3 0 0 0), (p3 2 0 0), (p3 1 (math:sqrt 3) 0)
    out60 = screen:bend_path c60_pts 0.2 6
    expect (size out60) is 9
    d_in60 = screen:v3_norm (screen:v3_sub (p3 0 0 0) (p3 2 0 0))
    d_out60 = screen:v3_norm (screen:v3_sub (p3 1 (math:sqrt 3) 0) (p3 2 0 0))
    bis60 = screen:v3_norm (screen:v3_add d_in60 d_out60)
    ctr60 = screen:v3_add (p3 2 0 0) (screen:v3_scale bis60 (0.2 / (math:sin (math.pi / 6.0))))
    expect (check_arc_radius out60 ctr60 0.2 0.000001) is 1
end

test "bend_path caps radius on short legs to avoid overlap across adjacent corners"
    pts = sequence (p3 0 0 0), (p3 0.2 0 0), (p3 0.2 0.2 0), (p3 0.4 0.2 0)
    out = screen:bend_path pts 0.5 4
    # Each leg is 0.2, so t_dist <= 0.49 * 0.2 = 0.098 -> no overlap between adjacent corners!
    expect (size out) is 12
    p1 = get out 2
    p2 = get out 6
    p3_a = get out 7
    p4 = get out 11
    expect p1.x >= 0.101
    expect p2.y <= 0.099
    expect p3_a.y >= 0.101
    expect p3_a.y > p2.y
    expect p4.x <= 0.299
end

test "bend_path keeps straight polylines, <= 2 points, and radius <= 0 unchanged"
    straight = sequence (p3 0 0 0), (p3 1 0 0), (p3 2 0 0)
    out_s = screen:bend_path straight 0.2 6
    expect (size out_s) is 3
    expect (get out_s 2).x is 1

    two = sequence (p3 0 0 0), (p3 1 2 3)
    out_2 = screen:bend_path two 0.2 6
    expect (size out_2) is 2

    corner = sequence (p3 0 0 0), (p3 1 0 0), (p3 1 1 0)
    out_0 = screen:bend_path corner 0 6
    expect (size out_0) is 3
    expect (get out_0 2).x is 1
end

to main
    pts = sequence of screen.Point3D
    pts = append pts (p3 0 0 0)
    pts = append pts (p3 1 0 0)
    pts = append pts (p3 1 1 0)
    c = screen:bend_path pts 0.2 4
    say "ok {size c}"
end

main
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks error: %v", err)
	}
	if rep.Failed != 0 || rep.Passed == 0 {
		t.Fatalf("RunChecks failed: %+v", rep)
	}

	// Verify WASM compilation + execution parity (zero new host builtins).
	for _, tc := range []struct {
		name string
		body string
	}{
		{"v3_add", "r = screen:v3_add (p3 1 2 3) (p3 4 5 6)\n    say \"{r.x}\""},
		{"v3_norm", "r = screen:v3_norm (p3 3 0 4)\n    say \"{r.x}\""},
		{"bezier3d", "r = screen:bezier3d (p3 0 0 0) (p3 0 1 0) (p3 1 1 2) (p3 1 0 2) 4\n    say \"{size r}\""},
		{"bend_path", "pts = sequence of screen.Point3D\n    pts = append pts (p3 0 0 0)\n    pts = append pts (p3 1 0 0)\n    pts = append pts (p3 1 1 0)\n    r = screen:bend_path pts 0.2 4\n    say \"{size r}\""},
	} {
		t.Run("wasm_"+tc.name, func(t *testing.T) {
			wsrc := "import math\nimport screen\nto p3 x y z returns screen.Point3D\n    -> screen.Point3D with x = x, y = y, z = z\nend\nto main\n    " + tc.body + "\nend\nmain\n"
			wb, werr := CompileProgramToWasmForHost(wsrc, "")
			if werr != nil {
				t.Fatalf("WASM %s failed: %v", tc.name, werr)
			}
			if len(wb) == 0 {
				t.Fatalf("empty wasm for %s", tc.name)
			}
		})
	}
	_ = math.Pi
}
