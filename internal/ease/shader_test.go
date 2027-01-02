package ease

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
)

func evalEaseShaderCode(t *testing.T, src string) (string, error) {
	t.Helper()
	var out strings.Builder
	_, err := EvalProgramWithOptions(src, "", EvalOptions{
		Out:      &out,
		Headless: true,
	})
	return strings.TrimSpace(out.String()), err
}

func TestShaderTranspilerValidAndGLSLTargets(t *testing.T) {
	src := `import shader

to main
    t = shader:time
    u = shader:uv
    n = shader:normal
    nx = shader:x u
    ny = shader:add (shader:y u) (shader:mul t (shader:float 0.8))
    scroll = shader:vec2_xy nx ny
    fl = shader:noise (shader:mul scroll (shader:float 4.0))
    fr = shader:fresnel (shader:float 2.0)
    hot = shader:mix (shader:rgb 1.0 0.3 0.05) (shader:rgb 1.0 0.95 0.6) fl
    col = shader:mul hot (shader:add (shader:float 0.5) (shader:mul (shader:x n) (shader:float 0.1)))
    surf = shader.Surface with color = col, emissive = hot, roughness = (shader:float 0.4), metalness = (shader:float 0.1), opacity = (shader:mul fl fr), alpha_cutoff = 0.25
    err = shader:validate surf
    say "ERR={err}"
    glsl = shader:compile surf
    say glsl
end

main
`
	out, err := evalEaseShaderCode(t, src)
	if err != nil {
		t.Fatalf("unexpected ease error: %v\nout=%s", err, out)
	}
	if !strings.HasPrefix(out, "ERR=\n") {
		t.Fatalf("expected empty validation error, got:\n%s", out)
	}
	userGLSL := strings.TrimPrefix(out, "ERR=\n")
	if strings.Contains(userGLSL, `\`) {
		t.Fatalf("unexpected backslash in GLSL output:\n%s", userGLSL)
	}
	if !strings.Contains(userGLSL, "void evalUserShader(") {
		t.Fatalf("missing evalUserShader in transpiler output:\n%s", userGLSL)
	}
	if !strings.Contains(userGLSL, "_easeNoise2(") {
		t.Fatalf("missing _easeNoise2 call in transpiler output:\n%s", userGLSL)
	}
	if !strings.Contains(userGLSL, "if (outAlpha < 0.25) outDiscard = true;") {
		t.Fatalf("missing alpha_cutoff discard in transpiler output:\n%s", userGLSL)
	}

	// 1. Desktop OpenGL 3.3 Core (#version 330 core)
	gl330 := desktop.BuildWorld3DFragmentShader(userGLSL)
	for _, want := range []string{
		"#version 330 core",
		"uTime;",
		"in vec2 vUV;",
		"float _easeNoise2(",
		"_easeNoise2(p.xy+i.z*17.0)",
		"void evalUserShader(",
		"evalUserShader(uv,N,V,uTime,albL,emitL,rough,metal,alpha,_uDisc);",
	} {
		if !strings.Contains(gl330, want) {
			t.Fatalf("#version 330 core shader missing %q", want)
		}
	}

	// 2. WebGL2 (#version 300 es) via ease_host.js
	if nodePath, err := exec.LookPath("node"); err == nil {
		tmpJS := filepath.Join(t.TempDir(), "check_glsl300es.js")
		script := `const fs = require("fs");
const host = fs.readFileSync(process.argv[2], "utf8");
const userGLSL = process.argv[3];
const i0 = host.indexOf('const baseFS = "#version 300 es');
const i1 = host.indexOf("const buildWorldU = ", i0);
if (i0 < 0 || i1 < 0) { console.error("baseFS not found"); process.exit(1); }
const expr = host.slice(i0 + "const baseFS = ".length, i1).trim().replace(/;$/, "");
const baseFS = eval(expr);
const fs300 = baseFS
  .replace("//__USER_SHADER_DECL__", userGLSL)
  .replace("//__USER_SHADER_CALL__", "bool _uDisc=false;evalUserShader(uv,N,V,uTime,albL,emL,r,m,alpha,_uDisc);if(_uDisc)discard;")
  .replace("__USER_SHADER_ADD__", "float fa=exp(-max(vCamZ,0.0)*max(uFog,0.0));fragColor=vec4((albL+emL)*fa,clamp(alpha,0.0,1.0));");
for (const req of ["#version 300 es", "uTime;", "in vec2 vUV;", "float _easeNoise2(", "void evalUserShader("]) {
  if (!fs300.includes(req)) { console.error("missing " + req); process.exit(2); }
}
console.log("OK_300ES");
`
		if err := os.WriteFile(tmpJS, []byte(script), 0o600); err != nil {
			t.Fatalf("write node check: %v", err)
		}
		cmd := exec.Command(nodePath, tmpJS, filepath.Join("wasm_assets", "ease_host.js"), userGLSL)
		if cmdOut, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("node 300 es check failed: %v\n%s", err, cmdOut)
		}
	}
}

func TestShaderTranspilerErrors(t *testing.T) {
	cases := []struct {
		name string
		code string
		want string
	}{
		{
			name: "cycle_by_id",
			code: `
a = shader.Node with op = "mul", id = "loopA"
b = shader.Node with op = "add", id = "loopB", a = (sequence a, (shader:float 1.0))
d = shader.Node with op = "mul", id = "loopB", a = (sequence b, (shader:float 1.0))
surf = shader.Surface with roughness = d
err = shader:validate surf
say err`,
			want: "cycle detected at node 'loopB'",
		},
		{
			name: "unknown_node_kind",
			code: `
bad = shader.Node with op = "voronoi_magic"
surf = shader.Surface with roughness = bad
err = shader:validate surf
say err`,
			want: "unknown node kind 'voronoi_magic'",
		},
		{
			name: "vec3_in_float_slot",
			code: `
surf = shader.Surface with roughness = (shader:rgb 1.0 0.5 0.0)
err = shader:validate surf
say err`,
			want: "slot 'roughness' expects float, got vec3",
		},
		{
			name: "float_in_vec3_slot",
			code: `
surf = shader.Surface with color = (shader:time)
err = shader:validate surf
say err`,
			want: "slot 'color' expects vec3, got float",
		},
		{
			name: "float_in_noise",
			code: `
surf = shader.Surface with roughness = (shader:noise (shader:time))
err = shader:validate surf
say err`,
			want: "noise coords expects vec2 or vec3, got float",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "import shader\n\nto main\n" + tc.code + "\nend\n\nmain\n"
			out, err := evalEaseShaderCode(t, src)
			if err != nil {
				t.Fatalf("unexpected ease error: %v", err)
			}
			if !strings.Contains(out, tc.want) {
				t.Fatalf("expected %q in output, got %q", tc.want, out)
			}
		})
	}
}

func TestBurnBarrelShaderGLSL(t *testing.T) {
	b, err := os.ReadFile("../../examples/burn_barrel.ease")
	if err != nil {
		t.Fatal(err)
	}
	absPath, err := filepath.Abs("../../examples/burn_barrel.ease")
	if err != nil {
		t.Fatal(err)
	}
	// Run in repo root so relative imports work, but avoid overwriting examples/burn_barrel.glb.
	tmpDir := t.TempDir()
	src := strings.ReplaceAll(string(b), `"examples/burn_barrel.glb"`, `"`+filepath.ToSlash(filepath.Join(tmpDir, "burn_barrel.glb"))+`"`)
	src += "\nto dump_sh\n    say (shader:compile barrel_cutout_surface)\n    say \"---FIRE---\"\n    say (shader:compile (fire_surface 2.4 5.5 2.4))\nend\ndump_sh\n"
	var outBuf strings.Builder
	_, err = EvalProgramWithOptions(src, absPath, EvalOptions{
		Out:      &outBuf,
		Headless: true,
		Policy:   CapabilityPolicy{AllowAllWrite: true},
	})
	out := strings.TrimSpace(outBuf.String())
	if err != nil {
		t.Fatalf("eval error: %v\nout=%s", err, out)
	}
	t.Logf("GENERATED:\n%s", out)
}

func TestShaderErrorStopsScreenRender(t *testing.T) {
	src := `import shader
import screen

to main
    win = screen.Screen with width = 320, height = 240, title = "err", fps = 60
    bad = shader:compile (shader.Surface with roughness = (shader:rgb 1.0 0.0 0.0))
    mat = screen.Material3D with shader = bad
    prop = screen.Prop3D with mesh = (screen:box 1 1 1), material = mat
    w = screen.World3D with props = (sequence prop)
    screen:render win w
end

main
`
	_, err := evalEaseShaderCode(t, src)
	if err == nil {
		t.Fatalf("expected RuntimeError when rendering invalid compiled shader")
	}
	if !strings.Contains(err.Error(), "slot 'roughness' expects float, got vec3") {
		t.Fatalf("expected clear shader error in RuntimeError, got: %v", err)
	}
}
