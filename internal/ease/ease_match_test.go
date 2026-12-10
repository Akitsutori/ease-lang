package ease

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestMatchStatementsExpressionsAndPatterns(t *testing.T) {
	t.Run("text statement forms, routing, early return, and loop exit", func(t *testing.T) {
		src := `
to route_cmd cmd returns text
  match cmd
    "PING" -> "PONG"
    "ECHO: {body}" -> "echo={body}"
    "PING" -> "UNREACHABLE"
  else
    -> "IGNORED"
  end
  -> "IGNORED"
end

to route_with_else cmd returns text
  match cmd
    "A" -> "alpha"
  else
    prefix = "other:"
    -> prefix + cmd
  end
end

to run_side_effects items returns text
  hits = 0
  log = ""
  for each in items
    match it
      "quit" -> stop
      "add:{n as number}"
        hits = hits + n
      else
        log = "{log}{it};"
    end
  end
  -> "{hits}|{log}"
end

say route_cmd "PING"
say route_cmd "ECHO: hi:there"
say route_cmd "NOOP"
say route_with_else "Z"
say run_side_effects (sequence "a", "add:4", "add:6", "quit", "add:99")

to start
    line = "PING"
    match line
      "PING"
        say "top_ok"
      else
        say "top_other"
    end
end
start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "PONG\necho=hi:there\nIGNORED\nother:Z\n10|a;\ntop_ok\n"
		if out.String() != want {
			t.Fatalf("unexpected output:\ngot:\n%q\nwant:\n%q", out.String(), want)
		}
	})

	t.Run("captures are immutable inside match arms", func(t *testing.T) {
		src := `
s = "KEY=val"
match s
  "KEY={v}"
    v = "changed"
end
`
		if _, err := EvalProgram(src, &bytes.Buffer{}); err == nil {
			t.Fatalf("expected runtime error when mutating capture variable")
		}
	})

	t.Run("text expressions, multi-line else, error handling, nesting, and parens", func(t *testing.T) {
		src := `
def Role = "admin" | "guest"

to classify msg returns text
  res = match msg
    "ROLE:{r as Role}" -> "role={r}"
    "WRAP:{inner}" -> match inner
      "OK" -> "wrapped-ok"
      else -> "wrapped-other"
    end
    else -> "unknown:{msg}"
  end
  -> res
end

to must_parse msg returns number
  -> match msg
    "ID={id as number}" -> id * 2
    else -> 1 / 0
  end
end

test "text match expressions"
  expect classify "ROLE:admin" is "role=admin"
  expect classify "ROLE:root" is "unknown:ROLE:root"
  expect classify "WRAP:OK" is "wrapped-ok"
  expect must_parse "ID=21" is 42
  expect must_parse "ID=nope" is error
  expect (match "hi"
    "hi" -> "bye"
    else -> "none"
  end) is "bye"
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Total != 6 || report.Passed != 6 || report.Failed != 0 {
			t.Fatalf("unexpected check report: %+v", report)
		}
	})

	t.Run("list match sieve, else fallback, it/it.index, records, where/with, and explicit return in to", func(t *testing.T) {
		src := `
def Level = "INFO" | "WARN" | "ERR"

def LogEntry
  idx   = 0
  level = "INFO" | "WARN" | "ERR"
  msg   = ""
end

to extract_errors lines returns sequence of LogEntry
  -> match lines
    "{lvl as Level}: {body}" -> LogEntry with idx = it.index, level = lvl, msg = body
    else -> LogEntry with idx = it.index, level = "INFO", msg = "skip"
  end
end

test "list extraction and transformations"
  raw_lines = sequence "INFO: booted", "noise line", "ERR: disk full", "WARN: low mem"
  entries = extract_errors raw_lines
  errs = filter entries where it.level is "ERR"
  bumped = update errs with idx = it.idx + 100

  labeled = match raw_lines
    "ERR: {body}" -> "{it.index}:{it}=>{body}"
    else -> "skip:{it.index}"
  end

  only_missing = match raw_lines
    "NOMATCH:{x}" -> x
    else -> "none"
  end

  expect size entries is 4
  expect (first entries).idx is 1
  expect (get entries 3).idx is 3
  expect (get entries 3).level is "ERR"
  expect (get entries 3).msg is "disk full"
  expect (first bumped).idx is 103
  expect size errs is 1
  expect size labeled is 4
  expect get labeled 2 is "skip:2"
  expect get labeled 3 is "3:ERR: disk full=>disk full"
  expect get only_missing 1 is "none"
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Total != 11 || report.Passed != 11 || report.Failed != 0 {
			t.Fatalf("unexpected check report: %+v", report)
		}
	})

	t.Run("pattern semantics: full-string anchor, 0+ captures, raw strings, rune widths, unions, backreferences", func(t *testing.T) {
		src := `
def HttpCode = 200 | 404 | 500

to check_anchor s returns text
  match s
    "MSG: {body}" -> body
    else -> "NO"
  end
end

def NumOrText = number | text
to check_nums s returns NumOrText
  match s
    "{a as number} - {b as number}" -> a + b
    "{a} - {b} - {...}" -> "{a}&{b}"
    else -> "NONE"
  end
end

to check_fixed_and_raw s returns text
  match s
    "{a: 2}{b}" -> "{a}|{b}"
    else -> "MISS"
  end
end

test "pattern semantics"
  expect check_anchor "MSG: a: b" is "a: b"
  expect check_nums "10 - 25" is 35
  expect check_nums "10 - 20 - 30" is "10&20"
  expect (match "10 - 20 - 30"
    "{a as number} - {b as number}" -> a + b
    else -> -999
  end) is -999

  # Minimum capture length is 0+ runes
  expect (match "KEY="
    "KEY={v}" -> "val=[{v}]"
    else -> "no"
  end) is "val=[]"
  expect (match "<b></b>"
    "<{t}>{body}</{t}>" -> "{t}:{body}"
    else -> "no"
  end) is "b:"

  # Single-quoted raw strings match brace literals literally
  expect (match '{"ok": true}'
    '{"ok": true}' -> "raw-json"
    else -> "no"
  end) is "raw-json"

  # Fixed rune widths handle multi-byte UTF-8 runes properly
  expect check_fixed_and_raw "äöü" is "äö|ü"
  expect (match "2026-04-19"
    "{y: 4}-{m: 2}-{d: 2}" -> "{y}/{m}/{d}"
    else -> "bad"
  end) is "2026/04/19"
  expect (match "foobarXY"
    "{...}{tag: 2}" -> tag
    else -> "bad"
  end) is "XY"
  expect (match "1234"
    "{a: 2}{b: 2}" -> "{a}-{b}"
    else -> "bad"
  end) is "12-34"

  # Strict number parsing rejects whitespace, underscores, NaN, Inf
  expect (match "ID=42"
    "ID={n as number}" -> n
    else -> -1
  end) is 42
  expect (match "ID=-3.5"
    "ID={n as number}" -> n
    else -> 0
  end) is -3.5
  expect (match "ID= 42"
    "ID={n as number}" -> n
    else -> -1
  end) is -1
  expect (match "ID=1_000"
    "ID={n as number}" -> n
    else -> -1
  end) is -1
  expect (match "ID=NaN"
    "ID={n as number}" -> n
    else -> -1
  end) is -1
  expect (match "ID=Inf"
    "ID={n as number}" -> n
    else -> -1
  end) is -1

  # Union captures (including numeric unions) fall through on mismatch
  expect (match "HTTP 404"
    "HTTP {c as HttpCode}" -> c + 1
    else -> 0
  end) is 405
  expect (match "HTTP 418"
    "HTTP {c as HttpCode}" -> c + 1
    else -> 0
  end) is 0

  # Backreferences enforce structural equality and inherit types
  expect (match "<a>hello</a>"
    "<{tag}>{body}</{tag}>" -> "{tag}:{body}"
    else -> "mismatch"
  end) is "a:hello"
  expect (match "<a>hello</b>"
    "<{tag}>{body}</{tag}>" -> "{tag}:{body}"
    else -> "mismatch"
  end) is "mismatch"
  expect (match "07:7"
    "{n as number}:{n}" -> n + 10
    else -> -1
  end) is 17
  expect (match "7:8"
    "{n as number}:{n}" -> n + 10
    else -> -1
  end) is -1
  expect (match "abab"
    "{a: 2}{a: 2}" -> a
    else -> "no"
  end) is "ab"
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Total != 24 || report.Passed != 24 || report.Failed != 0 {
			t.Fatalf("unexpected check report: %+v", report)
		}
	})

	t.Run("runtime step limit and dynamic runtime errors", func(t *testing.T) {
		pathological := fmt.Sprintf("to start\n    s = %q\n    res = match s\n      \"{a}:{b}:{c}:{d}:{e}:END\" -> \"{a}:{b}:{c}:{d}:{e}\"\n      else -> \"ok\"\n    end\n    say res\nend\nstart\n", strings.Repeat("x:", 60)+"NOPE")
		if _, err := EvalProgram(pathological, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "exceeded step limit") {
			t.Fatalf("expected step limit error on pathological backtracking, got: %v", err)
		}

		// Missing else on untyped text param caught get MatchExpr runtime
		missingElseDyn := `
to run_match x
  res = match x
    "A" -> 1
  end
  -> res
end
say run_match "A"
`
		if _, err := EvalProgram(missingElseDyn, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "requires an 'else' branch") {
			t.Fatalf("expected runtime error for text match without else on untyped param, got: %v", err)
		}

		// Non-text target passed dynamically
		badTargetDyn := `
to run_match x
  match x
    "A"
      say "ok"
    else
      say "other"
  end
end
run_match 123
`
		if _, err := EvalProgram(badTargetDyn, &bytes.Buffer{}); err == nil || (!strings.Contains(err.Error(), "'match' requires text target, got number") && !strings.Contains(err.Error(), "'match' requires text or a list of text, got number")) {
			t.Fatalf("expected type error for numeric target, got: %v", err)
		}

		// Mixed list outputs when branches return dynamic/untyped results
		mixedOutDyn := `
def NumOrText = number | text
to id x returns NumOrText
  -> x
end
to start
    lines = sequence "N=1", "T=hi"
    res = match lines
      "N={n as number}" -> id n
      "T={t}" -> id t
      else -> 0
    end
    say size res
end
start
`
		if _, err := EvalProgram(mixedOutDyn, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Mixed result types in") {
			t.Fatalf("expected runtime mixed result type error, got: %v", err)
		}
	})
}

func TestMatchSymmetricWildcardsAndTypedMatrix(t *testing.T) {
	src := `
def Env = "prod" | "staging"
def Code = 200 | 404

to parse_srt line returns text
  -> match line
    "{h as number}:{m as number}:{s as number},{...:3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
end

to parse_srt_spaced line returns text
  -> match line
    "{h as number}:{m as number}:{s as number},{...: 3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
end

to parse_env_log line returns text
  -> match line
    "[{... as Env}] {... as Code} {msg}" -> msg
    else -> "no"
  end
end

to parse_id_backtrack line returns text
  -> match line
    "id={... as number}-{rest}" -> rest
    else -> "no"
  end
end

to parse_trailing_num line returns text
  -> match line
    "prefix:{... as number}" -> "ok"
    else -> "no"
  end
end

test "symmetric wildcard matrix"
  # 1. SRT timestamp ({...:3 as number} and {...: 3 as number})
  expect parse_srt "00:00:04,480 --> 00:00:06,789" is "0:0:4"
  expect parse_srt "01:02:03,005 --> end" is "1:2:3"
  expect parse_srt "00:00:04,48 --> 00:00:06,789" is "no"
  expect parse_srt "00:00:04,4800 --> 00:00:06,789" is "no"
  expect parse_srt "00:00:04,abc --> 00:00:06,789" is "no"
  expect parse_srt "00:00:04, 48 --> 00:00:06,789" is "no"
  expect parse_srt "00:00:04,12. --> 00:00:06,789" is "no"
  expect parse_srt_spaced "00:00:04,480 --> 00:00:06,789" is "0:0:4"

  # 2. Explicit as text with fixed width & UTF-8 multibyte runes
  expect (match "äöü-123"
    "{key:3 as text}-{...:3 as number}" -> key
    else -> "no"
  end) is "äöü"
  expect (match "👍🎉🚀rest"
    "{...:3}{tail}" -> tail
    else -> "no"
  end) is "rest"

  # 3. Adjacent placeholders separated by fixed width
  expect (match "DE893704"
    "{...:2}{bank as number}" -> bank
    else -> -1
  end) is 893704
  expect (match "480ms"
    "{...:3 as number}{unit:2 as text}" -> unit
    else -> "no"
  end) is "ms"
  expect (match "abcd"
    "{...:2}{...:2}" -> "ok"
    else -> "no"
  end) is "ok"

  # 4. Variable-length typed wildcards + backtracking
  expect parse_env_log "[prod] 200 OK" is "OK"
  expect parse_env_log "[dev] 200 OK" is "no"
  expect parse_env_log "[prod] 500 OK" is "no"
  expect parse_env_log "[prod]  OK" is "no"
  expect parse_id_backtrack "id=12-34-ok" is "34-ok"
  expect parse_id_backtrack "id=ab-34-ok" is "no"
  expect parse_trailing_num "prefix:42" is "ok"
  expect parse_trailing_num "prefix:42x" is "no"

  # 5. List sieve with typed wildcard
  lines = sequence "200:ok", "abc:skip", "404:missing"
  labels = match lines
    "{... as number}:{label}" -> label
    else -> "skip"
  end
  expect labels is (sequence "ok", "skip", "missing")

  # 6. Backreference without body read stays allowed
  expect (match "<h1>Hallo</h1>"
    "<{tag}>{body}</{tag}>" -> body
    else -> "no"
  end) is "Hallo"
  expect (match "<h1>Hallo</h2>"
    "<{tag}>{body}</{tag}>" -> body
    else -> "no"
  end) is "no"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Total != 24 || report.Passed != 24 || report.Failed != 0 {
		t.Fatalf("unexpected check report: %+v", report)
	}
}
