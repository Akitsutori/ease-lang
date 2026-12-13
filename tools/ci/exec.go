package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func runStream(name string, args ...string) error {
	return runStreamWithEnv(nil, name, args...)
}

func runStreamWithEnv(env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if env != nil {
		cmd.Env = env
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("command failed (%s %s): %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func runCapture(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("command failed (%s %s): %w\n%s", name, strings.Join(args, " "), err, out.String())
	}
	return out.String(), nil
}

func findToolBinary(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	gopathOut, err := runCapture("go", "env", "GOPATH")
	if err != nil {
		return "", err
	}
	gopath := strings.TrimSpace(gopathOut)
	if gopath == "" {
		return "", nil
	}
	exeName := name
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	candidate := filepath.Join(gopath, "bin", exeName)
	if _, statErr := os.Stat(candidate); statErr == nil {
		return candidate, nil
	}
	return "", nil
}

func trackedEaseFiles(dir string) ([]string, error) {
	wantDir := filepath.ToSlash(filepath.Clean(dir))
	var out []string

	cmd := exec.Command("git", "ls-files", wantDir+"/*.ease")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err == nil {
		for line := range strings.SplitSeq(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n") {
			p := strings.TrimSpace(line)
			if p == "" {
				continue
			}
			p = filepath.ToSlash(p)
			if filepath.ToSlash(filepath.Dir(p)) == wantDir {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		matches, err := filepath.Glob(filepath.Join(dir, "*.ease"))
		if err != nil {
			return nil, fmt.Errorf("glob %s: %w", dir, err)
		}
		for _, m := range matches {
			out = append(out, filepath.ToSlash(m))
		}
	}
	sort.Strings(out)
	return out, nil
}
