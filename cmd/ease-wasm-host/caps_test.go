package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostCapPolicyEnvAndEnforcement(t *testing.T) {
	p, err := loadHostCapPolicyFromEnv(func(string) string { return "" })
	if err != nil || p.Enforce {
		t.Fatalf("expected empty EASE_CAPS to yield Enforce=false, got %+v err=%v", p, err)
	}

	base := t.TempDir()
	allowed := filepath.Join(base, "ok")
	if mkErr := os.MkdirAll(allowed, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	jsonPolicy := `{"enforce":true,"allow_read":[` + `"` + filepath.ToSlash(allowed) + `"` + `],"allow_run":["echo"]}`
	p, err = loadHostCapPolicyFromEnv(func(k string) string {
		if k == "EASE_CAPS" {
			return jsonPolicy
		}
		return ""
	})
	if err != nil || !p.Enforce {
		t.Fatalf("failed to parse EASE_CAPS: %v", err)
	}

	if err := p.checkPath("fs-read", filepath.Join(allowed, "..ok.txt")); err != nil {
		t.Fatalf("expected ..ok.txt inside allowed dir to pass, got: %v", err)
	}
	if err := p.checkPath("fs-read", filepath.Join(allowed, "..", "secret.txt")); err == nil {
		t.Fatalf("expected traversal outside allowed dir to be denied")
	}
	if err := p.checkPath("fs-write", filepath.Join(allowed, "out.txt")); err == nil {
		t.Fatalf("expected fs-write to be denied without allow_write")
	}
	if err := p.checkRunProgram("echo"); err != nil {
		t.Fatalf("expected bare echo allowed, got: %v", err)
	}
	if err := p.checkRunProgram("./evil/echo"); err == nil {
		t.Fatalf("expected ./evil/echo bypass rejected")
	}
	if err := p.checkEnv("system.environment"); err == nil || !strings.Contains(err.Error(), "sys-env denied") {
		t.Fatalf("expected sys-env denied, got: %v", err)
	}
	if err := p.checkUI("ask"); err == nil || !strings.Contains(err.Error(), "ui denied") {
		t.Fatalf("expected ui denied, got: %v", err)
	}
	if err := p.checkMedia("screen:open"); err == nil || !strings.Contains(err.Error(), "media denied") {
		t.Fatalf("expected media denied, got: %v", err)
	}
}
