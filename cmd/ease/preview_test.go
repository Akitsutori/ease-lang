package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ease-lang/internal/desktop"
)

func TestParseVec3FlagEquivalence(t *testing.T) {
	v, err := parseVec3Flag("1.5, -2, 3.25")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != (desktop.Vec3{X: 1.5, Y: -2, Z: 3.25}) {
		t.Fatalf("unexpected vec3: %+v", v)
	}
	for _, bad := range []string{"", "1,2", "1,2,3,4", "1,abc,3"} {
		if _, err := parseVec3Flag(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func captureStderr(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := fn()
	_ = w.Close()
	os.Stderr = orig
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	_ = r.Close()
	return code, string(buf[:n])
}

func TestCmdPreviewEquivalenceErrorsAndFlags(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"no args", []string{}, 2, "Usage: ease preview"},
		{"unknown flag", []string{"-bogus"}, 2, "unknown flag"},
		{"two files", []string{"a.glb", "b.glb"}, 2, "expected a single"},
		{"missing out", []string{"-out"}, 2, "missing value after -out"},
		{"missing size", []string{"--size"}, 2, "missing value after --size"},
		{"invalid size", []string{"-size", "abc"}, 2, "invalid -size"},
		{"invalid zoom zero", []string{"-zoom=0"}, 2, "invalid -zoom"},
		{"invalid zoom neg", []string{"-zoom", "-2"}, 2, "invalid -zoom"},
		{"invalid yaw", []string{"-yaw", "nope"}, 2, "invalid -yaw"},
		{"invalid pitch", []string{"--pitch=nope"}, 2, "invalid -pitch"},
		{"invalid dist", []string{"-dist", "0"}, 2, "invalid -dist"},
		{"invalid target", []string{"-target", "1,2"}, 2, "invalid -target"},
		{"missing file", []string{filepath.Join(t.TempDir(), "missing.glb")}, 1, "preview:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stderr := captureStderr(t, func() int { return cmdPreview(tc.args) })
			if code != tc.code {
				t.Fatalf("args=%v code=%d want=%d stderr=%q", tc.args, code, tc.code, stderr)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Fatalf("args=%v stderr=%q missing %q", tc.args, stderr, tc.want)
			}
		})
	}

	// Corrupt GLB exits 1 with load error.
	badGLB := filepath.Join(t.TempDir(), "bad.glb")
	if err := os.WriteFile(badGLB, []byte("glTFcorrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stderr := captureStderr(t, func() int {
		return cmdPreview([]string{"-cull", "-single", "-size=64", "-zoom=1.5", "-yaw=45", "-pitch=-10", "-dist=1.0", "-target=0,0,0", badGLB})
	})
	if code != 1 || !strings.Contains(stderr, "preview:") {
		t.Fatalf("expected exit 1 on corrupt GLB, got code=%d stderr=%q", code, stderr)
	}

	// Valid .ease script with no 3D props exits 1 with explicit message.
	emptyEase := filepath.Join(t.TempDir(), "empty.ease")
	if err := os.WriteFile(emptyEase, []byte("def x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stderr = captureStderr(t, func() int { return cmdPreview([]string{emptyEase}) })
	if code != 1 || !strings.Contains(stderr, "did not build/export any 3D World3D props") {
		t.Fatalf("expected exit 1 on empty ease file, got code=%d stderr=%q", code, stderr)
	}
}
