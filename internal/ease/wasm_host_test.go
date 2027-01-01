package ease

import (
	"bytes"
	"debug/pe"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func readPESubsystem(t *testing.T, exePath string) uint16 {
	t.Helper()
	pf, err := pe.Open(exePath)
	if err != nil {
		t.Fatalf("pe.Open(%s): %v", exePath, err)
	}
	defer func() { _ = pf.Close() }()
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return oh.Subsystem
	case *pe.OptionalHeader32:
		return oh.Subsystem
	default:
		t.Fatalf("%s: unexpected PE optional header %T", exePath, pf.OptionalHeader)
		return 0
	}
}

func TestWasmExeBuildAndRun(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	cases := []struct {
		name    string
		relPath string
		wantOut string
	}{
		{
			name:    "hello_world",
			relPath: filepath.Join("..", "..", "examples", "00_hello_world.ease"),
			wantOut: "Hallo Welt, willkommen bei ease!!",
		},
		{
			name:    "fibonacci",
			relPath: filepath.Join("..", "..", "examples", "fibonacci.ease"),
			wantOut: "fib(10) = 55",
		},
	}

	tmpDir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile(tc.relPath)
			if err != nil {
				t.Fatalf("read %s: %v", tc.relPath, err)
			}
			outExe := filepath.Join(tmpDir, tc.name+ext)
			if bErr := BuildWasmExeFromFile(string(src), tc.relPath, outExe); bErr != nil {
				t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
			}
			info, err := os.Stat(outExe)
			if err != nil {
				t.Fatalf("stat %s: %v", outExe, err)
			}
			sizeMB := float64(info.Size()) / (1024 * 1024)
			t.Logf("%s wasm-exe size: %d bytes (%.2f MB)", tc.name, info.Size(), sizeMB)
			if runtime.GOOS == "windows" {
				if sub := readPESubsystem(t, outExe); sub != pe.IMAGE_SUBSYSTEM_WINDOWS_CUI {
					t.Fatalf("%s PE subsystem = %d, want %d (WINDOWS_CUI)", tc.name, sub, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
				}
			}
			if info.Size() > 70*1024*1024/10 {
				t.Fatalf("expected wasm-exe <= 7.0 MiB, got %d bytes (%.2f MB)", info.Size(), sizeMB)
			}

			var stdout, stderr bytes.Buffer
			cmd := exec.Command(outExe)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("running %s failed: %v\nstderr:\n%s", outExe, err, stderr.String())
			}
			got := strings.TrimSpace(stdout.String())
			if got != tc.wantOut {
				t.Fatalf("unexpected stdout: got %q, want %q", got, tc.wantOut)
			}
		})
	}

	t.Run("runtime_error_reports_stderr_and_nonzero_exit", func(t *testing.T) {
		badSrc := `
to parse_num s returns number
  -> s as number
end

say parse_num "abc"
`
		outExe := filepath.Join(tmpDir, "bad_cast"+ext)
		if err := BuildWasmExeFromFile(badSrc, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatalf("expected non-zero exit code on runtime error, got nil (stdout=%q)", stdout.String())
		}
		if !strings.Contains(stderr.String(), "RuntimeError:") {
			t.Fatalf("expected RuntimeError on stderr, got:\n%s", stderr.String())
		}
	})
}

func TestWasmExeCOWAndUTF8Parity(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("cow_aliasing_and_linear_scaling", func(t *testing.T) {
		src := `
to start
    base = sequence 10, 20
    b1 = append base 30
    b2 = append base 40

    r = range 1 3
    r1 = append r 99
    s = slice r1 1 2
    s1 = append s 77

    xs = sequence of number
    loop over (range 1 5000)
      xs = append xs it
    end

    say "{size base}|{last base}|{size b1}|{last b1}|{size b2}|{last b2}"
    say "{size r}|{last r}|{size r1}|{last r1}|{size s}|{last s}|{size s1}|{last s1}"
    say "{size xs}|{first xs}|{last xs}|{sum xs}"
end
start
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "cow_test"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}

		want := "2|20|3|30|3|40\n3|3|4|99|2|2|3|77\n5000|1|5000|12502500\n"
		gotInterp := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotInterp != want {
			t.Fatalf("interpreter mismatch:\ngot:\n%s\nwant:\n%s", gotInterp, want)
		}
		if gotWasm != gotInterp {
			t.Fatalf("wasm vs interpreter mismatch:\nwasm:\n%s\ninterp:\n%s", gotWasm, gotInterp)
		}
	})

	t.Run("utf8_runes_parity", func(t *testing.T) {
		src := `
to start
    txt = "äöü€👍!"
    empty = ""
    fb1 = get txt 99 or "?"
    fb2 = first empty or "empty"
    say "{size txt}|{first txt}|{last txt}|{get txt 4}|{get txt 5}"
    say "{fb1}|{fb2}"
    say "{slice txt 2 5}|{slice txt -3 2}|{slice txt 5 99}|{slice txt 4 2}"
end
start
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "utf8_test"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}

		want := "6|ä|!|€|👍\n?|empty\nöü€👍|äö|👍!|\n"
		gotInterp := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotInterp != want {
			t.Fatalf("interpreter mismatch:\ngot:\n%s\nwant:\n%s", gotInterp, want)
		}
		if gotWasm != gotInterp {
			t.Fatalf("wasm vs interpreter mismatch:\nwasm:\n%s\ninterp:\n%s", gotWasm, gotInterp)
		}
	})

	t.Run("utf8_lookup_traps", func(t *testing.T) {
		trapCases := []struct {
			name string
			src  string
		}{
			{
				name: "oob_without_or",
				src:  "to start\n  txt = \"äöü\"\n  say (get txt 0)\nend\nstart\n",
			},
			{
				name: "non_integer_with_or",
				src:  "to start\n  txt = \"äöü\"\n  say (get txt 1.5 or \"?\")\nend\nstart\n",
			},
		}
		for _, tc := range trapCases {
			t.Run(tc.name, func(t *testing.T) {
				outExe := filepath.Join(tmpDir, tc.name+ext)
				if err := BuildWasmExeFromFile(tc.src, "", outExe); err != nil {
					t.Fatalf("BuildWasmExeFromFile failed: %v", err)
				}
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(outExe)
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				if err := cmd.Run(); err == nil {
					t.Fatalf("expected non-zero exit on runtime error, got nil (stdout=%q)", stdout.String())
				}
				if !strings.Contains(stderr.String(), "RuntimeError:") {
					t.Fatalf("expected RuntimeError on stderr, got:\n%s", stderr.String())
				}
			})
		}
	})
}

func TestWasmExeSystemFileIOAndMaps(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("system_args_and_environment", func(t *testing.T) {
		src := `
import system

to start
    raw_port = get system.environment "APP_PORT" or "8080"
    port = raw_port as number or 8080
    region = get system.environment "REGION" or "none"
    filtered = filter system.environment where it.key is "REGION"
    joined = join system.arguments ","
    say "{size system.arguments}|{joined}|{port}|{region}|{size filtered}"
end
start
`
		outExe := filepath.Join(tmpDir, "sys_args_env"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe, "--port", "8080", "alpha")
		cmd.Env = append(os.Environ(), "APP_PORT=9090", "REGION=eu")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		want := "3|--port,8080,alpha|9090|eu|1"
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("system_exit_codes_and_messages", func(t *testing.T) {
		cases := []struct {
			name       string
			src        string
			wantCode   int
			wantStderr string
		}{
			{
				name:     "exit_ok",
				src:      "import system\nsystem:exit system.ok\n",
				wantCode: 0,
			},
			{
				name:     "exit_code_2",
				src:      "import system\nsystem:exit 2\n",
				wantCode: 2,
			},
			{
				name:       "exit_msg",
				src:        "import system\nsystem:exit \"Konfiguration fehlt\"\n",
				wantCode:   1,
				wantStderr: "Konfiguration fehlt",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				outExe := filepath.Join(tmpDir, tc.name+ext)
				if err := BuildWasmExeFromFile(tc.src, "", outExe); err != nil {
					t.Fatalf("BuildWasmExeFromFile failed: %v", err)
				}
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(outExe)
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				err := cmd.Run()
				gotCode := 0
				if err != nil {
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) {
						t.Fatalf("unexpected error: %v", err)
					}
					gotCode = exitErr.ExitCode()
				}
				if gotCode != tc.wantCode {
					t.Fatalf("exit code: got %d, want %d (stderr=%q)", gotCode, tc.wantCode, stderr.String())
				}
				gotErr := strings.TrimSpace(stderr.String())
				if tc.wantStderr == "" {
					if gotErr != "" {
						t.Fatalf("expected empty stderr, got %q", gotErr)
					}
				} else {
					if gotErr != tc.wantStderr || strings.Contains(gotErr, "RuntimeError:") {
						t.Fatalf("got stderr %q, want exact %q without RuntimeError prefix", gotErr, tc.wantStderr)
					}
				}
			})
		}
	})

	t.Run("system_run_with_stdin_and_env", func(t *testing.T) {
		childSrc := `
import system
to start
    line = ask ""
    val = get system.environment "CHILD_VAR" or "missing"
    say "{line}:{val}"
end
start
`
		childExe := filepath.Join(tmpDir, "child_echo"+ext)
		if err := BuildWasmExeFromFile(childSrc, "", childExe); err != nil {
			t.Fatalf("build child failed: %v", err)
		}

		parentSrc := `
import system

to start
    prog = get system.arguments 1
    env_m = map of text by text with
      "CHILD_VAR" -> "from_parent"
    end
    cmd = system.command with program = prog, stdin = "ping\n", env = env_m
    rep = system:run cmd
    say "{rep.code}|{trim rep.stdout}|{rep.stderr}"
end
start
`
		parentExe := filepath.Join(tmpDir, "parent_runner"+ext)
		if err := BuildWasmExeFromFile(parentSrc, "", parentExe); err != nil {
			t.Fatalf("build parent failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(parentExe, childExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("parent run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "0|ping:from_parent|" {
			t.Fatalf("got %q, want %q", got, "0|ping:from_parent|")
		}
	})

	t.Run("load_save_remove_and_ask", func(t *testing.T) {
		txtPath := filepath.ToSlash(filepath.Join(tmpDir, "note.txt"))
		binPath := filepath.ToSlash(filepath.Join(tmpDir, "blob.bin"))
		missingPath := filepath.ToSlash(filepath.Join(tmpDir, "does_not_exist.txt"))
		dirPath := filepath.ToSlash(tmpDir)

		src := `
import system

to start
    name = ask "Name?"
    system:save "` + txtPath + `" "hello {name}"
    loaded_txt = system:load "` + txtPath + `"

    raw_bytes = sequence 65, 66, 67
    system:save "` + binPath + `" raw_bytes as bytes
    loaded_bytes = system:load "` + binPath + `" as bytes

    fb_missing = system:load "` + missingPath + `" or "fallback_missing"
    fb_dir = system:load "` + dirPath + `" or "fallback_dir"

    system:remove "` + txtPath + `"
    system:remove "` + txtPath + `"
    after_remove = system:load "` + txtPath + `" or "removed"

    say "{loaded_txt}|{size loaded_bytes}|{first loaded_bytes}|{last loaded_bytes}|{fb_missing}|{fb_dir}|{after_remove}"
end
start
`
		outExe := filepath.Join(tmpDir, "file_io_ask"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdin = strings.NewReader("Ease\n")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		want := "Name? hello Ease|3|65|67|fallback_missing|fallback_dir|removed"
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}

		// Safety guard: system:remove "." must fail with RuntimeError
		unsafeSrc := "import system\nsystem:remove \".\"\n"
		unsafeExe := filepath.Join(tmpDir, "unsafe_rm"+ext)
		if err := BuildWasmExeFromFile(unsafeSrc, "", unsafeExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var uOut, uErr bytes.Buffer
		uCmd := exec.Command(unsafeExe)
		uCmd.Stdout = &uOut
		uCmd.Stderr = &uErr
		if err := uCmd.Run(); err == nil || !strings.Contains(uErr.String(), "RuntimeError:") {
			t.Fatalf("expected RuntimeError for system:remove \".\", err=%v, stderr=%q", err, uErr.String())
		}
	})

	t.Run("system_fs_primitives", func(t *testing.T) {
		workDir := filepath.ToSlash(filepath.Join(tmpDir, "fs_sub", "nested"))
		f1 := filepath.ToSlash(filepath.Join(tmpDir, "fs_sub", "nested", "a.txt"))
		f2 := filepath.ToSlash(filepath.Join(tmpDir, "fs_sub", "nested", "b.txt"))
		f3 := filepath.ToSlash(filepath.Join(tmpDir, "fs_sub", "nested", "c.txt"))
		missing := filepath.ToSlash(filepath.Join(tmpDir, "fs_sub", "missing.txt"))

		src := `
import system

to start
    st0 = system:stat "` + missing + `"
    system:mkdir "` + workDir + `"
    system:save "` + f1 + `" "hi"
    system:append_file "` + f1 + `" "!"
    system:copy "` + f1 + `" "` + f2 + `"
    system:move "` + f2 + `" "` + f3 + `"
    st1 = system:stat "` + f3 + `"
    st_dir = system:stat "` + workDir + `"
    entries = system:list "` + workDir + `"
    joined = join entries ","
    txt = system:load "` + f3 + `"
    wd = system:cwd
    system:sleep 1
    say "{st0.kind}|{st1.kind}:{st1.size}|{st_dir.kind}|{joined}|{txt}|{size wd}"
end
start
`
		outExe := filepath.Join(tmpDir, "system_fs"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		got := strings.TrimSpace(stdout.String())
		if !strings.HasPrefix(got, "missing|file:3|dir|a.txt,c.txt|hi!|") {
			t.Fatalf("unexpected wasm-exe fs output: %q", got)
		}
	})

	t.Run("map_operations_and_loops", func(t *testing.T) {
		src := `
to start
    m = map of number by text with
      "a" -> 1
      "b" -> 2
    end
    m2 = insert m "c" 3
    m3 = update m2 "b" 20
    m4 = exclude m3 "a"
    extra = map of number by text with
      "d" -> 4
    end
    m5 = merge m4 extra

    total = 0
    loop over m5
      total = total + it.value
    end

    ks = keys m5
    has_c = 0
    if contains m5 "c"
      has_c = 1
    end
    has_a = 0
    if contains m5 "a"
      has_a = 1
    end

    vb = get m5 "b"
    say "{size m5}|{vb}|{total}|{size ks}|{has_c}|{has_a}"
end
start
`
		outExe := filepath.Join(tmpDir, "map_ops"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr:\n%s", err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "3|20|27|3|1|0" {
			t.Fatalf("got %q, want %q", got, "3|20|27|3|1|0")
		}
	})
}

func TestWasmExeSetSwarmAndMatchParity(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	runParity := func(t *testing.T, name, src string) {
		t.Helper()
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		outExe := filepath.Join(tmpDir, name+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}
		gotInterp := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotWasm != gotInterp {
			t.Fatalf("wasm vs interpreter mismatch for %s:\nwasm:\n%s\ninterp:\n%s", name, gotWasm, gotInterp)
		}
	}

	t.Run("set_operations_and_record_default", func(t *testing.T) {
		src := `
def Holder
  seen = set of text
end

to start
    h1 = Holder
    h2 = Holder
    h1 = h1 with seen = include h1.seen "alpha"
    h1 = h1 with seen = include h1.seen "alpha"
    h2 = h2 with seen = include h2.seen "beta"

    s1 = set 3, 1, 2, 2
    s2 = set 2, 3, 1
    eq_order = "no"
    if s1 is s2
      eq_order = "yes"
    end
    s3 = exclude s1 2
    s4 = merge s3 (set 9, 1)
    sorted_s4 = sort s4

    has_2 = "no"
    if contains s1 2
      has_2 = "yes"
    end
    is_s = "no"
    if s1 is set
      is_s = "yes"
    end

    joined_h1 = join (sort h1.seen) ","
    joined_h2 = join (sort h2.seen) ","
    say "{size h1.seen}:{joined_h1}|{size h2.seen}:{joined_h2}|{eq_order}|{size s3}|{sum s4}|{first sorted_s4}|{last sorted_s4}|{has_2}|{is_s}"
end
start
`
		runParity(t, "set_ops", src)
	})

	t.Run("swarm_all_forms_and_isolated_return", func(t *testing.T) {
		src := `
to tag_item x returns number
  if x > 2
    -> x * 10
  end
  -> x + 1
end

to process_batch items returns text
  doubled = swarm over items -> it * 2
  tagged = swarm over items -> tag_item it
  g = grid 2 2 of number with 1
  g2 = swarm over g -> it.x + it.y + it.value
  -> "{sum doubled}|{sum tagged}|{sum g2}"
end

to start
    res = process_batch (sequence 1, 2, 3)
    say res

    loop over (sequence "sw1", "sw2")
      say "{it.index}:{it}"
    end
end
start
`
		runParity(t, "swarm_forms", src)
	})

	t.Run("match_stmt_expr_sieve_5c_wildcards_and_backrefs", func(t *testing.T) {
		src := `
def Env = "prod" | "dev"

to parse_srt line returns text
  res = match line
    "{h as number}:{m as number}:{s as number},{...:3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
  -> res
end

to check_num line returns text
  res = match line
    "N={n as number}" -> "num:{n}"
    else -> "bad"
  end
  -> res
end

to stmt_test line returns text
  out = match line
    "[{e as Env}] {msg}" -> "{e}:{msg}"
    "<{t}>{b}</{t}>" -> "tag:{t}:{b}"
    else -> "miss"
  end
  -> out
end

to start
    p1 = parse_srt "00:00:04,480 --> 00:00:06,789"
    p2 = parse_srt "00:00:04,48 --> end"
    p3 = parse_srt "00:00:04,abc --> end"
    say "{p1}|{p2}|{p3}"
    c1 = check_num "N=42"
    c2 = check_num "N= 42"
    say "{c1}|{c2}"
    t1 = stmt_test "[prod] ok"
    t2 = stmt_test "<h1>Hi</h1>"
    t3 = stmt_test "<h1>Hi</h2>"
    say "{t1}|{t2}|{t3}"

    utf = match "äöü-123"
      "{key:3 as text}-{...:3 as number}" -> key
      else -> "no"
    end
    bref = match "07=7"
      "{n as number}={n}" -> n + 10
      else -> -1
    end
    say "{utf}|{bref}"

    lines = sequence "200:ok", "bad", "404:missing"
    sieved = match lines
      "{... as number}:{lbl}" -> "{it.index}:{lbl}"
      else -> "skip"
    end
    say (join sieved "|")
end
start
`
		runParity(t, "match_5c", src)
	})

	t.Run("compact_srt_logic_parity", func(t *testing.T) {
		src := `
def LineKind = "blank" | "index" | "time" | "text"

def ParserState
  seen = set of text
  out = sequence of text
end

to classify_line line returns LineKind
  t = trim line
  if t is "" -> "blank"
  res = match t
    "{... as number}" -> "index"
    "{...}:{...}:{...},{...:3 as number} --> {...}" -> "time"
    else -> "text"
  end
  -> res
end

to compact_srt raw returns text
  lines = split raw "\n"
  st = ParserState
  loop over lines
    kind = classify_line it
    if kind is "text"
      t = trim it
      if not (contains st.seen t)
        st = st with seen = (include st.seen t), out = (append st.out t)
      end
    end
  end
  -> join st.out "\n"
end

to start
    sample = "1\n00:00:01,000 --> 00:00:02,000\nHello world\n\n2\n00:00:02,000 --> 00:00:03,000\nHello world\nSecond line\n"
    say (compact_srt sample)
end
start
`
		runParity(t, "compact_srt", src)
	})
}

func TestWasmTorture6DAdversarialParity(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	tortureSrc := `
def Env = "prod" | "stage"
def Code = 200 | 404 | 500

def Pt
    x = 0
    tag = "a"
end

def BagHolder
    seen = set of text
end

to complex_swarm_step n returns number
    acc = 0
    loop over range 1 n
        acc = acc + it
    end
    if n % 2 is 0
        if acc > 5
            -> acc * 10
        else
            -> acc
        end
    end
    hit = match "{n}"
        "3" -> 999
        else -> -1
    end
    if hit is 999 -> 999
    -> acc + 1
end

to complex_swarm limit returns sequence of number
    res = swarm over range 1 limit -> complex_swarm_step it
    -> res
end

to nested_swarm_step n returns number
    inner = swarm over range 1 3 -> it * 10
    -> (sum inner) + n
end

to nested_swarm n returns sequence of number
    res = swarm over range 1 n -> nested_swarm_step it
    -> res
end

# 1. Backreference backtracking torture: first candidate for {t} ("a><b>x</b></a") fails at "-END", must unbind {t}!
to start
    bt1 = match "<a>x</a>-NO"
        "<{t}>{body}</{t}>-YES" -> "{t}:{body}"
        "<{t}>{body}</{t}>-NO"  -> "ok:{t}:{body}"
        else -> "miss"
    end

    # Ambiguous prefix where first {t} tries empty/short and must backtrack cleanly:
    bt2 = match "ab-cd-ab-OK"
        "{t}-{...}-{t}-NO" -> "wrong"
        "{t}-{mid}-{t}-OK" -> "{t}|{mid}"
        else -> "miss"
    end

    # Numeric backreference ("007" == "7") + negative float + strict whitespace rejection + multi-line else
    nb1 = match "007=-7.25:7"
        "{a as number}={b as number}:{a}" -> "{a + b}"
        else -> "bad:num"
    end
    nb2 = match " 42"
        "{n as number}" -> "{n}"
        else -> "rejected:space"
    end

    # List-sieve match with 5C fixed/typed wildcards, union, UTF-8 runes, and single-line else
    raw_lines = sequence "[prod] 200 äöü-480 --> ignore", "[dev] 200 skip", "[stage] 404 🚀🎉👍-005 --> tail"
    sieved = match raw_lines
        "[{... as Env}] {c as Code} {key:3 as text}-{...:3 as number} --> {...}" -> "#{it.index}:{c}:{key}"
        else -> "skip"
    end
    with_else = match (sequence "OK:10", "BAD")
        "OK:{n as number}" -> n * 2
        else -> it.index * 100
    end

    # Set order independence, deterministic iteration, record set value-equality, and record field isolation
    s_unsorted = set "gamma", "alpha", "beta", "alpha"
    iter_log = ""
    loop over s_unsorted
        iter_log = "{iter_log}{it};"
    end
    s_num_a = exclude (include (set 30, 10, 20) 40) 20
    s_num_b = set 40, 10, 30
    set_eq = "no"
    if s_num_a is s_num_b
        set_eq = "yes"
    end

    pts = include (set (Pt with x = 1, tag = "k"), (Pt with x = 2, tag = "m")) (Pt with x = 1, tag = "k")
    has_pt = "no"
    if contains pts (Pt with x = 1, tag = "k") and not (contains pts (Pt with x = 9, tag = "k"))
        has_pt = "yes"
    end

    h1 = BagHolder
    h2 = h1 with seen = include h1.seen "first"
    h3 = h1 with seen = include h1.seen "second"

    say "{bt1}|{bt2}|{nb1}|{nb2}"
    joined_sieved = join sieved ","
    say "{joined_sieved}|{sum with_else}"
    say "{iter_log}|{set_eq}|{size pts}:{has_pt}|{size h1.seen},{size h2.seen},{size h3.seen}"
    cs = complex_swarm 5
    ns = nested_swarm 2
    say "{sum cs}:{first cs}:{last cs}|{sum ns}:{first ns}:{last ns}"
end
start
`

	// 1. Go Interpreter
	var interpOut bytes.Buffer
	if _, err := EvalProgram(tortureSrc, &interpOut); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")

	// 2. Browser WASM in Node
	wasmBytes, err := CompileProgramToWasm(tortureSrc, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	nodeRes := runWasmInNode(t, wasmBytes, "[]", 0)
	nodeOut := ""
	if len(nodeRes.Prints) > 0 {
		nodeOut = strings.Join(nodeRes.Prints, "\n") + "\n"
	}
	if nodeOut != want {
		t.Fatalf("Node WASM vs Interpreter mismatch:\nnode:\n%s\ninterp:\n%s", nodeOut, want)
	}

	// 3. Native Host Exe (wazero)
	outExe := filepath.Join(tmpDir, "torture6d"+ext)
	if err := BuildWasmExeFromFile(tortureSrc, "", outExe); err != nil {
		t.Fatalf("BuildWasmExeFromFile failed: %v", err)
	}
	var hostOut, hostErr bytes.Buffer
	cmd := exec.Command(outExe)
	cmd.Stdout = &hostOut
	cmd.Stderr = &hostErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, hostErr.String())
	}
	gotHost := strings.ReplaceAll(hostOut.String(), "\r\n", "\n")
	if gotHost != want {
		t.Fatalf("Native Host WASM vs Interpreter mismatch:\nhost:\n%s\ninterp:\n%s", gotHost, want)
	}

	// Negative Traps
	t.Run("exclude_missing_traps", func(t *testing.T) {
		trapSrc := "to start\n  s = exclude (set 1, 2) 99\n  say size s\nend\nstart\n"
		trapExe := filepath.Join(tmpDir, "trap_exclude"+ext)
		if err := BuildWasmExeFromFile(trapSrc, "", trapExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var out, errBuf bytes.Buffer
		c := exec.Command(trapExe)
		c.Stdout = &out
		c.Stderr = &errBuf
		if err := c.Run(); err == nil {
			t.Fatalf("expected non-zero exit on missing exclude, got nil (stdout=%q)", out.String())
		}
		if !strings.Contains(errBuf.String(), "RuntimeError:") {
			t.Fatalf("expected RuntimeError on stderr, got:\n%s", errBuf.String())
		}
	})

	t.Run("pathological_backtracking_step_limit_traps", func(t *testing.T) {
		patho := fmt.Sprintf("to start\n  s = %q\n  res = match s\n    \"{a}:{b}:{c}:{d}:{e}:END\" -> \"{a}:{b}:{c}:{d}:{e}\"\n    else -> \"ok\"\n  end\n  say res\nend\nstart\n", strings.Repeat("x:", 60)+"NOPE")
		pathoExe := filepath.Join(tmpDir, "trap_step_limit"+ext)
		if err := BuildWasmExeFromFile(patho, "", pathoExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var out, errBuf bytes.Buffer
		c := exec.Command(pathoExe)
		c.Stdout = &out
		c.Stderr = &errBuf
		if err := c.Run(); err == nil {
			t.Fatalf("expected non-zero exit on step limit, got nil (stdout=%q)", out.String())
		}
		if !strings.Contains(errBuf.String(), "exceeded step limit") {
			t.Fatalf("expected 'exceeded step limit' on stderr, got:\n%s", errBuf.String())
		}
	})
}

func TestWasmExeAutoRoutingAndNorthStarCLI(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("north_star_cli_ytclip_profile", func(t *testing.T) {
		inPath := filepath.ToSlash(filepath.Join(tmpDir, "input.srt"))
		outPath := filepath.ToSlash(filepath.Join(tmpDir, "output.txt"))
		missingPath := filepath.ToSlash(filepath.Join(tmpDir, "missing.cfg"))

		northStarSrc := `
import system

def LineKind = "blank" | "index" | "time" | "text"

def ParserState
  seen = set of text
  out = sequence of text
end

to classify_line line returns LineKind
  t = trim line
  if t is "" -> "blank"
  res = match t
    "{... as number}" -> "index"
    "{... as number}:{... as number}:{... as number},{...:3 as number} --> {...}" -> "time"
    else -> "text"
  end
  -> res
end

to compact_srt raw returns text
  lines = split raw "\n"
  st = ParserState
  loop over lines
    kind = classify_line it
    if kind is "text"
      t = trim it
      if not (contains st.seen t)
        st = st with seen = (include st.seen t), out = (append st.out t)
      end
    end
  end
  -> join st.out "\n"
end

to run_north_star_task task self_exe returns text
  if self_exe is not ""
    cmd = system.command with program = self_exe, args = (sequence "--echo"), stdin = "{task}\n"
    rep = system:run cmd
    -> trim rep.stdout
  end
  -> "local:{task}"
end

to start
    mode = get system.arguments 1 or "main"
    if mode is "--echo"
      line = ask ""
      tag = get system.environment "NORTH_TAG" or "none"
      say "echo:{tag}:{line}"
      system:exit system.ok
    end

    self_exe = get system.arguments 2 or ""
    cfg = system:load "` + missingPath + `" or "default-cfg"
    raw_srt = system:load "` + inPath + `"
    compacted = compact_srt raw_srt
    system:save "` + outPath + `" compacted
    reloaded = system:load "` + outPath + `"
    system:remove "` + outPath + `"

    tasks = split reloaded "\n"
    processed = swarm over tasks -> run_north_star_task it self_exe

    say "{cfg}|{join processed \"|\"}"
end
start
`
		// Note: fix quotes inside interpolation by binding joined_proc first
		northStarSrc = strings.ReplaceAll(northStarSrc, `say "{cfg}|{join processed \"|\"}"`, "joined_proc = join processed \"|\"\nsay \"{cfg}|{joined_proc}\"")

		sampleSRT := "1\n00:00:01,000 --> 00:00:02,000\nFirst line\n\n2\n00:00:02,000 --> 00:00:03,000\nFirst line\nSecond line\n"
		if err := os.WriteFile(inPath, []byte(sampleSRT), 0o644); err != nil {
			t.Fatalf("write input.srt: %v", err)
		}

		prog, err := ParseProgram(northStarSrc)
		if err != nil {
			t.Fatalf("ParseProgram failed: %v", err)
		}
		if ok, reason := CanCompileToWasmExe(prog); !ok {
			t.Fatalf("expected CanCompileToWasmExe=true for North Star CLI, got false (%s)", reason)
		}

		outExe := filepath.Join(tmpDir, "north_star"+ext)
		if bErr := BuildWasmExeFromFile(northStarSrc, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}

		// Verify EASE_WASM_V1 trailer magic
		rawExe, err := os.ReadFile(outExe)
		if err != nil {
			t.Fatalf("read built exe: %v", err)
		}
		if !bytes.HasSuffix(rawExe, []byte(wasmExeMagic)) {
			t.Fatalf("expected built exe to end with %q", wasmExeMagic)
		}

		// Run compiled exe invoking itself in --echo mode via system:run
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe, "run", outExe)
		cmd.Env = append(os.Environ(), "NORTH_TAG=v6e")
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("north_star wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}

		want := "default-cfg|echo:v6e:First line|echo:v6e:Second line\n"
		gotWasm := strings.ReplaceAll(wasmOut.String(), "\r\n", "\n")
		if gotWasm != want {
			t.Fatalf("unexpected north_star output:\ngot:\n%q\nwant:\n%q", gotWasm, want)
		}

		// Compare 1:1 with Go interpreter in local mode
		var interpOut bytes.Buffer
		if _, err := EvalProgramWithOptions(northStarSrc, "", EvalOptions{
			In:   strings.NewReader(""),
			Out:  &interpOut,
			Args: []string{"run", ""},
			Env:  append(os.Environ(), "NORTH_TAG=v6e"),
		}); err != nil {
			t.Fatalf("EvalProgramWithOptions failed: %v", err)
		}
		var wasmLocalOut, wasmLocalErr bytes.Buffer
		cmdLocal := exec.Command(outExe, "run", "")
		cmdLocal.Stdout = &wasmLocalOut
		cmdLocal.Stderr = &wasmLocalErr
		if err := cmdLocal.Run(); err != nil {
			t.Fatalf("north_star local wasm-exe failed: %v\nstderr:\n%s", err, wasmLocalErr.String())
		}
		if strings.ReplaceAll(wasmLocalOut.String(), "\r\n", "\n") != strings.ReplaceAll(interpOut.String(), "\r\n", "\n") {
			t.Fatalf("local parity mismatch:\nwasm:\n%s\ninterp:\n%s", wasmLocalOut.String(), interpOut.String())
		}
	})

	t.Run("fallback_checks_for_non_wasm_exe_programs", func(t *testing.T) {
		nonWasm := []string{
			filepath.Join("..", "..", "examples", "07_http_server.ease"),
			filepath.Join("..", "..", "examples", "09_clinic_simulation.ease"),
			filepath.Join("..", "..", "examples", "10_game_server.ease"),
		}
		if runtime.GOOS != "windows" {
			nonWasm = append(nonWasm, filepath.Join("..", "..", "examples", "12_pacman.ease"))
		}
		for _, rel := range nonWasm {
			raw, err := os.ReadFile(rel)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			prog, err := ParseProgramFromFile(string(raw), rel)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			if ok, reason := CanCompileToWasmExe(prog); ok {
				t.Fatalf("expected CanCompileToWasmExe=false for %s, got true", rel)
			} else {
				t.Logf("%s correctly routed to bundle fallback (%s)", filepath.Base(rel), reason)
			}
		}

		// User-record JSON decoding must continue routing to the full runtime bundle.
		jsonRecSrc := `
def DeployConfig
  host = ""
  port = 0
end
to start
    raw = '{"host":"localhost","port":8080}'
    parsed = raw as json
    cfg = parsed as DeployConfig
    say cfg.host
end
start
`
		jsonProg, err := ParseProgram(jsonRecSrc)
		if err != nil {
			t.Fatalf("parse jsonRecSrc: %v", err)
		}
		if ok, _ := CanCompileToWasmExe(jsonProg); ok {
			t.Fatal("expected CanCompileToWasmExe=false for user-record 'as json' decode")
		}
	})

	t.Run("speed_benchmark_fib28", func(t *testing.T) {
		fibSrc := `
to fib n returns number
  if n <= 1 -> n
  -> (fib (n - 1)) + (fib (n - 2))
end

say (fib 28)
`
		t0 := time.Now()
		var interpOut bytes.Buffer
		if _, err := EvalProgram(fibSrc, &interpOut); err != nil {
			t.Fatalf("EvalProgram fib 28 failed: %v", err)
		}
		interpDur := time.Since(t0)

		fibExe := filepath.Join(tmpDir, "fib28"+ext)
		if err := BuildWasmExeFromFile(fibSrc, "", fibExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile fib 28 failed: %v", err)
		}

		t1 := time.Now()
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(fibExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("fib28 wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}
		wasmDur := time.Since(t1)

		if strings.TrimSpace(wasmOut.String()) != strings.TrimSpace(interpOut.String()) {
			t.Fatalf("fib 28 mismatch: wasm=%q interp=%q", wasmOut.String(), interpOut.String())
		}
		speedup := float64(interpDur) / float64(wasmDur)
		t.Logf("fib(28) = %s | AST Interpreter: %v | wazero wasm-exe (incl. process spawn): %v | Speedup: %.2fx",
			strings.TrimSpace(wasmOut.String()), interpDur, wasmDur, speedup)
	})
}

func TestWasmExeLookupCastFallbackAndYtclipV2Profile(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("lookup_cast_fallback_parity_and_traps", func(t *testing.T) {
		src := `
def LogLevel = "INFO" | "WARN" | "ERROR"

to start
    m = map of text by text with
      "PORT" -> "9090"
      "BAD" -> "bad"
    end
    empty_seq = sequence of text
    seq = sequence "WARN", "bad"
    grid_str = grid 2 2 of text with "42"

    v1 = get m "MISSING" as number or 30
    v2 = get m "PORT" as number or 30
    v3 = get m "BAD" as number or 30
    v4 = first empty_seq as number or 99
    v5 = get seq 99 as LogLevel or "INFO"
    v6 = get grid_str 9 9 as number or -1
    say "{v1}|{v2}|{v3}|{v4}|{v5}|{v6}"
end
start
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		outExe := filepath.Join(tmpDir, "lookup_cast"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}
		if strings.ReplaceAll(wasmOut.String(), "\r\n", "\n") != strings.ReplaceAll(interpOut.String(), "\r\n", "\n") {
			t.Fatalf("wasm vs interp mismatch:\nwasm:\n%s\ninterp:\n%s", wasmOut.String(), interpOut.String())
		}

		// Negative traps in wasm-exe: float index / float grid coord must still panic!
		for _, tc := range []struct {
			name string
			src  string
		}{
			{"float_seq", "to start\n  xs = sequence \"10\"\n  say (get xs 1.5 as number or 0)\nend\nstart\n"},
			{"float_grid", "to start\n  g = grid 2 2 of text with \"10\"\n  say (get g 1.5 1 as number or 0)\nend\nstart\n"},
		} {
			trapExe := filepath.Join(tmpDir, tc.name+ext)
			if err := BuildWasmExeFromFile(tc.src, "", trapExe); err != nil {
				t.Fatalf("BuildWasmExeFromFile %s failed: %v", tc.name, err)
			}
			var tOut, tErr bytes.Buffer
			c := exec.Command(trapExe)
			c.Stdout = &tOut
			c.Stderr = &tErr
			if err := c.Run(); err == nil || !strings.Contains(tErr.String(), "RuntimeError:") {
				t.Fatalf("%s: expected RuntimeError trap, err=%v, stderr=%q", tc.name, err, tErr.String())
			}
		}
	})

	t.Run("ytclip_v2_profile_routes_to_wasm_exe", func(t *testing.T) {
		inPath := filepath.ToSlash(filepath.Join(tmpDir, "yt.srt"))
		if err := os.WriteFile(inPath, []byte("1\n00:00:01,000 --> 00:00:02,000\nClip A\n"), 0o644); err != nil {
			t.Fatalf("write yt.srt: %v", err)
		}

		src := `
import system

def ParserState
  seen = set of text
  lines = sequence of text
end

to start
    interval = get system.environment "YTCLIP_INTERVAL" as number or 30
    prompt_ans = ask ""
    raw = system:load "` + inPath + `" or ""
    st = ParserState
    loop over (split raw "\n")
      t = trim it
      if t is not ""
        kind = match t
          "{... as number}" -> "skip"
          "{... as number}:{... as number}:{... as number},{...:3 as number} --> {...}" -> "skip"
          else -> "text"
        end
        if kind is "text"
          if not (contains st.seen t)
            st = st with seen = (include st.seen t), lines = (append st.lines t)
          end
        end
      end
    end

    out = swarm over st.lines -> "{interval}:{prompt_ans}:{it}"
    joined = join out "|"
    cmd = system.command with
      program = "go"
      args = sequence "version"
      stdin = "ignored-stdin"
    end
    if 1 is 0
      rep = system:run cmd
      say rep.stdout
    end
    say joined
end
start
`
		prog, err := ParseProgram(src)
		if err != nil {
			t.Fatalf("ParseProgram failed: %v", err)
		}
		if ok, reason := CanCompileToWasmExe(prog); !ok {
			t.Fatalf("expected CanCompileToWasmExe=true for ytclip_v2 profile, got false (%s)", reason)
		}

		outExe := filepath.Join(tmpDir, "ytclip_v2"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		info, err := os.Stat(outExe)
		if err != nil {
			t.Fatalf("stat %s: %v", outExe, err)
		}
		if info.Size() >= 8*1024*1024 {
			t.Fatalf("expected slim wasm-exe (< 8 MiB), got %d bytes", info.Size())
		}
		rawExe, err := os.ReadFile(outExe)
		if err != nil {
			t.Fatalf("read %s: %v", outExe, err)
		}
		if !bytes.HasSuffix(rawExe, []byte(wasmExeMagic)) {
			t.Fatalf("expected %q trailer on %s", wasmExeMagic, outExe)
		}

		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdin = strings.NewReader("go\n")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("ytclip_v2 wasm-exe failed: %v\nstderr:\n%s", err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "30:go:Clip A" {
			t.Fatalf("got %q, want %q", got, "30:go:Clip A")
		}
	})
}

func TestWasmExeExactYtclipV2AndRecordSeqInference(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmpDir := t.TempDir()

	t.Run("exact_ytclip_v2_source", func(t *testing.T) {
		src := `import system

def Block
    ts   = ""
    body = ""
end

def ParserState
    sec        = 0
    last_stamp = -999
    cur_ts     = ""
    buf        = ""
    seen       = set of text
    blocks     = sequence of Block
end

def LineKind = "skip" | "timestamp" | "caption"

def ParsedLine
    kind = LineKind
    sec  = 0
    text = ""
end

to pad_two n returns text
    if n < 10 -> "0{n}"
    -> "{n}"
end

to format_timestamp total_sec returns text
    hrs  = floor (total_sec / 3600)
    rem  = total_sec - (hrs * 3600)
    mins = floor (rem / 60)
    secs = rem - (mins * 60)
    -> "[{pad_two hrs}:{pad_two mins}:{pad_two secs}]"
end

to classify_line raw returns ParsedLine
    clean = trim raw
    if clean is "" -> ParsedLine with kind = "skip"

    idx = clean as number or -1
    if idx >= 0 -> ParsedLine with kind = "skip"

    res = match clean
        "{h as number}:{m as number}:{s as number},{...:3 as number} --> {...}" -> ParsedLine with
            kind = "timestamp"
            sec  = (h * 3600) + (m * 60) + s
        end
        else -> ParsedLine with kind = "caption", text = clean
    end
    -> res
end

to append_caption st line interval returns ParserState
    if contains st.seen line -> st

    next_seen = include st.seen line
    if (st.sec - st.last_stamp) < interval -> st with
        seen = next_seen
        buf  = "{st.buf}{line} "
    end

    next_blocks = st.blocks
    if st.buf is not ""
        next_blocks = append next_blocks (Block with ts = st.cur_ts, body = trim st.buf)
    end

    -> st with
        seen       = next_seen
        blocks     = next_blocks
        cur_ts     = format_timestamp st.sec
        buf        = "{line} "
        last_stamp = st.sec
    end
end

to step_parser st line interval returns ParserState
    if line.kind is "skip"      -> st
    if line.kind is "timestamp" -> st with sec = line.sec
    -> append_caption st line.text interval
end

to compact_srt raw_text interval returns text
    lines  = split raw_text "\n"
    parsed = loop over lines -> classify_line it

    st = ParserState
    loop over parsed
        st = step_parser st it interval
    end

    final_blocks = st.blocks
    if st.buf is not ""
        final_blocks = append final_blocks (Block with ts = st.cur_ts, body = trim st.buf)
    end

    formatted = loop over final_blocks -> "{it.ts} {it.body}"
    -> join formatted "\n\n"
end

to resolve_url returns text
    arg_url = trim (first system.arguments or "")
    if arg_url is not "" -> arg_url
    -> trim (ask "")
end

to run_ytclip
    url = resolve_url
    if url is ""
        system:exit "Verwendung: ytclipv2 <YOUTUBE_URL> [sprache]  oder  Get-Clipboard | .\\ytclipv2.exe"
    end

    lang     = get system.arguments 2 or (get system.environment "YTCLIP_LANG" or "en")
    interval = get system.environment "YTCLIP_INTERVAL" as number or 30

    tmp_prefix = ".ytclip_tmp"
    srt_file   = "{tmp_prefix}.{lang}.srt"

    dl_cmd = system.command with
        program = "yt-dlp"
        args    = sequence "--quiet", "--skip-download", "--write-subs", "--write-auto-subs", "--sub-langs", lang, "--convert-subs", "srt", "-o", "{tmp_prefix}.%(ext)s", url
    end
    dl_rep = system:run dl_cmd
    if dl_rep.code is not 0
        system:remove srt_file
        system:exit "yt-dlp Fehler: {dl_rep.stderr}"
    end

    raw_srt = system:load srt_file or ""
    system:remove srt_file
    if raw_srt is ""
        system:exit "Keine Untertitel für Sprache '{lang}' gefunden."
    end

    clean_text = compact_srt raw_srt interval
    clip_rep   = system:run (system.command with program = "clip", stdin = clean_text)
    if clip_rep.code is not 0
        system:exit "Clipboard-Fehler: {clip_rep.stderr}"
    end

    say "Fertig! Transkript ({size clean_text} Zeichen) in die Zwischenablage kopiert."
end

test "idiomatic_compact_srt"
    sample = "1\n00:00:04,480 --> 00:00:06,789\nhello world\n\n2\n00:00:06,799 --> 00:00:08,549\nhello world\nmy name is Stone\n\n3\n00:00:35,000 --> 00:00:38,000\nnext topic"
    expect (compact_srt sample 30) is "[00:00:04] hello world my name is Stone\n\n[00:00:35] next topic"
end

run_ytclip`

		prog, err := ParseProgram(src)
		if err != nil {
			t.Fatalf("ParseProgram failed: %v", err)
		}
		if ok, reason := CanCompileToWasmExe(prog); !ok {
			t.Fatalf("expected CanCompileToWasmExe=true, got false (%s)", reason)
		}
		if _, cErr := CompileProgramToWasmForHost(src, ""); cErr != nil {
			t.Fatalf("CompileProgramToWasmForHost failed: %v", cErr)
		}

		outExe := filepath.Join(tmpDir, "ytclipv2_exact"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		info, err := os.Stat(outExe)
		if err != nil {
			t.Fatalf("stat %s: %v", outExe, err)
		}
		if info.Size() >= 8*1024*1024 {
			t.Fatalf("expected slim wasm-exe (< 8 MiB), got %d bytes", info.Size())
		}
		rawExe, err := os.ReadFile(outExe)
		if err != nil {
			t.Fatalf("read %s: %v", outExe, err)
		}
		if !bytes.HasSuffix(rawExe, []byte(wasmExeMagic)) {
			t.Fatalf("expected %q trailer on %s", wasmExeMagic, outExe)
		}
	})

	t.Run("record_sequence_projections_to_untyped_params", func(t *testing.T) {
		src := `
def Item
  tag = ""
  val = 0
end

to make_item s returns Item
  -> Item with tag = s, val = (size s)
end

to leaf_label item returns text
  -> "{item.tag}:{item.val}"
end

to mid_label item returns text
  -> leaf_label item
end

to start
    xs = sequence "a", "bb", "ccc"

    mapped = loop over xs -> make_item it
    acc1 = ""
    loop over mapped
      acc1 = "{acc1}{mid_label it}|"
    end

    filtered = filter mapped where it.val >= 2
    acc2 = ""
    loop over filtered
      acc2 = "{acc2}{mid_label it}|"
    end

    matched = match xs
      "a" -> make_item "A"
      "bb" -> make_item "BB"
      else -> make_item "OTHER"
    end
    acc3 = ""
    loop over matched
      acc3 = "{acc3}{mid_label it}|"
    end

    swarmed = swarm over xs -> make_item it
    f = mid_label (first swarmed)
    l = mid_label (last swarmed)
    g = mid_label (get swarmed 2)

    say "{acc1}#{acc2}#{acc3}#{f},{l},{g}"
end
start
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		outExe := filepath.Join(tmpDir, "rec_seq_infer"+ext)
		if bErr := BuildWasmExeFromFile(src, "", outExe); bErr != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", bErr)
		}
		var wasmOut, wasmErr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &wasmOut
		cmd.Stderr = &wasmErr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s", err, wasmErr.String())
		}
		if got, want := strings.TrimSpace(wasmOut.String()), strings.TrimSpace(interpOut.String()); got != want {
			t.Fatalf("parity mismatch: wasm=%q interp=%q", got, want)
		}
	})
}

func TestWasmExeAllGUIAndSynthExamples(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("native screen/synth wasm-host is Windows-only")
	}
	examples := []string{
		"06_window.ease",
		"08_haunted_hotel.ease",
		"11_chords_and_melodies.ease",
		"12_pacman.ease",
		"13_tetris.ease",
		"14_game_of_life.ease",
		"15_image_filters.ease",
	}
	tmpDir := t.TempDir()
	const maxSize = 70 * 1024 * 1024 / 10 // 7.0 MiB (includes cached PBR-lite 3D engine & std/pbr)

	for _, name := range examples {
		t.Run(name, func(t *testing.T) {
			rel := filepath.Join("..", "..", "examples", name)
			raw, err := os.ReadFile(rel)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			prog, err := ParseProgramFromFile(string(raw), rel)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			if ok, reason := CanCompileToWasmExe(prog); !ok {
				t.Fatalf("expected CanCompileToWasmExe=true for %s on Windows, got false (%s)", name, reason)
			}

			outExe := filepath.Join(tmpDir, strings.TrimSuffix(name, ".ease")+".exe")
			if bErr := BuildWasmExeFromFile(string(raw), rel, outExe); bErr != nil {
				t.Fatalf("BuildWasmExeFromFile(%s) failed: %v", name, bErr)
			}

			exeBytes, err := os.ReadFile(outExe)
			if err != nil {
				t.Fatalf("read built exe %s: %v", outExe, err)
			}
			if len(exeBytes) > maxSize {
				t.Fatalf("%s size %d bytes (%.2f MiB) exceeds 7.0 MiB limit", filepath.Base(outExe), len(exeBytes), float64(len(exeBytes))/(1024*1024))
			}
			if !strings.HasSuffix(string(exeBytes), wasmExeMagic) {
				t.Fatalf("%s missing %q trailer", filepath.Base(outExe), wasmExeMagic)
			}
			t.Logf("%s: %.2f MiB (%d bytes)", filepath.Base(outExe), float64(len(exeBytes))/(1024*1024), len(exeBytes))

			wantSub := uint16(pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
			if name == "11_chords_and_melodies.ease" {
				wantSub = pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
			}
			if gotSub := readPESubsystem(t, outExe); gotSub != wantSub {
				t.Fatalf("%s PE subsystem = %d, want %d", filepath.Base(outExe), gotSub, wantSub)
			}

			var stdout, stderr bytes.Buffer
			cmd := exec.Command(outExe)
			env := append(os.Environ(), "EASE_WASM_HEADLESS_FRAMES=5")
			if name == "13_tetris.ease" || name == "11_chords_and_melodies.ease" {
				env = append(env, "EASE_WASM_AUDIO_PEAK=1")
			}
			cmd.Env = env
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("%s headless run failed: %v\nstderr:\n%s\nstdout:\n%s", filepath.Base(outExe), err, stderr.String(), stdout.String())
			}
			if strings.Contains(stderr.String(), "RuntimeError:") {
				t.Fatalf("%s emitted RuntimeError on stderr:\n%s", filepath.Base(outExe), stderr.String())
			}
			if name == "13_tetris.ease" || name == "11_chords_and_melodies.ease" {
				var peak int
				for line := range strings.SplitSeq(stderr.String(), "\n") {
					if strings.HasPrefix(line, "EASE_AUDIO_PEAK=") {
						_, _ = fmt.Sscanf(strings.TrimSpace(line), "EASE_AUDIO_PEAK=%d", &peak)
					}
				}
				t.Logf("%s audio peakAbs = %d", name, peak)
				if peak <= 1000 {
					t.Fatalf("%s produced silent/too-quiet audio: peakAbs=%d (want > 1000)", name, peak)
				}
			}
		})
	}
}

func TestWasmExeRunbookAndSystemClock(t *testing.T) {
	tmpDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	t.Run("happy path 2-step runbook with system:now and system:clock", func(t *testing.T) {
		src := `import system

step "Init"
    started = system:now
    t0 = system:clock
    expect contains started "T"
    expect contains started "Z"
    expect t0 >= 0
end

step "Check"
    t1 = system:clock
    expect t1 >= t0
    say "DONE:{started}"
end
`
		outExe := filepath.Join(tmpDir, "runbook_ok"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wasm-exe failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
		}
		got := stdout.String()
		if !strings.Contains(got, "==> [1/2] Init ... ok (") ||
			!strings.Contains(got, "==> [2/2] Check ... ok (") ||
			!strings.Contains(got, "DONE:") {
			t.Fatalf("unexpected wasm-exe runbook stdout:\n%s", got)
		}
	})

	t.Run("expect failure in step 1 stops before step 2", func(t *testing.T) {
		src := `step "Budget"
    n = 16420
    expect n < 16000
end

step "Second"
    say "STEP2_RAN"
end
`
		outExe := filepath.Join(tmpDir, "runbook_expect_fail"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			t.Fatalf("expected exit code 1, got %v", err)
		}
		if strings.Contains(stdout.String(), "STEP2_RAN") {
			t.Fatalf("step 2 must not run after step 1 failure, stdout:\n%s", stdout.String())
		}
		if !strings.Contains(stdout.String(), "==> [1/2] Budget ... FAILED (") {
			t.Fatalf("expected FAILED on stdout, got:\n%s", stdout.String())
		}
		if !strings.Contains(stderr.String(), `FAIL  step "Budget"`) || !strings.Contains(stderr.String(), "expect n < 16000") {
			t.Fatalf("expected FAIL step diagnostic on stderr, got:\n%s", stderr.String())
		}
	})

	t.Run("OS file error in step 1 formats FAIL step and exits 1", func(t *testing.T) {
		src := `import system
step "Load missing"
    doc = system:load "definitely_missing_12345.txt" as text
    say doc
end

step "Second"
    say "STEP2_RAN"
end
`
		outExe := filepath.Join(tmpDir, "runbook_os_fail"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(outExe)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			t.Fatalf("expected exit code 1, got %v", err)
		}
		if strings.Contains(stdout.String(), "STEP2_RAN") {
			t.Fatalf("step 2 must not run after OS error, stdout:\n%s", stdout.String())
		}
		if !strings.Contains(stdout.String(), "==> [1/2] Load missing ... FAILED (") {
			t.Fatalf("expected FAILED on stdout, got:\n%s", stdout.String())
		}
		if !strings.Contains(stderr.String(), `FAIL  step "Load missing"`) {
			t.Fatalf("expected FAIL step diagnostic on stderr, got:\n%s", stderr.String())
		}
	})
}

func TestSingleLineToWasmParity(t *testing.T) {
	src := `def Box
    x = 0
    y = 0
end

to answer returns number -> 42
to double x returns number -> x * 2
to inc x returns number -> x + 1
to scale xs returns sequence of number -> xs * 2
to make_grid w h returns grid of number -> grid w h of number with 3
to mk_box x y returns Box -> Box with x = x, y = y

to start
    say "{answer}"
    say "{inc (double 5)}"
    say "{sum (scale (sequence 1, 2, 3))}"
    say "{sum (make_grid 2 2)}"
    b = mk_box 4 5
    say "{b.x}:{b.y}"
end

start
`
	var interpOut bytes.Buffer
	if _, err := EvalProgram(src, &interpOut); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := strings.ReplaceAll(interpOut.String(), "\r\n", "\n")

	wasmBytes, err := CompileProgramToWasm(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	nodeRes := runWasmInNode(t, wasmBytes, "[]", 0)
	nodeOut := ""
	if len(nodeRes.Prints) > 0 {
		nodeOut = strings.Join(nodeRes.Prints, "\n") + "\n"
	}
	if nodeOut != want {
		t.Fatalf("Node WASM vs Interpreter mismatch:\nnode:\n%s\ninterp:\n%s", nodeOut, want)
	}
}
