package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSpawnAndInboxProducerConsumer(t *testing.T) {
	t.Run("producer-consumer with record inbox, take it/it.index, and close", func(t *testing.T) {
		src := `
def ClientEvent
  kind = "join" | "msg"
  user = ""
  body = ""
end

to produce chat
  put chat (ClientEvent with kind = "join", user = "Ada", body = "hi")
  put chat (ClientEvent with kind = "msg", user = "Ada", body = "hello")
  close chat
end

to start
    chat = inbox of ClientEvent
    spawn produce chat

    seen = 0
    loop
      ev = take chat
      seen = seen + 1
      say "{seen}:{ev.kind}:{ev.user}:{ev.body}"
    end
    say "done:{seen}"
end

start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "1:join:Ada:hi\n2:msg:Ada:hello\ndone:2\n"
		if out.String() != want {
			t.Fatalf("unexpected output:\ngot:\n%q\nwant:\n%q", out.String(), want)
		}
	})

	t.Run("multiple spawn producers and early exit via check -> end in take", func(t *testing.T) {
		src := `
to worker ch start count_n
  loop over range start (start + count_n - 1)
    put ch it
  end
end

ch = inbox of number
w1 = spawn worker ch 1 5
# Wait: spawn is a statement, launch two producers and close after waiting via a coordinator or second inbox
`
		_ = src
		src2 := `
to worker ch done start count_n
  loop over range start (start + count_n - 1)
    put ch it
  end
  put done 1
end

to coordinator ch done
  finished = 0
  loop
    cnt = take done
    finished = finished + cnt
    if finished >= 2
      close ch
    end
  end
end

to run_test
    ch = inbox of number
    done = inbox of number
    spawn worker ch done 1 5
    spawn worker ch done 10 5
    spawn coordinator ch done

    total = 0
    count_seen = 0
    loop
      n = take ch
      total = total + n
      count_seen = count_seen + 1
      if count_seen >= 10 -> stop
    end
    close done
    say "{count_seen}|{total}"
end

run_test
`
		var out bytes.Buffer
		if _, err := EvalProgram(src2, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		if out.String() != "10|75\n" {
			t.Fatalf("unexpected output: got %q, want %q", out.String(), "10|75\n")
		}
	})

	t.Run("nested worker pipeline (jobs + results), idempotent close, and value freeze on put", func(t *testing.T) {
		src := `
def Job
  id   = 0
  nums = sequence of number
end

def Result
  id  = 0
  sum = 0
end

to worker_loop jobs results done
  loop
    job = take jobs
    s = sum job.nums
    put results (Result with id = job.id, sum = s)
  end
  put done 1
end

to close_when_done done results n
  cnt = 0
  loop
    v = take done
    cnt = cnt + v
    if cnt >= n -> stop
  end
  close results
end

to start
    jobs = inbox of Job
    results = inbox of Result
    done = inbox of number

    spawn worker_loop jobs results done
    spawn worker_loop jobs results done
    spawn close_when_done done results 2

    base = sequence 1, 2
    put jobs (Job with id = 1, nums = append base 3)
    put jobs (Job with id = 2, nums = append base 10)
    # Mutating/appending base after put must not affect sent jobs
    base2 = append base 999
    close jobs
    close jobs

    total_sum = 0
    loop
      res = take results
      total_sum = total_sum + res.sum
    end
    close done
    say "{total_sum}|{size base2}"
end

start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		if out.String() != "19|3\n" {
			t.Fatalf("unexpected output: got %q, want %q", out.String(), "19|3\n")
		}
	})

	t.Run("spawn module function, worker error aborts blocked take, and stress test without goroutine leaks", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "worker_mod.ease")
		mainPath := filepath.Join(dir, "main.ease")
		if err := os.WriteFile(modPath, []byte(`
to emit ch count_n
  loop over range 1 count_n
    put ch it
  end
  close ch
end
`), 0o644); err != nil {
			t.Fatal(err)
		}
		mainSrc := `
import "./worker_mod.ease" as wm

to start
    ch = inbox of number
    spawn wm:emit ch 100
    total = 0
    loop
      n = take ch
      total = total + n
    end
    say total
end

start
`
		if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if _, err := EvalProgramFromFile(mainSrc, mainPath, &out); err != nil {
			t.Fatalf("EvalProgramFromFile failed: %v", err)
		}
		if out.String() != "5050\n" {
			t.Fatalf("unexpected output: %q", out.String())
		}

		// Worker error unblocks main goroutine waiting in `take`
		errSrc := `
to failing_worker ch
  put ch 1
  fail "worker-boom"
end

to start_err
  ch = inbox of number
  spawn failing_worker ch
  loop
    v = take ch
    say v
  end
end
start_err
`
		_, err := EvalProgram(errSrc, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "worker-boom") {
			t.Fatalf("expected worker-boom error, got: %v", err)
		}

		// Stress test & goroutine leak check on ev.Close()
		beforeG := runtime.NumGoroutine()
		stressSrc := `
to sender ch done n
  loop over range 1 n
    put ch it
  end
  put done 1
end

to close_after done ch total_workers
  cnt = 0
  loop
    v = take done
    cnt = cnt + v
    if cnt >= total_workers -> stop
  end
  close ch
end

to start
    ch = inbox of number
    done = inbox of number
    loop over range 1 16
      spawn sender ch done 50
    end
    spawn close_after done ch 16

    sum_all = 0
    loop
      n = take ch
      sum_all = sum_all + n
    end
    close done
    say sum_all
end

start
`
		var stressOut bytes.Buffer
		if _, stressErr := EvalProgram(stressSrc, &stressOut); stressErr != nil {
			t.Fatalf("stress EvalProgram failed: %v", stressErr)
		}
		if stressOut.String() != "20400\n" {
			t.Fatalf("unexpected stress output: got %q, want %q", stressOut.String(), "20400\n")
		}

		// Blocked take + ev.Close() cleans up goroutines cleanly
		blockedSrc := `
to blocked_take ch
  loop
    v = take ch
    say v
  end
end
to start
    ch = inbox of number
    spawn blocked_take ch
end
start
`
		prog, err := ParseProgram(blockedSrc)
		if err != nil {
			t.Fatal(err)
		}
		ev := NewEvaluator(blockedSrc, prog, &bytes.Buffer{})
		if _, err := ev.ExecTopLevel(prog.Body); err != nil {
			ev.Close()
			t.Fatal(err)
		}
		ev.Close()

		time.Sleep(20 * time.Millisecond)
		afterG := runtime.NumGoroutine()
		if afterG > beforeG+4 {
			t.Fatalf("possible goroutine leak: before=%d after=%d", beforeG, afterG)
		}
	})
}

func TestSpawnAndInboxStaticAndRuntimeErrors(t *testing.T) {
	errorCases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name:    "spawn non-call expression rejected",
			src:     "spawn 1 + 2\n",
			wantSub: "'spawn' requires a function call",
		},
		{
			name:    "spawn say rejected",
			src:     "spawn say \"hi\"\n",
			wantSub: "'spawn' requires a function call",
		},
		{
			name:    "inbox missing as rejected",
			src:     "ch = inbox number\n",
			wantSub: "Expected 'of <type>' after 'inbox'",
		},
		{
			name:    "inbox bool rejected",
			src:     "ch = inbox of bool\n",
			wantSub: `Boolean ("bool") is not a built-in type`,
		},
		{
			name:    "inbox csv rejected",
			src:     "ch = inbox of csv\n",
			wantSub: `Type "csv" cannot be used with 'inbox of'`,
		},
		{
			name:    "put wrong type rejected statically",
			src:     "ch = inbox of number\nput ch \"oops\"\n",
			wantSub: "Cannot 'put' text into inbox of number",
		},
		{
			name:    "put wrong union literal rejected statically",
			src:     "def Mode = \"fast\" | \"safe\"\nch = inbox of Mode\nput ch \"turbo\"\n",
			wantSub: `Value "turbo" is not valid for inbox union "Mode"`,
		},
		{
			name:    "put into non-inbox rejected statically",
			src:     "xs = sequence 1, 2\nput xs 3\n",
			wantSub: "'put' requires an inbox as first argument",
		},
		{
			name:    "close on non-inbox rejected statically",
			src:     "x = 1\nclose x\n",
			wantSub: "'close' requires an inbox",
		},
		{
			name:    "take on non-inbox rejected statically",
			src:     "xs = sequence 1, 2\nv = take xs\nsay v\n",
			wantSub: "'take' requires an inbox",
		},
		{
			name:    "take without inbox expression rejected",
			src:     "v = take\nsay v\n",
			wantSub: "'take' requires an inbox expression",
		},
		{
			name: "take infers record field types statically",
			src: `
def Msg
  body = ""
end
ch = inbox of Msg
m = take ch
say m.missing
`,
			wantSub: `Msg has no field "missing"`,
		},
		{
			name: "take fallback rejects invalid bare string for union inbox",
			src: `
def Ev = "none" | "click"
ch = inbox of Ev
e = take ch or "tock"
say e
`,
			wantSub: `Value "tock" is not valid for inbox union "Ev"`,
		},
		{
			name: "take fallback rejects free text variable for union inbox",
			src: `
def Ev = "none" | "click"
ch = inbox of Ev
raw = trim "none"
e = take ch or raw
say e
`,
			wantSub: "Value of type text is not guaranteed to belong to inbox union",
		},
		{
			name: "loop over inbox rejects unknown record field on it",
			src: `
def Msg
  body = ""
end
ch = inbox of Msg
loop over ch
  say it.missing
end
`,
			wantSub: `Msg has no field "missing"`,
		},
		{
			name: "inline projection over inbox is rejected statically",
			src: `
def Msg
  body = ""
end
ch = inbox of Msg
ys = loop over ch -> it
say ys
`,
			wantSub: "Cannot use inline projection '->' on an inbox stream",
		},
		{
			name: "take missing fallback after or shows helpful hint",
			src: `
ch = inbox of number
n = take ch or
say n
`,
			wantSub: "Expected fallback expression after 'or' in 'take'",
		},
		{
			name: "take fallback rejects wrong type for record inbox with with-example",
			src: `
def Msg
  body = ""
end
ch = inbox of Msg
m = take ch or "none"
say m
`,
			wantSub: "'take ... or' fallback for inbox of Msg must be a Msg record, got text",
		},
		{
			name: "take fallback accepts typed cast for union inbox",
			src: `
def Ev = "none" | "click"
ch = inbox of Ev
e = take ch or "none" as Ev
say e.missing
`,
			wantSub: `Cannot read field '.missing' on union variable "e" (Ev)`,
		},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src
			if strings.Contains(src, "def Msg") {
				idx := strings.Index(src, "\nend\n")
				src = src[:idx+5] + "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src[idx+5:]), "\n", "\n    ") + "\nend\n"
			} else if strings.Contains(src, "def Ev") {
				trimmed := strings.TrimSpace(src)
				nl := strings.Index(trimmed, "\n")
				src = trimmed[:nl+1] + "to start\n    " + strings.ReplaceAll(strings.TrimSpace(trimmed[nl+1:]), "\n", "\n    ") + "\nend\n"
			} else if strings.Contains(src, "def ") {
				idx := strings.Index(src, "\n")
				src = src[:idx+1] + "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src[idx+1:]), "\n", "\n    ") + "\nend\n"
			} else {
				src = "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src), "\n", "\n    ") + "\nend\n"
			}
			_, err := ParseProgram(src)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got:\n%v", tc.wantSub, err)
			}
		})
	}

	// Put into closed inbox returns RuntimeError (never panics)
	closedPutSrc := `
to start
    ch = inbox of number
    close ch
    put ch 1
end
start
`
	if _, err := EvalProgram(closedPutSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Cannot 'put' into a closed inbox") {
		t.Fatalf("expected RuntimeError on put into closed inbox, got: %v", err)
	}

	// Dynamic put type mismatch
	dynPutMismatch := `
to send_any ch v
  put ch v
end
to start
    ch = inbox of number
    send_any ch "bad"
end
start
`
	if _, err := EvalProgram(dynPutMismatch, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Cannot 'put' text into inbox of number") {
		t.Fatalf("expected TypeError on dynamic put mismatch, got: %v", err)
	}
}

func TestSpawnWorkerPanicRecoveryOutsideServiceMode(t *testing.T) {
	src := `import system

to panicking_worker
    t = system:now
    say t
end

to start
    spawn panicking_worker
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	defer ev.Close()
	ev.nowFunc = func() time.Time { panic("boom-spawn") }
	if modSys, ok := ev.modules["system"]; ok {
		modSys.nowFunc = ev.nowFunc
	}

	if _, execErr := ev.ExecTopLevel(prog.Body); execErr != nil {
		t.Fatalf("ExecTopLevel failed: %v", execErr)
	}
	waitErr := ev.WaitWorkers()
	if waitErr == nil || !strings.Contains(waitErr.Error(), "worker panic: boom-spawn") {
		t.Fatalf("expected worker panic error from WaitWorkers, got: %v", waitErr)
	}
}

func TestSwarmWorkerPanicRecovery(t *testing.T) {
	src := `import system

to start
    xs = sequence 1, 2, 3, 4
    res = swarm over xs -> system:now
    say size res
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	defer ev.Close()
	ev.nowFunc = func() time.Time { panic("boom-swarm") }
	if modSys, ok := ev.modules["system"]; ok {
		modSys.nowFunc = ev.nowFunc
	}

	_, execErr := ev.ExecTopLevel(prog.Body)
	if execErr == nil || !strings.Contains(execErr.Error(), "swarm worker panic: boom-swarm") {
		t.Fatalf("expected swarm worker panic error, got: %v", execErr)
	}
}

func TestSpawnMaxActiveWorkersLimit(t *testing.T) {
	src := `
to wait_on ch
    loop
        v = take ch
        say v
    end
end

to start
    ch = inbox of number
    loop over range 1 256
        spawn wait_on ch
    end
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	defer ev.Close()
	if _, execErr := ev.ExecTopLevel(prog.Body); execErr != nil {
		t.Fatalf("ExecTopLevel failed: %v", execErr)
	}
	if got := ev.rt.ActiveWorkerCount(); got != maxActiveSpawnWorkers {
		t.Fatalf("expected %d active workers, got %d", maxActiveSpawnWorkers, got)
	}

	// 257th concurrent spawn must fail cleanly with RuntimeError.
	overflowProg, err := ParseProgram("to extra_w c\n  loop\n    v = take c\n    say v\n  end\nend\nto overflow_start\n  ch = inbox of number\n  spawn extra_w ch\nend\noverflow_start\n")
	if err != nil {
		t.Fatalf("ParseProgram overflow failed: %v", err)
	}
	if rErr := ev.RegisterDeclarations(overflowProg); rErr != nil {
		t.Fatalf("RegisterDeclarations overflow failed: %v", rErr)
	}
	if _, ovErr := ev.ExecTopLevel(overflowProg.Body); ovErr == nil || !strings.Contains(ovErr.Error(), "Too many concurrent 'spawn' workers") {
		t.Fatalf("expected spawn limit error on 257th worker, got: %v", ovErr)
	}

	// Abort/close all workers cleanly and verify a new spawn succeeds afterwards.
	ev.rt.abort()
	_ = ev.WaitWorkers()
	if got := ev.rt.ActiveWorkerCount(); got != 0 {
		t.Fatalf("expected 0 active workers after abort+wait, got %d", got)
	}

	oneSrc := "to one_w c\n  loop\n    v = take c\n    say v\n  end\nend\nto one_start\n  ch2 = inbox of number\n  spawn one_w ch2\n  close ch2\nend\none_start\n"
	oneProg, err := ParseProgram(oneSrc)
	if err != nil {
		t.Fatalf("ParseProgram one failed: %v", err)
	}
	ev2 := NewEvaluator(oneSrc, oneProg, &bytes.Buffer{})
	defer ev2.Close()
	if _, oneErr := ev2.ExecTopLevel(oneProg.Body); oneErr != nil {
		t.Fatalf("expected spawn to succeed after cleanup, got: %v", oneErr)
	}
	if waitErr := ev2.WaitWorkers(); waitErr != nil {
		t.Fatalf("WaitWorkers failed: %v", waitErr)
	}
}

func TestLoopOverInbox(t *testing.T) {
	t.Run("producer consumer with it and 1-based it.index", func(t *testing.T) {
		src := `
to producer ch
  put ch "a"
  put ch "b"
  put ch "c"
  close ch
end

to start
  ch = inbox of text
  spawn producer ch
  out = sequence of text
  loop over ch
    out = append out "{it.index}:{it}"
  end
  say join out ","
end
start
`
		got := evalWithOutput(t, src)
		if got != "1:a,2:b,3:c\n" {
			t.Fatalf("expected 1:a,2:b,3:c\\n, got %q", got)
		}
	})

	t.Run("early exit via stop", func(t *testing.T) {
		src := `
to producer ch
  loop over range 1 10
    put ch it
  end
  close ch
end

to start
  ch = inbox of number
  spawn producer ch
  total = 0
  loop over ch
    if it is 4 -> stop
    total = total + it
  end
  say total
end
start
`
		got := evalWithOutput(t, src)
		if got != "6\n" {
			t.Fatalf("expected 6\\n, got %q", got)
		}
	})

	t.Run("mixed union inbox with narrowing and bare literal take fallback", func(t *testing.T) {
		src := `
def Ping
  from = ""
end

def Ev = Ping | "tick" | "pause"

to start
  bus = inbox of Ev
  fallback_ev = take bus or "tick"
  if fallback_ev is "tick"
    say "fb:tick"
  end

  put bus (Ping with from = "desk")
  put bus "pause"
  put bus "tick"
  close bus

  seen = sequence of text
  loop over bus
    if it is Ping
      seen = append seen "ping:{it.from}"
    end
    if it is "pause"
      seen = append seen "pause"
    end
    if it is "tick"
      seen = append seen "tick"
    end
  end
  say join seen ","
end
start
`
		got := evalWithOutput(t, src)
		want := "fb:tick\nping:desk,pause,tick\n"
		if got != want {
			t.Fatalf("expected %q, got %q", want, got)
		}
	})

	t.Run("parallel producers under race detector", func(t *testing.T) {
		src := `
to worker ch offset
  loop over range 1 20
    put ch (offset + it)
  end
end

to start
  ch = inbox of number
  spawn worker ch 0
  spawn worker ch 100
  seen = 0
  total = 0
  loop over ch
    seen = seen + 1
    total = total + it
    if seen is 40 -> stop
  end
  say "{seen}:{total}"
end
start
`
		got := evalWithOutput(t, src)
		// Sum(1..20) = 210, Sum(101..120) = 2210 -> total = 2420
		if got != "40:2420\n" {
			t.Fatalf("expected 40:2420\\n, got %q", got)
		}
	})
}

func evalWithOutput(t *testing.T, src string) string {
	t.Helper()
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	if err := validateProgramTypesWithMode(prog, src, false); err != nil {
		t.Fatalf("validateProgramTypesWithMode failed: %v", err)
	}
	var buf bytes.Buffer
	ev := NewEvaluator(src, prog, &buf)
	defer ev.Close()
	if _, err := ev.ExecTopLevel(prog.Body); err != nil {
		t.Fatalf("ExecTopLevel failed: %v", err)
	}
	if err := ev.WaitWorkers(); err != nil {
		t.Fatalf("WaitWorkers failed: %v", err)
	}
	return buf.String()
}
