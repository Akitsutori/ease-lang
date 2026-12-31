package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIDocCommands(t *testing.T) {
	t.Setenv("EASE_STD", "")

	// `ease doc` lists standard modules.
	var out, errOut bytes.Buffer
	if code := cmdDocWithWriters(nil, &out, &errOut); code != 0 {
		t.Fatalf("ease doc failed code=%d stderr=%q", code, errOut.String())
	}
	for _, mod := range []string{"math", "network", "random", "screen", "synth", "system", "testing", "text"} {
		if !strings.Contains(out.String(), mod) {
			t.Fatalf("expected %q in ease doc output:\n%s", mod, out.String())
		}
	}

	// `ease doc screen` shows unions, records (with field names), and functions.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"screen"}, &out, &errOut); code != 0 {
		t.Fatalf("ease doc screen failed code=%d stderr=%q", code, errOut.String())
	}
	for _, want := range []string{"module screen", "Unions:", "Records:", "Functions:", "def Shape", "Sprite", "def Screen (width, height, title, fps (required), cursor)", "to screen:draw", "to screen:texture"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in ease doc screen output:\n%s", want, out.String())
		}
	}

	// `ease doc screen draw` shows exact symbol detail without "Host:" line in text mode.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"screen", "draw"}, &out, &errOut); code != 0 {
		t.Fatalf("ease doc screen draw failed code=%d stderr=%q", code, errOut.String())
	}
	for _, want := range []string{"to screen:draw target item_or_list", "Capability: media", "Sprite"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in ease doc screen draw output:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Host:") {
		t.Fatalf("text output must not contain Host: line:\n%s", out.String())
	}

	// `ease doc --json screen draw` retains host metadata inside consistent DocLookupResult schema.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"--json", "screen", "draw"}, &out, &errOut); code != 0 {
		t.Fatalf("ease doc --json screen draw failed code=%d stderr=%q", code, errOut.String())
	}
	var lookup struct {
		Module  string            `json:"module"`
		Symbol  string            `json:"symbol"`
		Matches []json.RawMessage `json:"matches"`
	}
	if err := json.Unmarshal(out.Bytes(), &lookup); err != nil {
		t.Fatalf("invalid DocLookupResult JSON: %v\n%s", err, out.String())
	}
	if lookup.Module != "screen" || lookup.Symbol != "draw" || len(lookup.Matches) != 1 {
		t.Fatalf("unexpected lookup JSON: %+v", lookup)
	}
	if !strings.Contains(out.String(), `"screen_draw"`) || !strings.Contains(out.String(), `"arity": 2`) || !strings.Contains(out.String(), `"internal_hint": "screen:draw"`) {
		t.Fatalf("expected host metadata in --json output:\n%s", out.String())
	}

	// `ease doc screen.Sprite` works with dot syntax.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"screen.Sprite"}, &out, &errOut); code != 0 {
		t.Fatalf("ease doc screen.Sprite failed code=%d stderr=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "def screen.Sprite") || !strings.Contains(out.String(), "frames = 1") {
		t.Fatalf("unexpected ease doc screen.Sprite output:\n%s", out.String())
	}

	// `ease doc --json screen` emits valid JSON.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"--json", "screen"}, &out, &errOut); code != 0 {
		t.Fatalf("ease doc --json screen failed code=%d stderr=%q", code, errOut.String())
	}
	if !json.Valid(out.Bytes()) {
		t.Fatalf("invalid JSON from ease doc --json screen:\n%s", out.String())
	}

	// Unknown module and unknown symbol return non-zero with clear stderr.
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"nonexistent_mod"}, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "not found") {
		t.Fatalf("expected error for unknown module, got code=%d stderr=%q", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{"screen", "NoSuchSym"}, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "not found") {
		t.Fatalf("expected error for unknown symbol, got code=%d stderr=%q", code, errOut.String())
	}

	// Local `.ease` file module via CLI.
	localFile := filepath.Join(t.TempDir(), "math.ease")
	if err := os.WriteFile(localFile, []byte("# Math utils\n\n# Double value\nto dbl x returns number\n    -> x * 2\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters([]string{localFile}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "Math utils") || !strings.Contains(out.String(), "to math:dbl") {
		t.Fatalf("expected local file module doc, got code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Invalid EASE_STD fails with exit code 1 in `ease doc`.
	t.Setenv("EASE_STD", filepath.Join(t.TempDir(), "missing_std"))
	out.Reset()
	errOut.Reset()
	if code := cmdDocWithWriters(nil, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "EASE_STD") {
		t.Fatalf("expected exit code 1 and EASE_STD error, got code=%d stderr=%q", code, errOut.String())
	}
}
