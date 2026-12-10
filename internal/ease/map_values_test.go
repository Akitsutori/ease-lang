package ease

import (
	"strings"
	"testing"
)

// Milestone 4 / Phase A: the `values` built-in is gone; map values are extracted with `as bag` / `as set`.
func TestMapValuesViaAsBagAndAsSet(t *testing.T) {
	valid := `
test "map as bag and as set"
    scores = map of number by text
        "Ada" -> 10
        "Bob" -> 10
        "Cy" -> 30
    end

    values = scores as bag
    uniq = scores as set

    expect size values is 3
    expect count values 10 is 2
    expect size uniq is 2
    expect (contains uniq 30)
end
`
	prog, err := ParseProgram(valid)
	if err != nil {
		t.Fatalf("expected 'values' to be a free variable name and 'as bag'/'as set' on maps to typecheck, got: %v", err)
	}
	_ = prog

	rejected := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name:    "values builtin removed",
			src:     "m = map of number by text\nxs = values m\n",
			wantSub: "values",
		},
		{
			name:    "non-hashable map value cannot become a bag",
			src:     "def Holder\n    box = inbox of number\nend\nto start\n    m = map of Holder by text\n    b = m as bag\n    say size b\nend\n",
			wantSub: "non-hashable inbox field",
		},
		{
			name:    "non-hashable map value cannot become a set",
			src:     "def Holder\n    box = inbox of number\nend\nto start\n    m = map of Holder by text\n    s = m as set\n    say size s\nend\n",
			wantSub: "non-hashable inbox field",
		},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(tc.src)
			if err == nil {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected %q in error:\n%v", tc.wantSub, err)
			}
		})
	}
}
