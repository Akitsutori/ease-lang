package llama

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReasoningOffSendsNoBudget(t *testing.T) {
	args := ServerConfig{ReasoningOff: true, Budget: 512, GPULayers: -1}.Args()
	if slices.Contains(args, "--reasoning-budget") || !slices.Contains(args, "off") {
		t.Fatalf("args = %v", args)
	}
}

func TestGPULayersOnlyWhenSet(t *testing.T) {
	if slices.Contains(ServerConfig{GPULayers: -1}.Args(), "-ngl") {
		t.Fatal("-ngl sent for default")
	}
	if !slices.Contains(ServerConfig{GPULayers: 20}.Args(), "-ngl") {
		t.Fatal("-ngl missing")
	}
}

func setTempLockPath(t *testing.T) string {
	t.Helper()
	prev := lockPath
	path := filepath.Join(t.TempDir(), "gpu.lock")
	lockPath = path
	t.Cleanup(func() { lockPath = prev })
	return path
}

func TestSecondLockHolderIsRefused(t *testing.T) {
	setTempLockPath(t)
	first, err := AcquireGPULock()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	if _, err := AcquireGPULock(); err == nil {
		t.Fatal("second runner got the GPU lock")
	}
}

func TestStaleLockIsTakenOver(t *testing.T) {
	path := setTempLockPath(t)
	if err := os.WriteFile(path, []byte("999999"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := AcquireGPULock()
	if err != nil {
		t.Fatalf("stale lock not taken over: %v", err)
	}
	defer l.Release()
}

func TestProcessAliveBounds(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Fatal("current process reported as dead")
	}
	for _, pid := range []int{0, -1} {
		if processAlive(pid) {
			t.Fatalf("invalid pid %d reported as alive", pid)
		}
	}
}

func TestExtractPrefersEaseFence(t *testing.T) {
	raw := "intro\n```text\nlonger other block here\n```\n```ease\nsay 1\n```"
	if got := ExtractCode(raw); got != "say 1" {
		t.Fatalf("got %q", got)
	}
}

func TestSpecInUserMessageWhenNotSystem(t *testing.T) {
	msgs := Messages("SPEC", "TASK", false)
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "SPEC\n\nTASK" {
		t.Fatalf("msgs = %+v", msgs)
	}
}

func TestLocalGGUFUsesModelFileFlag(t *testing.T) {
	args := ServerConfig{Model: "models/bonsai-Q2_0.gguf", GPULayers: -1}.Args()
	if !slices.Contains(args, "-m") || slices.Contains(args, "-hf") {
		t.Fatalf("expected -m for local gguf, got %v", args)
	}
	hfArgs := ServerConfig{Model: "unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS", GPULayers: -1}.Args()
	if !slices.Contains(hfArgs, "-hf") || slices.Contains(hfArgs, "-m") {
		t.Fatalf("expected -hf for repo spec, got %v", hfArgs)
	}
}

func TestMTPEnablesDraftMTPFlags(t *testing.T) {
	args := ServerConfig{Model: "models/bonsai-PTQ1_0-mtp.gguf", GPULayers: 99, MTP: true}.Args()
	for _, want := range []string{"-ngl", "99", "-fa", "on", "--spec-type", "draft-mtp", "--spec-draft-n-max", "2"} {
		if !slices.Contains(args, want) {
			t.Fatalf("missing %q in %v", want, args)
		}
	}
}
