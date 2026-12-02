package ease

import (
	"bytes"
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
			if err := BuildWasmExeFromFile(string(src), tc.relPath, outExe); err != nil {
				t.Fatalf("BuildWasmExeFromFile failed: %v", err)
			}
			info, err := os.Stat(outExe)
			if err != nil {
				t.Fatalf("stat %s: %v", outExe, err)
			}
			sizeMB := float64(info.Size()) / (1024 * 1024)
			t.Logf("%s wasm-exe size: %d bytes (%.2f MB)", tc.name, info.Size(), sizeMB)
			if info.Size() > 6*1024*1024 {
				t.Fatalf("expected wasm-exe <= 6 MiB, got %d bytes (%.2f MB)", info.Size(), sizeMB)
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
base = sequence 10, 20
b1 = append base 30
b2 = append base 40

r = range 1 3
r1 = append r 99
s = slice r1 1 2
s1 = append s 77

xs = sequence of number
for each in (range 1 5000)
  xs = append xs it
end

say "{size base}|{last base}|{size b1}|{last b1}|{size b2}|{last b2}"
say "{size r}|{last r}|{size r1}|{last r1}|{size s}|{last s}|{size s1}|{last s1}"
say "{size xs}|{first xs}|{last xs}|{sum xs}"
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "cow_test"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
txt = "äöü€👍!"
empty = ""
fb1 = get txt 99 or "?"
fb2 = first empty or "empty"
say "{size txt}|{first txt}|{last txt}|{get txt 4}|{get txt 5}"
say "{fb1}|{fb2}"
say "{slice txt 2 5}|{slice txt -3 2}|{slice txt 5 99}|{slice txt 4 2}"
`
		var interpOut bytes.Buffer
		if _, err := EvalProgram(src, &interpOut); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}

		outExe := filepath.Join(tmpDir, "utf8_test"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
				src:  "txt = \"äöü\"\nsay (get txt 0)\n",
			},
			{
				name: "non_integer_with_or",
				src:  "txt = \"äöü\"\nsay (get txt 1.5 or \"?\")\n",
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

raw_port = get system.environment "APP_PORT" or "8080"
port = raw_port as number or 8080
region = get system.environment "REGION" or "none"
filtered = filter system.environment where it.key is "REGION"
joined = join system.arguments ","
say "{size system.arguments}|{joined}|{port}|{region}|{size filtered}"
`
		outExe := filepath.Join(tmpDir, "sys_args_env"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
line = ask ""
val = get system.environment "CHILD_VAR" or "missing"
say "{line}:{val}"
`
		childExe := filepath.Join(tmpDir, "child_echo"+ext)
		if err := BuildWasmExeFromFile(childSrc, "", childExe); err != nil {
			t.Fatalf("build child failed: %v", err)
		}

		parentSrc := `
import system

prog = get system.arguments 1
env_m = map of text by text
  "CHILD_VAR" -> "from_parent"
end
cmd = system.command with program = prog, stdin = "ping\n", env = env_m
rep = system:run cmd
say "{rep.code}|{trim rep.stdout}|{rep.stderr}"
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

name = ask "Name?"
save "` + txtPath + `" "hello {name}"
loaded_txt = load "` + txtPath + `"

raw_bytes = sequence 65, 66, 67
save "` + binPath + `" raw_bytes as bytes
loaded_bytes = load "` + binPath + `" as bytes

fb_missing = load "` + missingPath + `" or "fallback_missing"
fb_dir = load "` + dirPath + `" or "fallback_dir"

system:remove "` + txtPath + `"
system:remove "` + txtPath + `"
after_remove = load "` + txtPath + `" or "removed"

say "{loaded_txt}|{size loaded_bytes}|{first loaded_bytes}|{last loaded_bytes}|{fb_missing}|{fb_dir}|{after_remove}"
`
		outExe := filepath.Join(tmpDir, "file_io_ask"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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

	t.Run("map_operations_and_loops", func(t *testing.T) {
		src := `
m = map of number by text
  "a" -> 1
  "b" -> 2
end
m2 = insert m "c" 3
m3 = update m2 "b" 20
m4 = exclude m3 "a"
extra = map of number by text
  "d" -> 4
end
m5 = merge m4 extra

total = 0
for each in m5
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
`
		outExe := filepath.Join(tmpDir, "map_ops"+ext)
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
		if err := BuildWasmExeFromFile(src, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
`
		runParity(t, "set_ops", src)
	})

	t.Run("swarm_all_forms_and_isolated_return", func(t *testing.T) {
		src := `
to process_batch items returns text
  doubled = swarm for each in items -> it * 2
  tagged = swarm for each in items
    if it > 2
      -> it * 10
    end
    -> it + 1
  end
  g = grid width 2 height 2 of 1
  g2 = swarm for each in g
    -> it.x + it.y + it.value
  end
  -> "{sum doubled}|{sum tagged}|{sum g2}"
end

res = process_batch (sequence 1, 2, 3)
say res

swarm for each in (sequence "sw1", "sw2")
  say "{it.index}:{it}"
end
`
		runParity(t, "swarm_forms", src)
	})

	t.Run("match_stmt_expr_sieve_5c_wildcards_and_backrefs", func(t *testing.T) {
		src := `
def Env = "prod" | "dev"

to parse_srt line returns text
  -> match line
    "{h as number}:{m as number}:{s as number},{...:3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
end

to check_num line returns text
  -> match line
    "N={n as number}" -> "num:{n}"
    else -> "bad"
  end
end

to stmt_test line returns text
  out = "init"
  match line
    "[{e as Env}] {msg}"
      out = "{e}:{msg}"
    "<{t}>{b}</{t}>" -> "tag:{t}:{b}"
    else
      out = "miss"
  end
  -> out
end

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
end
say (join sieved "|")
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
  -> match t
    "{... as number}" -> "index"
    "{...}:{...}:{...},{...:3 as number} --> {...}" -> "time"
    else -> "text"
  end
end

to compact_srt raw returns text
  lines = split raw "\n"
  st = ParserState
  for each in lines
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

sample = "1\n00:00:01,000 --> 00:00:02,000\nHello world\n\n2\n00:00:02,000 --> 00:00:03,000\nHello world\nSecond line\n"
say (compact_srt sample)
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

to complex_swarm limit returns sequence of number
    -> swarm for each in range 1 limit
        acc = 0
        for each in range 1 it
            acc = acc + it
        end
        if it % 2 is 0
            if acc > 5
                -> acc * 10
            else
                -> acc
            end
        end
        match "{it}"
            "3" -> 999
        end
        -> acc + 1
    end
end

to nested_swarm n returns sequence of number
    -> swarm for each in range 1 n
        inner = swarm for each in range 1 3 -> it * 10
        -> (sum inner) + it
    end
end

# 1. Backreference backtracking torture: first candidate for {t} ("a><b>x</b></a") fails at "-END", must unbind {t}!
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
    else
        fb = "bad"
        -> "{fb}:num"
end
nb2 = match " 42"
    "{n as number}" -> "{n}"
    else
        p = "rejected"
        -> "{p}:space"
end

# List-sieve match with 5C fixed/typed wildcards, union, UTF-8 runes, and multi-line else
raw_lines = sequence "[prod] 200 äöü-480 --> ignore", "[dev] 200 skip", "[stage] 404 🚀🎉👍-005 --> tail"
sieved = match raw_lines
    "[{... as Env}] {c as Code} {key:3 as text}-{...:3 as number} --> {...}" -> "#{it.index}:{c}:{key}"
end
with_else = match (sequence "OK:10", "BAD")
    "OK:{n as number}" -> n * 2
    else
        base = it.index * 100
        -> base
end

# Set order independence, deterministic iteration, record set value-equality, and record field isolation
s_unsorted = set "gamma", "alpha", "beta", "alpha"
iter_log = ""
for each in s_unsorted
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
		trapSrc := "s = exclude (set 1, 2) 99\nsay size s\n"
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
		patho := fmt.Sprintf("s = %q\nres = match s\n  \"{a}:{b}:{c}:{d}:{e}:END\" -> \"{a}:{b}:{c}:{d}:{e}\"\n  else -> \"ok\"\nend\nsay res\n", strings.Repeat("x:", 60)+"NOPE")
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
  -> match t
    "{... as number}" -> "index"
    "{... as number}:{... as number}:{... as number},{...:3 as number} --> {...}" -> "time"
    else -> "text"
  end
end

to compact_srt raw returns text
  lines = split raw "\n"
  st = ParserState
  for each in lines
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

mode = get system.arguments 1 or "main"
if mode is "--echo"
  line = ask ""
  tag = get system.environment "NORTH_TAG" or "none"
  say "echo:{tag}:{line}"
  system:exit system.ok
end

self_exe = get system.arguments 2 or ""
cfg = load "` + missingPath + `" or "default-cfg"
raw_srt = load "` + inPath + `"
compacted = compact_srt raw_srt
save "` + outPath + `" compacted
reloaded = load "` + outPath + `"
system:remove "` + outPath + `"

tasks = split reloaded "\n"
processed = swarm for each in tasks
  if self_exe is not ""
    cmd = system.command with program = self_exe, args = (sequence "--echo"), stdin = "{it}\n"
    rep = system:run cmd
    -> trim rep.stdout
  end
  -> "local:{it}"
end

say "{cfg}|{join processed \"|\"}"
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
		if err := BuildWasmExeFromFile(northStarSrc, "", outExe); err != nil {
			t.Fatalf("BuildWasmExeFromFile failed: %v", err)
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
		for _, rel := range []string{
			filepath.Join("..", "..", "examples", "12_pacman.ease"),
			filepath.Join("..", "..", "examples", "07_http_server.ease"),
		} {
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
