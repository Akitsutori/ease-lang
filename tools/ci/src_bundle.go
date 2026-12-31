package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func isSourceBundleFile(path string) bool {
	lower := strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
	if strings.HasPrefix(lower, "tests/benchmark/") || strings.HasPrefix(lower, "tests/challenge/") || strings.HasPrefix(lower, "local/") {
		return false
	}
	if strings.HasSuffix(lower, "_src.txt") {
		return false
	}
	if strings.EqualFold(filepath.Base(path), "go.mod") {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go", ".ease", ".md", ".txt", ".yml", ".yaml", ".js", ".json", ".py", ".toml":
		return true
	default:
		return false
	}
}

func collectTrackedSourceFiles(root string) ([]string, bool) {
	cmd := exec.Command("git", "-C", root, "ls-files")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	var out []string
	for line := range strings.SplitSeq(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n") {
		p := strings.TrimSpace(line)
		if p == "" {
			continue
		}
		p = filepath.ToSlash(filepath.Clean(p))
		if isSourceBundleFile(p) {
			out = append(out, p)
		}
	}
	return out, len(out) > 0
}

func collectWalkSourceFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			if rel, relErr := filepath.Rel(root, path); relErr == nil {
				relSlash := strings.ToLower(filepath.ToSlash(filepath.Clean(rel)))
				if relSlash == "local" || relSlash == "tests/benchmark" || relSlash == "tests/challenge" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(filepath.Clean(rel))
		if !isSourceBundleFile(relSlash) {
			return nil
		}
		out = append(out, relSlash)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func resolveBundleExcludeRel(root, outPath string) string {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return filepath.ToSlash(filepath.Clean(outPath))
	}
	absOut := outPath
	if !filepath.IsAbs(absOut) {
		absOut = filepath.Join(absRoot, outPath)
	}
	absOut, err = filepath.Abs(absOut)
	if err != nil {
		return filepath.ToSlash(filepath.Clean(outPath))
	}
	rel, err := filepath.Rel(absRoot, absOut)
	if err != nil {
		return filepath.ToSlash(filepath.Clean(outPath))
	}
	return filepath.ToSlash(filepath.Clean(rel))
}

func buildSourceBundle(root, outPath string) error {
	if strings.TrimSpace(outPath) == "" {
		return fmt.Errorf("source bundle output path cannot be empty")
	}
	files, ok := collectTrackedSourceFiles(root)
	if !ok {
		var walkErr error
		files, walkErr = collectWalkSourceFiles(root)
		if walkErr != nil {
			return fmt.Errorf("collect source files: %w", walkErr)
		}
	}

	excludeRel := resolveBundleExcludeRel(root, outPath)
	filtered := make([]string, 0, len(files))
	for _, rel := range files {
		if rel == excludeRel {
			continue
		}
		filtered = append(filtered, rel)
	}
	slices.Sort(filtered)

	var buf bytes.Buffer
	for _, rel := range filtered {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		text := strings.TrimPrefix(string(raw), "\uFEFF")
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.TrimRight(text, "\n")
		fmt.Fprintf(&buf, "\n=== %s ===\n", rel)
		if text != "" {
			buf.WriteString(text)
			buf.WriteByte('\n')
		}
	}

	if dir := filepath.Dir(outPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output dir %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write source bundle %s: %w", outPath, err)
	}
	fmt.Printf("  source bundle: %s (%d files, %d bytes)\n", outPath, len(filtered), buf.Len())
	return nil
}

func (c *ciContext) stepSrcBundle() error {
	return buildSourceBundle(".", c.cfg.srcBundle)
}
