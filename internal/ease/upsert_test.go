package ease

import (
	"bytes"
	"strings"
	"testing"
)

func TestUpsertMapEvaluatorAndImmutability(t *testing.T) {
	src := `
def Score = number >= 0 and <= 100

test "upsert inserts new key, overwrites existing, preserves immutability"
  base = map of number by text with
    "a" -> 1
    "b" -> 2
  end
  m_new = upsert base "c" 3
  m_upd = upsert m_new "b" 20

  expect (size base) is 2
  expect (get base "b") is 2
  expect (contains base "c") is (1 is 2)

  expect (size m_new) is 3
  expect (get m_new "b") is 2
  expect (get m_new "c") is 3

  expect (size m_upd) is 3
  expect (get m_upd "a") is 1
  expect (get m_upd "b") is 20
  expect (get m_upd "c") is 3
end

test "upsert frequency counter pattern"
  words = sequence "go", "ease", "go", "wasm", "ease", "go"
  counts = map of number by text
  loop over words
    counts = upsert counts it ((get counts it or 0) + 1)
  end
  expect (size counts) is 3
  expect (get counts "go") is 3
  expect (get counts "ease") is 2
  expect (get counts "wasm") is 1
end

test "upsert constrained domain key and value"
  scores = map of Score by text
  scores = upsert scores "ada" 95
  scores = upsert scores "ada" 100
  expect (get scores "ada") is 100
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 15 {
		t.Fatalf("expected 15 passed / 0 failed, got passed=%d failed=%d", rep.Passed, rep.Failed)
	}
}

func TestUpsertPreservesStrictInsertAndUpdate(t *testing.T) {
	dupInsertSrc := `
step "s"
  m = map of number by text with
    "a" -> 1
  end
  m2 = insert m "a" 2
end
`
	var buf bytes.Buffer
	if _, err := EvalProgram(dupInsertSrc, &buf); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected strict insert duplicate error, got: %v", err)
	}

	missingUpdateSrc := `
step "s"
  m = map of number by text with
    "a" -> 1
  end
  m2 = update m "z" 2
end
`
	buf.Reset()
	if _, err := EvalProgram(missingUpdateSrc, &buf); err == nil || !strings.Contains(err.Error(), "missing key") {
		t.Fatalf("expected strict update missing-key error, got: %v", err)
	}
}

func TestUpsertTypecheckerRejectsNonMapsAndBadTypes(t *testing.T) {
	cases := []struct {
		name        string
		src         string
		wantSubstr  string
		wantHintSub string
	}{
		{
			name:        "sequence",
			src:         "step \"s\"\n  xs = sequence 1, 2, 3\n  ys = upsert xs 1 9\nend\n",
			wantSubstr:  "'upsert' requires a map",
			wantHintSub: "update",
		},
		{
			name:        "set",
			src:         "step \"s\"\n  xs = set 1, 2\n  ys = upsert xs 1 9\nend\n",
			wantSubstr:  "'upsert' requires a map",
			wantHintSub: "include",
		},
		{
			name:        "bag",
			src:         "step \"s\"\n  xs = bag 1, 2\n  ys = upsert xs 1 9\nend\n",
			wantSubstr:  "'upsert' requires a map",
			wantHintSub: "include",
		},
		{
			name:        "grid",
			src:         "step \"s\"\n  g = grid 2 2 of number\n  g2 = upsert g 1 9\nend\n",
			wantSubstr:  "'upsert' requires a map",
			wantHintSub: "update",
		},
		{
			name:        "number",
			src:         "step \"s\"\n  x = upsert 42 1 2\nend\n",
			wantSubstr:  "'upsert' requires a map",
			wantHintSub: "append",
		},
		{
			name:        "wrong_key_type",
			src:         "step \"s\"\n  m = map of number by text\n  m = upsert m 123 1\nend\n",
			wantSubstr:  "upsert key into",
			wantHintSub: "text",
		},
		{
			name:        "wrong_val_type",
			src:         "step \"s\"\n  m = map of number by text\n  m = upsert m \"a\" \"nope\"\nend\n",
			wantSubstr:  "upsert value into",
			wantHintSub: "number",
		},
		{
			name:        "domain_violation",
			src:         "def Score = number >= 0 and <= 100\nstep \"s\"\n  m = map of Score by text\n  m = upsert m \"a\" 150\nend\n",
			wantSubstr:  "TypeError",
			wantHintSub: "Score",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RunChecks(tc.src)
			if err == nil {
				t.Fatalf("expected TypeError for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantSubstr, err)
			}
			if tc.wantHintSub != "" && !strings.Contains(err.Error(), tc.wantHintSub) {
				t.Fatalf("expected hint containing %q, got: %v", tc.wantHintSub, err)
			}
		})
	}
}

func TestUpsertWasmParity(t *testing.T) {
	src := `
to start
  base = map of number by text with
    "a" -> 1
    "b" -> 2
  end
  b1 = upsert base "b" 20
  b2 = upsert base "c" 3
  b3 = upsert b2 "d" 4
  b4 = upsert b3 "a" 10

  # Deterministic order preserved after overwriting existing key.
  ks = ""
  loop over b4
    ks = "{ks}{it.key}={it.value},"
  end

  # Frequency counter pattern.
  words = sequence "x", "y", "x", "z", "y", "x"
  counts = map of number by text
  loop over words
    counts = upsert counts it ((get counts it or 0) + 1)
  end

  # Numeric key upsert + CoW branching.
  nm = map of number by number
  nm1 = upsert nm 10 100
  nm2 = upsert nm1 20 200
  nm3 = upsert nm1 10 999

  say "{size base}:{get base "b"}|{size b1}:{get b1 "b"}|{size b2}:{get b2 "c"}|{ks}|{get counts "x"}:{get counts "y"}:{get counts "z"}|{get nm1 10}:{get nm2 10}:{get nm2 20}:{get nm3 10}"
end
start
`
	var goBuf bytes.Buffer
	if _, err := EvalProgram(src, &goBuf); err != nil {
		t.Fatalf("interpreter failed: %v", err)
	}
	want := strings.TrimSpace(goBuf.String())

	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}

	wazeroOut, trapped, err := runWasmInProcess(wasmBytes)
	if err != nil || trapped {
		t.Fatalf("wazero failed: trapped=%v err=%v", trapped, err)
	}
	if got := strings.TrimSpace(wazeroOut); got != want {
		t.Fatalf("wazero parity mismatch:\n got: %q\nwant: %q", got, want)
	}
}
