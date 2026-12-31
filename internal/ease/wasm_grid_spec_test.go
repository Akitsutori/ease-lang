package ease

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const wasmGridParitySpecEase = `def Tile
    kind = "floor" | "wall"
    cost = 1
end

def BoxedVal = Tile | number

def Room
    name  = "arena"
    cells = grid 3 2 of number
end

to sum_rect_diag m returns number
    diag = filter m where it.x is it.y
    vals = loop over diag -> it.value
    -> sum vals
end

# 1. Non-square 4x3 multi-line literal (x=4, y=3)
to start
    mat = grid 4 3 of number with
        10, 20, 30, 40
        50, 60, 70, 80
        90, 15, 25, 35
    end
    say "dim={mat.x}x{mat.y}|size={size mat}"

    # 2. 1-based get + negative/zero/high OOB with lazy 'or' fallback
    say "get={get mat 4 1},{get mat 1 3}|oob={get mat 0 1 or -1},{get mat 1 -1 or -2},{get mat 5 1 or -3},{get mat 1 4 or -4}"

    # 3. Immutable update (original must stay untouched)
    mat2 = update (update mat 2 1 99) 4 3 77
    say "imm={get mat 2 1},{get mat2 2 1},{get mat2 4 3}|eq={size (filter mat2 where it.value is 99)}"

    # 4. count, contains, sum, avg
    dup = grid 3 2 of number with 5
    dup2 = update dup 2 2 9
    has9 = "no"
    if contains dup2 9 and not (contains dup 9)
        has9 = "yes"
    end
    say "agg={count dup2 5},{has9},{sum dup2},{avg (grid 2 2 of number with 10)}"

    # 5. SIMD arithmetic: scalar left, scalar right, and grid + grid
    g_a = grid 3 2 of number with
        1, 2, 3
        4, 5, 6
    end
    g_b = grid 3 2 of number with 10
    g_inv = 10 - g_a
    g_comb = (g_a * 2) + g_b
    say "simd={get g_inv 1 1},{get g_inv 3 2}|{sum g_comb},{get g_comb 2 2}"

    # 6. Grid-to-grid projection (preserves x and y)
    proj = loop over g_a -> (it.value * 100) + (it.y * 10) + it.x
    say "proj={proj.x}x{proj.y}:{get proj 1 1},{get proj 3 2}"

    # 7. Filter rectangular diagonal -> sequence of cells
    say "diag={sum_rect_diag mat}"

    # 8. Existential quantifiers any / none with short-circuit safety
    q_ok = "no"
    if any g_a where it.x is 3 and it.y is 2 and it.value is 6 and none g_a where it.value > 10
        q_ok = "yes"
    end
    say "quant={q_ok}"

    # 9. Record default grid field, default-filled record/boxed-union grids & structural equality
    rm = Room
    rm2 = rm with cells = update rm.cells 3 2 42
    tiles = grid 2 2 of Tile with (Tile with kind = "floor")
    tiles_b = grid 2 2 of Tile with (Tile with kind = "floor")
    tiles2 = update tiles 2 1 (Tile with kind = "wall", cost = 9)
    t1 = get tiles2 1 1
    t2 = get tiles2 2 1
    u1 = grid 2 2 of BoxedVal with (Tile with kind = "floor")
    u2 = grid 2 2 of BoxedVal with (Tile with kind = "floor")
    eq_check = "no"
    if g_b is (grid 3 2 of number with 10) and g_a is grid and g_a is not g_b and tiles is tiles_b and tiles is not tiles2 and u1 is u2
        eq_check = "yes"
    end
    say "rec={rm.cells.x}x{rm.cells.y},{get rm.cells 3 2},{get rm2.cells 3 2}|{t1.kind}:{t1.cost},{t2.kind}:{t2.cost}|is={eq_check}"

    # 10. Bidirectional sequence <-> grid + CoW safety + 'or' fallback
    base_seq = sequence 1, 2, 3, 4
    reshaped = base_seq as grid 2 2
    base_seq = append base_seq 99
    flat = reshaped as sequence
    flat = append flat 77
    bad_fb = (sequence 1, 2, 3) as grid 2 2 or (grid 2 2 of number with 8)
    say "conv={get reshaped 2 2},{size base_seq},{size flat},{get flat 5},{get bad_fb 1 1}"
end

start
`

func TestWasmGridSpecParityAndTraps(t *testing.T) {
	// 1. Run canonical spec in Go interpreter
	var evalOut bytes.Buffer
	if _, err := EvalProgram(wasmGridParitySpecEase, &evalOut); err != nil {
		t.Fatalf("Interpreter failed on wasmGridParitySpecEase: %v", err)
	}

	// 2. Compile to WASM and verify determinism
	wasmBytes, err := CompileProgramToWasm(wasmGridParitySpecEase, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	wasmBytes2, err := CompileProgramToWasm(wasmGridParitySpecEase, "")
	if err != nil || !bytes.Equal(wasmBytes, wasmBytes2) {
		t.Fatalf("WASM grid compilation is not deterministic")
	}

	// 3. Execute in Node WebAssembly and require 1:1 identical stdout
	res := runWasmInNode(t, wasmBytes, "[]", 1)
	wantOut := strings.TrimSpace(strings.ReplaceAll(evalOut.String(), "\r\n", "\n"))
	gotOut := strings.TrimSpace(strings.Join(res.Prints, "\n"))
	if gotOut != wantOut {
		t.Fatalf("Interpreter vs WASM Grid mismatch!\n--- Interpreter ---\n%s\n--- WASM ---\n%s", wantOut, gotOut)
	}

	// 4. Negative runtime traps that MUST panic in WASM too (even with 'or' on float coords!)
	nodePath, lookErr := exec.LookPath("node")
	if lookErr != nil {
		return
	}
	traps := []struct {
		name string
		src  string
	}{
		{
			name: "float_coord_must_panic_even_with_or",
			src:  "to start\n  g = grid 3 3 of number\n  say get g 1.5 1 or 99\nend\nstart\n",
		},
		{
			name: "oob_without_or_must_panic",
			src:  "to start\n  g = grid 2 2 of number\n  say get g 3 1\nend\nstart\n",
		},
		{
			name: "grid_arith_dim_mismatch_must_panic",
			src:  "to start\n  a = grid 2 3 of number with 1\n  b = grid 3 2 of number with 1\n  c = a + b\n  say size c\nend\nstart\n",
		},
		{
			name: "as_grid_size_mismatch_must_panic",
			src:  "to start\n  xs = sequence 1, 2, 3\n  g = xs as grid 2 2\n  say size g\nend\nstart\n",
		},
		{
			name: "dynamic_domain_fill_violation_must_panic",
			src:  "def Port = number >= 1 and <= 65535\nto start\n  p = \"0\" as Port\n  g = grid 2 2 of Port with p\n  say size g\nend\nstart\n",
		},
	}
	for _, tc := range traps {
		t.Run(tc.name, func(t *testing.T) {
			wb, cErr := CompileProgramToWasm(tc.src, "")
			if cErr != nil {
				t.Fatalf("compile trap %s failed: %v", tc.name, cErr)
			}
			dir := t.TempDir()
			wp := filepath.Join(dir, "trap.wasm")
			_ = os.WriteFile(wp, wb, 0o644)
			js := `const fs=require("fs");(async()=>{const b=fs.readFileSync(process.argv[2]);let mem;const dec=new TextDecoder();const enc=new TextEncoder();const i=await WebAssembly.instantiate(b,{env:{log(){},panic(p,l){throw new Error(dec.decode(new Uint8Array(mem.buffer,p,l)));},open_screen(){},clear_screen(){},draw_shape(){},blit_grid(){},upload_texture(){return 1;},upload_rgba(){return 1;},upload_image_bytes(){return 1;},render_world(){},export_glb(){return 0;},export_png(){return 0;},poll_event(){return 0;},poll_keys(){return 0;},random_int(){return 1n;},f64_to_text(v,p,c){const s=(v===0)?"0":v.toString();const bs=enc.encode(s);const n=Math.min(bs.length,c>>>0);if(mem&&n>0)new Uint8Array(mem.buffer,p>>>0,n).set(bs.subarray(0,n));return n;},play_melody(){},stop_melody(){}}});mem=i.instance.exports.memory;i.instance.exports.ease_init();})().catch(e=>{console.error(e.message);process.exit(1);});`
			jp := filepath.Join(dir, "run.js")
			_ = os.WriteFile(jp, []byte(js), 0o644)
			if out, runErr := exec.Command(nodePath, jp, wp).CombinedOutput(); runErr == nil {
				t.Fatalf("expected WASM runtime panic for %s, but succeeded with: %s", tc.name, string(out))
			}
		})
	}
}
