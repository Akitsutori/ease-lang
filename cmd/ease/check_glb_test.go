package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
)

func TestCmdCheckGLBBudgetAndTop(t *testing.T) {
	classicGLB := filepath.Join("..", "..", "tests", "benchmark_3d", "submissions", "kids_tricycle", "kids_tricycle_classic.glb")

	// 1. Failing budget returns exit 1 with explicit violations and top offender table.
	var out, errOut bytes.Buffer
	code := cmdCheckWithWriters([]string{
		"--glb", "--max-tris", "5000", "--max-meshes=1", "--max-materials", "1", "--top", "5", classicGLB,
	}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 on exceeded budget, got %d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "FAIL:") || !strings.Contains(out.String(), "top 5") {
		t.Fatalf("expected FAIL summary and top 5 table, got out=%q", out.String())
	}
	for _, want := range []string{"max-tris", "max-meshes", "max-materials"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("expected %q in stderr, got %q", want, errOut.String())
		}
	}

	// 2. JSON mode returns ok=false, errors, and top_groups when --top is passed.
	out.Reset()
	errOut.Reset()
	code = cmdCheckWithWriters([]string{
		"--glb", "--json", "--max-tris=5000", "--top=3", classicGLB,
	}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 in JSON mode, got %d", code)
	}
	var payload struct {
		OK        bool                  `json:"ok"`
		Triangles int                   `json:"triangles"`
		Errors    []string              `json:"errors"`
		TopGroups []desktop.GLBTriGroup `json:"top_groups"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if payload.OK || len(payload.Errors) == 0 || len(payload.TopGroups) != 3 {
		t.Fatalf("unexpected JSON payload: %+v", payload)
	}

	// 3. Invalid budget argument returns exit 2.
	out.Reset()
	errOut.Reset()
	code = cmdCheckWithWriters([]string{"--glb", "--max-tris", "abc", classicGLB}, &out, &errOut)
	if code != 2 {
		t.Fatalf("expected exit 2 on invalid --max-tris, got %d err=%q", code, errOut.String())
	}

	// 4. Generous budget passes with exit 0.
	out.Reset()
	errOut.Reset()
	code = cmdCheckWithWriters([]string{"--glb", "--max-tris", "50000", "--max-meshes", "200", "--max-materials", "20", classicGLB}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 on generous budget, got %d err=%q", code, errOut.String())
	}

	// 5. Self-compare passes with 0% deviation and reports compare metrics.
	out.Reset()
	errOut.Reset()
	code = cmdCheckWithWriters([]string{"--glb", "--compare", classicGLB, "--max-hausdorff-ratio", "0.001", classicGLB}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 on self-compare, got %d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "compare vs") || !strings.Contains(out.String(), "hausdorff=0.0000m") {
		t.Fatalf("expected compare summary in stdout, got %q", out.String())
	}

	// 6. Compare against a different asset (pastel vs classic) fails tight hausdorff budget.
	pastelGLB := filepath.Join("..", "..", "tests", "benchmark_3d", "submissions", "kids_tricycle", "kids_tricycle_pastel.glb")
	out.Reset()
	errOut.Reset()
	code = cmdCheckWithWriters([]string{"--glb", "--compare", classicGLB, "--max-hausdorff-ratio", "0.001", pastelGLB}, &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 comparing pastel vs classic under tight budget, got %d", code)
	}
	if !strings.Contains(errOut.String(), "max-hausdorff-ratio") {
		t.Fatalf("expected max-hausdorff-ratio error in stderr, got %q", errOut.String())
	}
}
