package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestExtractVerifiedExample(t *testing.T) {
	t.Run("fenced markdown section", func(t *testing.T) {
		doc := "# Spec\n\n## VERIFIED EXAMPLE\n\n```ease\nx = 1\nassert x == 1\n```\n\n## Next\n"
		got, err := extractVerifiedExample(doc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "x = 1\nassert x == 1"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("plain section with CRLF", func(t *testing.T) {
		doc := "INTRO\r\nVERIFIED EXAMPLE\r\n\r\nx = 2\r\nassert x == 2\r\n## END\r\n"
		got, err := extractVerifiedExample(doc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "x = 2\nassert x == 2"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("missing section", func(t *testing.T) {
		if _, err := extractVerifiedExample("# Only Intro\n"); err == nil {
			t.Fatal("expected error for missing VERIFIED EXAMPLE")
		}
	})

	t.Run("empty section", func(t *testing.T) {
		if _, err := extractVerifiedExample("## VERIFIED EXAMPLE\n\n   \n"); err == nil {
			t.Fatal("expected error for empty VERIFIED EXAMPLE")
		}
	})

	t.Run("unclosed code fence", func(t *testing.T) {
		if _, err := extractVerifiedExample("## VERIFIED EXAMPLE\n```ease\nx = 1\n"); err == nil {
			t.Fatal("expected error for unclosed code fence")
		}
	})
}

func TestExtractMapStringKeys(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "sample.go")
	src := `package sample

var keywords = map[string]int{
	"let": 1,
	"if":  2,
	"for": 3,
}

var other = map[string]int{
	"skip": 1,
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("write sample.go: %v", err)
	}

	keys, err := extractMapStringKeys(srcPath, "keywords")
	if err != nil {
		t.Fatalf("extractMapStringKeys failed: %v", err)
	}
	want := []string{"let", "if", "for"}
	if !slices.Equal(keys, want) {
		t.Fatalf("got %v, want %v", keys, want)
	}

	if _, err := extractMapStringKeys(filepath.Join(dir, "missing.go"), "keywords"); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestMissingLlmsSymbols(t *testing.T) {
	text := "Ease supports `let`, `if`, and `print_line`."
	required := []string{"let", "if", "print", "print_line", "while"}
	got := missingLlmsSymbols(text, required)
	want := []string{"print", "while"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindRepoRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "llms.txt"), []byte("spec\n"), 0o600); err != nil {
		t.Fatalf("write llms.txt: %v", err)
	}
	nested := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	got, err := findRepoRoot(nested)
	if err != nil {
		t.Fatalf("findRepoRoot failed: %v", err)
	}
	if got != root {
		t.Fatalf("got %q, want %q", got, root)
	}

	noMarker := t.TempDir()
	if _, err := findRepoRoot(noMarker); err == nil || !strings.Contains(err.Error(), "could not locate") {
		t.Fatalf("expected locate error, got %v", err)
	}
}
