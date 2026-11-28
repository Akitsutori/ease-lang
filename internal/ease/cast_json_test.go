package ease

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExplicitAsCast(t *testing.T) {
	src := `
user_age = ask "Age?" as number
say "next={user_age + 1}"
say 42 as text + "!"
`
	var out1 bytes.Buffer
	if _, err := EvalProgramWithInput(src, strings.NewReader("25\n"), &out1); err != nil {
		t.Fatalf("numeric input failed: %v", err)
	}
	if out1.String() != "Age? next=26\n42!\n" {
		t.Fatalf("unexpected numeric output: %q", out1.String())
	}

	var out2 bytes.Buffer
	_, err := EvalProgramWithInput(src, strings.NewReader("abc\n"), &out2)
	if err == nil {
		t.Fatalf("expected error on non-numeric input with strict 'as number', got output: %q", out2.String())
	}
	if !strings.Contains(err.Error(), `Cannot convert text "abc" to number`) {
		t.Fatalf("unexpected error message for 'as number': %v", err)
	}
}

func TestStdNetworkImportAndHTTPCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/age/ok":
			_, _ = w.Write([]byte("25"))
		case r.Method == http.MethodGet && r.URL.Path == "/age/negative":
			_, _ = w.Write([]byte("-5"))
		case r.Method == http.MethodGet && r.URL.Path == "/age/bad":
			_, _ = w.Write([]byte("abc"))
		case r.Method == http.MethodGet && r.URL.Path == "/fail":
			http.Error(w, "server error", http.StatusInternalServerError)
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte("echo:" + string(body)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := fmt.Sprintf(`
import network

to parse_age raw
    -> raw as number
end

to validate_age age
    check age is not number -> "Ungültiges Zahlenformat"
    check age < 0           -> "Alter kann nicht negativ sein"
    check age > 130         -> "Alter ist unrealistisch"
    -> age
end

test "std/network real HTTP GET/POST & Form/Inhalt"
    api = network.network with
        url     = %q
        timeout = 2
        token   = "secret-123"
    end

    # GET via network:fetch
    raw_ok  = network:fetch api "/age/ok"
    raw_neg = network:fetch api "/age/negative"
    raw_bad = network:fetch api "/age/bad"
    raw_err = network:fetch api "/fail"

    raw_ok is "25"
    raw_err is ""

    # Typ-Konformität (as) vs. Inhaltsvalidität (to + check)
    parse_age raw_ok is 25
    parse_age raw_neg is -5
    parse_age raw_bad is error
    validate_age parse_age raw_ok is 25
    validate_age parse_age raw_neg is "Alter kann nicht negativ sein"

    # POST via network:send
    posted = network:send api "/submit" 42
    posted is "echo:42"
end
`, srv.URL)

	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 8 || report.Failed != 0 {
		t.Fatalf("expected 8 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestRecordJSONCastAndValidation(t *testing.T) {
	src := `
def api_user
    id   = 0
    name = "Gast"
    role = "member" | "admin"
end

test "Record <-> JSON via 'as json' and strict 'as'"
    # Valid JSON with single-quoted raw string, unknown field tolerated, all def fields present
    raw_map = '{"id": 7, "name": "Aria", "role": "admin", "extra": true}' as json
    raw_map is not text
    type raw_map is "map"
    raw_map.id is 7

    u = raw_map as api_user
    u is api_user
    u.id is 7
    u.name is "Aria"
    u.role is "admin"

    # Explicit JSON encoding & roundtrip
    encoded = u as json
    decoded_map = encoded as json
    decoded = decoded_map as api_user
    decoded is api_user
    decoded.id is 7
    decoded.name is "Aria"
    decoded.role is "admin"

    # Defaults remain exclusively for 'with' construction
    with_defaults = api_user with id = 9
    with_defaults.name is "Gast"
    with_defaults.role is "member"

    # Raw text directly passed to 'as <def>' is rejected immediately
    '{"id": 7, "name": "Aria", "role": "admin"}' as api_user is error
    "" as api_user is error

    # Missing required fields in 'as <def>' (no silent default filling!)
    missing_name_map = '{"id": 7, "role": "admin"}' as json
    missing_name_map as api_user is error

    # Invalid JSON / non-map decoded values / wrong types / invalid union -> immediate error
    "" as json is error
    '{broken' as json is error
    42 as json is error
    null_val = 'null' as json
    null_val as api_user is error
    arr_val = '[1, 2]' as json
    arr_val as api_user is error
    bad_num_map = '{"id": "not-a-num", "name": "Aria", "role": "admin"}' as json
    bad_num_map as api_user is error
    bad_role_map = '{"id": 7, "name": "Aria", "role": "superuser"}' as json
    bad_role_map as api_user is error
    42 as api_user is error

    # Symmetry: no JSON magic in 'as text'
    u as text is error
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 25 || report.Failed != 0 {
		t.Fatalf("expected 25 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestAsCastBindsToWholeDoCall(t *testing.T) {
	src := `
def my_record
    first  = ""
    second = ""
end

to make_pair a b
    -> ("\{\"first\": \"{a}\", \"second\": \"{b}\"\}") as json
end

x = make_pair "a" "b" as my_record
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	assign, ok := prog.Body[0].(*AssignStmt)
	if !ok {
		t.Fatalf("expected AssignStmt, got %T", prog.Body[0])
	}
	cast, ok := assign.Value.(*CastExpr)
	if !ok {
		t.Fatalf("expected outer CastExpr wrapping do-call, got %T", assign.Value)
	}
	call, ok := cast.Target.(*CallExpr)
	if !ok || call.Callee != "make_pair" || len(call.Args) != 2 {
		t.Fatalf("expected CastExpr.Target to be CallExpr(make_pair, 2 args), got %#v", cast.Target)
	}

	evalSrc := src + `
test "as binds to whole do-call"
    x is my_record
    x.first is "a"
    x.second is "b"
end
`
	report, err := RunChecks(evalSrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 3 || report.Failed != 0 {
		t.Fatalf("expected 3 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestStrictAsRuntimeErrors(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantStage string
		wantSub   string
	}{
		{
			name:      "invalid number text",
			src:       `x = "not-a-num" as number`,
			wantStage: "RuntimeError",
			wantSub:   `Cannot convert text "not-a-num" to number`,
		},
		{
			name:      "disallowed union value",
			src:       "def ticket = \"open\" | \"closed\"\nx = \"pending\" as ticket\n",
			wantStage: "TypeError",
			wantSub:   `Value pending is not valid for union "ticket"`,
		},
		{
			name:      "raw text rejected for record def",
			src:       "def user\n    id = 0\nend\nx = '{\"id\": 1}' as user\n",
			wantStage: "TypeError",
			wantSub:   `Cannot validate text as user: expected structured map or user record`,
		},
		{
			name:      "json array rejected for record def",
			src:       "def user\n    id = 0\nend\narr = '[1, 2]' as json\nx = arr as user\n",
			wantStage: "TypeError",
			wantSub:   `Cannot validate sequence as user: expected structured map or user record`,
		},
		{
			name:      "missing required field rejected for record def",
			src:       "def user\n    id = 0\n    name = \"Gast\"\nend\nm = '{\"id\": 1}' as json\nx = m as user\n",
			wantStage: "TypeError",
			wantSub:   `Missing field 'user.name'`,
		},
		{
			name:      "wrong nested field type",
			src:       "def user\n    id = 0\nend\nm = '{\"id\": true}' as json\nx = m as user\n",
			wantStage: "TypeError",
			wantSub:   `Field 'user.id' expected number, got text (true)`,
		},
		{
			name:      "record as text rejected",
			src:       "def hero\n    hp = 100\nend\nx = hero as text\n",
			wantStage: "TypeError",
			wantSub:   `Cannot convert hero to text`,
		},
		{
			name:      "record string interpolation rejected",
			src:       "def hero\n    hp = 100\nend\nsay \"{hero}\"\n",
			wantStage: "TypeError",
			wantSub:   `Cannot interpolate hero into text`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := EvalProgram(tc.src, &out)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if tc.wantStage != "" && !strings.Contains(err.Error(), tc.wantStage) {
				t.Fatalf("expected stage %q in error:\n%v", tc.wantStage, err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected %q in error:\n%v", tc.wantSub, err)
			}
		})
	}
}

func TestUnifiedHomogeneousListValueSemantics(t *testing.T) {
	// Rule 1: Every runtime sequence is *SequenceValue with inferred or explicit ElemType.
	val, err := EvalProgram("xs = range 1 3\n", &bytes.Buffer{})
	if err != nil {
		t.Fatalf("range eval failed: %v", err)
	}
	rangeLV, ok := val.(*SequenceValue)
	if !ok || rangeLV.ElemType != "number" || rangeLV.Len() != 3 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 3}, got %T %+v", val, val)
	}

	val, err = EvalProgram("xs = sequence 10, 20\n", &bytes.Buffer{})
	if err != nil {
		t.Fatalf("sequence literal eval failed: %v", err)
	}
	litLV, ok := val.(*SequenceValue)
	if !ok || litLV.ElemType != "number" || litLV.Len() != 2 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 2}, got %T %+v", val, val)
	}

	val, err = EvalProgram("def p\n  x = 1\nend\ninst = p with x = 2\nfs = fields inst\n", &bytes.Buffer{})
	if err != nil {
		t.Fatalf("fields eval failed: %v", err)
	}
	fieldsLV, ok := val.(*SequenceValue)
	if !ok || fieldsLV.ElemType != "text" || fieldsLV.Len() != 1 {
		t.Fatalf("expected *SequenceValue{ElemType: text, len: 1}, got %T %+v", val, val)
	}

	val, err = EvalProgram(`arr = '[1, 2]' as json`+"\n", &bytes.Buffer{})
	if err != nil {
		t.Fatalf("as json array failed: %v", err)
	}
	jsonLV, ok := val.(*SequenceValue)
	if !ok || jsonLV.ElemType != "number" || jsonLV.Len() != 2 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 2} from as json, got %T %+v", val, val)
	}

	val, err = EvalProgram(`arr = '[]' as json`+"\n", &bytes.Buffer{})
	if err != nil {
		t.Fatalf("as json empty array failed: %v", err)
	}
	emptyJSONLV, ok := val.(*SequenceValue)
	if !ok || emptyJSONLV.ElemType != "" || emptyJSONLV.Len() != 0 {
		t.Fatalf("expected *SequenceValue{ElemType: \"\", len: 0} from empty as json, got %T %+v", val, val)
	}

	// Rule 1 & Rule 2 & Rule 3 & Rule 4 & Rule 5 via Ease source + checks.
	src := `
def user
    id   = 0
    name = "Gast"
end

def team
    title  = ""
    scores = sequence as number
end

def particle
    x     = 0
    vx    = 10
    life  = 100
    state = "active" | "dead"
end

def ticket = "vip" | "standard"

test "Rule 1 & 2: strict list types and 'as' validation"
    (sequence 1, 2) as number is sequence 1, 2
    (sequence "vip", "standard") as ticket is sequence "vip", "standard"
    raw_nums = '[1, 2, 3]' as json
    raw_nums as number is sequence 1, 2, 3
    raw_words = '["a", "b"]' as json
    raw_words as text is sequence "a", "b"
    raw_users = '[{"id": 1, "name": "Ada"}, {"id": 2, "name": "Bob"}]' as json
    users = raw_users as user
    count users is 2
    first in users is user
    (first in users).name is "Ada"
    (at 2 in users).id is 2

    raw_team = '{"title": "Red", "scores": [10, 20]}' as json
    t = raw_team as team
    t is team
    t.scores is sequence 10, 20

    (sequence "a", "b") as number is error
    (sequence 1, 2) as text is error
    (sequence "vip", "gold") as ticket is error
    bad_nums = '[1, "bad"]' as json
    bad_nums as number is error
    bad_users = '[{"id": 1, "name": "Ada"}, {"id": 2}]' as json
    bad_users as user is error
    bad_team = '{"title": "Red", "scores": [10, "bad"]}' as json
    bad_team as team is error
end

test "Rule 3: homogeneous list concatenation with append and vector +"
    combined = concat (sequence 1, 2) (sequence 3, 4)
    combined is sequence 1, 2, 3, 4
    combined2 = concat (sequence as number) (sequence 5, 6)
    combined2 is sequence 5, 6
    empty_json = '[]' as json
    combined3 = concat (sequence 7, 8) empty_json
    combined3 is sequence 7, 8
    ((sequence 1, 2) + (sequence 3, 4)) is sequence 4, 6
    concat (sequence 1, 2) (sequence "a", "b") is error
    concat (sequence as number) (sequence as text) is error
    ((sequence 1, 2) + (sequence "a", "b")) is error
end

test "Rule 4: batch-with on record lists"
    cloud = sequence as particle with
        x = 0, vx = 5, life = 20
        x = 10, vx = 2, life = 5
    end
    moved = update cloud with x = it.x + it.vx
    count moved is 2
    first in moved is particle
    (first in moved).x is 5
    (at 2 in moved).x is 12
    (first in cloud).x is 0

    p1 = particle with x = 1, vx = 3
    p2 = particle with x = 4, vx = 6
    moved2 = update (sequence p1, p2) with x = it.x + it.vx
    (first in moved2).x is 4
    (at 2 in moved2).x is 10
    (at 3 in (concat moved2 (sequence p1))).x is 1

    ((sequence 1, 2) with x = 1) is error
end

test "Rule 5: append type lock and value semantics under aliasing"
    r = range 1 1
    a = append r 2
    b = append a 3
    c = append a 4
    a is sequence 1, 2
    b is sequence 1, 2, 3
    c is sequence 1, 2, 4

    dyn = '[]' as json
    dyn_num = append dyn 42
    dyn_num is sequence 42
    count dyn is 0
    append dyn_num "bad" is error
    bad_empty = sequence as number
    append bad_empty "bad" is error
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 39 {
		t.Fatalf("expected 39 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}

	// Verify TypeError stage explicitly for cast, +, and append failures.
	typeErrCases := []struct {
		name string
		src  string
	}{
		{"cast list mismatch", `x = (sequence "a", "b") as number`},
		{"cast mixed json array", "raw = '[1, \"bad\"]' as json\nx = raw as number\n"},
		{"non-numeric list +", `x = (sequence 1, 2) + (sequence "a", "b")`},
		{"append list mismatch", `x = append (sequence 1, 2) (sequence "a", "b")`},
		{"append mismatch", "xs = sequence 1, 2\nys = append xs \"x\""},
	}
	for _, tc := range typeErrCases {
		_, err := EvalProgram(tc.src+"\n", &bytes.Buffer{})
		var easeErr *EaseError
		if !errors.As(err, &easeErr) || easeErr.Stage != "TypeError" {
			t.Fatalf("%s: expected TypeError, got %v", tc.name, err)
		}
	}

	// Verify batch-with preserves ElemType ("particle") and O(1) push backing-array reuse vs fork copy.
	prog, err := ParseProgram(`
def particle
    x = 0
    vx = 10
end
cloud = sequence as particle with
    x = 1, vx = 2
end
moved = update cloud with x = it.x + it.vx
`)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator("", prog, &bytes.Buffer{})
	defer ev.Close()
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("ExecStatements failed: %v", err)
	}
	movedVal, ok := ev.global.Lookup("moved")
	movedLV, isLV := movedVal.(*SequenceValue)
	if !ok || !isLV || movedLV.ElemType != "particle" {
		t.Fatalf("expected moved to be *SequenceValue{ElemType: particle}, got %#v", movedVal)
	}

	// Verify persistent immutability: branching appends never alias or corrupt each other.
	base := NewSequence("number", 1.0, 2.0)
	b1Val, handled, err := ev.callBuiltin("append", []Value{base, 3.0}, 1, 1)
	if !handled || err != nil {
		t.Fatalf("first append failed: handled=%v err=%v", handled, err)
	}
	b1 := b1Val.(*SequenceValue)
	b2Val, handled, err := ev.callBuiltin("append", []Value{base, 4.0}, 1, 1)
	if !handled || err != nil {
		t.Fatalf("second branched append failed: handled=%v err=%v", handled, err)
	}
	b2 := b2Val.(*SequenceValue)
	if base.Len() != 2 || b1.At(2) != 3.0 || b2.At(2) != 4.0 {
		t.Fatalf("value semantics corrupted: base=%v b1=%v b2=%v", base.ToSlice(), b1.ToSlice(), b2.ToSlice())
	}
}

func TestCastFallbackRuntimeAndPrecedence(t *testing.T) {
	t.Run("scalar, union, numeric union, batch list, and precedence checks", func(t *testing.T) {
		src := `
def Level = "INFO" | "WARN" | "ERROR"
def HttpCode = 200 | 404 | 500
def SubLevel = "INFO" | "WARN"

def Config
  lvl = "INFO" | "WARN" | "ERROR"
end

to fallback_port
    -> 9090
end

to check_guard raw flag
  check raw as number or 0 > 5 -> "big"
  check raw as number or 0 > 2 or flag is "force" -> "medium_or_forced"
  -> "small"
end

to test_logical_or a b
  check a is 1 or b is 2 -> "ok"
  -> "no"
end

test "cast fallback comprehensive behavior"
  # Scalar number casts (valid, trimmed, invalid, strict number rules)
  ("42" as number or 0) is 42
  (" -3.5 " as number or 0) is -3.5
  ("abc" as number or 0) is 0
  ("" as number or -1) is -1
  ("1_000" as number or -1) is -1
  ("NaN" as number or -1) is -1
  ("Inf" as number or -1) is -1
  (42 as number or -1) is 42

  # Variable, function call, and negated variable fallback
  def_port = 8080
  ("bad" as number or def_port) is 8080
  ("bad" as number or fallback_port) is 9090
  ("bad" as number or -def_port) is -8080

  # Scalar text fallback on dynamic JSON values
  null_val = 'null' as json
  (null_val as text or "missing") is "missing"
  ok_val = '"ok"' as json
  (ok_val as text or "missing") is "ok"

  # Scalar union and numeric union casts
  ("WARN" as Level or "INFO") is "WARN"
  ("DEBUG" as Level or "INFO") is "INFO"
  ("404" as HttpCode or 200) is 404
  (" 500 " as HttpCode or 200) is 500
  ("999" as HttpCode or 200) is 200
  ("abc" as HttpCode or 200) is 200

  # Sub-union constant/variable and record inline union fallback
  sub = "WARN" as SubLevel
  ("BAD" as Level or sub) is "WARN"
  cfg = Config with lvl = "ERROR"
  ("BAD" as Level or cfg.lvl) is "ERROR"

  # Precedence: 'or' binds tighter than arithmetic & comparisons
  ("abc" as number or 8080 + 1) is 8081
  ("42" as number or 8080 + 1) is 43
  (("abc" as number or 0) + 1) is 1
  ("abc" as number or 0) is 0
  "abc" as number or 0 is 0
  check_guard "10" "no" is "big"
  check_guard "abc" "force" is "medium_or_forced"
  check_guard "1" "no" is "small"
  test_logical_or 9 2 is "ok"
  test_logical_or 9 9 is "no"

  # Batch lists + downstream where / sum + empty list
  nums = (sequence "10", "bad", " -5.5 ", "1_000") as number or 0
  nums is sequence 10, 0, -5.5, 0
  sum nums is 4.5
  positives = nums where it > 0
  count positives is 1
  count ((sequence " -2 ", "5", "nope", "12") as number or 0 where it > 0) is 2

  lvls = (sequence "INFO", "TRACE", "ERROR") as Level or "WARN"
  lvls is sequence "INFO", "WARN", "ERROR"

  codes = (sequence "200", "bad", "500") as HttpCode or 404
  codes is sequence 200, 404, 500

  empty_out = (sequence as text) as number or 99
  count empty_out is 0

  raw_json_list = '[1, "bad", null, "4"]' as json
  json_nums = raw_json_list as number or -1
  json_nums is sequence 1, -1, -1, 4

  # Errors that must NOT be masked by 'or'
  "abc" as number is error
  (sequence "a", "b") as number is error
  (1 / 0) as number or 0 is error
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Failed != 0 || report.Passed != 42 {
			t.Fatalf("unexpected check report: passed=%d failed=%d total=%d\n%+v", report.Passed, report.Failed, report.Total, report.Results)
		}
	})

	t.Run("lazy and memoized batch fallback evaluation", func(t *testing.T) {
		src := `
to make_default tag
  say "CALLED:{tag}"
  -> -1
end

a = "42" as number or make_default "scalar_ok"
b = "bad" as number or make_default "scalar_bad"
c = (sequence "1", "2", "3") as number or make_default "list_ok"
d = (sequence "1", "x", "y", "z") as number or make_default "list_bad"

say "{a}|{b}|{count c}|{first in d},{at 2 in d},{at 3 in d},{at 4 in d}"
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "CALLED:scalar_bad\nCALLED:list_bad\n42|-1|3|1,-1,-1,-1\n"
		if out.String() != want {
			t.Fatalf("unexpected lazy output:\ngot:\n%q\nwant:\n%q", out.String(), want)
		}
	})

	t.Run("ask with as number or fallback reads stdin safely", func(t *testing.T) {
		src := `
p1 = ask "Port 1?" as number or 8080
p2 = ask "Port 2?" as number or 8080
say "{p1}|{p2}"
`
		prog, err := ParseProgram(src)
		if err != nil {
			t.Fatalf("ParseProgram failed: %v", err)
		}
		var out bytes.Buffer
		ev := NewEvaluatorWithInput(src, prog, strings.NewReader("invalid\n3000\n"), &out)
		defer ev.Close()
		if _, err := ev.ExecTopLevel(prog.Body); err != nil {
			t.Fatalf("ExecTopLevel failed: %v", err)
		}
		want := "Port 1? Port 2? 8080|3000\n"
		if out.String() != want {
			t.Fatalf("unexpected output: got %q, want %q", out.String(), want)
		}
	})

	t.Run("runtime validation on dynamic untyped fallback params", func(t *testing.T) {
		src := `
def Level = "INFO" | "WARN"

to dyn_num raw fb
    -> raw as number or fb
end

to dyn_lvl raw fb
    -> raw as Level or fb
end

good1 = dyn_num "nope" 99
good2 = dyn_lvl "nope" "WARN"
say "{good1}|{good2}"
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram valid dynamic fallbacks failed: %v", err)
		}
		if out.String() != "99|WARN\n" {
			t.Fatalf("unexpected output: %q", out.String())
		}

		badDynNum := `
to dyn_num raw fb
    -> raw as number or fb
end
say dyn_num "nope" "still-bad"
`
		if _, err := EvalProgram(badDynNum, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Fallback for 'as number' must be number") {
			t.Fatalf("expected runtime TypeError for bad dynamic number fallback, got: %v", err)
		}

		badDynLvl := `
def Level = "INFO" | "WARN"
to dyn_lvl raw fb
    -> raw as Level or fb
end
say dyn_lvl "nope" "TYPO"
`
		if _, err := EvalProgram(badDynLvl, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "is not valid for union \"Level\"") {
			t.Fatalf("expected runtime TypeError for bad dynamic union fallback, got: %v", err)
		}
	})
}
