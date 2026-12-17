package ease

import (
	"bytes"
	"strings"
	"testing"
)

func TestRandomRollBoundsAndErrors(t *testing.T) {
	src := `import random

test "random:roll covers inclusive integer bounds including negatives and equality"
    expect random:roll 5 5 is 5
    expect random:roll -3 -3 is -3

    pos_rolls = loop over range 1 50 -> random:roll 1 6
    expect none pos_rolls where it < 1 or it > 6 or (floor it) is not it

    neg_rolls = loop over range 1 30 -> random:roll -5 2
    expect none neg_rolls where it < -5 or it > 2 or (floor it) is not it
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed == 0 {
		t.Fatalf("unexpected report: passed=%d failed=%d", report.Passed, report.Failed)
	}

	var out bytes.Buffer
	if _, err := EvalProgram("import random\nsay random:roll 10 2\n", &out); err == nil || !strings.Contains(err.Error(), "low <= high") {
		t.Fatalf("expected low <= high RuntimeError, got %v", err)
	}
	if _, err := EvalProgram("import random\nsay random:roll 1.5 5\n", &out); err == nil || !strings.Contains(err.Error(), "integer bounds") {
		t.Fatalf("expected integer bounds RuntimeError, got %v", err)
	}
	if _, err := EvalProgram("import random\nsay random:roll 1 4.2\n", &out); err == nil || !strings.Contains(err.Error(), "integer bounds") {
		t.Fatalf("expected integer bounds RuntimeError for high=4.2, got %v", err)
	}
	if _, err := EvalProgram("import random\nsay random:roll \"a\" 5\n", &out); err == nil || !strings.Contains(err.Error(), "low got text") {
		t.Fatalf("expected RuntimeError (low got text) for non-number roll arg, got %v", err)
	}
}

func TestRandomPickAndShuffleImmutabilityAndErrors(t *testing.T) {
	src := `import random

test "random:pick and immutable random:shuffle"
    items = sequence "alpha", "beta", "gamma", "delta"
    picked = random:pick items
    expect picked is text

    original_snapshot = items as json
    shuffled = random:shuffle items

    expect (items as json) is original_snapshot
    expect size shuffled is 4
    expect ((sort shuffled) as json) is ((sort items) as json)

    empty = sequence of number
    expect size (random:shuffle empty) is 0
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed == 0 {
		t.Fatalf("unexpected report: passed=%d failed=%d", report.Passed, report.Failed)
	}

	var out bytes.Buffer
	if _, err := EvalProgram("import random\nto start\n  empty = sequence of number\n  say random:pick empty\nend\nstart\n", &out); err == nil || !strings.Contains(err.Error(), "RuntimeError") {
		t.Fatalf("expected RuntimeError for random:pick empty, got %v", err)
	}
	if _, err := EvalProgram("import random\nsay random:pick 42\n", &out); err == nil || !strings.Contains(err.Error(), "RuntimeError") {
		t.Fatalf("expected RuntimeError for random:pick 42, got %v", err)
	}
	if _, err := EvalProgram("import random\nsay random:shuffle \"abc\"\n", &out); err == nil || !strings.Contains(err.Error(), "RuntimeError") {
		t.Fatalf("expected RuntimeError for random:shuffle \"abc\", got %v", err)
	}
}

func TestRandomStaticTypeInferenceAndAlias(t *testing.T) {
	goodSrc := `import random as r

def card
    suit  = "hearts" | "spades"
    value = 0
end

to start
    deck = sequence of card with
        suit = "hearts", value = 10
        suit = "spades", value = 11
    end

    chosen = r:pick deck
    say chosen.suit

    mixed = r:shuffle deck
    say (first mixed).value

    nums = r:shuffle (sequence 1, 2, 3)
    rolled = r:roll 1 10
    say "{sum nums}|{rolled + chosen.value}"
end

start
`
	var out bytes.Buffer
	if _, err := EvalProgram(goodSrc, &out); err != nil {
		t.Fatalf("expected valid aliased random usage to pass, got: %v", err)
	}

	errCases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name: "pick infers record type and catches missing field statically",
			src: `import random
def card
    value = 0
end
to start
    deck = sequence (card with value = 1)
    c = random:pick deck
    say c.missing
end
start
`,
			wantSub: `card has no field "missing"`,
		},
		{
			name: "shuffle preserves list element record type and catches missing field",
			src: `import random as r
def card
    value = 0
end
to start
    deck = sequence (card with value = 1)
    mixed = r:shuffle deck
    say (first mixed).missing
end
start
`,
			wantSub: `card has no field "missing"`,
		},
		{
			name: "shuffle preserves non-numeric element type for sum check",
			src: `import random
def card
    value = 0
end
to start
    deck = sequence (card with value = 1)
    mixed = random:shuffle deck
    say sum mixed
end
start
`,
			wantSub: "sum requires a list of numbers",
		},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(tc.src)
			if err == nil {
				t.Fatalf("expected static TypeError containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantSub, err)
			}
		})
	}
}
