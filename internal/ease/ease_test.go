package ease

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLexerAndIsNotTokens(t *testing.T) {
	src := "# comment\nto check_eq a b\n  a is not b\nend\n"
	toks, err := NewLexer(src).Tokenize()
	if err != nil {
		t.Fatalf("unexpected lexer error: %v", err)
	}
	foundIs := false
	foundNot := false
	for _, tok := range toks {
		if tok.Type == TOK_IS {
			foundIs = true
		}
		if tok.Type == TOK_NOT {
			foundNot = true
		}
	}
	if !foundIs || !foundNot {
		t.Fatalf("expected TOK_IS and TOK_NOT tokens in %+v", toks)
	}
}

func TestToWhereAndCheckBlockExecution(t *testing.T) {
	src := `
to double x returns number
  -> x * 2
end

to divide a b returns number
  -> a / b
end

test "functions"
  expect double 4 is 8
  expect double 4 is not 9
  expect divide 10 2 is 5
end

test "loops and mutability"
  factor = 3
  acc = 0
  loop over range 1 4
    acc = acc + factor
  end
  expect acc is 12
end

to start
    res = double 7
    say "result={res}"
end
start
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Total != 4 || report.Passed != 4 || report.Failed != 0 {
		t.Fatalf("unexpected check report: %+v", report)
	}

	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "result=14" {
		t.Fatalf("unexpected stdout: %q", out.String())
	}
}

func TestCheckFailureAndImmutabilityHint(t *testing.T) {
	badCheck := `
to square n returns number
  -> n * n
end

test
  expect square 3 is 10
end
`
	report, err := RunChecks(badCheck)
	if err != nil {
		t.Fatalf("RunChecks returned syntax error instead of test report: %v", err)
	}
	if report.Failed != 1 {
		t.Fatalf("expected 1 failed check, got %+v", report)
	}

	immutableAssign := `
def speed = 10
to start
    speed = 20
end
start
`
	_, err = EvalProgram(immutableAssign, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected immutability error when reassigning def constant")
	}
	if !strings.Contains(err.Error(), "Hint:") || !strings.Contains(err.Error(), "def") {
		t.Fatalf("expected beginner-friendly hint mentioning 'def', got: %v", err)
	}
}

func TestFriendlySyntaxHints(t *testing.T) {
	_, err := ParseProgram("to foo a\n  a\n")
	if err == nil {
		t.Fatal("expected syntax error on unclosed 'to' block")
	}
	if !strings.Contains(err.Error(), "end") || !strings.Contains(err.Error(), "Hint:") {
		t.Fatalf("expected helpful hint, got: %v", err)
	}
}

func TestBareAssignment(t *testing.T) {
	src := `
to start
    x = 1
    y = 0.5
    x = x + 2
    say "Sum of {x} and {y} is {x+y}"
end
start
test "bare assignment in test block"
  z = 10
  z = z + 5
  expect z is 15
end
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "Sum of 3 and 0.5 is 3.5\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
	}
	report, err := RunChecks(src)
	if err != nil || report.Passed != 1 || report.Failed != 0 {
		t.Fatalf("RunChecks failed: report=%+v err=%v", report, err)
	}
}

func TestStringInterpolation(t *testing.T) {
	src := `
def x = 1
def y = 0.5
say "Sum of {x} and {y} is {x+y}"
say "Literal \{braces\} and nested {"hi"}"
test "interpolation in assertions"
  expect "val={x + 2}" is "val=3"
end
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "Sum of 1 and 0.5 is 1.5\nLiteral {braces} and nested hi\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
	}
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 1 || report.Failed != 0 {
		t.Fatalf("expected 1 passed check, got %d passed / %d failed", report.Passed, report.Failed)
	}

	if _, err := ParseProgram("say \"unclosed {x\"\n"); err == nil {
		t.Fatal("expected error for unclosed interpolation")
	}
	if _, err := ParseProgram("say \"empty {}\"\n"); err == nil {
		t.Fatal("expected error for empty interpolation")
	}
}

func TestEntryCheckFeatures(t *testing.T) {
	src := `
to allow_entry name age returns text
    if name is not text  -> "Name muss Text sein"
    if name is ""        -> "Name darf nicht leer sein"
    if age is not number -> "Alter muss eine Zahl sein"
    if age < 18          -> "Du bist {age}. Das ist jung"
    if age > 120         -> "Ungültiges Alter"

    -> "Willkommen {name}, du darfst rein!"
end

to is_valid_vip code age returns text
    if code is not text      -> "invalid"
    if code is not "VIP2026" -> "invalid"
    if age is not number     -> "invalid"
    if age < 18              -> "invalid"

    -> "valid"
end

test
    expect allow_entry 123 25      is "Name muss Text sein"
    expect allow_entry "" 25       is "Name darf nicht leer sein"
    expect allow_entry "Max" "abc" is "Alter muss eine Zahl sein"
    expect allow_entry "Max" 16    is "Du bist 16. Das ist jung"
    expect allow_entry "Max" 150   is "Ungültiges Alter"
    expect allow_entry "Max" 25    is "Willkommen Max, du darfst rein!"

    expect is_valid_vip "VIP2026" 20 is "valid"
    expect is_valid_vip "VIP2026" 16 is "invalid"
    expect is_valid_vip "FALSCH" 25  is "invalid"
    expect is_valid_vip "VIP2026" "x" is "invalid"
end

to start
    user_name = ask "Wie heißt du?"
    user_age  = ask "Wie alt bist du?"
    if user_age is not number
        say "{user_name}: Bitte beim nächsten Mal eine Zahl eingeben."
    end
end
start
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 10 || report.Failed != 0 {
		t.Fatalf("expected 10 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	var out bytes.Buffer
	in := strings.NewReader("Max\nabc\n")
	if _, err := EvalProgramWithInput(src, in, &out); err != nil {
		t.Fatalf("EvalProgramWithInput failed: %v", err)
	}
	if !strings.Contains(out.String(), "Bitte beim nächsten Mal eine Zahl eingeben.") {
		t.Fatalf("expected top-level check message in output, got: %q", out.String())
	}
}

func TestDefAndWithRecords(t *testing.T) {
	src := `
def player
    x = 360
    speed = 400
end

to start
    greg = player with x = 10
    moved = greg with x = 20

    boss = player with
        x = 500
        speed = 150
    end

    say "{greg.x},{greg.speed}|{moved.x},{moved.speed}|{boss.x},{boss.speed}"
end
start

test
    greg_t = player with x = 10
    moved_t = greg_t with x = 20
    boss_t = player with
        x = 500
        speed = 150
    end
    expect greg_t.x is 10
    expect greg_t.speed is 400
    expect moved_t.x is 20
    expect boss_t.x is 500
    expect boss_t.speed is 150
    expect greg_t is player
    expect greg_t is not moved_t
end
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "10,400|20,400|500,150\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
	}

	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 7 || report.Failed != 0 {
		t.Fatalf("expected 7 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	typoSrc := `
def player
    x = 360
end
to start
    bad = player with speeed = 10
    say bad.x
end
`
	if _, err := EvalProgram(typoSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no field") {
		t.Fatalf("expected unknown field error, got: %v", err)
	}
}

func TestIntrospectionTraceAndFields(t *testing.T) {
	src := `
def player
    x = 360
    speed = 400
end
to start
    greg = player with x = 10
    say type greg
    say fields greg
    name = ask "Name?"
    say name
end
start
`
	var out, trace bytes.Buffer
	in := strings.NewReader("Ada\n")
	if _, err := EvalProgramWithTrace(src, in, &out, &trace); err != nil {
		t.Fatalf("EvalProgramWithTrace failed: %v", err)
	}
	wantOut := "player\n[\"x\", \"speed\"]\nName? Ada\n"
	if out.String() != wantOut {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), wantOut)
	}
	traceStr := trace.String()
	for _, expected := range []string{"[trace] parsed 1 def(s)", "waiting for stdin", "ask received \"Ada\""} {
		if !strings.Contains(traceStr, expected) {
			t.Fatalf("expected trace to contain %q, got:\n%s", expected, traceStr)
		}
	}
}

func TestUnionTypesAndBareCalls(t *testing.T) {
	src := `
def ticket = "vip" | "standard" | "none"

to check_access age pass returns text
    if pass is not ticket -> "Ungültiges Ticket"
    if age < 18           -> "Abgelehnt: zu jung"
    if pass is "none"     -> "Abgelehnt: kein Ticket"
    if pass is "vip"      -> "Willkommen in der Lounge"
    -> "Willkommen im Hauptbereich"
end

test
    expect check_access 16 "vip" is "Abgelehnt: zu jung"
    expect check_access 22 "none" is "Abgelehnt: kein Ticket"
    expect check_access 22 "standard" is "Willkommen im Hauptbereich"
    expect check_access 30 "vip" is "Willkommen in der Lounge"
    expect check_access 30 "gold" is "Ungültiges Ticket"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 5 || report.Failed != 0 {
		t.Fatalf("expected 5 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestInlineUnionFieldInDef(t *testing.T) {
	src := `
def player
    name = "Gast"
    x = 0
    hp = 100
    state = "idle" | "running" | "KO"
end

to take_damage p amount returns player
    next_hp = p.hp - amount
    if next_hp <= 0 -> p with hp = 0, state = "KO"
    -> p with hp = next_hp
end

test
    hero = player with name = "Aria", x = 10, state = "idle"
    injured = take_damage hero 35
    defeated = take_damage injured 80

    expect hero.hp is 100
    expect injured.hp is 65
    expect injured.state is "idle"
    expect defeated.hp is 0
    expect defeated.state is "KO"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 5 || report.Failed != 0 {
		t.Fatalf("expected 5 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	invalidSrc := `
def player
    state = "idle" | "running" | "KO"
end
to start
    bad = player with state = "flying"
    say bad.state
end
`
	if _, err := EvalProgram(invalidSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Invalid value") {
		t.Fatalf("expected invalid union field value error, got: %v", err)
	}
}

func TestDefConstantsAndDoActions(t *testing.T) {
	// Variant 1: flat top-level def constants + runtime assignment + ask inside to start
	src1 := `
def x = 1
def y = 0.5
to start
    say "Hello World"
    say "Sum of {x} and {y} is {x+y}"
    name = ask "Wie heißt du?"
    say "Hello, {name}"
end
start
`
	var out1 bytes.Buffer
	if _, err := EvalProgramWithInput(src1, strings.NewReader("Ada\n"), &out1); err != nil {
		t.Fatalf("variant 1 failed: %v", err)
	}
	want1 := "Hello World\nSum of 1 and 0.5 is 1.5\nWie heißt du? Hello, Ada\n"
	if out1.String() != want1 {
		t.Fatalf("variant 1 mismatch:\ngot:  %q\nwant: %q", out1.String(), want1)
	}

	// Variant 2: structured with `to start`, `say`, `add`, `ask ... as number`, `start`
	src2 := `
def x = 1
def y = 0.5

to add a b returns number
  -> a + b
end

to start
    say "Hello World"
    total = add x y
    say "Sum of {x} and {y} is {total}"

    age = ask "Wie alt bist du?" as number
    if age is not number
        say "Keine gültige Zahl."
    end
    say "Du bist {age} Jahre alt."
end

start
`
	var out2 bytes.Buffer
	if _, err := EvalProgramWithInput(src2, strings.NewReader("28\n"), &out2); err != nil {
		t.Fatalf("variant 2 failed: %v", err)
	}
	want2 := "Hello World\nSum of 1 and 0.5 is 1.5\nWie alt bist du? Du bist 28 Jahre alt.\n"
	if out2.String() != want2 {
		t.Fatalf("variant 2 mismatch:\ngot:  %q\nwant: %q", out2.String(), want2)
	}
}

func TestTypedListsAndRecordBuilder(t *testing.T) {
	src := `
def particle
    x = 0
    vx = 10
    life = 100
    state = "active" | "dead"
end

to update_particles items dt returns number
    total = size items
    -> total + dt
end

test
    empty_scores = sequence of number
    empty_cloud  = sequence of particle
    stepped = update_particles sequence of particle 1
    cloud = sequence of particle with
        x = 0, vx = 5, life = 20, state = "active"
        x = 10, vx = 2, life = 5, state = "active"
    end
    scores = sequence 10, 25, 40
    names  = sequence "Aria", "Ben", "Cid"
    sum_x = 0
    loop over cloud
        sum_x = sum_x + it.x
    end

    expect empty_scores is sequence
    expect size empty_scores is 0
    expect size empty_cloud is 0
    expect stepped is 1
    expect size cloud is 2
    expect (first cloud).vx is 5
    expect (first cloud).state is "active"
    expect (get cloud 2).x is 10
    expect (get cloud 2).life is 5
    expect scores is sequence 10, 25, 40
    expect first names is "Aria"
    expect get names 2 is "Ben"
    expect sum_x is 10
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 13 || report.Failed != 0 {
		t.Fatalf("expected 13 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	// Mixed types in `sequence` must fail
	if _, err := EvalProgram("to start\n  bad = sequence 10, \"hi\"\n  say size bad\nend\nstart\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Mixed types") {
		t.Fatalf("expected mixed types error, got: %v", err)
	}

	// Pushing wrong type into `sequence of number` must fail
	if _, err := EvalProgram("to start\n  xs = sequence of number\n  xs = append xs \"bad\"\n  say size xs\nend\nstart\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Cannot append") {
		t.Fatalf("expected append type error, got: %v", err)
	}

	// Strict field type check in `with`
	if _, err := EvalProgram("def p\n    hp = 100\nend\nto start\n    bad = p with hp = \"high\"\n    say bad.hp\nend\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Field 'p.hp' expected number, got text") {
		t.Fatalf("expected strict 'with' field type error, got: %v", err)
	}
}

func TestLegacySyntaxRejected(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"param brackets", "to add [a b]\n  a + b\nend\n"},
		{"param commas", "to add a, b\n  a + b\nend\n"},
		{"call commas", "to add a b\n  a + b\nend\nx = add 1, 2\n"},
		{"double equals", "if 1 == 1\n  say 1\nend\n"},
		{"not equals", "if 1 != 2\n  say 1\nend\n"},
		{"hyphenated is-not", "if 1 is-not 2\n  say 1\nend\n"},
		{"report keyword", "to add a b\n  report a + b\nend\n"},
		{"test colon", "test:\n  1 is 1\nend\n"},
		{"if colon", "check \"math\":\n  1 is 1\nend\n"},
		{"bracket list literal", "xs = [1, 2, 3]\n"},
		{"bracket indexing", "xs = list 1, 2\ny = xs[0]\n"},
		{"paren function call", "to add a b\n  a + b\nend\ny = add(1, 2)\n"},
		{"paren ask call", "x = ask()\n"},
		{"inline test inside function", "to greet name\n  \"Hi {name}\"\ntest\n  greet \"World\" is \"Hi World\"\nend\n"},
	}
	for _, tc := range cases {
		if tc.name == "report keyword" {
			if _, err := EvalProgram(tc.src+"x = add 1 2\n", &bytes.Buffer{}); err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
			continue
		}
		if _, err := ParseProgram(tc.src); err == nil {
			t.Fatalf("%s: expected SyntaxError, got nil for:\n%s", tc.name, tc.src)
		}
	}
}

func TestInclusiveRangeAndHeadlessScreen(t *testing.T) {
	src := `
import screen

to move_x x key returns number
    if key is "right" -> x + 6
    if key is "left"  -> x - 6
    -> x
end

to run_window returns text
    win = screen.Screen with
        width  = 800
        height = 600
        title  = "Go with ease"
        fps    = 60
    end

    pos_x = 400
    state = screen.FrameState with status = "open"

    loop over range 1 10
        if state.status is "closed" -> "Fenster geschlossen:{pos_x}"

        pos_x = move_x pos_x state.key
        current = screen.Scene with
            background = "slate"
            circles = sequence of screen.Circle with
                x = pos_x, y = 300, size = 35, color = "amber", style = "solid"
            end
            boxes = sequence of screen.Box with
                x = 120, y = 500, width = 560, height = 24, color = "emerald", style = "solid"
            end
        end

        state = screen:present win current
    end

    -> "Fertig"
end

test "inclusive range & headless screen"
    expect range 1 4 is sequence 1, 2, 3, 4
    expect run_window is "Fenster geschlossen:406"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 2 || report.Failed != 0 {
		t.Fatalf("expected 2 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestSingleLineLoopExpressions(t *testing.T) {
	src := `
to start
    loop over range 1 10 say it end
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
	}

	srcNamed := `
test "single-line loop"
    total = 0
    loop over range 1 4 total = total + it end
    expect total is 10
end
`
	report, err := RunChecks(srcNamed)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 1 || report.Failed != 0 {
		t.Fatalf("expected 1 passed check, got %+v", report)
	}
}

func TestCommaFreeFunctionCalls(t *testing.T) {
	src := `
to greet name suffix returns text
  -> "Hallo {name}{suffix}"
end

to add_three a b c returns number
  -> a + b + c
end

test "comma-free parameters and calls"
    total = 0
    loop over range 1 3 total = total + it end
    expect greet "Welt" "!" is "Hallo Welt!"
    expect greet "Welt" "" is "Hallo Welt"
    expect add_three 2 3 4 is 9
    expect total is 6
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 4 || report.Failed != 0 {
		t.Fatalf("expected 4 passed checks, got %+v", report)
	}
}

func TestUnicodeIdentifierLexer(t *testing.T) {
	tokens, err := NewLexer(`response = "ok" as ö`).Tokenize()
	if err != nil {
		t.Fatalf("Tokenize failed: %v", err)
	}
	var lastIdent Token
	for _, tok := range tokens {
		if tok.Type == TOK_IDENT {
			lastIdent = tok
		}
	}
	if lastIdent.Lexeme != "ö" {
		t.Fatalf("expected final identifier 'ö', got %+v", lastIdent)
	}
}

func TestMinusRuleAtomicLiteralVsSubtraction(t *testing.T) {
	src := `
to classify n returns text
    if n > 0 -> "positive"
    -> "non-positive"
end

to get_count returns number
  -> 10
end

to negate x returns number
  -> -x
end
to add a b returns number
  -> a + b
end

test "atomic negative literal vs binary subtraction"
    a = 10
    expect classify -2 is "non-positive"
    expect classify -0.5 is "non-positive"
    expect add 10 -4 is 6
    expect range -2 1 is sequence -2, -1, 0, 1
    expect get_count - 2 is 8
    expect a - 2 is 8
    expect negate 5 is -5
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 7 || report.Failed != 0 {
		t.Fatalf("expected 7 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	wantHint := "Put spaces around '-' for subtraction (e.g. 'x - 2'); '-2' without a space is parsed as a negative number argument."
	missingSpaceCases := []struct {
		name string
		src  string
	}{
		{"literal_sub", "3-2\n"},
		{"var_sub", "x = 10\ny = x-2\n"},
		{"paren_expr_sub", "(1+2)-3\n"},
		{"inside_parens", "x = 10\ny = (x-2)\n"},
		{"inside_interp", "x = 10\nsay \"val={x-2}\"\n"},
		{"inside_check_header", "x = 10\nif x-2 > 0 -> 1\n"},
	}
	for _, tc := range missingSpaceCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(tc.src)
			if err == nil || !strings.Contains(err.Error(), wantHint) {
				t.Fatalf("expected hint %q for %s, got: %v", wantHint, tc.name, err)
			}
		})
	}
}

func TestRawSingleQuotedStrings(t *testing.T) {
	src := `
test "raw single quotes preserve braces and backslashes literally"
    raw_json = '{"id": 7, "msg": "hi\n{not_interp}"}'
    expect raw_json is "\{\"id\": 7, \"msg\": \"hi\\n\{not_interp\}\"\}"
    expect '{x}' is "\{x\}"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 2 || report.Failed != 0 {
		t.Fatalf("expected 2 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	if _, err := ParseProgram("bad = 'unterminated\n"); err == nil || !strings.Contains(err.Error(), "Unterminated raw string literal") {
		t.Fatalf("expected Unterminated raw string literal error, got: %v", err)
	}
}

func TestErrorBlockRemoved(t *testing.T) {
	src := `
test "error block syntax is rejected"
    expect 10 / 0 ->
        expect error.message is "Division by zero"
    end
end
`
	if _, err := RunChecks(src); err == nil || !strings.Contains(err.Error(), "removed from Ease") {
		t.Fatalf("expected SyntaxError for removed error block, got: %v", err)
	}
}

func TestModuloFloatAndZero(t *testing.T) {
	src := `
test "float modulo and modulo by zero"
    expect 5 % 0.5 is 0
    expect 5.5 % 2 is 1.5
    expect 10 % 3 is 1
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 3 || report.Failed != 0 {
		t.Fatalf("expected 3 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
	for _, zeroSrc := range []string{"say (1 / 0)\n", "say (5 % 0)\n", "say (5 % 0.0)\n"} {
		if _, zErr := EvalProgram(zeroSrc, &bytes.Buffer{}); zErr == nil || !strings.Contains(zErr.Error(), "zero") {
			t.Fatalf("expected division/modulo by zero error for %q, got %v", zeroSrc, zErr)
		}
	}
}

func TestFormatValueLargeIntegersNoInt64Overflow(t *testing.T) {
	two63 := math.Ldexp(1, 63) // 9223372036854775808 (exact in float64, overflows int64)
	if got := FormatValue(two63); got != "9223372036854775808" {
		t.Fatalf("FormatValue(2^63) = %q, want %q", got, "9223372036854775808")
	}
	negZero := math.Copysign(0, -1)
	if got := FormatValue(negZero); got != "0" {
		t.Fatalf("FormatValue(-0.0) = %q, want %q", got, "0")
	}
	if got := FormatValue(-10000000000.0 * 1000000000.0); got != "-10000000000000000000" {
		t.Fatalf("FormatValue(-1e19) = %q, want %q", got, "-10000000000000000000")
	}

	src := `
test "large integer floats format without int64 overflow"
    n = 9223372036854775808
    expect n as text is "9223372036854775808"
    expect "{n}" is "9223372036854775808"
    big = 10000000000 * 1000000000
    expect big as text is "10000000000000000000"
    neg_big = -big
    expect neg_big as text is "-10000000000000000000"
    expect (-0.0) as text is "0"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 5 || report.Failed != 0 {
		t.Fatalf("expected 5 passed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}
}

func TestInterpStringErrorLineAndColOffset(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantSub  string
		wantLine int
		wantCol  int
	}{
		{
			name: "division by zero inside interpolation",
			src: `to start
a = 1
b = 2
c = 3
say "{a}{b}{c} result={10 / 0}"
end
start
`,
			wantSub:  "Division by zero",
			wantLine: 5,
			wantCol:  27,
		},
		{
			name: "non-atomic record interpolated on later line",
			src: `def hero
    hp = 100
end
to start
say "hero={hero}"
end
start
`,
			wantSub:  "Cannot interpolate hero into text",
			wantLine: 5,
			wantCol:  12,
		},
		{
			name: "unknown variable inside interpolation",
			src: `to start
x = 1
y = 2
say "{x}{y} val={missing_var}"
end
start
`,
			wantSub:  `Unknown variable "missing_var"`,
			wantLine: 4,
			wantCol:  18,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := EvalProgram(tc.src, &out)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			var easeErr *EaseError
			if !errors.As(err, &easeErr) {
				t.Fatalf("expected *EaseError, got %T: %v", err, err)
			}
			if easeErr.Line != tc.wantLine || easeErr.Col != tc.wantCol {
				t.Fatalf("position mismatch for %s: got line %d col %d, want line %d col %d\nerr:\n%v",
					tc.name, easeErr.Line, easeErr.Col, tc.wantLine, tc.wantCol, err)
			}
			if !strings.Contains(easeErr.Message, tc.wantSub) {
				t.Fatalf("expected message containing %q, got %q", tc.wantSub, easeErr.Message)
			}
		})
	}
}

func TestForLoopNoImplicitFieldInjectionAndTailoredHint(t *testing.T) {
	// 1. Outer `vx = 100` and function parameter `vx` must NOT be shadowed by record field `vx = 5` inside `for ps ... end`.
	src := `
def particle
    vx = 0
end

to check_param_and_field vx items returns number
    outer_seen = 0
    field_seen = 0
    loop over items
        if vx is not 100 -> -1
        if it.vx is not 5 -> -2
        outer_seen = vx
        field_seen = it.vx
    end
    -> outer_seen * 10 + field_seen
end

test "no implicit field injection in loop"
    vx = 100
    p = particle with vx = 5
    ps = sequence of particle
    ps = append ps p
    outer_seen = 0
    field_seen = 0
    loop over ps
        outer_seen = vx
        field_seen = it.vx
    end
    expect outer_seen is 100
    expect field_seen is 5
    expect check_param_and_field 100 ps is 1005
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 3 {
		t.Fatalf("expected 3 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}

	// 2. Accessing an undefined bare field `vx` inside `loop over ps` produces a tailored error pointing to `it.vx`.
	missingFieldSrc := `
def particle
    vx = 0
end

to start
    p = particle with vx = 5
    ps = sequence of particle
    ps = append ps p

    loop over ps
        say "{vx}"
    end
end
start
`
	_, err = EvalProgram(missingFieldSrc, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected RuntimeError for bare record field access inside 'loop', got nil")
	}
	full := err.Error()
	for _, want := range []string{"Unknown variable \"vx\"", "it.vx", "particle"} {
		if !strings.Contains(full, want) {
			t.Fatalf("expected %q in tailored loop error, got:\n%s", want, full)
		}
	}
}

func TestLargeInputsAndResourceLimitsIssue13(t *testing.T) {
	// 1. Huge `range 1 1000000000` must fail with RuntimeError instead of Go OOM.
	_, err := EvalProgram("to start\n  xs = range 1 1000000000\n  say size xs\nend\nstart\n", &bytes.Buffer{})
	var easeErr *EaseError
	if !errors.As(err, &easeErr) || easeErr.Stage != "RuntimeError" || !strings.Contains(easeErr.Message, "range too large") {
		t.Fatalf("expected RuntimeError 'range too large', got: %v", err)
	}

	// Huge bounds beyond int64 range must also fail cleanly.
	_, err = EvalProgram("to start\n  xs = range 1 100000000000000000000\n  say size xs\nend\nstart\n", &bytes.Buffer{})
	if !errors.As(err, &easeErr) || !strings.Contains(easeErr.Message, "range too large") {
		t.Fatalf("expected RuntimeError 'range too large' for huge float bound, got: %v", err)
	}

	// 2. 200,000 nested `(` in source must fail with SyntaxError instead of stack overflow.
	nested := "say " + strings.Repeat("(", 200_000) + "1" + strings.Repeat(")", 200_000) + "\n"
	_, err = ParseProgram(nested)
	if !errors.As(err, &easeErr) || easeErr.Stage != "SyntaxError" || !strings.Contains(easeErr.Message, "Nesting deeper than") {
		t.Fatalf("expected SyntaxError 'Nesting deeper than ...', got: %v", err)
	}

	// 3. Unbounded HTTP response body (>10 MB) must be capped cleanly without unbounded memory read.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		chunk := bytes.Repeat([]byte("A"), 1024*1024)
		for range 12 {
			_, _ = w.Write(chunk)
		}
	}))
	defer srv.Close()

	httpSrc := fmt.Sprintf(`
import network
step "s"
  n = network.network with url = %q, timeout = 5
  body = network:fetch n "/big"
  req = network.http_request with method = "GET", url = "%s/big", timeout = 5
end
`, srv.URL, srv.URL)
	prog, err := ParseProgram(httpSrc)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator("", prog, &bytes.Buffer{})
	defer ev.Close()
	if _, execErr := ev.ExecStatements(prog.Body, ev.global); execErr != nil {
		t.Fatalf("ExecStatements failed: %v", execErr)
	}
	bodyVal, _ := ev.global.Lookup("body")
	if bodyVal != "" {
		t.Fatalf("expected empty body for oversized response, got %d bytes", len(FormatValue(bodyVal)))
	}
	reqBigVal, _ := ev.global.Lookup("req")
	respRec, err := ev.execHTTPCall(reqBigVal.(*RecordValue), 1, 1)
	if err != nil {
		t.Fatalf("execHTTPCall(/big) failed: %v", err)
	}
	if respRec.Fields["body"] != "" {
		t.Fatalf("expected empty body for oversized response, got %d bytes", len(FormatValue(respRec.Fields["body"])))
	}
	if !strings.Contains(FormatValue(respRec.Fields["error"]), "exceeds 10 MB limit") {
		t.Fatalf("expected HTTP size limit error, got %q", respRec.Fields["error"])
	}

	// 4. Unopted-in ./std/<name>.ease in working directory must NOT silently override embedded stdlib.
	tmpDir := t.TempDir()
	stdDir := filepath.Join(tmpDir, "std")
	if mkErr := os.MkdirAll(stdDir, 0755); mkErr != nil {
		t.Fatalf("mkdir std: %v", mkErr)
	}
	customMod := "def poisoned\n    flag = \"override\"\nend\n"
	if wErr := os.WriteFile(filepath.Join(stdDir, "network.ease"), []byte(customMod), 0644); wErr != nil {
		t.Fatalf("write override module: %v", wErr)
	}
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if chErr := os.Chdir(tmpDir); chErr != nil {
		t.Fatalf("chdir: %v", chErr)
	}
	defer func() { _ = os.Chdir(oldWd) }()

	// Without EASE_STD, the poisoned disk file must be ignored.
	t.Setenv("EASE_STD", "")
	pEmbedded, err := ParseProgram("import network\nto start\n  n = network.network with url = \"https://example.test\"\n  say n.url\nend\n")
	if err != nil || len(pEmbedded.Imports) == 0 || pEmbedded.Imports[0].ModuleProg == nil || len(pEmbedded.Imports[0].ModuleProg.Defs) == 0 {
		t.Fatalf("expected embedded network stdlib to load cleanly, got err=%v", err)
	}
	for _, d := range pEmbedded.Imports[0].ModuleProg.Defs {
		if d.Name == "poisoned" {
			t.Fatalf("unexpectedly loaded ./std/network.ease without EASE_STD opt-in")
		}
	}

	// With EASE_STD=1, disk override is honored explicitly.
	t.Setenv("EASE_STD", "1")
	pOverride, err := ParseProgram("import network\nto start\n  x = network.poisoned with flag = \"ok\"\n  say x.flag\nend\n")
	if err != nil {
		t.Fatalf("expected EASE_STD=1 to load ./std/network.ease override, got err=%v", err)
	}
	if _, err := EvalProgram("import network\nto start\n  x = network.poisoned with flag = \"ok\"\n  say x.flag\nend\nstart\n", &bytes.Buffer{}); err != nil {
		t.Fatalf("expected EvalProgram with EASE_STD=1 override to succeed, got: %v", err)
	}
	_ = pOverride
}

func TestFunctionScopingReadOnlyGlobalsBlockScopeAndNoIf(t *testing.T) {
	// 1. Function local assignment does not overwrite outer variables, and reading def constants works.
	src := `
def tax_rate = 0.2

to sum_to n returns number
    total = 0
    loop over range 1 n
        total = total + it
    end
    -> total
end

to with_tax price returns number
  -> price + (price * tax_rate)
end

to start
    total = 100
    say sum_to 3
    say total
    say with_tax 10
end

start
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("expected valid scoping program, got error: %v", err)
	}
	if got, want := strings.TrimSpace(out.String()), "6\n100\n12"; got != want {
		t.Fatalf("unexpected output: got %q, want %q", got, want)
	}

	// 2. Attempting to read a step variable inside a function raises TypeError.
	readStepSrc := `
to bump returns number
    -> counter + 1
end
step "init"
    counter = 0
end
`
	if _, err := EvalProgram(readStepSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Cannot access step variable "counter" inside 'to bump'`) {
		t.Fatalf("expected step variable isolation error, got: %v", err)
	}

	// 4. Block scope in check effect block keeps newly assigned variables local to the branch.
	checkArrowLeakSrc := `
to describe x returns text
    if x > 0
        r = "pos"
    end
    -> "got {r}"
end
say describe 1
`
	if _, err := EvalProgram(checkArrowLeakSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Unknown variable "r"`) {
		t.Fatalf("expected block-scoped r inside check effect block to be unknown outside, got: %v", err)
	}

	checkElseLeakSrc := `
to describe x returns text
    if x > 0
        r = "pos"
    else
        r = "non-pos"
    end
    -> "got {r}"
end
say describe 0
`
	if _, err := EvalProgram(checkElseLeakSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Unknown variable "r"`) {
		t.Fatalf("expected block-scoped r inside check else to be unknown outside, got: %v", err)
	}

	// Updating a pre-declared local variable inside check effect block works.
	checkUpdateLocalSrc := `
to describe x returns text
    r = "non-pos"
    if x > 0
        r = "pos"
    end
    -> "got {r}"
end
say describe 1
`
	var out2 bytes.Buffer
	if _, err := EvalProgram(checkUpdateLocalSrc, &out2); err != nil {
		t.Fatalf("expected pre-declared local update inside check to succeed, got: %v", err)
	}
	if got := strings.TrimSpace(out2.String()); got != "got pos" {
		t.Fatalf("unexpected output: got %q, want %q", got, "got pos")
	}

	// 5. Reassigning a function parameter is rejected statically at ParseProgram time.
	paramReassignSrc := `
to inc n
    n = n + 1
    -> n
end
say inc 1
`
	if _, err := ParseProgram(paramReassignSrc); err == nil || !strings.Contains(err.Error(), `Cannot reassign function parameter "n"`) {
		t.Fatalf("expected static parameter reassignment TypeError, got: %v", err)
	}

	// 6. 'if ... end' is removed from Ease.
	ifStmtSrc := `
to f x
    if x > 0
        "pos"
    end
end
`
	if _, err := ParseProgram(ifStmtSrc); err == nil {
		t.Fatalf("expected 'if ... end' to fail parsing after removal")
	}
}

func TestIssue8CheckFormsArrowSemanticsAndTopLevelValueError(t *testing.T) {
	// 1. Parse-time rejection of unclosed effect check and bare rules inside verdict table.
	bareSingle := "to start\n  x = 1\n  if x > 0\n"
	if _, err := ParseProgram(bareSingle); err == nil || !strings.Contains(err.Error(), "'if' block is missing 'end'") {
		t.Fatalf("expected parse error for unclosed check effect block, got: %v", err)
	}

	bareBlock := "to start\n  x = 1\n  if\n    x > 0\n  end\nend\n"
	if _, err := ParseProgram(bareBlock); err == nil || !strings.Contains(err.Error(), "Expected condition expression after 'if'") {
		t.Fatalf("expected parse error for bare check verdict block, got: %v", err)
	}

	// 2. Arrow semantics in functions & loops vs effect blocks:
	//    - `-> <expr>` returns from the entire function (even inside loops)
	//    - `check <cond> ... end` effect block runs statements and continues to next iteration/line
	arrowLoopSrc := `
to count_a words returns number
    cnt = 0
    loop over words
        if it is "a"
            cnt = cnt + 1
        end
    end
    -> cnt
end

to first_big xs returns number
    loop over xs
        if it > 1 -> it
    end
    -> 0
end

to start
    words = sequence "a", "b", "a"
    nums = sequence 1, 2, 3
    say count_a words
    say first_big nums
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(arrowLoopSrc, &out); err != nil {
		t.Fatalf("expected arrow loop program to succeed, got: %v", err)
	}
	if got, want := strings.TrimSpace(out.String()), "2\n2"; got != want {
		t.Fatalf("unexpected output: got %q, want %q", got, want)
	}

	// 3. Top-level value after `->` is rejected statically (both when true and when false).
	for _, xVal := range []string{"1", "0"} {
		topValSrc := "step \"s\"\n  x = " + xVal + "\n  if x > 0 -> \"A\"\nend\n"
		if _, err := EvalProgram(topValSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Cannot use '-> <value>' at top level") {
			t.Fatalf("expected top-level check value error (x=%s), got: %v", xVal, err)
		}
	}

	// Effect block inside to start works cleanly.
	var topOut bytes.Buffer
	if _, err := EvalProgram("to start\n  x = 1\n  if x > 0\n    say \"ok\"\n  end\nend\nstart\n", &topOut); err != nil {
		t.Fatalf("expected top-level check effect block to succeed, got: %v", err)
	}
	if got := strings.TrimSpace(topOut.String()); got != "ok" {
		t.Fatalf("unexpected top-level output: got %q, want %q", got, "ok")
	}
}

func TestHardeningEvalRepeatHTTPPoolingScreenCloseAndListDefaults(t *testing.T) {
	// 1. Loop range limit (Finding 2 / maxListSize)
	_, err := EvalProgram("to start\n    loop over range 1 1000001\n        say it\n    end\nend\nstart\n", &bytes.Buffer{})
	var easeErr *EaseError
	if err == nil || !errors.As(err, &easeErr) || easeErr.Stage != "RuntimeError" || !strings.Contains(easeErr.Message, "range too large") {
		t.Fatalf("expected RuntimeError for oversized loop range, got: %v", err)
	}

	// 2. Shared http.Client connection pooling & per-request timeout (Finding 3)
	var newConns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(150 * time.Millisecond)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	httpSrc := fmt.Sprintf(`
import network
to start
  n = network.network with url = %q, timeout = 2
  a = network:fetch n "/fast"
  b = network:fetch n "/fast"
  c = network:fetch n "/fast"
  say "{a}-{b}-{c}"
end
start
`, srv.URL)
	var httpOut bytes.Buffer
	if _, httpErr := EvalProgram(httpSrc, &httpOut); httpErr != nil {
		t.Fatalf("expected pooled HTTP calls to succeed, got: %v", httpErr)
	}
	if got := strings.TrimSpace(httpOut.String()); got != "ok-ok-ok" {
		t.Fatalf("unexpected HTTP output: got %q, want %q", got, "ok-ok-ok")
	}
	if conns := newConns.Load(); conns != 1 {
		t.Fatalf("expected HTTP keep-alive connection reuse (1 connection), got %d", conns)
	}

	timeoutSrc := fmt.Sprintf(`
import network
step "s"
  n = network.network with url = %q, timeout = 0.03
  body = network:fetch n "/slow"
  req = network.http_request with method = "GET", url = %q, timeout = 0.03
end
`, srv.URL, srv.URL+"/slow")
	timeoutProg, err := ParseProgram(timeoutSrc)
	if err != nil {
		t.Fatalf("ParseProgram(timeoutSrc) failed: %v", err)
	}
	timeoutEv := NewEvaluator(timeoutSrc, timeoutProg, &bytes.Buffer{})
	defer timeoutEv.Close()
	if _, execErr := timeoutEv.ExecStatements(timeoutProg.Body, timeoutEv.global); execErr != nil {
		t.Fatalf("expected timeout network:fetch to return empty string cleanly, got: %v", execErr)
	}
	reqVal, _ := timeoutEv.global.Lookup("req")
	rRec, err := timeoutEv.execHTTPCall(reqVal.(*RecordValue), 1, 1)
	if err != nil {
		t.Fatalf("expected timeout execHTTPCall to return error record cleanly, got: %v", err)
	}
	errStr := FormatValue(rRec.Fields["error"])
	if !strings.Contains(errStr, "deadline exceeded") && !strings.Contains(errStr, "context") {
		t.Fatalf("expected context deadline error in response.error, got: %q", errStr)
	}

	// 3. screenSession.close() waits cleanly without deadlocking if exited or non-ticking (Finding 4)
	sessExited := &screenSession{
		game:   &screenGame{doneCh: make(chan struct{})},
		exited: make(chan struct{}),
	}
	go func() {
		<-sessExited.game.doneCh
		close(sessExited.exited)
	}()
	done := make(chan struct{})
	go func() {
		sessExited.close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatalf("screenSession.close() blocked unexpectedly when exited closed")
	}

	// 4. Default lists (and nested records inside lists) are cloned per record instance (Finding 7)
	listDefaultSrc := `
def pt
    x = 0
end
def pouch
    items = sequence 1, 2
    pts = sequence pt
end
to start
    b1 = pouch with items = pouch.items
    b2 = pouch with items = pouch.items
    items1 = append b1.items 3
    say "{size items1}-{size b2.items}-{size pouch.items}"
end
start
`
	var listOut bytes.Buffer
	if _, listErr := EvalProgram(listDefaultSrc, &listOut); listErr != nil {
		t.Fatalf("expected default list isolation program to succeed, got: %v", listErr)
	}
	if got := strings.TrimSpace(listOut.String()); got != "3-2-2" {
		t.Fatalf("expected isolated list lengths 3-2-2, got %q", got)
	}

	// Also verify nested record inside default list is instantiated (IsPrototype == false).
	prog, err := ParseProgram("def pt\n    x = 0\nend\ndef pouch\n    pts = sequence pt\nend\nstep \"s\"\n    b = pouch with pts = pouch.pts\nend\n")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	ev := NewEvaluator("", prog, &bytes.Buffer{})
	defer ev.Close()
	if _, err := ev.ExecStatements(prog.Body, ev.global); err != nil {
		t.Fatalf("exec failed: %v", err)
	}
	bVal, ok := ev.global.Lookup("b")
	if !ok {
		t.Fatalf("missing variable b")
	}
	bRec := bVal.(*RecordValue)
	ptsList := bRec.Fields["pts"].(*SequenceValue)
	if ptsList.Len() != 1 || ptsList.At(0).(*RecordValue).IsPrototype {
		t.Fatalf("expected nested record inside default sequence to be instantiated (IsPrototype=false)")
	}
}

func TestUnifiedLoopItIndexBreakEndAndDynamicIndexing(t *testing.T) {
	// 1. it.index (1-based) on range and records, plus dynamic indexing xs.(expr) & Fibonacci with `-> end`
	happySrc := `
def item
    label = ""
end

to start
    items = sequence of item with
        label = "a"
        label = "b"
    end

    loop over items
        say "{it.index}:{(get items it.index).label}"
    end

    # Fibonacci with loop range 1 100, seq.(it.index - 1), and check -> end
    seq = sequence 0, 1
    loop over range 1 100
        if it.index <= 2
            say "seed:{get seq it.index}"
        else
            next = (get seq (it.index - 1)) + (get seq (it.index - 2))
            if next > 25 -> stop
            seq = append seq next
        end
    end
    say size seq
    say get seq size seq
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(happySrc, &out); err != nil {
		t.Fatalf("expected happy loop program to succeed, got: %v", err)
	}
	want := "1:a\n2:b\nseed:0\nseed:1\n9\n21"
	if got := strings.TrimSpace(out.String()); got != want {
		t.Fatalf("unexpected output:\ngot:  %q\nwant: %q", got, want)
	}

	// 2. check -> end exits ONLY innermost loop (not enclosing `to` function or outer loop)
	nestedAndFnSrc := `
to find_first_over limit xs returns number
    found = -1
    loop over xs
        if it <= limit
            say "small:{it}"
        else
            found = it
            if it > 0 -> stop
        end
    end
    -> found + 100
end

to start
    xs_in = sequence 1, 8, 12
    say find_first_over 5 xs_in

    pairs = sequence of text
    loop over range 1 2
        outer = it
        loop over range 10 12
            if it is 11 -> stop
            pairs = append pairs "{outer}:{it}:{it.index}"
        end
    end
    say size pairs
    say first pairs
    say get pairs 2
end
start
`
	var out2 bytes.Buffer
	if _, err := EvalProgram(nestedAndFnSrc, &out2); err != nil {
		t.Fatalf("expected nested loop & check -> end in function to succeed, got: %v", err)
	}
	want2 := "small:1\n108\n2\n1:10:1\n2:10:1"
	if got := strings.TrimSpace(out2.String()); got != want2 {
		t.Fatalf("unexpected nested output:\ngot:  %q\nwant: %q", got, want2)
	}

	// 3. Negative tests: loop 3, loop x in xs, for, repeat, -> end outside loop, def field named index
	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "loop scalar number",
			src:  "to start\n  loop over 3\n    say it\n  end\nend\n",
			want: "requires a",
		},
		{
			name: "loop scalar text",
			src:  "to start\n  loop over \"abc\"\n    say it\n  end\nend\n",
			want: "requires a",
		},
		{
			name: "loop named var",
			src:  "to start\n  xs = sequence 1, 2\n  loop x over xs\n    say x\n  end\nend\n",
			want: "Named loop variables like 'loop x over ...' are not supported",
		},
		{
			name: "legacy for",
			src:  "to start\n  xs = sequence 1\n  for xs do\n    say it\n  end\nend\n",
			want: "'for' loops were removed; use 'loop over' instead",
		},
		{
			name: "legacy repeat",
			src:  "to start\n    repeat 3\n        say 1\n    end\nend\n",
			want: "'repeat' loops were removed; use 'loop over range' instead",
		},
		{
			name: "arrow stop at top level",
			src:  "to start\n    x = 1\n    if x > 0 -> stop\nend\n",
			want: "'-> stop' can only be used inside a 'loop', 'loop over', or 'take' block",
		},
		{
			name: "arrow end in value-returning function",
			src:  "to f x\n    if x > 0 -> end\n    -> x\nend\n",
			want: "Cannot use '-> end' inside value-returning function 'f'",
		},
		{
			name: "def field named index",
			src:  "def bad\n    index = 0\nend\n",
			want: "reserved for 'it.index'",
		},
		{
			name: "reassign it inside loop",
			src:  "to start\n    loop over range 1 3\n        it = 99\n        say it\n    end\nend\nstart\n",
			want: "Cannot reassign constant \"it\"",
		},
	}
	for _, tc := range negCases {
		_, err := EvalProgram(tc.src, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got: %v", tc.name, tc.want, err)
		}
	}
}

func TestArityPrefixCallsAndNoDo(t *testing.T) {
	happySrc := `
def user
    id   = 0
    name = "Guest"
end

say greet "Ada"

to greet name returns text
  -> "Hi {name}"
end

to ping returns text
  -> "pong"
end

to add a b returns number
  -> a + b
end

to sum_squares xs returns number
    total = 0
    loop over xs
        total = total + (it * it)
    end
    -> total
end

to fib n returns number
    if n <= 1 -> n
    -> fib (n - 1) + fib (n - 2)
end

to start
    say ping
    say add (1 + 2) 3
    say sum_squares range 1 5
    say fib 7
    raw = '{"id": 1, "name": "Ada"}'
    decoded_u = raw as json
    u = decoded_u as user
    say u.name
    loop over range 1 3 say it end
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(happySrc, &out); err != nil {
		t.Fatalf("expected arity prefix program to succeed, got: %v", err)
	}
	want := "Hi Ada\npong\n6\n55\n13\nAda\n1\n2\n3\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), want)
	}

	// Fixed arity 1 for ask ""
	var askOut bytes.Buffer
	val, err := EvalProgramWithInput("to start\n  ans = ask \"\"\n  say ans\nend\nstart\n", strings.NewReader("hello\n"), &askOut)
	if err != nil {
		t.Fatalf("ask \"\" failed: %v", err)
	}
	_ = val
	if askOut.String() != "hello\n" {
		t.Fatalf("expected 'hello\\n', got %q", askOut.String())
	}

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "unknown prefix identifier do",
			src:  "to add a b\n  a + b\nend\nx = do add 2 3\n",
			want: "SyntaxError",
		},
		{
			name: "too few arguments",
			src:  "to add a b\n  a + b\nend\nx = add 2\n",
			want: "Function 'add' expects 2 argument(s), got 1",
		},
		{
			name: "ask without argument",
			src:  "x = ask\n",
			want: "Function 'ask' expects 1 argument(s), got 0",
		},
		{
			name: "var collides with function",
			src:  "to add a b returns number\n  -> a + b\nend\nadd = 5\n",
			want: "Cannot name variable \"add\" the same as a 'to' function",
		},
		{
			name: "var collides with builtin",
			src:  "count = 0\n",
			want: "Cannot name variable \"count\" the same as a built-in function",
		},
		{
			name: "var collides with builtin before later read",
			src:  "count = 5\nsay \"{count}\"\n",
			want: "TypeError at line 2",
		},
		{
			name: "param collides with builtin before later read",
			src:  "to f type\n  if type is \"a\" -> 1\n  -> 0\nend\n",
			want: "TypeError at line 1",
		},
		{
			name: "func collides with builtin",
			src:  "to size x\n  -> x\nend\n",
			want: "Cannot define function \"size\": it conflicts with a built-in function",
		},
		{
			name: "param collides with function",
			src:  "to add a b returns number\n  -> a + b\nend\nto f add returns number\n  -> 1\nend\n",
			want: "Cannot name parameter \"add\" the same as a 'to' function",
		},
	}
	for _, tc := range negCases {
		if _, pErr := ParseProgram(wrapDomainCase(tc.src)); pErr == nil || !strings.Contains(pErr.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got: %v", tc.name, tc.want, pErr)
		}
	}
}

func TestVectorArithmeticAppendAndAggregations(t *testing.T) {
	happySrc := `
to start
    prices = sequence 10, 20, 30
    shipping = sequence 5, 5, 10
    totals = prices * 2 + shipping
    say totals
    say 100 - (sequence 10, 25)
    say (sequence 10, 20) / (sequence 2, 5)
    say (sequence 10, 7) % (sequence 3, 4)

    seq = sequence 1, 1
    loop over range 1 3
        next = (last seq) + (get seq ((size seq) - 1))
        seq = append seq next
    end
    say seq
    say concat (sequence 1, 2) (sequence 3, 4)

    say sum prices
    say sum (sequence of number)
    say avg prices

    unsorted_nums = sequence 3, 1, 2
    sorted_nums = sort unsorted_nums
    say sorted_nums
    say unsorted_nums

    unsorted_words = sequence "c", "a", "b"
    say sort unsorted_words

    # Typecheck inference for vectorized arithmetic and loop over result
    scaled = (sequence 1, 2) * 3
    loop over scaled
        say it
    end
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(happySrc, &out); err != nil {
		t.Fatalf("expected vector arithmetic program to succeed, got: %v", err)
	}
	want := "[25, 45, 70]\n[90, 75]\n[5, 4]\n[1, 3]\n[1, 1, 2, 3, 5]\n[1, 2, 3, 4]\n60\n0\n20\n[1, 2, 3]\n[3, 1, 2]\n[\"a\", \"b\", \"c\"]\n3\n6\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), want)
	}

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "length mismatch",
			src:  "say (sequence 1, 2) + (sequence 3, 4, 5)\n",
			want: "Sequence length mismatch",
		},
		{
			name: "division by zero in vector",
			src:  "say (sequence 10, 20) / (sequence 2, 0)\n",
			want: "Division by zero",
		},
		{
			name: "modulo by zero in broadcast",
			src:  "say (sequence 10, 20) % 0\n",
			want: "Modulo by zero",
		},
		{
			name: "plus on text lists",
			src:  "say (sequence \"a\") + (sequence \"b\")\n",
			want: "Use 'concat xs ys'",
		},
		{
			name: "plus on list and text",
			src:  "say (sequence \"a\") + \"b\"\n",
			want: "Cannot use '+'",
		},
		{
			name: "append element type mismatch",
			src:  "say append (sequence 1, 2) \"bad\"\n",
			want: "Cannot append text into sequence of number",
		},
		{
			name: "concat sequence type mismatch",
			src:  "say concat (sequence 1, 2) (sequence \"a\", \"b\")\n",
			want: "Cannot concat sequence of number with sequence of text",
		},
		{
			name: "avg on empty sequence",
			src:  "say avg (sequence of number)\n",
			want: "Cannot compute average of an empty sequence",
		},
		{
			name: "sum on text sequence",
			src:  "say sum (sequence \"a\", \"b\")\n",
			want: "sum requires a",
		},
		{
			name: "sort on record sequence",
			src:  "def p\n  x = 0\nend\nto start\n  xs = sequence of p with\n    x = 1\n  end\n  say sort xs\nend\nstart\n",
			want: "sort requires a homogeneous sequence of numbers or text",
		},
		{
			name: "unknown function push",
			src:  "say push (sequence 1, 2) 3\n",
			want: "SyntaxError",
		},
	}
	for _, tc := range negCases {
		if _, err := EvalProgram(tc.src, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got: %v", tc.name, tc.want, err)
		}
	}
}

func TestDataDrivenTestsErrorBlocksAndFailureFormat(t *testing.T) {
	happySrc := `
def div_case
    a = 0
    b = 0
end

def DivResult = number | "division_by_zero"

to safe_div a b returns DivResult
  if b is 0 -> "division_by_zero"
  -> a / b
end

test "data-driven rules and domain errors"
    a = 10
    b = 3
    expect a - b >= 0
    expect a + b <= 20
    expect safe_div 10 2 is 5
    expect safe_div 1 0 is "division_by_zero"

    cases = sequence of div_case with
        a = 10, b = 2
        a = 1, b = 0
    end

    c1 = get cases 1
    expect c1.a >= 1
    expect c1.b >= 0
end
`
	report, err := RunChecks(happySrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.TestBlocks != 1 || report.Failed != 0 || report.Passed != 6 {
		t.Fatalf("expected 1 test block, 6 passed / 0 failed, got blocks=%d passed=%d failed=%d:\n%+v",
			report.TestBlocks, report.Passed, report.Failed, report.Results)
	}

	// Verify exact FAIL formatting with block context chain, variables, and soft assertions.
	failSrc := `def div_case
    a = 0
    b = 0
end

to safe_div a b returns number
    # native division by zero
    -> a / b
end

test "Calculator rules"
    a = 150
    b = 170
    expect a + b <= 299
    expect a + b is 320
end

test "Error handling"
    cases = sequence of div_case with
        a = 1, b = 0
    end
    c0 = first cases
    expect safe_div c0.a c0.b is 1
end
`
	failReport, err := RunChecks(failSrc)
	if err != nil {
		t.Fatalf("RunChecks(failSrc) failed: %v", err)
	}
	if failReport.TestBlocks != 2 || failReport.Passed != 1 || failReport.Failed != 2 {
		t.Fatalf("expected 2 blocks, 1 passed / 2 failed (soft asserts), got blocks=%d passed=%d failed=%d",
			failReport.TestBlocks, failReport.Passed, failReport.Failed)
	}

	var failedOutputs []string
	for _, r := range failReport.Results {
		if !r.Passed {
			failedOutputs = append(failedOutputs, FormatFailure(r, "tests/discount.ease", failSrc))
		}
	}
	if len(failedOutputs) != 2 {
		t.Fatalf("expected 2 formatted failures, got %d", len(failedOutputs))
	}

	wantFirst := "FAIL  test \"Calculator rules\" (tests/discount.ease:14)\n" +
		"  11 | test \"Calculator rules\"\n" +
		"   . |     ...\n" +
		"  14 |     expect a + b <= 299\n" +
		"     |     -> a = 150, b = 170 (320 <= 299)\n"
	if failedOutputs[0] != wantFirst {
		t.Fatalf("first failure format mismatch:\ngot:\n%s\nwant:\n%s", failedOutputs[0], wantFirst)
	}

	wantSecond := "FAIL  test \"Error handling\" (tests/discount.ease:23)\n" +
		"  18 | test \"Error handling\"\n" +
		"   . |     ...\n" +
		"  23 |     expect safe_div c0.a c0.b is 1\n" +
		"     |     -> c0.a = 1, c0.b = 0 (Division by zero)\n"
	if failedOutputs[1] != wantSecond {
		t.Fatalf("second failure format mismatch:\ngot:\n%s\nwant:\n%s", failedOutputs[1], wantSecond)
	}

	// Negative syntax & typecheck cases
	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "trailing raises expression",
			src:  "test \"x\"\n    expect 1 / 0 raises \"Division by zero\"\nend\n",
			want: "SyntaxError",
		},
		{
			name: "legacy top-level check label",
			src:  "check \"math\"\n    1 is 1\nend\n",
			want: "'check' was replaced: use 'if' for conditions/guards, or 'expect' for assertions inside 'test' blocks",
		},
		{
			name: "removed expect error block",
			src:  "test \"x\"\n    expect 10 / 0 ->\n        expect error.type is \"RuntimeError\"\n    end\nend\n",
			want: "removed from Ease",
		},
	}
	for _, tc := range negCases {
		if _, pErr := ParseProgram(wrapDomainCase(tc.src)); pErr == nil || !strings.Contains(pErr.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got: %v", tc.name, tc.want, pErr)
		}
	}
}

func TestWhereFilterAndBatchWithIt(t *testing.T) {
	src := `
def order
    id     = 0
    status = "open" | "paid"
    amount = 0
end

def ErrorMessage
    code    = 500
    message = "Unknown"
end

def outcome = "OK" | ErrorMessage

def particle
    x  = 0
    vx = 0
end

test "where filters and batch-with using it"
    orders = sequence of order with
        id = 1, status = "open", amount = 120
        id = 2, status = "paid", amount = 40
        id = 3, status = "paid", amount = 80
        id = 4, status = "paid", amount = 150
    end

    expected_orders = sequence of order with
        id = 3, status = "paid", amount = 80
        id = 4, status = "paid", amount = 150
    end

    # Single-line where inside test assertion
    expect (filter orders where it.status is "paid" and it.amount > 50) is expected_orders

    # Multi-line where block with it.index
    tail_paid = filter orders where
        it.status is "paid"
        it.index >= 4
    end
    expect size tail_paid is 1
    expect (first tail_paid).id is 4

    # Union narrowing inside where
    e1 = ErrorMessage with code = 404, message = "Not Found"
    e2 = ErrorMessage with code = 503, message = "Unavailable"
    items = sequence of outcome
    items = append items "OK"
    items = append items e1
    items = append items e2

    server_errs = filter items where it is ErrorMessage and it.code >= 500
    expect size server_errs is 1
    expect first server_errs is e2

    # Batch update using it and it.index
    cloud = sequence of particle with
        x = 10, vx = 5
        x = 20, vx = -3
    end
    moved = update cloud with x = it.x + it.vx
    expect (first moved).x is 15
    expect (get moved 2).x is 17
    expect (first cloud).x is 10

    indexed = update cloud with x = it.index * 100
    expect (first indexed).x is 100
    expect (get indexed 2).x is 200
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 10 {
		t.Fatalf("expected 10 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "where condition not boolean",
			src:  "say filter (sequence 1, 2) where it + 1\n",
			want: "'where' requires a condition (e.g. 'x > 0' or 'x is ...'), got number",
		},
		{
			name: "where on non-list",
			src:  "say filter 42 where it > 0\n",
			want: "Cannot use 'where' on",
		},
		{
			name: "update without it prefix fails",
			src:  "def particle\n  x = 0\n  vx = 0\nend\nto start\n  cloud = sequence of particle with\n    x = 1, vx = 2\n  end\n  moved = update cloud with x = x + vx\n  say size moved\nend\nstart\n",
			want: "Unknown variable \"x\"",
		},
	}
	for _, tc := range negCases {
		if _, err := EvalProgram(tc.src, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got: %v", tc.name, tc.want, err)
		}
	}
}

func TestStrictPlusOperator(t *testing.T) {
	// Happy path: number + number, text + text (NFC normalized), numeric_list + numeric_list / number
	happySrc := `say "hello " + "world"
say 10 + 32
say "a" + "\u0308" is "ä"
`
	// Note: conditions cannot be passed to `say`, so test `"a" + "\u0308" is "ä"` in a `test` block.
	_ = happySrc
	src := `def user
  name = "Ada"
end

to bad_add a b returns number
  -> a + b
end

say "hello " + "world"
say 10 + 32
say "a" + "b"

test "strict + operator happy cases"
  expect ("hello " + "world") is "hello world"
  expect (10 + 32) is 42
  expect ((sequence 1, 2) + (sequence 3, 4)) is (sequence 4, 6)
end
`
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if out.String() != "hello world\n42\nab\n" {
		t.Fatalf("unexpected output: %q", out.String())
	}

	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 3 {
		t.Fatalf("expected 3 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}

	// Static TypeError checks outside `is error`
	for _, bad := range []struct {
		code string
		want string
	}{
		{`to start
  x = "41" + 1
  say x
end`, `Cannot add text and number with '+'`},
		{`to start
  x = 1 + "41"
  say x
end`, `Cannot add number and text with '+'`},
		{"def user\n  name = \"Ada\"\nend\nto start\n  x = \"user: \" + user\n  say x\nend\n", `Cannot add text and user with '+'`},
		{`to start
  x = "items: " + (sequence 1, 2)
  say x
end`, `Cannot add text and sequence with '+'`},
	} {
		if _, err := ParseProgram(bad.code); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Fatalf("expected static TypeError %q for %q, got: %v", bad.want, bad.code, err)
		}
	}

	// Runtime TypeError for dynamically typed parameters
	if _, err := EvalProgram("to f a b returns number\n  -> a + b\nend\nto start\n  x = f \"41\" 1\n  say x\nend\nstart\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Cannot add text and number with '+'") {
		t.Fatalf("expected runtime TypeError for dynamic mixed '+', got: %v", err)
	}
}

func TestBuiltinsFloorRoundUpperLowerSliceAndDidYouMean(t *testing.T) {
	src := `
test "math, text, and slice built-ins"
  nums = sequence 10, 20, 30, 40
  txt = "äöü€!"
  expect (floor 3.9) is 3
  expect (floor -1.2) is -2
  expect (round 3.5) is 4
  expect (round 3.4) is 3
  expect (upper "hello äöü") is "HELLO ÄÖÜ"
  expect (lower "HELLO ÄÖÜ") is "hello äöü"
  expect (slice nums 1 3) is (sequence 10, 20, 30)
  expect (slice nums 1 1) is (sequence 10)
  expect (slice nums -5 2) is (sequence 10, 20)
  expect (slice nums 2 99) is (sequence 20, 30, 40)
  expect (slice nums 3 1) is (filter (sequence 0) where it > 0)
  expect (slice nums 0 0) is (filter (sequence 0) where it > 0)
  expect (slice nums 5 9) is (filter (sequence 0) where it > 0)
  expect (slice txt 1 4) is "äöü€"
  expect (slice txt 1 1) is "ä"
  expect (slice txt -1 2) is "äö"
  expect (slice txt 3 10) is "ü€!"
  expect (slice "" 1 3) is ""
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 18 {
		t.Fatalf("expected 18 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}
	for _, badCode := range []string{
		`say (slice "abc" 1.5 2)` + "\n",
		`say (floor "x")` + "\n",
		`say (upper 123)` + "\n",
	} {
		if _, bErr := EvalProgram(badCode, &bytes.Buffer{}); bErr == nil {
			t.Fatalf("expected error for %q, got nil", badCode)
		}
	}

	// Did you mean hints for variables, functions, and record fields
	if _, err := EvalProgram("to start\n  user = \"Ada\"\n  say \"{user}:{usr}\"\nend\nstart\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Did you mean "user"?`) {
		t.Fatalf("expected Did you mean hint for variable, got: %v", err)
	}
	if _, err := EvalProgram("say cunt\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Did you mean "count"?`) {
		t.Fatalf("expected Did you mean hint for function, got: %v", err)
	}
	if _, err := EvalProgram("def player\n  speed = 10\nend\nto start\n  p = player with speed = 5\n  say p.speeed\nend\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `Did you mean "speed"?`) {
		t.Fatalf("expected Did you mean hint for field, got: %v", err)
	}

	// Recursion limit message and hint
	recSrc := "to down n returns number\n  if n <= 0 -> 0\n  -> down (n - 1)\nend\nsay down 300\n"
	if _, err := EvalProgram(recSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Maximum recursion depth (256) exceeded") || !strings.Contains(err.Error(), "use a 'loop' over 'range'") {
		t.Fatalf("expected recursion limit (256) message and loop hint, got: %v", err)
	}

	// Standard module encapsulation, `as <alias>`, and migration hints
	aliasSrc := "import network as net\nto start\n  api = net.network with url = \"http://127.0.0.1:1\", timeout = 1\n  say net:fetch api \"/x\"\nend\nstart\n"
	var aliasOut bytes.Buffer
	if _, err := EvalProgram(aliasSrc, &aliasOut); err != nil {
		t.Fatalf("expected import network as net to succeed, got: %v", err)
	}
	if _, err := ParseProgram("import network\nto start\n  x = network with url = \"http://127.0.0.1:1\"\n  say x\nend\n"); err == nil || !strings.Contains(err.Error(), "Use 'network.network with ...'") {
		t.Fatalf("expected migration hint for 'network with ...', got: %v", err)
	}
	if _, err := EvalProgram("import network\nsay fetch\n", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Did you mean 'network:fetch'?") {
		t.Fatalf("expected migration hint for bare 'fetch', got: %v", err)
	}
}

func TestErgonomicParserHintsForMultilineArrowCheckAndLoopExpr(t *testing.T) {
	multilineCheck := "to start\n  x = 1\n  if x > 0 ->\n    say x\n  end\nend\n"
	if _, err := ParseProgram(multilineCheck); err == nil ||
		!strings.Contains(err.Error(), "Single-line 'if <cond> -> <value | stop | end>' cannot span multiple lines") ||
		!strings.Contains(err.Error(), "Start the action on the same line right after '->'") {
		t.Fatalf("expected multiline single-line if hint, got: %v", err)
	}

	loopExpr := "to start\n  xs = loop over range 1 3\n    it * 2\n  end\nend\n"
	if _, err := ParseProgram(loopExpr); err == nil ||
		!strings.Contains(err.Error(), "Expected '-> <expr>' after 'loop over' iterable in expression") ||
		!strings.Contains(err.Error(), "Inline projection syntax: loop over") {
		t.Fatalf("expected for-each-as-expression hint, got: %v", err)
	}
}

func TestNotTypecheckAndCanonicalAsConversions(t *testing.T) {
	// Static TypeError for `not <non-condition>`
	for _, bad := range []string{
		"to start\n  if not 42\n    say 1\n  end\nend\n",
		"to start\n  if not \"hi\"\n    say 1\n  end\nend\n",
		"to start\n  x = 1\n  if not x\n    say 1\n  end\nend\n",
		"to start\n  if not (size (sequence 1, 2))\n    say 1\n  end\nend\n",
	} {
		if _, err := ParseProgram(bad); err == nil || !strings.Contains(err.Error(), "'not' requires a condition") {
			t.Fatalf("expected static TypeError for %q, got: %v", bad, err)
		}
	}

	// Canonical `as text` / `as number` + fallback
	src := `test "canonical conversions"
  expect (42 as text) is "42"
  expect ("42" as number) is 42
  expect ("abc" as number or -1) is -1
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 3 {
		t.Fatalf("expected 3 passed / 0 failed checks, got %d passed / %d failed:\n%+v", report.Passed, report.Failed, report.Results)
	}
	if _, nErr := EvalProgram("to start\n  if not 42\n    say \"x\"\n  end\nend\nstart\n", &bytes.Buffer{}); nErr == nil {
		t.Fatalf("expected error for 'not 42'")
	}

	// `str` and `num` built-ins are removed
	for _, oldBuiltin := range []string{"say str 42\n", "say num \"42\"\n"} {
		if _, err := EvalProgram(oldBuiltin, &bytes.Buffer{}); err == nil {
			t.Fatalf("expected error for removed built-in in %q", oldBuiltin)
		}
	}
}

func TestInfiniteLoopWithExitCondition(t *testing.T) {
	// Happy path: command loop reading stdin with `it.index` and exiting on `"quit"`
	cmdSrc := `to start
  loop
    cmd = ask "> "
    if cmd is "quit" -> stop
    say "{it.index}:{cmd}"
  end
  say "bye"
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgramWithInput(cmdSrc, strings.NewReader("look\nfight\nquit\n"), &out); err != nil {
		t.Fatalf("EvalProgramWithInput failed: %v", err)
	}
	if out.String() != "> 1:look\n> 2:fight\n> bye\n" {
		t.Fatalf("unexpected output: %q", out.String())
	}

	// Infinite loop inside a `to` function tested from a `test` block (early return exit)
	fnSrc := `to find_first_over limit returns number
  n = 1
  loop
    if n > limit -> n
    n = n + it.index
  end
end

test "infinite loop inside function"
  expect find_first_over 5 is 7
end
`
	report, err := RunChecks(fnSrc)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed != 1 {
		t.Fatalf("expected 1 passed / 0 failed checks, got %d passed / %d failed", report.Passed, report.Failed)
	}

	// Negative test: infinite loop with no exit condition
	if _, err := ParseProgram("to start\n  loop\n    say it.index\n  end\nend\n"); err == nil ||
		!strings.Contains(err.Error(), "Infinite 'loop' has no exit condition") ||
		!strings.Contains(err.Error(), "if <condition> -> stop") {
		t.Fatalf("expected infinite loop exit condition TypeError, got: %v", err)
	}
}

func TestHalfValueReturningFunctionRejected(t *testing.T) {
	badLoop := `
to find_even xs returns number
  loop over xs
    if it % 2 is 0 -> it
    say it
  end
end
`
	_, err := ParseProgram(badLoop)
	if err == nil {
		t.Fatalf("expected TypeError for half-value-returning function, got nil")
	}
	if !strings.Contains(err.Error(), "returns a value on some paths via '->' but can finish without returning a value") {
		t.Fatalf("unexpected error message: %v", err)
	}
	if !strings.Contains(err.Error(), "Ensure every execution path in the function ends with '-> <value>'") {
		t.Fatalf("expected hint about '-> <value>', got: %v", err)
	}

	badTake := `
to drain_until_zero ch returns number
  loop
    v = take ch
    if v is 0 -> v
    say v
  end
end
`
	if _, err := ParseProgram(badTake); err == nil || !strings.Contains(err.Error(), "can finish without returning a value") {
		t.Fatalf("expected TypeError for take fallthrough, got: %v", err)
	}

	okEndExit := `
to print_until_zero xs
  loop over xs
    if it is 0 -> stop
    say it
  end
end
`
	if _, err := ParseProgram(okEndExit); err != nil {
		t.Fatalf("expected '-> end' loop exit to pass, got: %v", err)
	}

	okConsistentReturn := `
to find_even_or_zero xs returns number
  loop over xs
    if it % 2 is 0 -> it
  end
  -> 0
end
`
	if _, err := ParseProgram(okConsistentReturn); err != nil {
		t.Fatalf("expected consistent return at end to pass, got: %v", err)
	}
}

func TestKeywordFieldNamesNumberTextList(t *testing.T) {
	src := `
def Seat
    number = 1
    state  = "free" | "occupied"
end

def Message
    text = ""
end

def Todo
    sequence = sequence of number
end

test "number, text, list work as record field names"
    s = Seat with number = 4, state = "occupied"
    m = Message with text = "hello"
    td = Todo with sequence = sequence 10, 20

    raw_seat = '{"number": 7, "state": "free"}' as json
    decoded_seat = raw_seat as Seat
    raw_msg = '{"text": "from json"}' as json
    decoded_msg = raw_msg as Message

    expect s.number is 4
    expect s.state is "occupied"
    expect m.text is "hello"
    expect td.sequence is sequence 10, 20
    expect decoded_seat.number is 7
    expect decoded_seat.state is "free"
    expect decoded_msg.text is "from json"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 7 || report.Failed != 0 {
		t.Fatalf("expected 7 passed / 0 failed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	// Variables named `number` or `text` must remain rejected.
	for _, bad := range []string{"number = 5\n", "text = \"hi\"\n"} {
		if _, err := ParseProgram(bad); err == nil {
			t.Fatalf("expected parse error for reserved type name as variable %q, got nil", bad)
		}
	}
}

func TestCheckEffectBlockAndUnionNarrowingInTestBlocks(t *testing.T) {
	src := `
def CinemaHall
    rows = sequence of number
end

def BookingRejected
    reason = ""
end

def BookingResult = CinemaHall | BookingRejected

to book_seat ok returns BookingResult
    if ok is 1 -> CinemaHall with rows = sequence 10, 20
    -> BookingRejected with reason = "full"
end

to first_row hall returns number
    -> first hall.rows
end

test "if effect blocks and union narrowing in test blocks"
    r1 = book_seat 1
    expect r1 is CinemaHall
    expect first_row r1 is 10
    expect get r1.rows 2 is 20

    r2 = book_seat 0
    expect r2 is BookingRejected
    expect r2.reason is "full"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 5 || report.Failed != 0 {
		t.Fatalf("expected 5 passed / 0 failed checks, got %d passed / %d failed: %+v", report.Passed, report.Failed, report.Results)
	}

	// Single-line `if ... ->` inside `test` must report a clear SyntaxError.
	wantMsg := "Single-line 'if ... ->' is not used in 'test'"
	if _, err := ParseProgram("test \"bad\"\n  if 1 is 1 -> 2\nend\n"); err == nil || !strings.Contains(err.Error(), wantMsg) {
		t.Fatalf("expected error containing %q, got: %v", wantMsg, err)
	}
	if _, err := ParseProgram("test \"bad\"\n  if\n    1 is 1 -> 2\n  end\nend\n"); err == nil || !strings.Contains(err.Error(), "Expected condition expression after 'if'") {
		t.Fatalf("expected condition error for bare 'if', got: %v", err)
	}
}

func TestElseAfterSingleLineCheckAndContinueHints(t *testing.T) {
	elseSrc := "to f x\n  if x > 0 -> 1\n  else\n    -> 0\n  end\nend\n"
	wantElseHint := "Single-line 'if <cond> -> <val>' cannot be followed by 'else'"
	if _, err := ParseProgram(elseSrc); err == nil || !strings.Contains(err.Error(), wantElseHint) {
		t.Fatalf("expected hint %q, got: %v", wantElseHint, err)
	}

	contSrc := "to start\n  loop over range 1 3\n    if it is 2\n      continue\n    end\n    say it\n  end\nend\n"
	wantContHint := "Ease has no 'continue' keyword; wrap the remaining loop body in 'check <inverted_cond> ... end' instead."
	if _, err := ParseProgram(contSrc); err == nil || !strings.Contains(err.Error(), wantContHint) {
		t.Fatalf("expected hint %q, got: %v", wantContHint, err)
	}
}

func TestContainsOnAtomicListsRuntime(t *testing.T) {
	src := `
def Role = "admin" | "guest"
to check_dynamic_bad xs item returns text
  if contains xs item
    -> "yes"
  end
  -> "no"
end

test "runtime contains on atomic lists and error tests"
  roles = (sequence "admin", "guest") as Role
  nums = sequence 13, 16
  empty_json = '[]' as json
  expect contains nums 16
  expect not (contains nums 99)
  expect contains roles "guest"
  expect not (contains empty_json "nope")
end
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Passed != 4 || report.Failed != 0 {
		t.Fatalf("expected 4 passed / 0 failed, got %d/%d: %+v", report.Passed, report.Failed, report.Results)
	}
	if _, dErr := EvalProgram("to check_dynamic_bad xs v returns text\n  if contains xs v -> \"yes\"\n  -> \"no\"\nend\nsay (check_dynamic_bad (sequence \"a\", \"b\") 32)\n", &bytes.Buffer{}); dErr == nil || !strings.Contains(dErr.Error(), "Cannot check 'contains'") {
		t.Fatalf("expected TypeError for check_dynamic_bad, got: %v", dErr)
	}
}

func TestReturnTypeRuntimeEnforcement(t *testing.T) {
	// Uncalled/dynamic-arg function returning mismatched runtime value from dynamic json map must fail with TypeError.
	src := `
to extract_age raw returns number
    -> raw
end
to start
    raw = '{"age":"not_a_number"}' as json
    say extract_age (get raw "age")
end
start
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	_, err := EvalProgram(src, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "TypeError") || !strings.Contains(err.Error(), "declares return type 'number'") {
		t.Fatalf("expected runtime TypeError for return contract violation, got: %v", err)
	}
}

func TestDefConstantsEvalOrderAndAccess(t *testing.T) {
	src := `
def A = B + 1
def B = 10

def item
    val = 0
end

to sum_catalog returns number
    -> (first catalog).val + (get catalog 2).val + A
end

def catalog = sequence of item with
    val = 5
    val = 7
end

say sum_catalog
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "23" {
		t.Fatalf("expected 23, got %q", out.String())
	}
}

func TestVoidProcArrowReturnAndNestedLoopUnwind(t *testing.T) {
	src := `
to log_nonzero x
    if x is 0 -> end
    say x
end

to find_first_gt limit
    loop over range 1 5
        if it > limit
            say "found:{it}"
            -> end
        end
    end
    say "none"
end

to start
    loop over range 1 5
        if it is 3
            log_nonzero 0
        else
            log_nonzero it
        end
    end
    find_first_gt 2
end
start
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "1\n2\n4\n5\nfound:3\n"
	if out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
}

func TestListProjectionEvalAndNestedIndex(t *testing.T) {
	src := `
def user
    name = ""
    age  = 0
end

to scale_row row returns sequence of number
    out = sequence of number
    loop over row
        out = append out (it * 10 + it.index)
    end
    -> out
end

to count_doubled row returns number
    d = loop over row -> it * 2
    -> size d
end

to start
    users = sequence of user with
        name = "Ada", age = 30
        name = "Bob", age = 15
        name = "Eve", age = 25
    end

    names = loop over (filter users where it.age >= 18) -> "{it.index}:{it.name}"
    doubled = loop over range 1 4 -> it * 2
    empty_proj = loop over (sequence of user) -> it.name
    matrix = sequence (sequence 1, 2), (sequence 3, 4)

    nested = loop over matrix -> scale_row it
    outer_idx = loop over matrix -> (count_doubled it) + it.index

    say join names ","
    say sum doubled
    say size empty_proj
    say get (get nested 2) 2
    say get outer_idx 2
end
start
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "1:Ada,2:Eve\n20\n0\n42\n4\n"
	if out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
}

func TestQuantifiersEvalShortCircuitAndEmpty(t *testing.T) {
	src := `
to start
    # Short-circuit: second element (0) would divide by zero if evaluated!
    xs = sequence 2, 0
    if any xs where (10 / it) is 5
        say "any_short"
    end
    if none xs where (10 / it) is 5
        say "bad"
    else
        say "none_short"
    end

    empty = sequence of number
    if any empty where it > 0
        say "bad_empty_any"
    else
        say "empty_any_false"
    end
    if none empty where it > 0
        say "empty_none_true"
    end

    nums = sequence 10, 20, 30
    if 1 is 1 and any nums where it.index is 2 and it is 20
        say "idx_ok"
    end
end
start
`
	if _, err := ParseProgram(src); err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := EvalProgram(src, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := "any_short\nnone_short\nempty_any_false\nempty_none_true\nidx_ok\n"
	if out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
}

func TestMultilineWithCommas(t *testing.T) {
	okSrc := `
def Ticket
  id = 0
  name = ""
end

to start
    t = Ticket with
      id = 1,
      name = "Bram"
    end
    say t.name
end
start
`
	var buf bytes.Buffer
	if _, err := EvalProgram(okSrc, &buf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(buf.String()) != "Bram" {
		t.Fatalf("expected Bram, got %q", buf.String())
	}

	badSrc := `
def Ticket
  id = 0
  name = ""
end

t = Ticket with
  id = 1,
  name = "Bram",
end
`
	if _, err := EvalProgram(badSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Trailing comma before 'end'") {
		t.Fatalf("expected trailing comma error, got %v", err)
	}
}

func TestProcedureReturnWithoutReturnsError(t *testing.T) {
	badSrc := `
to helper x
  -> x + 1
end
say helper 5
`
	if _, err := EvalProgram(badSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "without declaring 'returns <type>'") {
		t.Fatalf("expected TypeError for procedure returning value without 'returns', got %v", err)
	}
}
