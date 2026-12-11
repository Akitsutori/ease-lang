package ease

import (
	"strings"
	"testing"
)

// Milestone 4 / Phase A: the `values` built-in is gone; map values are extracted with `as bag` / `as set`.
func TestMapValuesViaAsBagAndAsSet(t *testing.T) {
	valid := `
test "map as bag and as set"
    scores = map of number by text with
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

func TestMapWithSyntaxAndNesting(t *testing.T) {
	posSrc := `
def Config
    name = ""
    headers = map of text by text
end

to route_empty kind returns map of number by text
    res = match kind
        "a" -> map of number by text
        else -> map of number by text
    end
    -> res
end

to count_entries m returns number
    -> size m
end

test "map with empty block, record with field, nested map, and empty contexts"
    empty_block = map of number by text with
    end
    expect size empty_block is 0

    cfg = Config with
        name = "api"
        headers = map of text by text with
            "User-Agent" -> "ease/1.0"
            "Accept" -> "application/json"
        end
    end
    expect get cfg.headers "User-Agent" is "ease/1.0"
    expect size cfg.headers is 2

    nested = map of map of number by text by text with
        "teamA" -> map of number by text with
            "Ada" -> 10
        end
    end
    expect get (get nested "teamA") "Ada" is 10

    expect size (route_empty "a") is 0
    expect count_entries (map of number by text) is 0
end
`
	rep, err := RunChecks(posSrc)
	if err != nil {
		t.Fatalf("RunChecks(posSrc) failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 6 {
		t.Fatalf("expected 6 passed / 0 failed, got %d passed / %d failed:\n%+v", rep.Passed, rep.Failed, rep.Results)
	}

	negCases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name:    "deprecated map without with rejected",
			src:     "to start\n    m = map of number by text\n        \"a\" -> 1\n    end\n    say m\nend\n",
			wantSub: "requires 'with' before entries",
		},
		{
			name:    "single-line map with rejected",
			src:     "to start\n    m = map of number by text with \"a\" -> 1\n    say m\nend\n",
			wantSub: "single-line populated map literals are not allowed",
		},
		{
			name:    "single-line map without with rejected",
			src:     "to start\n    m = map of number by text \"a\" -> 1\n    say m\nend\n",
			wantSub: "single-line populated map literals are not allowed",
		},
		{
			name:    "with on existing map variable rejected",
			src:     "to start\n    m = map of number by text\n    m2 = m with a = 1\n    say m2\nend\n",
			wantSub: "Cannot use 'with' on map",
		},
	}
	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, parseErr := ParseProgram(tc.src); parseErr == nil || !strings.Contains(parseErr.Error(), tc.wantSub) {
				t.Fatalf("expected %q in error for %s, got: %v", tc.wantSub, tc.name, parseErr)
			}
		})
	}
}
