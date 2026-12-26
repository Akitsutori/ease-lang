package ease

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapabilityStrictSandboxDefaultDenyAndPureAllowed(t *testing.T) {
	pureSrc := `import random
to start
    xs = range 1 4
    s = sort xs
    r = random:roll 1 1
    say "{size s}:{r}"
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgramWithOptions(pureSrc, "", EvalOptions{
		Out:    &out,
		Policy: StrictSandboxPolicy(),
	}); err != nil {
		t.Fatalf("expected CapPure program to pass under StrictSandboxPolicy, got: %v", err)
	}
	if strings.TrimSpace(out.String()) != "4:1" {
		t.Fatalf("expected 4:1, got %q", out.String())
	}

	deniedCases := []struct {
		name   string
		src    string
		policy CapabilityPolicy
		want   string
	}{
		{
			name:   "fs-read load",
			src:    "import system\nto start\n    x = system:load \"a.txt\"\n    say x\nend\nstart\n",
			policy: CapabilityPolicy{Enforce: true, AllowEnv: true},
			want:   "capability fs-read denied",
		},
		{
			name:   "fs-write save",
			src:    "import system\nto start\n    system:save \"a.txt\" \"hi\"\nend\nstart\n",
			policy: CapabilityPolicy{Enforce: true, AllowEnv: true},
			want:   "capability fs-write denied",
		},
		{
			name: "fs-write system:remove",
			src:  "import system\nto start\n    system:remove \"a.txt\"\nend\nstart\n",
			want: "capability ",
		},
		{
			name: "net fetch",
			src:  "import network\nto start\n    n = network.network with url = \"http://127.0.0.1:1\"\n    say network:fetch n \"/\"\nend\nstart\n",
			want: "capability net denied",
		},
		{
			name: "net serve_http",
			src:  "import network\nto start\n    reqs = inbox of network.http_request\n    say network:serve_http 0 reqs\nend\nstart\n",
			want: "capability net denied",
		},
		{
			name: "net serve_tcp",
			src:  "import network\nto start\n    cls = inbox of network.tcp_client\n    say network:serve_tcp 0 cls\nend\nstart\n",
			want: "capability net denied",
		},
		{
			name:   "sys-exec system:run",
			src:    "import system\nto start\n    c = system.command with program = \"echo\"\n    r = system:run c\n    say r.code\nend\nstart\n",
			policy: CapabilityPolicy{Enforce: true, AllowEnv: true},
			want:   "capability sys-exec denied",
		},
		{
			name:   "sys-env arguments",
			src:    "import system\nto start\n    say size system.arguments\nend\nstart\n",
			policy: StrictSandboxPolicy(),
			want:   "capability sys-env denied",
		},
		{
			name:   "sys-env environment",
			src:    "import system\nto start\n    say size system.environment\nend\nstart\n",
			policy: StrictSandboxPolicy(),
			want:   "capability sys-env denied",
		},
		{
			name:   "ui ask",
			src:    "to start\n    say ask \"?\"\nend\nstart\n",
			policy: StrictSandboxPolicy(),
			want:   "capability ui denied",
		},
		{
			name:   "media screen:open",
			src:    "import screen\nto start\n    ev = inbox of screen.Event\n    w = screen.Screen with width = 100, height = 100, fps = 60\n    screen:open w ev\nend\nstart\n",
			policy: StrictSandboxPolicy(),
			want:   "capability media denied",
		},
		{
			name:   "media synth:play",
			src:    "import synth\nto start\n    m = synth.melody with notes = (sequence \"A4/4\"), wave = \"triangle\", repeat = \"once\"\n    synth:play m\nend\nstart\n",
			policy: StrictSandboxPolicy(),
			want:   "capability media denied",
		},
	}

	for _, tc := range deniedCases {
		t.Run(tc.name, func(t *testing.T) {
			pol := tc.policy
			if !pol.Enforce {
				pol = StrictSandboxPolicy()
			}
			_, err := EvalProgramWithOptions(tc.src, "", EvalOptions{
				In:     strings.NewReader("hi\n"),
				Out:    io.Discard,
				Policy: pol,
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got: %v", tc.want, err)
			}
		})
	}
}

func TestCapabilityPathContainmentAndSymlinks(t *testing.T) {
	base := t.TempDir()
	allowedDir := filepath.Join(base, "allowed")
	secretDir := filepath.Join(base, "secret")
	if err := os.MkdirAll(allowedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(allowedDir, "ok.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(allowedDir, "..ok.txt"), []byte("dotdot-name"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(secretDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("topsecret"), 0o644); err != nil {
		t.Fatal(err)
	}

	policy := CapabilityPolicy{
		Enforce:    true,
		AllowEnv:   true,
		AllowRead:  []string{allowedDir},
		AllowWrite: []string{allowedDir},
	}

	// Valid files inside allowedDir (including `..ok.txt`).
	for _, okName := range []string{"ok.txt", "..ok.txt"} {
		src := fmt.Sprintf("import system\nto start\n    say system:load %q\nend\nstart\n", filepath.Join(allowedDir, okName))
		var out bytes.Buffer
		if _, err := EvalProgramWithOptions(src, "", EvalOptions{Out: &out, Policy: policy}); err != nil {
			t.Fatalf("expected %s to be readable, got: %v", okName, err)
		}
	}

	// Traversal `..` and absolute path outside allowedDir must fail.
	traversalPath := filepath.Join(allowedDir, "..", "secret", "secret.txt")
	for _, badPath := range []string{traversalPath, secretFile} {
		src := fmt.Sprintf("import system\nto start\n    say system:load %q\nend\nstart\n", badPath)
		if _, err := EvalProgramWithOptions(src, "", EvalOptions{Out: io.Discard, Policy: policy}); err == nil || !strings.Contains(err.Error(), "outside allowed paths") {
			t.Fatalf("expected path %q to be denied, got: %v", badPath, err)
		}
	}

	// Saving to a non-existent file inside allowedDir works, outside fails.
	saveOK := fmt.Sprintf("import system\nto start\n    system:save %q \"ok\"\nend\nstart\n", filepath.Join(allowedDir, "new.txt"))
	if _, err := EvalProgramWithOptions(saveOK, "", EvalOptions{Out: io.Discard, Policy: policy}); err != nil {
		t.Fatalf("expected save inside allowedDir to pass, got: %v", err)
	}
	saveBad := fmt.Sprintf("import system\nto start\n    system:save %q \"bad\"\nend\nstart\n", filepath.Join(secretDir, "new.txt"))
	if _, err := EvalProgramWithOptions(saveBad, "", EvalOptions{Out: io.Discard, Policy: policy}); err == nil || !strings.Contains(err.Error(), "outside allowed paths") {
		t.Fatalf("expected save outside allowedDir to fail, got: %v", err)
	}

	// Symlink escape inside allowedDir pointing to secretFile.
	linkPath := filepath.Join(allowedDir, "escape.txt")
	if err := os.Symlink(secretFile, linkPath); err == nil {
		src := fmt.Sprintf("import system\nto start\n    say system:load %q\nend\nstart\n", linkPath)
		if _, err := EvalProgramWithOptions(src, "", EvalOptions{Out: io.Discard, Policy: policy}); err == nil || !strings.Contains(err.Error(), "outside allowed paths") {
			t.Fatalf("expected symlink escape to be denied, got: %v", err)
		}
	}
}

func TestCapabilityNetHostAllowlistAndRedirect(t *testing.T) {
	disallowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "nope")
	}))
	defer disallowedSrv.Close()

	// Replace 127.0.0.1 with localhost in redirect target so host allowlist ("127.0.0.1") distinguishes them.
	redirectURL := strings.Replace(disallowedSrv.URL, "127.0.0.1", "localhost", 1)
	allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok-net")
	}))
	defer allowedSrv.Close()

	policy := CapabilityPolicy{
		Enforce:  true,
		AllowNet: []string{"127.0.0.1", "*.example.com", "10.0.0.0/8"},
	}

	if err := policy.CheckNetHost("api.example.com"); err != nil {
		t.Fatalf("expected wildcard *.example.com match, got: %v", err)
	}
	if err := policy.CheckNetHost("10.1.2.3"); err != nil {
		t.Fatalf("expected CIDR 10.0.0.0/8 match, got: %v", err)
	}
	if err := policy.CheckNetHost("evil.com"); err == nil {
		t.Fatalf("expected evil.com to be denied")
	}

	// Direct allowed host works.
	srcOK := fmt.Sprintf("import network\nto start\n    n = network.network with url = %q\n    say network:fetch n \"/ok\"\nend\nstart\n", allowedSrv.URL)
	var out bytes.Buffer
	if _, err := EvalProgramWithOptions(srcOK, "", EvalOptions{Out: &out, Policy: policy}); err != nil {
		t.Fatalf("EvalProgramWithOptions failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "ok-net" {
		t.Fatalf("expected ok-net, got %q", out.String())
	}

	// Redirect from allowed 127.0.0.1 to disallowed localhost must be blocked.
	ev := newEvaluatorWithPolicy("", nil, strings.NewReader(""), io.Discard, nil, nil, "", nil, policy)
	defer ev.Close()
	resp, err := ev.execHTTPCall(&RecordValue{
		TypeName: "http_request",
		Fields: map[string]Value{
			"method":  "GET",
			"url":     allowedSrv.URL + "/redir",
			"timeout": float64(5),
			"headers": NewMap("text", "text"),
		},
	}, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if errMsg, _ := resp.Fields["error"].(string); !strings.Contains(errMsg, "capability net denied") {
		t.Fatalf("expected redirect to disallowed host to fail with capability net denied, got error=%q body=%q", errMsg, resp.Fields["body"])
	}
}

func TestCapabilityRunProgramAndInheritance(t *testing.T) {
	policy := CapabilityPolicy{
		Enforce:  true,
		AllowRun: []string{"echo"},
	}
	if err := policy.CheckRunProgram("echo"); err != nil {
		t.Fatalf("expected bare echo allowed, got: %v", err)
	}
	if err := policy.CheckRunProgram("./evil/echo"); err == nil {
		t.Fatalf("expected ./evil/echo path bypass to be rejected")
	}
	if err := policy.CheckRunProgram("sh"); err == nil {
		t.Fatalf("expected sh to be rejected")
	}

	// Inheritance across import, spawn, and swarm.
	dir := t.TempDir()
	modPath := filepath.Join(dir, "helper.ease")
	if err := os.WriteFile(modPath, []byte("import system\nto read_secret p returns text\n    -> system:load p\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./helper.ease" as h

to start
    xs = sequence "a.txt"
    res = swarm over xs -> h:read_secret it
    say size res
end
start
`
	if _, err := EvalProgramWithOptions(mainSrc, mainPath, EvalOptions{
		Out:    io.Discard,
		Policy: CapabilityPolicy{Enforce: true, AllowEnv: true},
	}); err == nil || !strings.Contains(err.Error(), "capability fs-read denied") {
		t.Fatalf("expected imported module inside swarm to inherit StrictSandboxPolicy, got: %v", err)
	}

	spawnSrc := `import system
to w ch
    say system:load "a.txt"
    close ch
end
to start
    ch = inbox of number
    spawn w ch
    loop
        v = take ch
        say v
    end
end
start
`
	if _, err := EvalProgramWithOptions(spawnSrc, "", EvalOptions{
		Out:    io.Discard,
		Policy: CapabilityPolicy{Enforce: true, AllowEnv: true},
	}); err == nil || !strings.Contains(err.Error(), "capability fs-read denied") {
		t.Fatalf("expected spawn worker to inherit StrictSandboxPolicy, got: %v", err)
	}
}
