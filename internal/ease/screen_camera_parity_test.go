package ease

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestScreenCameraGoVsWasmParity(t *testing.T) {
	const src = `
import screen

to start
    win = screen.Screen with width = 800, height = 600, title = "t", fps = 60
    cam = screen.Camera3D with position = (screen.Point3D with x = 1, y = 2, z = -3), yaw = 0.7, pitch = -0.3, roll = 0.25, fov = 70
    d = screen:aim cam
    say "{d.x}|{d.y}|{d.z}"

    p1 = screen:project cam win (screen.Point3D with x = 1, y = 2, z = 7)
    say "p1:{p1.x}|{p1.y}"

    p2 = screen:project cam win (screen.Point3D with x = 4.5, y = 1.2, z = 8)
    say "p2:{p2.x}|{p2.y}"

    pBehind = screen:project cam win (screen.Point3D with x = 1, y = 2, z = -10)
    say "behind:{pBehind.x}|{pBehind.y}"

    cam0 = screen.Camera3D with position = (screen.Point3D with x = 0, y = 0, z = 0), yaw = 0, pitch = 0, roll = 0, fov = 70
    pNear = screen:project cam0 win (screen.Point3D with x = 0, y = 0, z = 0.15)
    say "near:{pNear.x}|{pNear.y}"

    camBig = screen.Camera3D with position = (screen.Point3D with x = -2, y = 0.5, z = 4), yaw = -10, pitch = 1.2, roll = -2, fov = 90
    dBig = screen:aim camBig
    say "big:{dBig.x}|{dBig.y}|{dBig.z}"
    pBig = screen:project camBig win (screen.Point3D with x = 3, y = 4, z = -2)
    say "pBig:{pBig.x}|{pBig.y}"
end

start
`
	var goOut bytes.Buffer
	if _, err := EvalProgramWithInput(src, strings.NewReader(""), &goOut); err != nil {
		t.Fatalf("go eval failed: %v", err)
	}

	wasmBytes, err := CompileProgramToWasm(src, "alpha.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	wasmOut, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, "")
	if err != nil {
		t.Fatalf("wasm runtime error: %v", err)
	}
	if wasmTrap != "" {
		t.Fatalf("wasm trap: %q", wasmTrap)
	}

	want := strings.TrimSpace(goOut.String())
	got := strings.TrimSpace(wasmOut)
	if got != want {
		t.Fatalf("Go vs WASM camera parity mismatch:\ngo:\n%s\n\nwasm:\n%s", want, got)
	}
}

func TestWasmCircleAlphaAndBlendSerialization(t *testing.T) {
	const src = `
import screen

to run_alpha returns text
    win = screen.Screen with width = 320, height = 200, title = "alpha", fps = 60
    st = screen.FrameState with status = "open"
    loop over range 1 10
        if (st.status as text) is "closed" -> "done"
        c = screen.Circle with x = 50, y = 60, size = 12, color = "#ff0000", style = "solid", alpha = 0.5, blend = "add"
        screen:clear win "#000000"
        screen:draw win c
        st = screen:show win
    end
    -> "done"
end

to start
    res = run_alpha
    say res
end

start
`
	wasmBytes, err := CompileProgramToWasm(src, "alpha.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	events := `[{"kind": 1, "key": "", "x": 0, "y": 0}]`
	res := runWasmInNode(t, wasmBytes, events, 5)
	var circle struct {
		Op    string  `json:"op"`
		Alpha float64 `json:"alpha"`
		Blend int     `json:"blend"`
	}
	found := false
	for _, raw := range res.Draws {
		var probe struct {
			Op any `json:"op"`
		}
		if err := json.Unmarshal(raw, &probe); err == nil && probe.Op == "circle" {
			if err := json.Unmarshal(raw, &circle); err != nil {
				t.Fatalf("decode circle: %v", err)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected at least 1 circle draw op, got %+v", res.Draws)
	}
	if circle.Alpha != 0.5 || circle.Blend != 1 {
		t.Fatalf("expected alpha=0.5 blend=1, got %+v", circle)
	}
}
