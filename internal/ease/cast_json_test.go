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
to start
    user_age = ask "Age?" as number
    say "next={user_age + 1}"
    say 42 as text + "!"
end
start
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

def AgeValidation = number | text

to parse_age raw returns number
    -> raw as number
end

to validate_age age returns AgeValidation
    if age is not number -> "Ungültiges Zahlenformat"
    if age < 0           -> "Alter kann nicht negativ sein"
    if age > 130         -> "Alter ist unrealistisch"
    -> age
end

test "std/network real HTTP GET/POST & Form/Inhalt"
    api = network.network with
        url     = %q
        timeout = 2
        headers = map of text by text with
            "Authorization" -> "Bearer secret-123"
        end
    end

    # GET via network:fetch
    raw_ok  = network:fetch api "/age/ok"
    raw_neg = network:fetch api "/age/negative"
    raw_bad = network:fetch api "/age/bad"
    raw_err = network:fetch api "/fail"

    expect raw_ok is "25"
    expect raw_err is ""

    # Typ-Konformität (as) vs. Inhaltsvalidität (to + if)
    expect parse_age raw_ok is 25
    expect parse_age raw_neg is -5
    expect (raw_bad as number or -1) is -1
    expect validate_age parse_age raw_ok is 25
    expect validate_age parse_age raw_neg is "Alter kann nicht negativ sein"

    # POST via network:send
    posted = network:send api "/submit" 42
    expect posted is "echo:42"
end
`, srv.URL)

	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 8 || report.Failed != 0 {
		t.Fatalf("expected 8 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
	if _, err := EvalProgram("say (\"not_a_num\" as number)\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "RuntimeError") {
		t.Fatalf("expected RuntimeError for invalid number cast, got %v", err)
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
    expect raw_map is not text
    expect type raw_map is "map"
    expect raw_map.id is 7

    u = raw_map as api_user
    expect u is api_user
    expect u.id is 7
    expect u.name is "Aria"
    expect u.role is "admin"

    # Explicit JSON encoding & roundtrip
    encoded = u as json
    decoded_map = encoded as json
    decoded = decoded_map as api_user
    expect decoded is api_user
    expect decoded.id is 7
    expect decoded.name is "Aria"
    expect decoded.role is "admin"

    # Defaults remain exclusively for 'with' construction
    with_defaults = api_user with id = 9, role = "member"
    expect with_defaults.name is "Gast"
    expect with_defaults.role is "member"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 13 || report.Failed != 0 {
		t.Fatalf("expected 13 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	apiDef := "def api_user\n    id   = 0\n    name = \"Gast\"\n    role = \"member\" | \"admin\"\nend\n"
	for _, tc := range []struct {
		name string
		code string
	}{
		{"raw string to as api_user", apiDef + "say ('{\"id\": 7, \"name\": \"Aria\", \"role\": \"admin\"}' as api_user)\n"},
		{"empty string to as api_user", apiDef + "say (\"\" as api_user)\n"},
		{"missing required field", apiDef + "to start\n  m = '{\"id\": 7, \"role\": \"admin\"}' as json\n  say (m as api_user)\nend\nstart\n"},
		{"empty as json", "say (\"\" as json)\n"},
		{"broken json", "say ('{broken' as json)\n"},
		{"number as json", "say (42 as json)\n"},
		{"null json as api_user", apiDef + "to start\n  m = 'null' as json\n  say (m as api_user)\nend\nstart\n"},
		{"array json as api_user", apiDef + "to start\n  m = '[1, 2]' as json\n  say (m as api_user)\nend\nstart\n"},
		{"bad id type in json", apiDef + "to start\n  m = '{\"id\": \"not-a-num\", \"name\": \"Aria\", \"role\": \"admin\"}' as json\n  say (m as api_user)\nend\nstart\n"},
		{"bad role union in json", apiDef + "to start\n  m = '{\"id\": 7, \"name\": \"Aria\", \"role\": \"superuser\"}' as json\n  say (m as api_user)\nend\nstart\n"},
		{"number as api_user", apiDef + "say (42 as api_user)\n"},
		{"record as text", apiDef + "to start\n  u = api_user with id = 1, name = \"A\"\n  say (u as text)\nend\nstart\n"},
	} {
		if _, err := EvalProgram(tc.code, &bytes.Buffer{}); err == nil {
			t.Fatalf("expected error for %s, got nil", tc.name)
		}
	}
}

func TestAsCastBindsToWholeDoCall(t *testing.T) {
	src := `
def my_record
    first  = ""
    second = ""
end

to make_pair a b returns my_record
    raw_map = ("\{\"first\": \"{a}\", \"second\": \"{b}\"\}") as json
    -> raw_map as my_record
end

to start
    x = make_pair "a" "b" as my_record
    say x.first
end
start
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var startFn *FuncDecl
	for _, fn := range prog.Functions {
		if fn.Name == "start" {
			startFn = fn
			break
		}
	}
	if startFn == nil {
		t.Fatalf("expected start function")
	}
	assign, ok := startFn.Body[0].(*AssignStmt)
	if !ok {
		t.Fatalf("expected AssignStmt, got %T", startFn.Body[0])
	}
	cast, ok := assign.Value.(*CastExpr)
	if !ok {
		t.Fatalf("expected outer CastExpr wrapping do-call, got %T", assign.Value)
	}
	call, ok := cast.Target.(*CallExpr)
	if !ok || call.Callee != "make_pair" || len(call.Args) != 2 {
		t.Fatalf("expected CastExpr.Target to be CallExpr(make_pair, 2 args), got %#v", cast.Target)
	}

	evalSrc := `
def my_record
    first  = ""
    second = ""
end

to make_pair a b returns my_record
    raw_map = ("\{\"first\": \"{a}\", \"second\": \"{b}\"\}") as json
    -> raw_map as my_record
end

test "as binds to whole do-call"
    x = make_pair "a" "b" as my_record
    expect x is my_record
    expect x.first is "a"
    expect x.second is "b"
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
			src:       "to start\n    x = \"not-a-num\" as number\n    say x\nend\nstart\n",
			wantStage: "RuntimeError",
			wantSub:   `Cannot convert text "not-a-num" to number`,
		},
		{
			name:      "disallowed union value",
			src:       "def ticket = \"open\" | \"closed\"\nto start\n    x = \"pending\" as ticket\n    say x\nend\nstart\n",
			wantStage: "TypeError",
			wantSub:   `Value pending is not valid for union "ticket"`,
		},
		{
			name:      "raw text rejected for record def",
			src:       "def user\n    id = 0\nend\nto start\n    x = '{\"id\": 1}' as user\n    say x.id\nend\nstart\n",
			wantStage: "TypeError",
			wantSub:   `Cannot validate text as user: expected structured map or user record`,
		},
		{
			name:      "json array rejected for record def",
			src:       "def user\n    id = 0\nend\nto start\n    arr = '[1, 2]' as json\n    x = arr as user\n    say x.id\nend\nstart\n",
			wantStage: "TypeError",
			wantSub:   `Cannot validate sequence as user: expected structured map or user record`,
		},
		{
			name:      "missing required field rejected for record def",
			src:       "def user\n    id = 0\n    name = \"Gast\"\nend\nto start\n    m = '{\"id\": 1}' as json\n    x = m as user\n    say x.id\nend\nstart\n",
			wantStage: "TypeError",
			wantSub:   `Missing field 'user.name'`,
		},
		{
			name:      "wrong nested field type",
			src:       "def user\n    id = 0\nend\nto start\n    m = '{\"id\": true}' as json\n    x = m as user\n    say x.id\nend\nstart\n",
			wantStage: "TypeError",
			wantSub:   `Field 'user.id' expected number, got text (true)`,
		},
		{
			name:      "record as text rejected",
			src:       "def hero\n    hp = 100\nend\nto start\n    x = hero as text\n    say x\nend\nstart\n",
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
	evalProbe := func(fnSrc string) (Value, error) {
		prog, err := ParseProgram(fnSrc)
		if err != nil {
			return nil, err
		}
		ev := NewEvaluator(fnSrc, prog, &bytes.Buffer{})
		defer ev.Close()
		return ev.EvalExpr(&CallExpr{Callee: "probe"}, ev.global)
	}

	// Rule 1: Every runtime sequence is *SequenceValue with inferred or explicit ElemType.
	val, err := evalProbe("to probe returns sequence of number\n    -> range 1 3\nend\n")
	if err != nil {
		t.Fatalf("range eval failed: %v", err)
	}
	rangeLV, ok := val.(*SequenceValue)
	if !ok || rangeLV.ElemType != "number" || rangeLV.Len() != 3 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 3}, got %T %+v", val, val)
	}

	val, err = evalProbe("to probe returns sequence of number\n    -> sequence 10, 20\nend\n")
	if err != nil {
		t.Fatalf("sequence literal eval failed: %v", err)
	}
	litLV, ok := val.(*SequenceValue)
	if !ok || litLV.ElemType != "number" || litLV.Len() != 2 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 2}, got %T %+v", val, val)
	}

	evalStepVar := func(src, varName string) (Value, error) {
		prog, parseErr := ParseProgram(src)
		if parseErr != nil {
			return nil, parseErr
		}
		ev := NewEvaluator(src, prog, &bytes.Buffer{})
		defer ev.Close()
		if _, execErr := ev.ExecTopLevel(prog.Body); execErr != nil {
			return nil, execErr
		}
		v, found := ev.global.Lookup(varName)
		if !found {
			return nil, fmt.Errorf("missing %s", varName)
		}
		return v, nil
	}

	val, err = evalStepVar("def p\n  x = 1\nend\nstep \"fields\"\n    inst = p with x = 2\n    fs = fields inst\nend\n", "fs")
	if err != nil {
		t.Fatalf("fields eval failed: %v", err)
	}
	fieldsLV, ok := val.(*SequenceValue)
	if !ok || fieldsLV.ElemType != "text" || fieldsLV.Len() != 1 {
		t.Fatalf("expected *SequenceValue{ElemType: text, len: 1}, got %T %+v", val, val)
	}

	val, err = evalStepVar("step \"json_arr\"\n    arr = '[1, 2]' as json\nend\n", "arr")
	if err != nil {
		t.Fatalf("as json array failed: %v", err)
	}
	jsonLV, ok := val.(*SequenceValue)
	if !ok || jsonLV.ElemType != "number" || jsonLV.Len() != 2 {
		t.Fatalf("expected *SequenceValue{ElemType: number, len: 2} from as json, got %T %+v", val, val)
	}

	val, err = evalStepVar("step \"empty_json\"\n    arr = '[]' as json\nend\n", "arr")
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
    scores = sequence of number
end

def particle
    x     = 0
    vx    = 10
    life  = 100
    state = "active" | "dead"
end

def ticket = "vip" | "standard"

test "Rule 1 & 2: strict list types and 'as' validation"
    expect (sequence 1, 2) as number is sequence 1, 2
    expect (sequence "vip", "standard") as ticket is sequence "vip", "standard"
    raw_nums = '[1, 2, 3]' as json
    expect raw_nums as number is sequence 1, 2, 3
    raw_words = '["a", "b"]' as json
    expect raw_words as text is sequence "a", "b"
    raw_users = '[{"id": 1, "name": "Ada"}, {"id": 2, "name": "Bob"}]' as json
    users = raw_users as user
    expect size users is 2
    expect first users is user
    expect (first users).name is "Ada"
    expect (get users 2).id is 2

    raw_team = '{"title": "Red", "scores": [10, 20]}' as json
    t = raw_team as team
    expect t is team
    expect t.scores is sequence 10, 20

    expect (sequence 1, 2) as text is sequence "1", "2"
end

test "Rule 3: homogeneous list concatenation with append and vector +"
    combined = concat (sequence 1, 2) (sequence 3, 4)
    expect combined is sequence 1, 2, 3, 4
    combined2 = concat (sequence of number) (sequence 5, 6)
    expect combined2 is sequence 5, 6
    empty_json = '[]' as json
    combined3 = concat (sequence 7, 8) empty_json
    expect combined3 is sequence 7, 8
    expect ((sequence 1, 2) + (sequence 3, 4)) is sequence 4, 6
end

test "Rule 4: batch-with on record lists"
    cloud = sequence of particle with
        x = 0, vx = 5, life = 20, state = "active"
        x = 10, vx = 2, life = 5, state = "active"
    end
    moved = update cloud with x = it.x + it.vx
    expect size moved is 2
    expect first moved is particle
    expect (first moved).x is 5
    expect (get moved 2).x is 12
    expect (first cloud).x is 0

    p1 = particle with x = 1, vx = 3, state = "active"
    p2 = particle with x = 4, vx = 6, state = "active"
    moved2 = update (sequence p1, p2) with x = it.x + it.vx
    expect (first moved2).x is 4
    expect (get moved2 2).x is 10
    expect (get (concat moved2 (sequence p1)) 3).x is 1
end

test "Rule 5: append type lock and value semantics under aliasing"
    r = range 1 1
    a = append r 2
    b = append a 3
    c = append a 4
    expect a is sequence 1, 2
    expect b is sequence 1, 2, 3
    expect c is sequence 1, 2, 4

    dyn = '[]' as json
    dyn_num = append dyn 42
    expect dyn_num is sequence 42
    expect size dyn is 0
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 28 {
		t.Fatalf("expected 28 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}

	// Verify TypeError / RuntimeError stage explicitly for cast, +, and append failures.
	typeErrCases := []struct {
		name  string
		src   string
		stage string
	}{
		{"cast list mismatch", "to start\n    x = (sequence \"a\", \"b\") as number\n    say size x\nend\nstart", "RuntimeError"},
		{"cast mixed json array", "to start\n    raw = '[1, \"bad\"]' as json\n    x = raw as number\n    say size x\nend\nstart", "RuntimeError"},
		{"non-numeric list +", "to start\n    x = (sequence 1, 2) + (sequence \"a\", \"b\")\n    say size x\nend\nstart", "TypeError"},
		{"append list mismatch", "to start\n    x = append (sequence 1, 2) (sequence \"a\", \"b\")\n    say size x\nend\nstart", "TypeError"},
		{"append mismatch", "to start\n    xs = sequence 1, 2\n    ys = append xs \"x\"\n    say size ys\nend\nstart", "TypeError"},
	}
	for _, tc := range typeErrCases {
		_, typeErr := EvalProgram(tc.src+"\n", &bytes.Buffer{})
		var easeErr *EaseError
		if !errors.As(typeErr, &easeErr) || easeErr.Stage != tc.stage {
			t.Fatalf("%s: expected %s, got %v", tc.name, tc.stage, typeErr)
		}
	}

	// Verify batch-with preserves ElemType ("particle") and O(1) push backing-array reuse vs fork copy.
	prog, err := ParseProgram(`
def particle
    x = 0
    vx = 10
end
step "batch_with"
    cloud = sequence of particle with
        x = 1, vx = 2
    end
    moved = update cloud with x = it.x + it.vx
end
`)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator("", prog, &bytes.Buffer{})
	defer ev.Close()
	if _, execErr := ev.ExecStatements(prog.Body, ev.global); execErr != nil {
		t.Fatalf("ExecStatements failed: %v", execErr)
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

to fallback_port returns number
    -> 9090
end

to check_guard raw flag returns text
  if raw as number or 0 > 5 -> "big"
  if raw as number or 0 > 2 or flag is "force" -> "medium_or_forced"
  -> "small"
end

to test_logical_or a b returns text
  if a is 1 or b is 2 -> "ok"
  -> "no"
end

test "cast fallback comprehensive behavior"
  # Scalar number casts (valid, trimmed, invalid, strict number rules)
  expect ("42" as number or 0) is 42
  expect (" -3.5 " as number or 0) is -3.5
  expect ("abc" as number or 0) is 0
  expect ("" as number or -1) is -1
  expect ("1_000" as number or -1) is -1
  expect ("NaN" as number or -1) is -1
  expect ("Inf" as number or -1) is -1
  expect (42 as number or -1) is 42

  # Variable, function call, and negated variable fallback
  def_port = 8080
  expect ("bad" as number or def_port) is 8080
  expect ("bad" as number or fallback_port) is 9090
  expect ("bad" as number or -def_port) is -8080

  # Scalar text fallback on dynamic JSON values
  null_val = 'null' as json
  expect (null_val as text or "missing") is "missing"
  ok_val = '"ok"' as json
  expect (ok_val as text or "missing") is "ok"

  # Scalar union and numeric union casts
  expect ("WARN" as Level or "INFO") is "WARN"
  expect ("DEBUG" as Level or "INFO") is "INFO"
  expect ("404" as HttpCode or 200) is 404
  expect (" 500 " as HttpCode or 200) is 500
  expect ("999" as HttpCode or 200) is 200
  expect ("abc" as HttpCode or 200) is 200

  # Sub-union constant/variable and record inline union fallback
  sub = "WARN" as SubLevel
  expect ("BAD" as Level or sub) is "WARN"
  cfg = Config with lvl = "ERROR"
  expect ("BAD" as Level or cfg.lvl) is "ERROR"

  # Precedence: 'or' binds tighter than arithmetic & comparisons
  expect ("abc" as number or 8080 + 1) is 8081
  expect ("42" as number or 8080 + 1) is 43
  expect (("abc" as number or 0) + 1) is 1
  expect ("abc" as number or 0) is 0
  expect "abc" as number or 0 is 0
  expect check_guard "10" "no" is "big"
  expect check_guard "abc" "force" is "medium_or_forced"
  expect check_guard "1" "no" is "small"
  expect test_logical_or 9 2 is "ok"
  expect test_logical_or 9 9 is "no"

  # Batch lists + downstream where / sum + empty list
  nums = (sequence "10", "bad", " -5.5 ", "1_000") as number or 0
  expect nums is sequence 10, 0, -5.5, 0
  expect sum nums is 4.5
  positives = filter nums where it > 0
  expect size positives is 1
  expect size (filter ((sequence " -2 ", "5", "nope", "12") as number or 0) where it > 0) is 2

  lvls = (sequence "INFO", "TRACE", "ERROR") as Level or "WARN"
  expect lvls is sequence "INFO", "WARN", "ERROR"

  codes = (sequence "200", "bad", "500") as HttpCode or 404
  expect codes is sequence 200, 404, 500

  empty_out = (sequence of text) as number or 99
  expect size empty_out is 0

  raw_json_list = '[1, "bad", null, "4"]' as json
  json_nums = raw_json_list as number or -1
  expect json_nums is sequence 1, -1, -1, 4
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Failed != 0 || report.Passed != 39 {
			t.Fatalf("unexpected if report: passed=%d failed=%d total=%d\n%+v", report.Passed, report.Failed, report.Total, report.Results)
		}

		// Errors that must NOT be masked by 'or'
		for _, badSrc := range []string{
			`say ("abc" as number)` + "\n",
			`say ((sequence "a", "b") as number)` + "\n",
			`say ((1 / 0) as number or 0)` + "\n",
		} {
			if _, err := EvalProgram(badSrc, &bytes.Buffer{}); err == nil {
				t.Fatalf("expected error for %q, got nil", badSrc)
			}
		}
	})

	t.Run("lazy and memoized batch fallback evaluation", func(t *testing.T) {
		src := `
to make_default tag returns number
  say "CALLED:{tag}"
  -> -1
end

to start
    a = "42" as number or make_default "scalar_ok"
    b = "bad" as number or make_default "scalar_bad"
    c = (sequence "1", "2", "3") as number or make_default "list_ok"
    d = (sequence "1", "x", "y", "z") as number or make_default "list_bad"

    say "{a}|{b}|{size c}|{first d},{get d 2},{get d 3},{get d 4}"
end
start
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
to start
    p1 = ask "Port 1?" as number or 8080
    p2 = ask "Port 2?" as number or 8080
    say "{p1}|{p2}"
end
start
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

to dyn_num raw fb returns number
    -> raw as number or fb
end

to dyn_lvl raw fb returns Level
    -> raw as Level or fb
end

to start
    good1 = dyn_num "nope" 99
    good2 = dyn_lvl "nope" "WARN"
    say "{good1}|{good2}"
end
start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram valid dynamic fallbacks failed: %v", err)
		}
		if out.String() != "99|WARN\n" {
			t.Fatalf("unexpected output: %q", out.String())
		}

		badDynNum := `
to dyn_num raw fb returns number
    -> raw as number or fb
end
say dyn_num "nope" "still-bad"
`
		if _, err := EvalProgram(badDynNum, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Fallback for 'as number' must be number") {
			t.Fatalf("expected runtime TypeError for bad dynamic number fallback, got: %v", err)
		}

		badDynLvl := `
def Level = "INFO" | "WARN"
to dyn_lvl raw fb returns Level
    -> raw as Level or fb
end
say dyn_lvl "nope" "TYPO"
`
		if _, err := EvalProgram(badDynLvl, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "is not valid for union \"Level\"") {
			t.Fatalf("expected runtime TypeError for bad dynamic union fallback, got: %v", err)
		}
	})

	t.Run("lookup with cast fallback catches lookup miss but not invalid index", func(t *testing.T) {
		src := `
def LogLevel = "INFO" | "WARN" | "ERROR"

to start
    m = map of text by text with
      "PORT" -> "9090"
      "BAD" -> "bad"
    end
    empty_seq = sequence of text
    seq = sequence "WARN", "bad"
    grid_str = grid 2 2 of text with "42"

    v1 = get m "MISSING" as number or 30
    v2 = get m "PORT" as number or 30
    v3 = get m "BAD" as number or 30
    v4 = first empty_seq as number or 99
    v5 = get seq 99 as LogLevel or "INFO"
    v6 = get grid_str 9 9 as number or -1
    say "{v1}|{v2}|{v3}|{v4}|{v5}|{v6}"
end
start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		if out.String() != "30|9090|30|99|INFO|-1\n" {
			t.Fatalf("unexpected output: got %q, want %q", out.String(), "30|9090|30|99|INFO|-1\n")
		}

		// Negative boundaries: non-integer index / coord or div-by-zero must STILL fail!
		negCases := []struct {
			name string
			src  string
		}{
			{
				name: "float_seq_index",
				src:  "to start\n    xs = sequence \"10\", \"20\"\n    say (get xs 1.5 as number or 0)\nend\nstart\n",
			},
			{
				name: "float_grid_coord",
				src:  "to start\n    g = grid 2 2 of text with \"10\"\n    say (get g 1.5 1 as number or 0)\nend\nstart\n",
			},
			{
				name: "div_zero_index",
				src:  "to start\n    xs = sequence \"10\"\n    say (get xs (1 / 0) as number or 0)\nend\nstart\n",
			},
		}
		for _, tc := range negCases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := EvalProgram(tc.src, &bytes.Buffer{}); err == nil {
					t.Fatalf("expected runtime error for %s, got nil", tc.name)
				}
			})
		}

		// Verify formatted missing string key in MapValue error
		if _, err := EvalProgram("to start\n    m = map of text by text\n    say (get m \"YTCLIP_INTERVAL\")\nend\nstart\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Map has no key "YTCLIP_INTERVAL"`) {
			t.Fatalf("expected quoted missing key error, got: %v", err)
		}
	})
}

func TestJSONRecordWithEmbeddedContainers(t *testing.T) {
	src := `
def Flag = "true" | "false"

def Pos
    x = 0
    y = 0
end

def Snapshot
    tags    = set of text
    counts  = bag of number
    players = map of Pos by text
    flags   = map of Flag by text
end

test "embedded map, set, and bag fields roundtrip via JSON"
    raw = '{"tags": ["a", "b", "a"], "counts": [1, 2, 1], "players": {"ada": {"x": 14, "y": 28}}, "flags": {"dark": true, "beta": false}}'
    parsed = raw as json
    snap = parsed as Snapshot
    encoded = snap as json
    encoded_map = encoded as json
    reparsed = encoded_map as Snapshot

    expect size snap.tags is 2
    expect contains snap.tags "a"
    expect count snap.counts 1 is 2
    expect (get snap.players "ada").x is 14
    expect (get snap.players "ada").y is 28
    expect get snap.flags "dark" is "true"
    expect get snap.flags "beta" is "false"
    expect contains encoded "true"
    expect (get reparsed.players "ada").x is 14
    expect get reparsed.flags "dark" is "true"
end
`
	report, err := RunChecksFromFile(src, "cast_embedded.ease")
	if err != nil {
		t.Fatalf("RunChecksFromFile failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 10 {
		t.Fatalf("unexpected report: passed=%d failed=%d\n%+v", report.Passed, report.Failed, report.Results)
	}

	snapPrefix := "def Point\n  x = 0\n  y = 0\nend\ndef Snapshot\n  tags = set of text\n  counts = bag of number\n  players = map of Point by text\n  flags = map of text by text\nend\n"
	if _, err := EvalProgram(snapPrefix+"to start\n  bad_null = '{\"tags\": [\"a\"], \"counts\": [1], \"players\": {\"ada\": null}, \"flags\": {}}' as json\n  say (bad_null as Snapshot)\nend\nstart\n", &bytes.Buffer{}); err == nil {
		t.Fatalf("expected error for bad_null as Snapshot")
	}
	if _, err := EvalProgram(snapPrefix+"to start\n  bad_set = '{\"tags\": [123], \"counts\": [1], \"players\": {}, \"flags\": {}}' as json\n  say (bad_set as Snapshot)\nend\nstart\n", &bytes.Buffer{}); err == nil {
		t.Fatalf("expected error for bad_set as Snapshot")
	}
}

func TestJSONNestingStringGrowthAndAskLineLimits(t *testing.T) {
	// 1. Deeply nested JSON (200 levels) rejected cleanly.
	deepJSON := strings.Repeat("[", 200) + "1" + strings.Repeat("]", 200)
	srcDeep := fmt.Sprintf("to start\n    x = %q as json\n    say type x\nend\nstart\n", deepJSON)
	if _, err := EvalProgram(srcDeep, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "JSON nesting exceeds 128 levels") {
		t.Fatalf("expected JSON nesting limit error, got: %v", err)
	}

	// 2. String doubling via '+' hits maxStringBytes cleanly.
	srcPlus := `
to start
    s = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
    loop over range 1 25
        s = s + s
    end
    say size s
end
start
`
	if _, err := EvalProgram(srcPlus, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Text length exceeds 50 MB limit") {
		t.Fatalf("expected string '+' limit error, got: %v", err)
	}

	// 3. String doubling via interpolation hits maxStringBytes cleanly.
	srcInterp := `
to start
    s = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
    loop over range 1 25
        s = "{s}{s}"
    end
    say size s
end
start
`
	if _, err := EvalProgram(srcInterp, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Text length exceeds 50 MB limit") {
		t.Fatalf("expected string interpolation limit error, got: %v", err)
	}

	// 4. join & replace limits.
	ev := NewEvaluator("", nil, &bytes.Buffer{})
	bigChunk := strings.Repeat("a", 26*1024*1024)
	if _, err := ev.builtinJoin([]Value{NewSequence("text", bigChunk, bigChunk), ""}, 1, 1); err == nil || !strings.Contains(err.Error(), "Text length exceeds 50 MB limit") {
		t.Fatalf("expected join limit error, got: %v", err)
	}
	if _, err := ev.builtinReplace([]Value{strings.Repeat("x", 1024*1024), "x", strings.Repeat("y", 60)}, 1, 1); err == nil || !strings.Contains(err.Error(), "Text length exceeds 50 MB limit") {
		t.Fatalf("expected replace limit error, got: %v", err)
	}

	// 5. ask line > 8 KiB (< 1 MB) succeeds; > 1 MB fails.
	srcAsk := "to start\n    v = ask \"\"\n    say size v\nend\nstart\n"
	mediumLine := strings.Repeat("a", 9*1024) + "\n"
	var outMed bytes.Buffer
	if _, err := EvalProgramWithInput(srcAsk, strings.NewReader(mediumLine), &outMed); err != nil {
		t.Fatalf("expected 9 KiB ask line to succeed, got: %v", err)
	}
	if strings.TrimSpace(outMed.String()) != "9216" {
		t.Fatalf("expected 9216, got %q", outMed.String())
	}

	tooLongLine := strings.Repeat("a", maxAskLineBytes+64) + "\n"
	if _, err := EvalProgramWithInput(srcAsk, strings.NewReader(tooLongLine), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "exceeds 1 MB limit") {
		t.Fatalf("expected >1 MB ask line error, got: %v", err)
	}
}
