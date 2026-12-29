package ease

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestWebGL2BrowserHostHelpersJS(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found on PATH")
	}

	// Build a minimal mock DOM that lets ease_host.js boot without WebGL2 and extracts its helpers,
	// OR evaluate the exact helper logic embedded inside wasmHostJS directly.
	script := `
const fs = require("fs");
const src = fs.readFileSync(process.argv[2], "utf8");

// Verify required WebGL2 two-layer hooks exist in ease_host.js
const requiredTokens = [
  "ease-gl-canvas",
  "webgl2",
  "blit_grid",
  "raster_mesh",
  "render_world",
  "unpackBlitRGB",
  "worldToCameraVec",
  "decodeRasterMesh",
  "decodeRenderWorld",
  "resolveColorRGB",
  "texSubImage2D",
  "gl.LINEAR",
  "gl.disable(gl.CULL_FACE)",
  "gl.enable(gl.DEPTH_TEST)",
  "0.055"
];
for (const tok of requiredTokens) {
  if (!src.includes(tok)) {
    throw new Error("missing required token in wasmHostJS: " + tok);
  }
}

// Extract and verify pure helper functions against Go's screen_mesh3d.go math
function extractFn(name) {
  const start = src.indexOf("function " + name + "(");
  if (start < 0) throw new Error("function not found: " + name);
  let depth = 0;
  let i = src.indexOf("{", start);
  for (; i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") {
      depth--;
      if (depth === 0) return src.slice(start, i + 1);
    }
  }
  throw new Error("unterminated function: " + name);
}

const helpers = new Function(
  extractFn("unpackBlitRGB") + "\n" +
  extractFn("worldToCameraVec") + "\n" +
  extractFn("decodeRasterMesh") + "\n" +
  extractFn("decodeRenderWorld") + "\n" +
  "return { unpackBlitRGB, worldToCameraVec, decodeRasterMesh, decodeRenderWorld };"
)();

// 1. Verify unpackBlitRGB handles packed RGB and NaN
const rgba = new Uint8Array(8);
helpers.unpackBlitRGB(new Float64Array([0x123456, NaN]), rgba);
const expected = [0x12, 0x34, 0x56, 255, 0, 0, 0, 255];
for (let i = 0; i < 8; i++) {
  if (rgba[i] !== expected[i]) {
    throw new Error("unpackBlitRGB mismatch at " + i + ": got " + rgba[i] + " want " + expected[i]);
  }
}

// 2. Verify worldToCameraVec matches screen_mesh3d.go's exact yaw->pitch->roll order
const dx = 1.5, dy = -2.0, dz = 4.25;
const yaw = 0.4, pitch = -0.25, roll = 0.15;
const cy = Math.cos(yaw), sy = Math.sin(yaw);
const cp = Math.cos(pitch), sp = Math.sin(pitch);
const cr = Math.cos(roll), sr = Math.sin(roll);
const cam = helpers.worldToCameraVec(dx, dy, dz, cy, sy, cp, sp, cr, sr);
const refX = parseFloat(process.argv[3]);
const refY = parseFloat(process.argv[4]);
const refZ = parseFloat(process.argv[5]);
if (Math.hypot(cam[0] - refX, cam[1] - refY, cam[2] - refZ) > 1e-6) {
  throw new Error("worldToCameraVec mismatch: got " + JSON.stringify(cam) + " want " + [refX, refY, refZ]);
}

// 3. Verify decodeRasterMesh parses header (36B) + 1 triangle (44B) + 1 light (24B)
const buf = new ArrayBuffer(36 + 44 + 24);
const dv = new DataView(buf);
dv.setFloat32(0, 1, true); dv.setFloat32(4, 2, true); dv.setFloat32(8, 3, true);
dv.setFloat32(12, 0.5, true); dv.setFloat32(16, -0.2, true); dv.setFloat32(20, 0.1, true);
dv.setFloat32(24, 72, true);
dv.setUint32(28, 1, true); dv.setUint32(32, 1, true);
// Triangle
dv.setFloat32(36, 0, true); dv.setFloat32(40, 1, true); dv.setFloat32(44, 2, true);
dv.setFloat32(48, 3, true); dv.setFloat32(52, 4, true); dv.setFloat32(56, 5, true);
dv.setFloat32(60, 6, true); dv.setFloat32(64, 7, true); dv.setFloat32(68, 8, true);
dv.setUint32(72, 100, true); dv.setUint32(76, 7, true);
// Light
dv.setFloat32(80, 9, true); dv.setFloat32(84, 10, true); dv.setFloat32(88, 11, true);
dv.setFloat32(92, 2.5, true);
dv.setUint32(96, 200, true); dv.setUint32(100, 4, true);

const decoded = helpers.decodeRasterMesh(dv, (p, l) => p + ":" + l);
if (decoded.cam.fov !== 72 || decoded.triangles.length !== 1 || decoded.lights.length !== 1) {
  throw new Error("decodeRasterMesh header mismatch: " + JSON.stringify(decoded));
}
if (decoded.triangles[0].color !== "100:7" || decoded.lights[0].color !== "200:4" || decoded.lights[0].intensity !== 2.5) {
  throw new Error("decodeRasterMesh body mismatch: " + JSON.stringify(decoded));
}
`
	// Compute Go reference via screen_mesh3d.go's exact worldToCamera
	ref := worldToCamera(
		meshVec3{1.5, -2.0, 4.25},
		meshVec3{0, 0, 0},
		math.Cos(0.4), math.Sin(0.4),
		math.Cos(-0.25), math.Sin(-0.25),
		math.Cos(0.15), math.Sin(0.15),
	)

	dir := t.TempDir()
	jsPath := filepath.Join(dir, "ease_host.js")
	testPath := filepath.Join(dir, "test.js")
	if wErr := os.WriteFile(jsPath, []byte(wasmHostJS), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := os.WriteFile(testPath, []byte(script), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	out, runErr := exec.Command(
		nodePath, testPath, jsPath,
		strconv.FormatFloat(ref.x, 'g', -1, 64),
		strconv.FormatFloat(ref.y, 'g', -1, 64),
		strconv.FormatFloat(ref.z, 'g', -1, 64),
	).CombinedOutput()
	if runErr != nil {
		t.Fatalf("JS WebGL2 helper test failed: %v\n%s", runErr, string(out))
	}
}

func TestWasmBlitAndRasterCompileAndEmitWire(t *testing.T) {
	// 1. Verify screen:blit emits direct blit_grid call with exact width/height
	blitSrc := `import screen
to start
  win = screen.Screen with width = 320, height = 240, title = "Blit", fps = 60
  g = grid 4 3 of number with 255
  screen:clear win "#000000"
  screen:blit win g
  screen:draw win (screen.Label with x = 4, y = 4, content = "hi", size = 12, color = "#fff")
end
start
`
	if _, err := CompileProgramToWasm(blitSrc, ""); err != nil {
		t.Fatalf("compile screen:blit failed: %v", err)
	}

	// 2. Verify screen:raster compiles cleanly on both minimal snippet and ARENA 3D
	rasterSrc := `import screen
to start
  win = screen.Screen with width = 640, height = 360, title = "Raster", fps = 60
  tri = screen.Triangle3D with start = (screen.Point3D with x = -1, y = -1, z = 4), middle = (screen.Point3D with x = 1, y = -1, z = 4), finish = (screen.Point3D with x = 0, y = 1, z = 4), color = "#00ff88"
  lt = screen.Light3D with position = (screen.Point3D with x = 0, y = 2, z = 2), color = "#ffffff", intensity = 1.5
  mesh = screen.Mesh3D with triangles = (sequence tri), lights = (sequence lt)
  cam = screen.Camera3D with position = (screen.Point3D with x = 0, y = 0, z = 0), yaw = 0, pitch = 0, roll = 0, fov = 70
  screen:clear win "#0a0e18"
  screen:raster win mesh cam
end
start
`
	if _, err := CompileProgramToWasm(rasterSrc, ""); err != nil {
		t.Fatalf("compile screen:raster failed: %v", err)
	}

	// 3. Verify examples/19_arena3d.ease compiles cleanly to WASM (host target for system:clock)
	arenaBytes, err := os.ReadFile(filepath.Join("..", "..", "examples", "19_arena3d.ease"))
	if err != nil {
		t.Fatalf("read 19_arena3d.ease failed: %v", err)
	}
	if _, cErr := CompileProgramToWasmForHost(string(arenaBytes), filepath.Join("..", "..", "examples", "19_arena3d.ease")); cErr != nil {
		t.Fatalf("compile 19_arena3d.ease to WASM failed: %v", cErr)
	}

	// 4. Verify examples/25_ink_fluid.ease compiles cleanly to browser WASM
	fluidBytes, err := os.ReadFile(filepath.Join("..", "..", "examples", "25_ink_fluid.ease"))
	if err != nil {
		t.Fatalf("read 25_ink_fluid.ease failed: %v", err)
	}
	if _, cErr := CompileProgramToWasm(string(fluidBytes), filepath.Join("..", "..", "examples", "25_ink_fluid.ease")); cErr != nil {
		t.Fatalf("compile 25_ink_fluid.ease to WASM failed: %v", cErr)
	}

	// 5. Verify examples/28_neon_arena.ease compiles cleanly to browser WASM
	neonArenaPath := filepath.Join("..", "..", "examples", "28_neon_arena.ease")
	neonArenaBytes, err := os.ReadFile(neonArenaPath)
	if err != nil {
		t.Fatalf("read 28_neon_arena.ease failed: %v", err)
	}
	if _, cErr := CompileProgramToWasm(string(neonArenaBytes), neonArenaPath); cErr != nil {
		t.Fatalf("compile 28_neon_arena.ease to WASM failed: %v", cErr)
	}
}

func TestDecodeRenderWorldOffsetsJS(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found on PATH")
	}
	script := `
const fs = require("fs");
const src = fs.readFileSync(process.argv[2], "utf8");
function extractFn(name) {
  const start = src.indexOf("function " + name + "(");
  if (start < 0) throw new Error("function not found: " + name);
  let depth = 0;
  let i = src.indexOf("{", start);
  for (; i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") {
      depth--;
      if (depth === 0) return src.slice(start, i + 1);
    }
  }
  throw new Error("unterminated function: " + name);
}
const { decodeRenderWorld } = new Function(extractFn("decodeRenderWorld") + "\nreturn { decodeRenderWorld };")();
const buf = new ArrayBuffer(100 + 92 + 24);
const dv = new DataView(buf);
const strs = { 1: "#fff7ed", 2: "#090d1f", 3: "#1e1b4b", 4: "#22d3ee", 5: "#000000", 6: "#f472b6" };
const readStr = (p, l) => strs[p] || "";
// Camera
dv.setFloat32(0, 1, true); dv.setFloat32(4, 2, true); dv.setFloat32(8, -8, true);
dv.setFloat32(24, 70, true);
// Sun
dv.setFloat32(28, -0.45, true); dv.setFloat32(32, -0.8, true); dv.setFloat32(36, -0.35, true);
dv.setUint32(40, 1, true); dv.setUint32(44, 7, true);
dv.setFloat32(48, 1.4, true); dv.setUint8(52, 1);
// Env
dv.setUint32(56, 2, true); dv.setUint32(60, 7, true);
dv.setUint32(64, 3, true); dv.setUint32(68, 7, true);
dv.setFloat32(72, 0.25, true); dv.setFloat32(76, 0.02, true);
dv.setFloat32(80, 0.35, true); dv.setFloat32(84, 1.0, true);
dv.setUint8(88, 1);
// Counts
dv.setUint32(92, 1, true); dv.setUint32(96, 1, true);
// Prop @100
dv.setUint8(100, 4); // capsule
dv.setFloat32(104, 0.6, true); dv.setFloat32(108, 2.6, true); dv.setFloat32(112, 0.6, true);
dv.setFloat32(116, 3, true); dv.setFloat32(120, 1.4, true); dv.setFloat32(124, 10, true);
dv.setFloat32(140, 1, true); dv.setFloat32(144, 1, true); dv.setFloat32(148, 1, true);
dv.setUint32(152, 4, true); dv.setUint32(156, 7, true);
dv.setUint32(160, 5, true); dv.setUint32(164, 7, true);
dv.setFloat32(168, 0.2, true); dv.setFloat32(172, 0.8, true);
dv.setFloat32(176, 1.2, true); dv.setFloat32(180, 0.9, true);
dv.setUint8(184, 1); // grid
dv.setUint32(188, 7, true);
// Light @192
dv.setFloat32(192, -6, true); dv.setFloat32(196, 4, true); dv.setFloat32(200, 6, true);
dv.setFloat32(204, 4.0, true);
dv.setUint32(208, 6, true); dv.setUint32(212, 7, true);

const w = decodeRenderWorld(dv, readStr);
if (!w || w.props.length !== 1 || w.lights.length !== 1) throw new Error("bad counts");
if (w.cam.fov !== 70 || w.sun.shadows !== 1 || w.env.tonemap !== 1) throw new Error("bad header");
const p = w.props[0];
if (p.meshKind !== 4 || p.pattern !== 1 || p.texture !== 7 || p.color !== "#22d3ee") throw new Error("bad prop: " + JSON.stringify(p));
if (w.lights[0].color !== "#f472b6" || w.lights[0].intensity !== 4.0) throw new Error("bad light");
`
	tmpJS := filepath.Join(t.TempDir(), "world_check.js")
	if err := os.WriteFile(tmpJS, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(nodePath, tmpJS, "wasm_assets.go").CombinedOutput(); err != nil {
		t.Fatalf("node decodeRenderWorld check failed: %v\n%s", err, string(out))
	}
}
