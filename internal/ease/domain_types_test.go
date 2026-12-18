package ease

import (
	"io"
	"strings"
	"testing"
)

func wrapDomainCase(src string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var decls []string
	var body []string
	depth := 0
	inBody := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if !inBody {
			if t == "" || strings.HasPrefix(t, "#") {
				decls = append(decls, l)
				continue
			}
			if depth == 0 && (strings.HasPrefix(t, "import ") || (strings.HasPrefix(t, "def ") && strings.Contains(t, " = "))) {
				decls = append(decls, l)
				continue
			}
			if depth == 0 && (strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "to ") || strings.HasPrefix(t, "step ") || strings.HasPrefix(t, "test ")) {
				decls = append(decls, l)
				depth++
				continue
			}
			if depth > 0 {
				decls = append(decls, l)
				if strings.HasPrefix(t, "match ") || strings.Contains(t, " = match ") || strings.HasPrefix(t, "loop") || strings.HasPrefix(t, "for ") || strings.HasPrefix(t, "take ") || (strings.HasPrefix(t, "if ") && !strings.Contains(t, "->")) || strings.HasSuffix(t, " with") {
					depth++
				} else if t == "end" {
					depth--
				}
				continue
			}
			inBody = true
		}
		body = append(body, l)
	}
	if len(body) == 0 || strings.TrimSpace(strings.Join(body, "\n")) == "" {
		return src
	}
	var out strings.Builder
	out.WriteString(strings.Join(decls, "\n"))
	if len(decls) > 0 {
		out.WriteByte('\n')
	}
	out.WriteString("to start\n")
	for _, bl := range body {
		if strings.TrimSpace(bl) == "" {
			continue
		}
		out.WriteString("    ")
		out.WriteString(bl)
		out.WriteByte('\n')
	}
	out.WriteString("end\nstart\n")
	return out.String()
}

func runEaseTestSource(t *testing.T, src string) {
	t.Helper()
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed > 0 {
		for _, r := range rep.Results {
			if !r.Passed {
				t.Fatalf("test %q failed: %s", r.TestTitle, r.Message)
			}
		}
	}
}

func TestConstrainedNumberTypes(t *testing.T) {
	src := `
def Cents = number >= 0
def Port = number >= 1 and <= 65535
def TaxRate = number >= 0 and <= 1

def Money
	cents    = Cents
	currency = "EUR" | "USD"
end

to parse_port raw returns Port
	-> raw as Port or 8080
end

to add_cents a b returns Cents
	-> (a + b) as Cents or 0
end

test "Constrained number domain types"
	m = Money with cents = 250, currency = "EUR"
	expect m.cents is 250
	expect m.currency is "EUR"
	expect m.cents is Cents
	expect (-5) is not Cents
	expect 0 is Cents
	expect 65535 is Port
	expect 65536 is not Port
	expect 0.19 is TaxRate

	expect parse_port "443" is 443
	expect parse_port "0" is 8080
	expect parse_port "99999" is 8080
	expect parse_port "abc" is 8080

	expect not (-1 is Cents)
	expect ("-1" as Cents or 0) is 0
	expect add_cents 100 50 is 150

	xs = sequence of Cents
	xs = append xs 10
	xs = append xs 20
	expect sum xs is 30
	expect avg xs is 15

	raw_ok = '{"cents": 500, "currency": "USD"}' as json
	parsed_ok = raw_ok as Money
	expect parsed_ok.cents is 500
end
`
	runEaseTestSource(t, src)
	if _, err := EvalProgram("def Cents = number >= 0\nsay (\"-1\" as Cents)\n", &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for \"-1\" as Cents, got %v", err)
	}
	if _, err := EvalProgram("def Cents = number >= 0\ndef Money\n  cents = Cents\n  currency = \"EUR\" | \"USD\"\nend\nto start\n  raw_bad = '{\"cents\": -5, \"currency\": \"USD\"}' as json\n  m = raw_bad as Money\n  say m.cents\nend\nstart\n", &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for negative cents JSON cast, got %v", err)
	}
}

func TestConstrainedNumberStaticErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "out_of_bounds_with_literal",
			src:  "def Cents = number >= 0\ndef Money\n  cents = Cents\nend\nm = Money with cents = -5\n",
			want: "Invalid value -5",
		},
		{
			name: "out_of_bounds_fallback",
			src:  "def Port = number >= 1 and <= 65535\np = \"abc\" as Port or 0\n",
			want: "Fallback 0 is not a valid value",
		},
		{
			name: "impossible_range",
			src:  "def Bad = number > 10 and < 5\n",
			want: "Impossible number range",
		},
		{
			name: "redundant_number_union",
			src:  "def Cents = number >= 0\ndef U = Cents | number\n",
			want: "already covered by 'number'",
		},
		{
			name: "redundant_literal_in_range_union",
			src:  "def Cents = number >= 0\ndef U = Cents | 5\n",
			want: "already covered by",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvalProgram(wrapDomainCase(tc.src), io.Discard)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestTextPatternDomainTypes(t *testing.T) {
	src := `
def CardLast4  = "{Digit: 4}"
def PostalCode = "{Country}-{Digit: 5}"
def IsoDate    = "{Digit: 4}-{Digit: 2}-{Digit: 2}"
def MaskedCard = "****-{CardLast4}"
def Digit      = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def Decade     = "0" | "1" | "2" | "3"
def FullYear   = "20{Decade: 1}{Digit: 1}"
def Country    = "DE" | "AT" | "CH"
def PartyId    = CardLast4 | "guest"

def Card
	last4  = CardLast4
	holder = text
end

to extract_card line returns PartyId
	res = match line
		"card:{c as CardLast4}" -> c
		"guest" -> "guest"
		else -> "guest"
	end
	-> res
end

to extract_year line returns text
	res = match line
		"[{y as FullYear}] {...}" -> y
		else -> ""
	end
	-> res
end

test "Text pattern domain types"
	c = Card with last4 = "0042", holder = ""
	expect c.last4 is "0042"
	expect c.last4 is CardLast4
	expect "0O42" is not CardLast4
	expect "-123" is not CardLast4
	expect "1.23" is not CardLast4
	expect "DE-38100" is PostalCode
	expect "FR-38100" is not PostalCode
	expect "2026-12-04" is IsoDate
	expect "****-0042" is MaskedCard
	expect "{c.last4}" is "0042"

	expect extract_card "card:0042" is "0042"
	expect extract_card "card:0O42" is "guest"
	expect extract_card "card:-123" is "guest"

	expect "2019" is FullYear
	expect "2026" is FullYear
	expect "1999" is not FullYear
	expect "8080" is not FullYear
	expect extract_year "[2019] Deployed v1" is "2019"
	expect extract_year "[8080] Listening" is ""

	expect ("0O42" as CardLast4 or "0000") is "0000"

	s = set of CardLast4
	s = include s "0042"
	expect contains s "0042"

	raw_m = '{"0042": 100}' as json
	m = raw_m as map of number by CardLast4
	expect get m "0042" is 100
end
`
	runEaseTestSource(t, src)
}

func TestTextPatternStaticErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "invalid_literal_in_with",
			src:  "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\ndef Card\n  last4 = CardLast4\nend\nc = Card with last4 = \"0O42\"\n",
			want: "Invalid value \"0O42\"",
		},
		{
			name: "invalid_fallback_for_pattern",
			src:  "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\nx = \"bad\" as CardLast4 or \"nope\"\n",
			want: "Fallback \"nope\" is not a valid value",
		},
		{
			name: "cyclic_text_pattern",
			src:  "def A = \"{B: 1}\"\ndef B = \"{A: 1}\"\n",
			want: "Cyclic reference",
		},
		{
			name: "indistinguishable_range_records_in_union",
			src:  "def Pos = number >= 0\ndef Ten = number >= 10\ndef A\n  v = Pos\nend\ndef B\n  v = Ten\nend\ndef U = A | B\n",
			want: "indistinguishable",
		},
		{
			name: "inline_domain_in_record_field_rejected",
			src:  "def Ticket\n  id = number >= 1\nend\n",
			want: "Inline domain constraint in record field",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvalProgram(wrapDomainCase(tc.src), io.Discard)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestRequiredFieldsInDefRecords(t *testing.T) {
	src := `
def Cents = number >= 0

def Money
	cents    = Cents
	currency = "EUR" | "USD"
end

def Invoice
	id    = number
	total = Money
end

test "Required fields and cloning"
	m1 = Money with cents = 100, currency = "EUR"
	m2 = m1 with currency = "USD"
	expect m2.cents is 100
	expect m2.currency is "USD"

	inv = Invoice with id = 1, total = m1
	expect inv.id is 1
	expect inv.total.cents is 100

	empty_seq = sequence of Money
	expect size empty_seq is 0

	rows = sequence of Money with
		cents = 10, currency = "EUR"
		cents = 20, currency = "USD"
	end
	expect size rows is 2
end
`
	runEaseTestSource(t, src)

	errCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "bare_required_record",
			src:  "def Money\n  cents = number\nend\nm = Money\n",
			want: "cannot be used without 'with'",
		},
		{
			name: "missing_required_field_in_with",
			src:  "def Money\n  cents = number\n  currency = \"EUR\" | \"USD\"\nend\nm = Money with currency = \"USD\"\n",
			want: "missing required field(s): cents",
		},
		{
			name: "missing_required_field_in_typed_sequence",
			src:  "def Money\n  cents = number\n  currency = \"EUR\" | \"USD\"\nend\nxs = sequence of Money with\n  currency = \"USD\"\nend\n",
			want: "missing required field(s): cents",
		},
		{
			name: "bare_required_record_in_grid_fill",
			src:  "def Money\n  cents = number\nend\ng = grid 2 2 of Money\n",
			want: "requires 'with <val>'",
		},
		{
			name: "wrong_type_for_bare_text_field",
			src:  "def Card\n  holder = text\nend\nc = Card with holder = 123\n",
			want: "expected text, got number",
		},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvalProgram(wrapDomainCase(tc.src), io.Discard)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestWasmDomainTypeTraps(t *testing.T) {
	trapCases := []struct {
		name string
		src  string
	}{
		{
			name: "dynamic_bounds_violation_in_with",
			src:  "def Cents = number >= 0\ndef Money\n  cents = Cents\nend\nxs = sequence (-5)\nm = Money with cents = (first xs as Cents)\nsay m.cents\n",
		},
		{
			name: "dynamic_pattern_violation_in_with",
			src:  "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\ndef Card\n  last4 = CardLast4\nend\ns = \"0O\" + \"42\"\nc = Card with last4 = (s as CardLast4)\nsay c.last4\n",
		},
		{
			name: "dynamic_cast_out_of_range",
			src:  "def Port = number >= 1 and <= 65535\nto parse_it s returns Port\n  -> s as Port\nend\np = parse_it \"0\"\nsay p\n",
		},
		{
			name: "dynamic_cast_invalid_pattern",
			src:  "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\nto parse_it s returns CardLast4\n  -> s as CardLast4\nend\nc = parse_it \"0O42\"\nsay c\n",
		},
		{
			name: "dynamic_with_subrange_violation",
			src:  "def Cents = number >= 0\ndef Money\n  cents = Cents\nend\na = 10\nm = Money with cents = a - 100\nsay m.cents\n",
		},
		{
			name: "dynamic_return_domain_violation",
			src:  "def Cents = number >= 0\nto make_cents x returns Cents\n  -> x - 10\nend\nc = make_cents 5\nsay c\n",
		},
		{
			name: "dynamic_return_seq_domain_violation",
			src:  "def Cents = number >= 0\nto make_cents_list x returns sequence of Cents\n  xs = sequence (x - 10)\n  -> xs\nend\nres = make_cents_list 5\nsay size res\n",
		},
		{
			name: "dynamic_return_mixed_union_violation",
			src:  "def Cents = number >= 0\ndef Pay = Cents | \"free\"\nto make_pay x returns Pay\n  -> x - 10\nend\np = make_pay 5\nsay p\n",
		},
		{
			name: "inf_bounds_violation",
			src:  "def Cents = number >= 0\nbig = 1000000000000000\nbig = big * big\nbig = big * big\nbig = big * big\nbig = big * big\nbig = big * big\nc = big as Cents\nsay c\n",
		},
	}
	for _, tc := range trapCases {
		t.Run(tc.name, func(t *testing.T) {
			wasmBytes, err := CompileProgramToWasm(wrapDomainCase(tc.src), "")
			if err != nil {
				t.Fatalf("CompileProgramToWasm failed: %v", err)
			}
			_, rawOut, err := tryRunWasmInNode(t, wasmBytes, "[]", 100)
			if err == nil {
				t.Fatalf("expected WASM runtime trap/panic, but succeeded (output=%q)", rawOut)
			}
		})
	}
}

func TestDynamicDomainExpressions(t *testing.T) {
	src := `def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def BoxId = "BX-{Digit: 4}"
def Cents = number >= 0
def Freq  = number >= 1

def Money
    cents = Cents
end

def BoxFreq
    box  = BoxId
    freq = Freq
end

to make_cents x returns Cents
    -> x - 10
end

to bad_subrange x returns Money
    -> Money with cents = x - 100
end

to bad_box code returns BoxFreq
    -> BoxFreq with box = "BX-{code}", freq = 1
end

test "dynamic subrange and pattern expressions"
    b = bag of BoxId
    b = include b "BX-0001"
    b = include b "BX-0001"
    sorted_boxes = sort b by it
    items = loop over sorted_boxes -> BoxFreq with box = it, freq = count b it
    expect (first items).freq is 2

    a = 15
    c = 25
    m = Money with cents = a + c
    expect m.cents is 40
    expect (make_cents 25) is 15

    code = "0042"
    bf = BoxFreq with box = "BX-{code}", freq = 1
    expect bf.box is "BX-0042"
end
`
	runEaseTestSource(t, src)
	prefix := "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef BoxId = \"BX-{Digit: 4}\"\ndef Cents = number >= 0\ndef Freq = number >= 1\ndef Money\n  cents = Cents\nend\ndef BoxFreq\n  box = BoxId\n  freq = Freq\nend\nto make_cents x returns Cents\n  -> x - 10\nend\nto bad_subrange x returns Money\n  -> Money with cents = x - 100\nend\nto bad_box code returns BoxFreq\n  -> BoxFreq with box = \"BX-{code}\", freq = 1\nend\n"
	for _, tc := range []struct {
		call string
		want string
	}{
		{`bad_subrange 10`, "Invalid value"},
		{`make_cents 5`, "declares return type 'Cents'"},
		{`bad_box "ABCD"`, "Invalid value"},
	} {
		if _, err := EvalProgram(prefix+"say ("+tc.call+")\n", &strings.Builder{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q error for %s, got %v", tc.want, tc.call, err)
		}
	}
}

func TestMatchSieveForDomainTypes(t *testing.T) {
	src := `def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def BoxId = "BOX-{Digit: 4}"

def BoxMatch = BoxId | "INVALID"

to parse_valid_boxes lines returns sequence of BoxId
    parsed = match lines
        "{id as BoxId}" -> id as BoxMatch
        else -> "INVALID" as BoxMatch
    end
    -> (filter parsed where it is BoxId) as BoxId
end

test "match sieve for domain types"
    raw = sequence "BOX-0001", "BAD", "BOX-123", "BOX-9999"
    valid = parse_valid_boxes raw
    expect valid is sequence "BOX-0001", "BOX-9999"
    expect size valid is 2
end
`
	runEaseTestSource(t, src)
}

func TestCallSiteDomainLiteralSpecialization(t *testing.T) {
	posSrc := `
def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def BoxId = "BX-{Digit: 4}"
def Cents = number >= 0

to lookup_fee fees box_id fallback_cents returns Cents
    -> get fees box_id or fallback_cents
end

test "call-site domain literal specialization"
    fees = map of Cents by BoxId with
        "BX-0042" -> 500
    end
    expect lookup_fee fees "BX-0042" 100 is 500
    expect lookup_fee fees "BX-9999" 100 is 100
end
`
	runEaseTestSource(t, posSrc)

	negSrc := `
def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def BoxId = "BX-{Digit: 4}"
def Cents = number >= 0

to lookup_fee fees box_id fallback_cents returns Cents
    -> get fees box_id or fallback_cents
end

to start
    fees = map of Cents by BoxId with
        "BX-0042" -> 500
    end
    say lookup_fee fees "BX-0042" 100
    say lookup_fee fees "BAD" 100
end
start
`
	_, err := EvalProgram(negSrc, io.Discard)
	if err == nil {
		t.Fatalf("expected static TypeError for invalid BoxId literal after valid call, got nil")
	}
	if !strings.Contains(err.Error(), "TypeError") || !strings.Contains(err.Error(), "BoxId") {
		t.Fatalf("expected TypeError mentioning BoxId, got: %v", err)
	}
}

func TestStaticKnownVariantsAndReturnSeqErrors(t *testing.T) {
	staticErrCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "local_negative_var_in_with",
			src:  "def Cents = number >= 0\ndef Money\n  cents = Cents\nend\nbad = -50\nm = Money with cents = bad\nsay m.cents\n",
			want: "TypeError",
		},
		{
			name: "call_site_invalid_pattern_literal",
			src:  "def Digit = \"0\" | \"1\" | \"2\" | \"3\" | \"4\" | \"5\" | \"6\" | \"7\" | \"8\" | \"9\"\ndef CardLast4 = \"{Digit: 4}\"\ndef Card\n  last4 = CardLast4\nend\nto make_card code returns Card\n  -> Card with last4 = code\nend\nc = make_card \"0O42\"\nsay c.last4\n",
			want: "TypeError",
		},
	}
	for _, tc := range staticErrCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvalProgram(wrapDomainCase(tc.src), io.Discard)
			if err == nil {
				t.Fatalf("expected static %s, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s, got: %v", tc.want, err)
			}
		})
	}

	runtimeSeqSrc := `
def Cents = number >= 0
to make_cents_list x returns sequence of Cents
    xs = sequence (x - 10)
    -> xs
end
say make_cents_list 5
`
	if _, err := EvalProgram(runtimeSeqSrc, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for runtime return sequence of Cents, got %v", err)
	}
}

func TestSortMapByParityAndErrors(t *testing.T) {
	src := `
def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def ItemId = "ID-{Digit: 2}"
def Prio = "urgent" | "routine" | "low"
def Cents = number >= 0
def MixKey = Cents | "free"

def Coord
    x = 0
    y = 0
end

to top_key m returns text
    ranked = sort m by -it.value
    -> (first ranked).key
end

to start
    freq = map of number by ItemId with
        "ID-02" -> 5
        "ID-01" -> 5
        "ID-03" -> 9
    end

    ranked = sort freq by -it.value
    say "{(get ranked 1).key}:{(get ranked 1).value}"
    say "{(get ranked 2).key}:{(get ranked 3).key}"
    say top_key freq
    loop over (slice ranked 1 2)
        say "{it.index}:{it.key}={it.value}"
    end
    ties = filter ranked where it.value is 5
    say size ties

    cm = map of number by Coord with
        (Coord with x = 2, y = 1) -> 10
        (Coord with x = 1, y = 5) -> 10
    end
    cm_ranked = sort cm by -it.value
    say (first cm_ranked).key.x

    pm = map of number by Prio with
        "low" -> 10
        "urgent" -> 10
        "routine" -> 10
    end
    pm_ranked = sort pm by -it.value
    say "{(first pm_ranked).key}:{(last pm_ranked).key}"
    pm_by_key = sort pm by it.key
    say (first pm_by_key).key

    mm = map of number by MixKey with
        "free" -> 10
        5 -> 10
    end
    mm_ranked = sort mm by -it.value
    if (first mm_ranked).key is "free"
        say "free"
    else
        say "num"
    end
end
start
`
	var goOut strings.Builder
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	wasmOut, trapped, err := runWasmInProcess(wasmBytes)
	if err != nil || trapped {
		t.Fatalf("runWasmInProcess failed: trapped=%v err=%v out=%q", trapped, err, wasmOut)
	}
	if strings.ReplaceAll(goOut.String(), "\r\n", "\n") != strings.ReplaceAll(wasmOut, "\r\n", "\n") {
		t.Fatalf("Go vs WASM mismatch:\nGo:\n%s\nWASM:\n%s", goOut.String(), wasmOut)
	}

	errCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "bare_sort_map_without_by",
			src:  "m = map of number by text with\n    \"a\" -> 1\nend\nxs = sort m\nsay size xs\n",
			want: "Sorting a map requires a 'by' clause",
		},
		{
			name: "map_as_sequence",
			src:  "m = map of number by text with\n    \"a\" -> 1\nend\nxs = m as sequence\nsay size xs\n",
			want: "Maps are unordered and cannot be cast with 'as sequence'. Use 'sort <map> by it.value'",
		},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(wrapDomainCase(tc.src))
			if err == nil {
				t.Fatalf("expected TypeError containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got: %v", tc.want, err)
			}
		})
	}
}

func TestBatchSequenceCastParityAndErrors(t *testing.T) {
	src := `def Cents = number >= 0
def Mix = Cents | "free"

to parse_nums xs returns sequence of number
    -> xs as number
end

to start
    a = (sequence "57", "43") as number
    b = (sequence "57", "bad") as number or 0
    c = (sequence "57", "-5") as Cents or 0
    d = (sequence 1, 2) as text
    m = (sequence "57", "free", "-5", "bad") as Mix or "free"
    m_strict_ws = (sequence "57", " 42 ", "+42", "free") as Mix or "free"
    m_strict = (sequence "57", "free") as Mix
    p1 = parse_nums (sequence "1", "2")

    say "{get a 1}|{get a 2}|{get b 2}|{get c 2}|{get d 1}|{get d 2}|{size m}|{size m_strict}|{sum p1}"
    if (get m 1) is Cents
        say "cents"
    else
        say "free"
    end
    if (get m 2) is "free"
        say "free2"
    else
        say "num2"
    end
    if (get m 3) is "free"
        say "free3"
    else
        say "num3"
    end
    if (get m_strict_ws 2) is "free"
        say "ws_rejected"
    else
        say "ws_accepted"
    end
    if (get m_strict_ws 3) is "free"
        say "plus_rejected"
    else
        say "plus_accepted"
    end
end

start

test "batch sequence cast parity"
    expect ((sequence "57", "43") as number) is sequence 57, 43
    expect ((sequence "57", "bad") as number or 0) is sequence 57, 0
    expect ((sequence "57", "-5") as Cents or 0) is sequence 57, 0
    expect ((sequence 1, 2) as text) is sequence "1", "2"
end
`
	var goOut strings.Builder
	if _, err := EvalProgram(src, &goOut); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}
	wasmOut, trapped, err := runWasmInProcess(wasmBytes)
	if err != nil || trapped {
		t.Fatalf("runWasmInProcess failed: trapped=%v err=%v out=%q", trapped, err, wasmOut)
	}
	if strings.ReplaceAll(goOut.String(), "\r\n", "\n") != strings.ReplaceAll(wasmOut, "\r\n", "\n") {
		t.Fatalf("Go vs WASM mismatch:\nGo:\n%s\nWASM:\n%s", goOut.String(), wasmOut)
	}
	rep, err := RunChecksFromFile(src, "")
	if err != nil || rep.Failed > 0 || rep.Passed == 0 {
		t.Fatalf("RunChecksFromFile failed: rep=%+v err=%v", rep, err)
	}

	polySrc := `to parse_nums xs returns sequence of number
    -> xs as number
end
to start
    p1 = parse_nums (sequence "1", "2")
    p2 = parse_nums (sequence 1, 2)
    say "{sum p1}|{sum p2}"
end
start
`
	var polyOut strings.Builder
	if _, err := EvalProgram(polySrc, &polyOut); err != nil {
		t.Fatalf("EvalProgram polySrc failed: %v", err)
	}
	if strings.TrimSpace(polyOut.String()) != "3|3" {
		t.Fatalf("polySrc unexpected output: %q", polyOut.String())
	}

	errCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "invalid_fallback_for_domain_sequence",
			src:  "def Cents = number >= 0\nlines = sequence \"57\", \"-5\"\nxs = lines as Cents or -1\nsay size xs\n",
			want: "TypeError",
		},
		{
			name: "call_site_record_sequence_to_number",
			src:  "def Coord\n    x = 0\n    y = 0\nend\nto parse_nums xs returns sequence of number\n    -> xs as number\nend\nres = parse_nums (sequence (Coord with x = 1, y = 2))\nsay size res\n",
			want: "TypeError",
		},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(wrapDomainCase(tc.src))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got: %v", tc.want, err)
			}
		})
	}
}
