package ease

import (
	"bytes"
	"strings"
	"testing"
)

func TestUpdateWithTextKeyOnForwardedUntypedMapParamTypechecks(t *testing.T) {
	src := `to adjust balances account delta returns map of number by text
  if contains balances account
    -> update balances account ((get balances account) + delta)
  end
  -> insert balances account delta
end

to apply_line balances line returns map of number by text
  parts = split line " "
  -> adjust balances (get parts 2 or "") 5
end

to start
  b = map of number by text
  b = insert b "a" 1
  say get (apply_line b "D a") "a"
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "6" {
		t.Errorf("output = %q, want 6", out.String())
	}
}

func TestUpdateWithTextPositionOnKnownSequenceStillRejected(t *testing.T) {
	src := "to start\n    xs = sequence 1, 2\n    ys = update xs \"a\" 3\n    say ys\nend\nstart\n"
	_, err := ParseProgram(src)
	if err == nil || !strings.Contains(err.Error(), "Sequence position in 'update' must be a number") {
		t.Fatalf("want sequence position TypeError, got: %v", err)
	}
}
