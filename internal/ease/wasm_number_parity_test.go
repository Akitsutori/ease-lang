package ease

import (
	"bytes"
	"strings"
	"testing"
)

func TestWasmNumberRepresentationParity(t *testing.T) {
	const matchProgramSrc = `
def Code = "AB" | "CD"

to start
    s = ask ""
    res = match s
        "{code as Code}#{n as number}" -> "dom:{code}|{n}"
        else -> "else"
    end
    say res
end
start
`
	wasmBytes := compileEaseToWasmBytes(t, matchProgramSrc)

	cases := []struct {
		name  string
		input string
	}{
		{"ci_regression_2_45", "AB#2.45"},
		{"negative_2_45", "CD#-2.45"},
		{"zero_point_one", "AB#0.1"},
		{"zero_point_two", "AB#0.2"},
		{"zero_point_three", "AB#0.3"},
		{"zero_point_fourteen", "AB#0.14"},
		{"zero_point_twentynine", "AB#0.29"},
		{"one_point_005", "AB#1.005"},
		{"one_point_fifteen", "AB#1.15"},
		{"two_point_three", "AB#2.3"},
		{"price_19_99", "AB#19.99"},
		{"small_0_00001", "AB#0.00001"},
		{"large_999999_99", "CD#999999.99"},
		{"negative_zero", "AB#-0.0"},
		{"integer_zero", "AB#0"},
		{"integer_42", "AB#42"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var goOut bytes.Buffer
			_, goErr := EvalProgramWithInput(matchProgramSrc, strings.NewReader(tc.input+"\n"), &goOut)
			if goErr != nil {
				t.Fatalf("go eval error for %q: %v", tc.input, goErr)
			}

			wasmOut, wasmTrap, err := runCompiledWasmWithAskInput(wasmBytes, tc.input)
			if err != nil {
				t.Fatalf("wasm runtime error for %q: %v", tc.input, err)
			}
			if wasmTrap != "" {
				t.Fatalf("wasm trap for %q: %q", tc.input, wasmTrap)
			}

			want := strings.TrimSpace(goOut.String())
			got := strings.TrimSpace(wasmOut)
			if got != want {
				t.Fatalf("output mismatch for %q:\ngo:   %q\nwasm: %q", tc.input, want, got)
			}
		})
	}
}
