package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newGrader(t *testing.T) grader {
	t.Helper()
	root, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	dir := t.TempDir()
	exe, err := buildEase(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	return grader{easeExe: exe, workDir: dir, timeout: 20 * time.Second}
}

// Every hidden test must reject a program that does not implement the task,
// and accept the reference solution.
func TestHiddenTestsRejectStubAndAcceptReference(t *testing.T) {
	tasks, err := loadTasks(filepath.Join("..", "micro", "tasks"), "")
	if err != nil {
		t.Fatal(err)
	}
	g := newGrader(t)
	for _, tk := range tasks {
		if r := g.grade(tk.ID+"_stub", `say "stub"`, tk.HiddenTest); r.Pass {
			t.Errorf("%s: stub passes the hidden test", tk.ID)
		}
		if r := g.grade(tk.ID+"_ref", tk.Reference, tk.HiddenTest); !r.Pass {
			t.Errorf("%s: reference fails: %s", tk.ID, r.Detail)
		}
	}
}

func TestWrongButValidCodeFailsPassNotCheck(t *testing.T) {
	g := newGrader(t)
	raw, err := os.ReadFile(filepath.Join("..", "micro", "tasks", "02_not_equal", "hidden_test.ease"))
	if err != nil {
		t.Fatal(err)
	}
	wrong := "to compare_codes a b returns text -> \"same\""
	r := g.grade("wrong", wrong, string(raw))
	if !r.Check || r.Pass {
		t.Fatalf("want check ok and pass failed, got %+v", r)
	}
}

func TestOnlyFilterMatchesPrefixes(t *testing.T) {
	if !matchesFilter("03_loop", "01,03") || matchesFilter("13_match", "3") {
		t.Fatal("prefix filter wrong")
	}
}

func TestSyntaxErrorFailsCheck(t *testing.T) {
	g := newGrader(t)
	if r := g.grade("broken", "to compare_codes a b returns\n", "test \"x\"\nend\n"); r.Check || r.Pass {
		t.Fatalf("broken code passed check: %+v", r)
	}
}

func TestOwnWrongTestDoesNotFailCorrectSolution(t *testing.T) {
	g := newGrader(t)
	raw, err := os.ReadFile(filepath.Join("..", "micro", "tasks", "02_not_equal", "hidden_test.ease"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := os.ReadFile(filepath.Join("..", "micro", "tasks", "02_not_equal", "reference.ease"))
	if err != nil {
		t.Fatal(err)
	}
	withOwnTest := string(ref) + "\ntest \"mine\"\n  expect compare_codes \"a\" \"a\" is \"diff\"\nend\n"
	if r := g.grade("own", withOwnTest, string(raw)); !r.Pass {
		t.Fatalf("model's own wrong test failed a correct solution: %+v", r)
	}
}
