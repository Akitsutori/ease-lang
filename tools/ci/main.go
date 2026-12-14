package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

type ciConfig struct {
	race      bool
	version   string
	out       string
	vscode    bool
	srcBundle string
}

type ciContext struct {
	cfg     ciConfig
	easeBin string
}

type ciStep struct {
	title string
	run   func(*ciContext) error
}

func main() {
	defaultOut := "ease"
	if runtime.GOOS == "windows" {
		defaultOut = "ease.exe"
	}

	raceFlag := flag.Bool("race", false, "run go test with -race")
	versionFlag := flag.String("version", "dev", "version string embedded via ldflags")
	outFlag := flag.String("out", defaultOut, "output path for built CLI binary")
	vscodeFlag := flag.Bool("vscode", false, "validate and package the VS Code extension (.vsix)")
	srcBundleFlag := flag.String("src-bundle", "", "output path for concatenated source bundle (.txt)")
	flag.Parse()

	cfg := ciConfig{
		race:      *raceFlag,
		version:   *versionFlag,
		out:       *outFlag,
		vscode:    *vscodeFlag,
		srcBundle: *srcBundleFlag,
	}
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "ci error: %v\n", err)
		os.Exit(1)
	}
}

func run(cfg ciConfig) error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("locate working directory: %w", err)
	}
	root, err := findRepoRoot(wd)
	if err != nil {
		return fmt.Errorf("locate repo root: %w", err)
	}
	if chErr := os.Chdir(root); chErr != nil {
		return fmt.Errorf("chdir to repo root: %w", chErr)
	}

	ctx := &ciContext{cfg: cfg}
	steps := []ciStep{
		{
			title: "Formatting (gofmt) & Static Analysis (go vet, go mod tidy, gopls, staticcheck, tools/lint)",
			run:   (*ciContext).stepStaticAnalysis,
		},
		{
			title: "Go Unit & Integration Tests",
			run:   (*ciContext).stepGoTests,
		},
		{
			title: "Build Ease CLI (" + cfg.out + ")",
			run:   (*ciContext).stepBuildCLI,
		},
		{
			title: "Ease Feature & Conformance Tests",
			run:   (*ciContext).stepEaseTests,
		},
		{
			title: "Examples Verification",
			run:   (*ciContext).stepExamples,
		},
		{
			title: "Packaging Smoke Tests (Standalone Binary & WASM Bundle)",
			run:   (*ciContext).stepPackagingSmoke,
		},
		{
			title: "llms.txt Integrity Gate (100% Keyword Coverage + VERIFIED EXAMPLE)",
			run:   (*ciContext).stepLlmsGate,
		},
		{
			title: "Differential Fuzz Gate (Go vs. WASM, 5s)",
			run:   (*ciContext).stepDiffFuzz,
		},
	}
	if cfg.vscode {
		steps = append(steps, ciStep{
			title: "VS Code Extension Validation & Packaging (.vsix)",
			run:   (*ciContext).stepVSCodeExtension,
		})
	}
	if cfg.srcBundle != "" {
		steps = append(steps, ciStep{
			title: "Build Source Bundle (" + cfg.srcBundle + ")",
			run:   (*ciContext).stepSrcBundle,
		})
	}

	totalSteps := len(steps)
	for i, step := range steps {
		fmt.Printf("\n==> [%d/%d] %s\n", i+1, totalSteps, step.title)
		if stepErr := step.run(ctx); stepErr != nil {
			return stepErr
		}
	}

	fmt.Println("\nALL CI CHECKS PASSED.")
	return nil
}

func findRepoRoot(startDir string) (string, error) {
	dir := startDir
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, llmsErr := os.Stat(filepath.Join(dir, "llms.txt")); llmsErr == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not locate go.mod + llms.txt from working directory")
		}
		dir = parent
	}
}
