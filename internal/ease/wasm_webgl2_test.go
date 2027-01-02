package ease

import (
	"os"
	"os/exec"
	"path/filepath"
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
  "upload_texture",
  "upload_rgba",
  "upload_image_bytes",
  "render_world",
  "unpackBlitRGB",
  "decodeRenderWorld",
  "generateMipmap",
  "sans-serif",
  "resolveColorRGB",
  "EXT_color_buffer_float",
  "DEPTH_COMPONENT24",
  "RGBA16F",
  "calcShadow",
  "acesTone",
  "uBloomStrength",
  "texSubImage2D",
  "gl.LINEAR",
  "gl.disable(gl.CULL_FACE)",
  "gl.enable(gl.DEPTH_TEST)"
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
  extractFn("decodeRenderWorld") + "\n" +
  "return { unpackBlitRGB, decodeRenderWorld };"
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
`
	dir := t.TempDir()
	jsPath := filepath.Join(dir, "ease_host.js")
	testPath := filepath.Join(dir, "test.js")
	if wErr := os.WriteFile(jsPath, []byte(wasmHostJS), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := os.WriteFile(testPath, []byte(script), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	out, runErr := exec.Command(nodePath, testPath, jsPath).CombinedOutput()
	if runErr != nil {
		t.Fatalf("JS WebGL2 helper test failed: %v\n%s", runErr, string(out))
	}
}

func TestWasmBlitTextureAndWorldCompile(t *testing.T) {
	// 1. Verify screen:blit and screen:texture emit valid WASM
	blitSrc := `import screen
to start
  win = screen.Screen with width = 320, height = 240, title = "Blit", fps = 60
  g = grid 4 3 of number with 255
  tex = screen:texture win g
  screen:clear win "#000000"
  screen:blit win g
  screen:draw win (screen.Label with x = 4, y = 4, content = "hi {tex}", size = 12, color = "#fff", font = "sans")
end
start
`
	if _, err := CompileProgramToWasm(blitSrc, ""); err != nil {
		t.Fatalf("compile screen:blit/texture failed: %v", err)
	}

	// 2. Verify examples/19_arena3d.ease compiles cleanly to WASM (host target for system:clock)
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
const fns = ["rotEulerJS", "eulerToMat3JS", "composeEulerJS", "composeXformJS", "readPropEntryJS", "decodeGroupsJS", "decodeRenderWorld"].map(extractFn).join("\n");
const { decodeRenderWorld } = new Function(fns + "\nreturn { decodeRenderWorld };")();
const buf = new ArrayBuffer(104 + 196 + 24);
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
dv.setUint32(92, 1, true); dv.setUint32(96, 0, true); dv.setUint32(100, 1, true);
// Prop @104 (148 B)
dv.setUint8(104, 5); // torus
dv.setUint8(106, 1); // doubleSided = 1
dv.setFloat32(108, 2.55, true); dv.setFloat32(112, 0.08, true); dv.setFloat32(116, 2.55, true);
dv.setFloat32(120, 3, true); dv.setFloat32(124, 1.4, true); dv.setFloat32(128, 10, true);
dv.setFloat32(144, 1, true); dv.setFloat32(148, 1, true); dv.setFloat32(152, 1, true);
dv.setUint32(156, 4, true); dv.setUint32(160, 7, true);
dv.setUint32(164, 5, true); dv.setUint32(168, 7, true);
dv.setFloat32(172, 0.2, true); dv.setFloat32(176, 0.8, true);
dv.setFloat32(180, 1.2, true); dv.setFloat32(184, 0.9, true);
dv.setUint8(188, 4); // edge
dv.setUint8(189, 1); // blend = add
dv.setUint32(192, 7, true);
dv.setUint32(228, 8, true); dv.setUint32(232, 9, true); dv.setUint32(236, 10, true);
dv.setFloat32(240, 3.5, true); dv.setFloat32(244, 2.0, true);
dv.setUint32(248, 11, true); // emissiveMap
dv.setFloat32(252, 0.1, true); // deform.arch
dv.setFloat32(256, 0.05, true); // deform.cup
dv.setFloat32(260, 0.2, true); // deform.twist
dv.setFloat32(264, 0.02, true); // deform.wave
dv.setFloat32(268, 0.01, true); // deform.noise
dv.setUint8(107, 3); // alpha_mode = blend
dv.setUint32(272, 12, true); dv.setUint32(276, 13, true); dv.setFloat32(280, 12, true);
dv.setUint32(284, 14, true); dv.setFloat32(288, 0.5, true);
// Light @300
dv.setFloat32(300, -6, true); dv.setFloat32(304, 4, true); dv.setFloat32(308, 6, true);
dv.setFloat32(312, 4.0, true);
dv.setUint32(316, 6, true); dv.setUint32(320, 7, true);

const w = decodeRenderWorld(dv, readStr);
if (!w || w.props.length !== 1 || w.lights.length !== 1) throw new Error("bad counts");
if (w.cam.fov !== 70 || w.sun.shadows !== 1 || w.env.tonemap !== 1) throw new Error("bad header");
const p = w.props[0];
if (p.meshKind !== 5 || p.doubleSided !== 1 || p.pattern !== 4 || p.blend !== 1 || p.texture !== 7 || p.roughnessMap !== 8 || p.metalnessMap !== 9 || p.normalMap !== 10 || p.emissiveMap !== 11 || p.uvScale[0] !== 3.5 || p.uvScale[1] !== 2.0 || p.color !== "#22d3ee") throw new Error("bad prop: " + JSON.stringify(p));
if (p.alphaMode !== 3 || p.detailNormalMap !== 12 || p.detailRoughnessMap !== 13 || p.detailScale !== 12 || p.heightMap !== 14 || p.parallaxDepth !== 0.5) throw new Error("bad material extensions: " + JSON.stringify(p));
if (w.lights[0].color !== "#f472b6" || w.lights[0].intensity !== 4.0) throw new Error("bad light");
`
	tmpJS := filepath.Join(t.TempDir(), "world_check.js")
	if err := os.WriteFile(tmpJS, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(nodePath, tmpJS, filepath.Join("wasm_assets", "ease_host.js")).CombinedOutput(); err != nil {
		t.Fatalf("node decodeRenderWorld check failed: %v\n%s", err, string(out))
	}

	triScript := `const fs = require("fs");
const src = fs.readFileSync(process.argv[2], "utf8");
const m = src.match(/function triangulate2DJS\([\s\S]*?\n  \}\n/);
if (!m) throw new Error("missing triangulate2DJS");
const { triangulate2DJS } = new Function(m[0] + "\nreturn { triangulate2DJS };")();
const res = triangulate2DJS([[10, 10], [60, 10], [60, 25], [25, 25], [25, 60], [10, 60]]);
if (res.poly.length !== 6 || res.tris.length !== 4) {
  throw new Error("bad triangulate2DJS result: " + JSON.stringify(res));
}
`
	triJS := filepath.Join(t.TempDir(), "tri_check.js")
	if err := os.WriteFile(triJS, []byte(triScript), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(nodePath, triJS, filepath.Join("wasm_assets", "ease_host.js")).CombinedOutput(); err != nil {
		t.Fatalf("node triangulate2DJS check failed: %v\n%s", err, string(out))
	}
}
