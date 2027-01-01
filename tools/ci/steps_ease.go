package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (c *ciContext) stepEaseTests() error {
	testFiles, err := trackedEaseFiles("tests")
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(filepath.Join("tests", "conformance")); statErr == nil {
		confFiles, confErr := trackedEaseFiles(filepath.Join("tests", "conformance"))
		if confErr != nil {
			return confErr
		}
		testFiles = append(testFiles, confFiles...)
	}
	if len(testFiles) == 0 {
		return fmt.Errorf("no .ease test files found in tests/")
	}
	for _, f := range testFiles {
		fmt.Printf("  ease test %s\n", f)
		if runErr := runStream(c.easeBin, "test", f); runErr != nil {
			return runErr
		}
	}
	return nil
}

func (c *ciContext) stepExamples() error {
	onlineOnlyExamples := map[string]bool{
		"examples/051_network.ease": true,
	}
	exampleFiles, err := trackedEaseFiles("examples")
	if err != nil {
		return err
	}
	if len(exampleFiles) == 0 {
		return fmt.Errorf("no .ease example files found in examples/")
	}
	for _, f := range exampleFiles {
		if onlineOnlyExamples[f] {
			fmt.Printf("  ease check & ast %s (online example)\n", f)
			if checkErr := runStream(c.easeBin, "check", f); checkErr != nil {
				return checkErr
			}
			if _, astErr := runCapture(c.easeBin, "ast", f); astErr != nil {
				return astErr
			}
			continue
		}
		fmt.Printf("  ease test %s\n", f)
		if testErr := runStream(c.easeBin, "test", f); testErr != nil {
			return testErr
		}
	}

	headlessRunExamples := []string{
		"examples/00_hello_world.ease",
		"examples/06_window.ease",
		"examples/07_http_server.ease",
		"examples/08_haunted_hotel.ease",
		"examples/09_clinic_simulation.ease",
		"examples/10_game_server.ease",
		"examples/11_chords_and_melodies.ease",
		"examples/12_pacman.ease",
		"examples/13_tetris.ease",
		"examples/14_game_of_life.ease",
		"examples/15_image_filters.ease",
		"examples/27_neon_particles.ease",
		"examples/28_neon_arena.ease",
		"examples/29_sprite_runner.ease",
		"examples/30_textured_gallery.ease",
		"examples/fibonacci.ease",
		"examples/showcase.ease",
	}
	for _, f := range headlessRunExamples {
		fmt.Printf("  ease run --ci %s\n", f)
		if runErr := runStream(c.easeBin, "run", f, "--ci"); runErr != nil {
			return runErr
		}
	}
	return nil
}

func (c *ciContext) stepPackagingSmoke() error {
	tmpDir, err := os.MkdirTemp("", "ease-ci-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	helloName := "hello"
	if runtime.GOOS == "windows" {
		helloName = "hello.exe"
	}
	helloBin := filepath.Join(tmpDir, helloName)
	if buildErr := runStream(c.easeBin, "build", "examples/00_hello_world.ease", "-o", helloBin); buildErr != nil {
		return buildErr
	}
	helloInfo, err := os.Stat(helloBin)
	if err != nil {
		return fmt.Errorf("stat standalone hello executable: %w", err)
	}
	if helloInfo.Size() >= 8*1024*1024 {
		return fmt.Errorf("expected slim wasm-exe for hello world (< 8 MiB), got %d bytes", helloInfo.Size())
	}
	helloOut, err := runCapture(helloBin)
	if err != nil {
		return err
	}
	if !strings.Contains(helloOut, "Hallo Welt") {
		return fmt.Errorf("unexpected standalone executable output: %q", helloOut)
	}

	windowName := "window_app"
	fallbackSrc := "examples/06_window.ease"
	if runtime.GOOS == "windows" {
		windowName = "window_app.exe"
		fallbackSrc = "examples/09_clinic_simulation.ease"
		slimWinBin := filepath.Join(tmpDir, "window_slim.exe")
		fmt.Println("  -> slim wasm-exe GUI smoke build: examples/06_window.ease")
		if buildErr := runStream(c.easeBin, "build", "examples/06_window.ease", "-o", slimWinBin); buildErr != nil {
			return buildErr
		}
		if info, statErr := os.Stat(slimWinBin); statErr != nil || info.Size() == 0 || info.Size() > 70*1024*1024/10 {
			return fmt.Errorf("expected slim wasm-exe for 06_window (<= 7.0 MiB), got err=%v", statErr)
		}
	}
	windowBin := filepath.Join(tmpDir, windowName)
	fmt.Printf("  -> fallback bundle smoke build: %s\n", fallbackSrc)
	if buildErr := runStream(c.easeBin, "build", fallbackSrc, "-o", windowBin); buildErr != nil {
		return buildErr
	}
	if info, statErr := os.Stat(windowBin); statErr != nil || info.Size() == 0 {
		return fmt.Errorf("missing or empty fallback bundle executable: %s", windowBin)
	}

	wasmExamples := []string{
		"examples/12_pacman.ease",
		"examples/13_tetris.ease",
		"examples/14_game_of_life.ease",
		"examples/15_image_filters.ease",
		"examples/27_neon_particles.ease",
		"examples/28_neon_arena.ease",
		"examples/29_sprite_runner.ease",
		"examples/30_textured_gallery.ease",
	}
	for _, wasmEx := range wasmExamples {
		wasmDir := filepath.Join(tmpDir, strings.TrimSuffix(filepath.Base(wasmEx), ".ease")+"_web")
		fmt.Printf("  -> web smoke build: %s\n", wasmEx)
		if buildErr := runStream(c.easeBin, "build", wasmEx, "--target", "web", "-o", wasmDir); buildErr != nil {
			return buildErr
		}
		for _, req := range []string{"index.html", "ease_host.js", "app.wasm"} {
			p := filepath.Join(wasmDir, req)
			if info, statErr := os.Stat(p); statErr != nil || info.Size() == 0 {
				return fmt.Errorf("missing or empty WASM build output for %s: %s", wasmEx, p)
			}
		}
		if _, lookErr := exec.LookPath("node"); lookErr == nil {
			if checkErr := runStream("node", "--check", filepath.Join(wasmDir, "ease_host.js")); checkErr != nil {
				return checkErr
			}
		}
	}
	return nil
}

func (c *ciContext) stepVSCodeExtension() error {
	jsonFiles := []string{
		"editors/vscode/package.json",
		"editors/vscode/language-configuration.json",
		"editors/vscode/syntaxes/ease.tmLanguage.json",
	}
	for _, jf := range jsonFiles {
		data, err := os.ReadFile(jf)
		if err != nil {
			return fmt.Errorf("read %s: %w", jf, err)
		}
		if !json.Valid(data) {
			return fmt.Errorf("invalid JSON in %s", jf)
		}
	}
	if _, err := exec.LookPath("node"); err == nil {
		if checkErr := runStream("node", "--check", "editors/vscode/extension.js"); checkErr != nil {
			return checkErr
		}
	}
	env := os.Environ()
	if c.cfg.version != "dev" {
		env = append(env, "EASE_VERSION="+c.cfg.version)
	}
	return runStreamWithEnv(env, "go", "run", "./editors/vscode")
}
