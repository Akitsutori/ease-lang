package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func (c *ciContext) stepStaticAnalysis() error {
	unformatted, err := runCapture("gofmt", "-l", "./cmd", "./internal", "./editors", "./tools", "./tests/benchmark")
	if err != nil {
		return err
	}
	if strings.TrimSpace(unformatted) != "" {
		return fmt.Errorf("unformatted Go files (run gofmt -w):\n%s", unformatted)
	}
	if err := runCrossOSVetAndBuild(); err != nil {
		return err
	}
	if err := runModTidyDiff(""); err != nil {
		return err
	}
	if err := runModTidyDiff(filepath.Join("tools", "lint")); err != nil {
		return err
	}
	if err := runGoplsCheck(); err != nil {
		return err
	}
	if err := runStaticcheck(); err != nil {
		return err
	}
	return runEaseLint()
}

func headlessCITestEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "DISPLAY=") || strings.HasPrefix(kv, "WAYLAND_DISPLAY=") ||
			strings.HasPrefix(kv, "EASE_TEST_GL=") || strings.HasPrefix(kv, "EASE_NO_DISPLAY=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "EASE_NO_DISPLAY=1")
}

func (c *ciContext) stepGoTests() error {
	env := headlessCITestEnv()
	testArgs := []string{"test", "-count=1"}
	if c.cfg.race {
		testArgs = append(testArgs, "-race")
	}
	rootArgs := append(append([]string(nil), testArgs...), "./...")
	if err := runStreamWithEnv(env, "go", rootArgs...); err != nil {
		return err
	}
	lintTestArgs := append([]string{"test", "-C", filepath.Join("tools", "lint")}, testArgs[1:]...)
	lintTestArgs = append(lintTestArgs, "./...")
	return runStreamWithEnv(env, "go", lintTestArgs...)
}

func (c *ciContext) stepBuildCLI() error {
	rawStubFile, err := os.CreateTemp("", "ease-wasm-host-raw-*")
	if err != nil {
		return fmt.Errorf("create temp stub file: %w", err)
	}
	rawStubPath := rawStubFile.Name()
	_ = rawStubFile.Close()
	defer func() { _ = os.Remove(rawStubPath) }()

	if buildErr := runStream("go", "build", "-trimpath", "-ldflags=-s -w", "-o", rawStubPath, "./cmd/ease-wasm-host"); buildErr != nil {
		return buildErr
	}

	rawStubBytes, err := os.ReadFile(rawStubPath)
	if err != nil {
		return fmt.Errorf("read raw wasm host stub: %w", err)
	}
	gzStubPath := filepath.Join("internal", "ease", "wasm_host_stub.bin.gz")
	defer func() { _ = os.Remove(gzStubPath) }()

	if writeErr := writeGzipStub(gzStubPath, rawStubBytes); writeErr != nil {
		return writeErr
	}

	ldflags := fmt.Sprintf("-s -w -X ease-lang/internal/ease.Version=%s", c.cfg.version)
	if buildErr := runStream("go", "build", "-tags", "embedwasmhost", "-trimpath", "-ldflags", ldflags, "-o", c.cfg.out, "./cmd/ease"); buildErr != nil {
		return buildErr
	}

	absOut, err := filepath.Abs(c.cfg.out)
	if err != nil {
		return fmt.Errorf("resolve binary path: %w", err)
	}
	verOut, err := runCapture(absOut, "version")
	if err != nil {
		return err
	}
	fmt.Print(verOut)
	if !strings.Contains(verOut, c.cfg.version) {
		return fmt.Errorf("expected version output to contain %q, got %q", c.cfg.version, verOut)
	}
	c.easeBin = absOut
	return nil
}

func writeGzipStub(gzStubPath string, rawStubBytes []byte) error {
	gzFile, err := os.Create(gzStubPath)
	if err != nil {
		return fmt.Errorf("create %s: %w", gzStubPath, err)
	}
	gw, err := gzip.NewWriterLevel(gzFile, gzip.BestCompression)
	if err != nil {
		_ = gzFile.Close()
		return fmt.Errorf("create gzip writer: %w", err)
	}
	if _, wErr := gw.Write(rawStubBytes); wErr != nil {
		_ = gw.Close()
		_ = gzFile.Close()
		return fmt.Errorf("gzip wasm host stub: %w", wErr)
	}
	if cErr := gw.Close(); cErr != nil {
		_ = gzFile.Close()
		return fmt.Errorf("close gzip writer: %w", cErr)
	}
	if cErr := gzFile.Close(); cErr != nil {
		return fmt.Errorf("close %s: %w", gzStubPath, cErr)
	}
	gzInfo, err := os.Stat(gzStubPath)
	if err != nil {
		return fmt.Errorf("stat %s: %w", gzStubPath, err)
	}
	if gzInfo.Size() >= int64(len(rawStubBytes)) {
		return fmt.Errorf("compressed wasm host stub (%d bytes) is not smaller than raw binary (%d bytes)", gzInfo.Size(), len(rawStubBytes))
	}
	fmt.Printf("  wasm_host_stub: %d bytes raw -> %d bytes gzip\n", len(rawStubBytes), gzInfo.Size())
	return nil
}

func (c *ciContext) stepDiffFuzz() error {
	if err := runStream("go", "test", "./internal/ease", "-run=^$", "-fuzz=FuzzWasmInterpreterParity", "-fuzztime=5s"); err != nil {
		return err
	}
	for _, target := range []string{"FuzzLexerAndParser", "FuzzMatchRuntimeAndWasmParity", "FuzzJSONAndCSVBoundaries"} {
		if err := runStream("go", "test", "./internal/ease", "-run=^$", "-fuzz=^"+target+"$", "-fuzztime=1s"); err != nil {
			return err
		}
	}
	return nil
}

func runModTidyDiff(dir string) error {
	var args []string
	if dir != "" {
		args = append(args, "-C", dir)
	}
	args = append(args, "mod", "tidy", "-diff")
	cmd := exec.Command("go", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		label := "root"
		if dir != "" {
			label = dir
		}
		return fmt.Errorf("%s go.mod / go.sum are not tidy (run go mod tidy) (%w):\n%s\n%s",
			label, err, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	return nil
}

func runGoplsCheck() error {
	goplsBin, err := findToolBinary("gopls")
	if err != nil {
		return err
	}
	if goplsBin == "" {
		fmt.Println("  note: gopls not found in PATH or GOPATH/bin (install via: go install golang.org/x/tools/gopls@latest); skipping gopls check")
		return nil
	}

	roots := []string{"cmd", "internal", "editors", "tools", "tests/benchmark"}
	var goFiles []string
	for _, root := range roots {
		if _, statErr := os.Stat(root); statErr != nil {
			continue
		}
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".go") {
				goFiles = append(goFiles, path)
			}
			return nil
		})
		if walkErr != nil {
			return fmt.Errorf("walk %s for Go files: %w", root, walkErr)
		}
	}
	sort.Strings(goFiles)
	if len(goFiles) == 0 {
		return nil
	}

	cacheDir, err := os.MkdirTemp("", "ease-gopls-cache-*")
	if err != nil {
		return fmt.Errorf("create temp dir for gopls: %w", err)
	}
	defer func() { _ = os.RemoveAll(cacheDir) }()

	args := append([]string{"check"}, goFiles...)
	cmd := exec.Command(goplsBin, args...)
	cmd.Env = isolatedCacheEnv(cacheDir)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()
	if runErr != nil || strings.TrimSpace(out.String()) != "" {
		return fmt.Errorf("gopls check failed (%w):\n%s", runErr, out.String())
	}
	fmt.Printf("  gopls check passed (%d Go files)\n", len(goFiles))
	return nil
}

func withGOOS(baseEnv []string, goos string) []string {
	out := make([]string, 0, len(baseEnv)+1)
	for _, kv := range baseEnv {
		if strings.HasPrefix(kv, "GOOS=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GOOS="+goos)
}

func runCrossOSVetAndBuild() error {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		cmd := exec.Command("go", "vet", "./...")
		cmd.Env = withGOOS(os.Environ(), goos)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go vet (GOOS=%s) failed (%w):\n%s", goos, err, strings.TrimSpace(out.String()))
		}
	}
	tmpDir, err := os.MkdirTemp("", "ease-cross-build-*")
	if err != nil {
		return fmt.Errorf("create temp dir for cross-build: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	for _, goos := range []string{"windows", "linux"} {
		outDir := filepath.Join(tmpDir, goos)
		if mkErr := os.MkdirAll(outDir, 0o755); mkErr != nil {
			return mkErr
		}
		cmd := exec.Command("go", "build", "-o", outDir, "./cmd/ease", "./cmd/ease-wasm-host")
		cmd.Env = withGOOS(os.Environ(), goos)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if bErr := cmd.Run(); bErr != nil {
			return fmt.Errorf("cross-build (GOOS=%s) failed (%w):\n%s", goos, bErr, strings.TrimSpace(out.String()))
		}
	}
	fmt.Println("  cross-OS go vet (windows/linux/darwin) & go build (windows/linux) passed")
	return nil
}

func runStaticcheck() error {
	tmpDir, err := os.MkdirTemp("", "ease-staticcheck-bin-*")
	if err != nil {
		return fmt.Errorf("create temp dir for staticcheck: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	scBin := filepath.Join(tmpDir, "staticcheck")
	if runtime.GOOS == "windows" {
		scBin += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-C", filepath.Join("tools", "lint"), "-o", scBin, "honnef.co/go/tools/cmd/staticcheck")
	var buildOut bytes.Buffer
	buildCmd.Stdout = &buildOut
	buildCmd.Stderr = &buildOut
	if bErr := buildCmd.Run(); bErr != nil {
		return fmt.Errorf("build pinned staticcheck failed (%w):\n%s", bErr, strings.TrimSpace(buildOut.String()))
	}

	for _, goos := range []string{"windows", "linux"} {
		cacheDir := filepath.Join(tmpDir, "cache-"+goos)
		if mkErr := os.MkdirAll(cacheDir, 0o755); mkErr != nil {
			return mkErr
		}
		cmd := exec.Command(scBin, "-checks=all,-ST*", "./...")
		cmd.Env = withGOOS(isolatedCacheEnv(cacheDir), goos)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil || strings.TrimSpace(stdout.String()) != "" {
			return fmt.Errorf("staticcheck (GOOS=%s) failed (%w):\n%s\n%s", goos, runErr, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
		}
	}
	fmt.Println("  staticcheck passed (-checks=all,-ST*, pinned via tools/lint, windows+linux)")
	return nil
}

func runEaseLint() error {
	tmpDir, err := os.MkdirTemp("", "ease-lint-bin-*")
	if err != nil {
		return fmt.Errorf("create temp dir for tools/lint: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	lintBin := filepath.Join(tmpDir, "ease-lint")
	if runtime.GOOS == "windows" {
		lintBin += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-C", filepath.Join("tools", "lint"), "-o", lintBin, ".")
	var buildOut bytes.Buffer
	buildCmd.Stdout = &buildOut
	buildCmd.Stderr = &buildOut
	if bErr := buildCmd.Run(); bErr != nil {
		return fmt.Errorf("build tools/lint failed (%w):\n%s", bErr, buildOut.String())
	}

	listCmd := exec.Command("go", "list", "./...")
	var listOut bytes.Buffer
	listCmd.Stdout = &listOut
	if err := listCmd.Run(); err != nil {
		return fmt.Errorf("list packages for tools/lint: %w", err)
	}
	var lintPkgs []string
	for line := range strings.SplitSeq(strings.ReplaceAll(listOut.String(), "\r\n", "\n"), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || p == "ease-lang/local" || strings.HasPrefix(p, "ease-lang/local/") {
			continue
		}
		lintPkgs = append(lintPkgs, p)
	}
	for _, goos := range []string{"windows", "linux"} {
		lintCmd := exec.Command(lintBin, lintPkgs...)
		lintCmd.Env = withGOOS(os.Environ(), goos)
		var stdout, stderr bytes.Buffer
		lintCmd.Stdout = &stdout
		lintCmd.Stderr = &stderr
		if lErr := lintCmd.Run(); lErr != nil || strings.TrimSpace(stdout.String()) != "" {
			return fmt.Errorf("tools/lint (GOOS=%s) failed (%w):\n%s\n%s", goos, lErr, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
		}
	}
	fmt.Println("  tools/lint passed (windows+linux: SA*/S*/QF*/modernize/unparam/errcheck/nilness/shadow/scannererr/copylock/lostcancel/unusedresult/easecog/easeifelse)")
	return nil
}

func isolatedCacheEnv(cacheDir string) []string {
	return append(os.Environ(),
		"LOCALAPPDATA="+cacheDir,
		"APPDATA="+cacheDir,
		"XDG_CACHE_HOME="+cacheDir,
		"XDG_CONFIG_HOME="+cacheDir,
	)
}
