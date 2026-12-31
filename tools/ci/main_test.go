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

func TestBuildSourceBundle(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"z.go":                   "\uFEFFpackage main\r\nfunc main() {}\r\n",
		"a.md":                   "# Title\r\nhello\r\n",
		"sub/b.ease":             "say \"hi\"\r\n",
		"notes.txt":              "line1\nline2",
		"go.mod":                 "module example\n",
		"tools/lint/go.mod":      "module example/lint\n",
		"go.sum":                 "h1:abc\n",
		".github/ci.yml":         "name: ci\n",
		"cfg.yaml":               "k: v\n",
		"ext/app.js":             "console.log(1)\n",
		"pkg.json":               "{}\n",
		"run.py":                 "print(1)\n",
		"pyproject.toml":         "[project]\n",
		"ease_0.1.0_src.txt":     "OLD_BUNDLE",
		"ignored.png":            "PNG",
		"ignored.exe":            "MZ",
		".git/HEAD":              "ref: refs/heads/main\n",
		"tests/benchmark/a.go":   "package bench\n",
		"tests/challenge/a.json": "{\"challenge\":true}\n",
		"local/secret_notes.txt": "PRIVATE_LOCAL\n",
		"out_src.txt":            "OLD_SELF_CONTENT",
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	outPath := filepath.Join(root, "out_src.txt")
	if err := buildSourceBundle(root, outPath); err != nil {
		t.Fatalf("buildSourceBundle failed: %v", err)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	got := string(raw)
	if strings.Contains(got, "\r\n") {
		t.Fatalf("expected CRLF normalized to LF, got:\n%q", got)
	}
	if strings.Contains(got, "\uFEFF") {
		t.Fatalf("expected UTF-8 BOM stripped, got:\n%q", got)
	}
	for _, skip := range []string{"OLD_SELF_CONTENT", "OLD_BUNDLE", "out_src.txt", "ease_0.1.0_src.txt", "go.sum", "ignored.png", "ignored.exe", ".git/HEAD", "tests/benchmark/a.go", "package bench", "tests/challenge/a.json", "local/secret_notes.txt", "PRIVATE_LOCAL"} {
		if strings.Contains(got, skip) {
			t.Fatalf("bundle must exclude %s:\n%s", skip, got)
		}
	}
	for _, wantHeader := range []string{
		"=== .github/ci.yml ===",
		"=== a.md ===",
		"=== cfg.yaml ===",
		"=== ext/app.js ===",
		"=== go.mod ===",
		"=== notes.txt ===",
		"=== pkg.json ===",
		"=== pyproject.toml ===",
		"=== run.py ===",
		"=== sub/b.ease ===",
		"=== tools/lint/go.mod ===",
		"=== z.go ===",
	} {
		if !strings.Contains(got, wantHeader) {
			t.Fatalf("expected header %q in bundle:\n%s", wantHeader, got)
		}
	}
}
