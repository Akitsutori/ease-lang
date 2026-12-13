package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
