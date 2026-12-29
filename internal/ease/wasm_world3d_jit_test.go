package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func assertWasmValidatesInWazero(t *testing.T, name, src, srcPath string, frames int) {
	t.Helper()
	wasmBytes, err := CompileProgramToWasmForHost(src, srcPath)
	if err != nil {
		t.Fatalf("%s: CompileProgramToWasmForHost failed: %v", name, err)
	}
	var out, errOut bytes.Buffer
	code, runErr := runWasmBytesDesktop(wasmBytes, &out, &errOut, frames)
	if runErr != nil {
		t.Fatalf("%s: wazero validation/run failed: %v (stderr=%s)", name, runErr, errOut.String())
	}
	if code != 0 {
		t.Fatalf("%s: expected exit code 0, got %d (stderr=%s)", name, code, errOut.String())
	}
}

// Step 1: Failing reproduction test for examples/28_neon_arena.ease in wazero JIT.
func TestTryRunWasmGUI28NeonArenaHeadless(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "28_neon_arena.ease")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	assertWasmValidatesInWazero(t, "28_neon_arena.ease (direct)", string(src), path, 10)

	var out, errOut bytes.Buffer
	handled, code, runErr := TryRunWasmGUI(string(src), path, &out, &errOut, 10)
	if runErr != nil {
		t.Fatalf("TryRunWasmGUI(28_neon_arena.ease) error: %v (stderr=%s)", runErr, errOut.String())
	}
	if !handled {
		t.Fatalf("expected TryRunWasmGUI to handle 28_neon_arena.ease")
	}
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d (stderr=%s)", code, errOut.String())
	}
}

// Step 2: Broad regression tests for Phase-2 World3D & cached primitive WASM codegen.
func TestWasmWorld3DValidationAndInstantiation(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "default_world3d",
			src: `import screen
to start
    win = screen.Screen with width = 640, height = 360, title = "def", fps = 60
    p = screen.Prop3D with mesh = (screen:box 2 2 2)
    w = screen.World3D with props = (sequence p)
    loop
        screen:clear win "#000000"
        screen:render win w
        st = screen:show win
        if st.status is "closed" -> stop
    end
end
start
`,
		},
		{
			name: "partial_with_world3d",
			src: `import screen
to start
    win = screen.Screen with width = 640, height = 360, title = "part", fps = 60
    cam = screen.Camera3D with position = (screen.Point3D with x = 0, y = 2, z = -6), yaw = 0.2, pitch = -0.1
    sun = screen.Sun3D with intensity = 1.6, shadows = "none"
    env = screen.Environment3D with fog = 0.03, tonemap = "neutral"
    mat = screen.Material3D with color = "#38bdf8", roughness = 0.2, pattern = "grid"
    lt = screen.Light3D with position = (screen.Point3D with x = 1, y = 3, z = 2), intensity = 3.0
    p = screen.Prop3D with mesh = (screen:sphere 1.2), material = mat, position = (screen.Point3D with x = 0, y = 1, z = 4)
    w = screen.World3D with camera = cam, sun = sun, environment = env, props = (sequence p), lights = (sequence lt)
    loop
        screen:clear win "#090d1f"
        screen:render win w
        st = screen:show win
        if st.status is "closed" -> stop
    end
end
start
`,
		},
		{
			name: "all_four_primitives",
			src: `import screen
to make_prop m px py pz pat returns screen.Prop3D
    mat = screen.Material3D with color = "#22d3ee", roughness = 0.3, metalness = 0.5, pattern = pat
    -> screen.Prop3D with mesh = m, material = mat, position = (screen.Point3D with x = px, y = py, z = pz)
end
to start
    win = screen.Screen with width = 640, height = 360, title = "prims", fps = 60
    m_box = screen:box 2 1 3
    m_sph = screen:sphere 1.0
    m_cyl = screen:cylinder 0.5 3.0
    m_cap = screen:capsule 0.6 2.4
    props = sequence of screen.Prop3D
    props = append props (make_prop m_box -3 0 8 "grid")
    props = append props (make_prop m_sph -1 0 8 "checker")
    props = append props (make_prop m_cyl 1 0 8 "noise")
    props = append props (make_prop m_cap 3 0 8 "solid")
    cam = screen.Camera3D with position = (screen.Point3D with x = 0, y = 1, z = -4)
    w = screen.World3D with camera = cam, props = props
    loop
        screen:clear win "#060814"
        screen:render win w
        st = screen:show win
        if st.status is "closed" -> stop
    end
end
start
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertWasmValidatesInWazero(t, tc.name, tc.src, tc.name+".ease", 3)
		})
	}
}

// Step 2: Validate and instantiate all WASM-eligible GUI examples in wazero.
func TestWasmValidateAllGUIExamplesInWazero(t *testing.T) {
	examples := []string{
		"19_arena3d.ease",
		"25_ink_fluid.ease",
		"26_grid_studio.ease",
		"27_neon_particles.ease",
		"28_neon_arena.ease",
	}
	for _, ex := range examples {
		t.Run(ex, func(t *testing.T) {
			path := filepath.Join("..", "..", "examples", ex)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			assertWasmValidatesInWazero(t, ex, string(src), path, 5)
		})
	}
}

func TestWasmValidateTextureAndMultiFont(t *testing.T) {
	src := `import screen

to run_case
    win = screen.Screen with width = 320, height = 240, title = "TexFont", fps = 60
    px = grid 2 2 of number with 16711680
    h = screen:texture win px
    cam = screen.Camera3D with position = (screen.Point3D with x = 0, y = 0, z = -4), yaw = 0, pitch = 0, roll = 0, fov = 60
    mat = screen.Material3D with color = "#ffffff", roughness = 0.5, metalness = 0, texture = h
    prop = screen.Prop3D with mesh = (screen:box 2 2 2), material = mat
    w = screen.World3D with camera = cam, props = (sequence prop)
    screen:clear win "#000000"
    screen:render win w
    screen:draw win (screen.Label with x = 10, y = 10, content = "Mono", size = 14, color = "#ffffff", font = "mono")
    screen:draw win (screen.Label with x = 10, y = 30, content = "Sans", size = 14, color = "#ffffff", font = "sans")
    screen:draw win (screen.Label with x = 10, y = 50, content = "Serif", size = 14, color = "#ffffff", font = "serif")
    frame = screen:show win
    say "done {h} {frame.status}"
end

run_case
`
	assertWasmValidatesInWazero(t, "tex_font", src, "tex_font.ease", 3)
}
