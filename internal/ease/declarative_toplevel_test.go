package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeclarativeTopLevelAndScopeSymmetry(t *testing.T) {
	t.Run("positive_top_level_say_only", func(t *testing.T) {
		var out bytes.Buffer
		if _, err := EvalProgram("say \"Hello\"\n", &out); err != nil {
			t.Fatalf("top-level say failed: %v", err)
		}
		if got := strings.TrimSpace(out.String()); got != "Hello" {
			t.Fatalf("unexpected output: got %q, want %q", got, "Hello")
		}
	})

	t.Run("positive_def_and_void_to_entrypoint", func(t *testing.T) {
		dir := t.TempDir()
		outPath := filepath.Join(dir, "out.txt")
		src := `import system
def const_x = 10

to worker ch
  loop
    v = take ch
    say "got:{v}"
  end
end

to run_app path
  if const_x > 5
    ch = inbox of number
    spawn worker ch
    put ch const_x
    close ch
    system:save path "ok:{const_x}"
  end
end

run_app ` + "`" + filepath.ToSlash(outPath) + "`" + `
`
		// Ease uses double-quoted strings, not backticks.
		src = strings.ReplaceAll(src, "`", `"`)
		var out bytes.Buffer
		if _, err := EvalProgramFromFile(src, filepath.Join(dir, "app.ease"), &out); err != nil {
			t.Fatalf("run_app failed: %v", err)
		}
		if got := strings.TrimSpace(out.String()); got != "got:10" {
			t.Fatalf("unexpected output: got %q, want %q", got, "got:10")
		}
		data, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("expected saved file %s: %v", outPath, err)
		}
		if string(data) != "ok:10" {
			t.Fatalf("unexpected saved content: got %q, want %q", string(data), "ok:10")
		}
	})

	t.Run("positive_top_level_void_module_calls", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "mod.ease")
		if err := os.WriteFile(modPath, []byte("to notify msg\n  say \"mod:{msg}\"\nend\n"), 0o644); err != nil {
			t.Fatalf("write mod.ease: %v", err)
		}
		mainPath := filepath.Join(dir, "main.ease")
		mainSrc := "import \"./mod.ease\" as m\nm:notify \"ok\"\n"
		var out bytes.Buffer
		if _, err := EvalProgramFromFile(mainSrc, mainPath, &out); err != nil {
			t.Fatalf("top-level module void call failed: %v", err)
		}
		if got := strings.TrimSpace(out.String()); got != "mod:ok" {
			t.Fatalf("unexpected output: got %q, want %q", got, "mod:ok")
		}

		if _, err := ParseProgram("import system\nsystem:exit 0\n"); err != nil {
			t.Fatalf("system:exit 0 parse failed: %v", err)
		}
	})

	t.Run("positive_runbook_step_ssa_def_to_test", func(t *testing.T) {
		src := `def base = 2

to double n returns number
  -> n * base
end

test "double"
  expect double 3 is 6
end

step "init"
  x = 5
  expect x is 5
end

step "use_ssa"
  y = double x
  if y > 5
    say "y={y}"
  end
  expect y is 10
end
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("Runbook EvalProgram failed: %v", err)
		}
		if !strings.Contains(out.String(), "y=10") {
			t.Fatalf("unexpected runbook output: got %q, want substring %q", out.String(), "y=10")
		}
	})

	t.Run("positive_repl_multiline_session_no_reexec", func(t *testing.T) {
		// Simulate multi-turn REPL using ParseProgramForRepl + ParseProgramWithAritiesForRepl
		// without re-executing earlier preamble statements.
		p1, err := ParseProgramForRepl("x = 10\n")
		if err != nil {
			t.Fatalf("turn 1 parse failed: %v", err)
		}
		var out bytes.Buffer
		ev := NewEvaluator("", p1, &out)
		defer ev.Close()
		if _, execErr := ev.ExecStatements(p1.Body, ev.global); execErr != nil {
			t.Fatalf("turn 1 eval failed: %v", execErr)
		}

		// Turn 2: reassign x
		p2, err := ParseProgramWithAritiesForRepl("x = 10\nx = x + 5\n", nil)
		if err != nil {
			t.Fatalf("turn 2 parse failed: %v", err)
		}
		if _, execErr := ev.ExecStatements(p2.Body[len(p1.Body):], ev.global); execErr != nil {
			t.Fatalf("turn 2 eval failed: %v", execErr)
		}

		// Turn 3: control flow
		p3, err := ParseProgramWithAritiesForRepl("x = 10\nx = x + 5\nif x > 10\n  say x\nend\n", nil)
		if err != nil {
			t.Fatalf("turn 3 parse failed: %v", err)
		}
		if _, execErr := ev.ExecStatements(p3.Body[len(p2.Body):], ev.global); execErr != nil {
			t.Fatalf("turn 3 eval failed: %v", execErr)
		}
		if got := strings.TrimSpace(out.String()); got != "15" {
			t.Fatalf("unexpected turn 3 output: got %q, want %q", got, "15")
		}

		// Turn 4: trailing value expr
		p4, err := ParseProgramWithAritiesForRepl("x = 10\nx = x + 5\nif x > 10\n  say x\nend\nx * 2\n", nil)
		if err != nil {
			t.Fatalf("turn 4 parse failed: %v", err)
		}
		val, err := ev.ExecStatements(p4.Body[len(p3.Body):], ev.global)
		if err != nil {
			t.Fatalf("turn 4 eval failed: %v", err)
		}
		if num, ok := val.(float64); !ok || num != 30 {
			t.Fatalf("unexpected turn 4 value: got %#v, want 30", val)
		}
	})

	t.Run("negative_matrix", func(t *testing.T) {
		cases := []struct {
			name      string
			src       string
			repl      bool
			wantStage string
			wantSubs  []string
		}{
			{
				name:      "top_level_assign",
				src:       "x = 10\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level variable assignment", "def x = ...", "to ... end", "step"},
			},
			{
				name:      "top_level_if",
				src:       "if 1 is 1\n  say \"a\"\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level control flow", "to ... end", "step"},
			},
			{
				name:      "top_level_for_each",
				src:       "loop over range 1 3\n  say it\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level control flow"},
			},
			{
				name:      "top_level_loop",
				src:       "loop\n  if 1 is 1 -> stop\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level control flow"},
			},
			{
				name:      "top_level_match",
				src:       "match \"a\"\n  \"a\"\n    say \"ok\"\n  else\n    say \"no\"\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"'match' is a value expression and must be assigned to a variable"},
			},
			{
				name:      "top_level_take",
				src:       "loop\n  v = take ch\n  say v\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level control flow"},
			},
			{
				name:      "top_level_spawn",
				src:       "to worker\n  say \"w\"\nend\nspawn worker\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"Top-level 'spawn'", "to ... end", "step"},
			},
			{
				name:      "top_level_save",
				src:       "import system\nsystem:save \"out.txt\" \"hi\"\n",
				wantStage: "TypeError",
				wantSubs:  []string{"Top-level", "system:save"},
			},
			{
				name:      "top_level_put",
				src:       "put ch 1\n",
				wantStage: "TypeError",
				wantSubs:  []string{"Top-level", "put"},
			},
			{
				name:      "top_level_close",
				src:       "close ch\n",
				wantStage: "TypeError",
				wantSubs:  []string{"Top-level", "close"},
			},
			{
				name:      "to_reads_step_var",
				src:       "to f returns number\n  -> x\nend\nstep \"s1\"\n  x = 10\nend\n",
				wantStage: "TypeError",
				wantSubs:  []string{"step variable \"x\"", "inside 'to f'"},
			},
			{
				name:      "test_reads_step_var",
				src:       "step \"s1\"\n  x = 10\nend\ntest \"t\"\n  expect x is 10\nend\n",
				wantStage: "TypeError",
				wantSubs:  []string{"step variable \"x\"", "inside a 'test' block"},
			},
			{
				name:      "repl_to_reads_top_level_var",
				src:       "x = 10\nto f returns number\n  -> x\nend\n",
				repl:      true,
				wantStage: "TypeError",
				wantSubs:  []string{"top-level variable \"x\"", "inside 'to f'"},
			},
			{
				name:      "runbook_mix_say",
				src:       "say \"hi\"\nstep \"s1\"\n  say \"a\"\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"cannot mix loose top-level statements"},
			},
			{
				name:      "runbook_mix_assign",
				src:       "x = 1\nstep \"s1\"\n  say x\nend\n",
				wantStage: "SyntaxError",
				wantSubs:  []string{"cannot mix loose top-level statements"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var err error
				if tc.repl {
					_, err = ParseProgramForRepl(tc.src)
				} else {
					_, err = ParseProgram(tc.src)
				}
				if err == nil {
					t.Fatalf("%s: expected %s, got nil", tc.name, tc.wantStage)
				}
				msg := err.Error()
				if !strings.Contains(msg, tc.wantStage) {
					t.Fatalf("%s: expected stage %q, got:\n%s", tc.name, tc.wantStage, msg)
				}
				for _, sub := range tc.wantSubs {
					if !strings.Contains(msg, sub) {
						t.Fatalf("%s: expected substring %q in error, got:\n%s", tc.name, sub, msg)
					}
				}
			})
		}
	})

	t.Run("lsp_to_inside_runbook_excludes_step_vars", func(t *testing.T) {
		src := `def CONST_LIMIT = 42

to helper p returns number
  local_v = p + 1
  -> local_v
end

step "s1"
  step_secret = 99
  say helper step_secret
end
`
		uri := "file:///tmp/runbook_scope.ease"
		// Cursor on line 4 (`  -> local_v`) inside `to helper`
		items := CompletionItemsForURIAt(uri, src, LSPPosition{Line: 4, Character: 5})
		labels := make(map[string]bool, len(items))
		for _, it := range items {
			labels[it.Label] = true
		}
		if labels["step_secret"] {
			t.Fatalf("LSP completion inside 'to helper' must NOT suggest step variable 'step_secret'")
		}
		if !labels["CONST_LIMIT"] {
			t.Fatalf("LSP completion inside 'to helper' MUST suggest def constant 'CONST_LIMIT'")
		}
		if !labels["local_v"] {
			t.Fatalf("LSP completion inside 'to helper' MUST suggest local variable 'local_v'")
		}
	})
}
