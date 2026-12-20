package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// gradeResult is the verdict for one submission.
type gradeResult struct {
	Check  bool   `json:"check"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail,omitempty"` // first error line when check or tests fail
}

// grader runs `ease check` and `ease test` (submission + hidden test) with a time limit.
type grader struct {
	easeExe string
	workDir string
	timeout time.Duration
}

// buildEase compiles the Ease CLI once per run into workDir.
func buildEase(root, workDir string) (string, error) {
	exe := filepath.Join(workDir, "ease.exe")
	cmd := exec.Command("go", "build", "-o", exe, "./cmd/ease")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build ease: %v: %s", err, out)
	}
	return exe, nil
}

func (g grader) grade(id, code, hiddenTest string) gradeResult {
	code = stripTestBlocks(code)
	subPath := filepath.Join(g.workDir, id+".ease")
	if err := os.WriteFile(subPath, []byte(code+"\n"), 0o644); err != nil {
		return gradeResult{Detail: err.Error()}
	}
	if out, err := g.run("check", subPath); err != nil {
		return gradeResult{Detail: firstLine(out, err)}
	}
	testPath := filepath.Join(g.workDir, id+"_test.ease")
	if err := os.WriteFile(testPath, []byte(code+"\n\n"+hiddenTest), 0o644); err != nil {
		return gradeResult{Check: true, Detail: err.Error()}
	}
	if out, err := g.run("test", testPath); err != nil {
		return gradeResult{Check: true, Detail: firstLine(out, err)}
	}
	return gradeResult{Check: true, Pass: true}
}

func (g grader) run(verb, path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, g.easeExe, verb, path).CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return string(out), fmt.Errorf("timeout after %s", g.timeout)
	}
	return string(out), err
}

// firstLine keeps the first meaningful error line so reports stay small for the optimizer.
func firstLine(out string, err error) string {
	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); strings.Contains(line, "Error") || strings.Contains(line, "FAIL") {
			return line
		}
	}
	return err.Error()
}

var testStartRe = regexp.MustCompile(`^test\s+"`)

// stripTestBlocks removes the model's own top-level `test "..." ... end` blocks: the task
// measures the requested functions, and a wrong self-written test must not fail them.
// A block is the lines from `test "` at column 0 up to the next `end` at column 0.
func stripTestBlocks(code string) string {
	var kept []string
	inTest := false
	for line := range strings.SplitSeq(code, "\n") {
		switch {
		case !inTest && testStartRe.MatchString(line):
			inTest = true
		case inTest && strings.TrimRight(line, " \t\r") == "end":
			inTest = false
		case !inTest:
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
