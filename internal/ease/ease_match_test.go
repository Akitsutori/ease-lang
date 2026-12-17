package ease

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestMatchStatementsExpressionsAndPatterns(t *testing.T) {
	t.Run("named value match, routing, early return, and loop exit", func(t *testing.T) {
		src := `
to route_cmd cmd returns text
  res = match cmd
    "PING" -> "PONG"
    "ECHO: {body}" -> "echo={body}"
    "PING" -> "UNREACHABLE"
    else -> "IGNORED"
  end
  -> res
end

to route_with_else cmd returns text
  res = match cmd
    "A" -> "alpha"
    else -> "other:" + cmd
  end
  -> res
end

to run_side_effects items returns text
  hits = 0
  log = ""
  loop over items
    act = match it
      "quit" -> -1
      "add:{n as number}" -> n
      else -> -2
    end
    if act is -1 -> stop
    if act >= 0
      hits = hits + act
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
    res = match line
      "PING" -> "top_ok"
      else -> "top_other"
    end
    say res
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

	t.Run("forbidden match forms and trailing tokens rejected", func(t *testing.T) {
		badCases := []struct {
			name string
			src  string
			want string
		}{
			{
				name: "standalone statement match",
				src:  "to f s\n  match s\n    \"a\" -> \"b\"\n    else -> \"c\"\n  end\nend\n",
				want: "'match' is a value expression and must be assigned to a variable",
			},
			{
				name: "match after arrow",
				src:  "to f s returns text\n  -> match s\n    \"a\" -> \"b\"\n    else -> \"c\"\n  end\nend\n",
				want: "'match' cannot appear directly after '->'",
			},
			{
				name: "parenthesized match in call",
				src:  "to f\n  say (match \"a\"\n    \"a\" -> \"b\"\n    else -> \"c\"\n  end)\nend\n",
				want: "'match' can only appear directly on the right-hand side of a variable assignment",
			},
			{
				name: "nested match in arm",
				src:  "to f s returns text\n  res = match s\n    \"W:{x}\" -> match x\n      \"a\" -> \"ok\"\n      else -> \"no\"\n    end\n    else -> \"miss\"\n  end\n  -> res\nend\n",
				want: "'match' can only appear directly on the right-hand side of a variable assignment",
			},
			{
				name: "multi-line else rejected",
				src:  "to f s returns text\n  res = match s\n    \"a\" -> \"b\"\n    else\n      -> \"c\"\n  end\n  -> res\nend\n",
				want: "'match' 'else' branch must be a single-line 'else -> <expr>'",
			},
			{
				name: "trailing token after match assignment",
				src:  "to f s returns number\n  res = match s\n    \"a\" -> 1\n    else -> 2\n  end + 1\n  -> res\nend\n",
				want: "Unexpected \"+\" after assignment",
			},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ParseProgram(tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected error containing %q, got: %v", tc.want, err)
				}
			})
		}
	})

	t.Run("text expressions and error handling", func(t *testing.T) {
		src := `
def Role = "admin" | "guest"

to classify msg returns text
  res = match msg
    "ROLE:{r as Role}" -> "role={r}"
    else -> "unknown:{msg}"
  end
  -> res
end

def ParseIdResult = number | "invalid_id"

to must_parse msg returns ParseIdResult
  res = match msg
    "ID={id as number}" -> (id * 2) as ParseIdResult
    else -> "invalid_id" as ParseIdResult
  end
  -> res
end

test "text match expressions"
  expect classify "ROLE:admin" is "role=admin"
  expect classify "ROLE:root" is "unknown:ROLE:root"
  expect must_parse "ID=21" is 42
  expect must_parse "ID=nope" is "invalid_id"
  hi_res = match "hi"
    "hi" -> "bye"
    else -> "none"
  end
  expect hi_res is "bye"
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Total != 5 || report.Passed != 5 || report.Failed != 0 {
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
  res = match lines
    "{lvl as Level}: {body}" -> LogEntry with idx = it.index, level = lvl, msg = body
    else -> LogEntry with idx = it.index, level = "INFO", msg = "skip"
  end
  -> res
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
  res = match s
    "MSG: {body}" -> body
    else -> "NO"
  end
  -> res
end

def NumOrText = number | text
to check_nums s returns NumOrText
  res = match s
    "{a as number} - {b as number}" -> (a + b) as NumOrText
    "{a} - {b} - {...}" -> "{a}&{b}" as NumOrText
    else -> "NONE" as NumOrText
  end
  -> res
end

to check_fixed_and_raw s returns text
  res = match s
    "{a: 2}{b}" -> "{a}|{b}"
    else -> "MISS"
  end
  -> res
end

test "pattern semantics"
  expect check_anchor "MSG: a: b" is "a: b"
  expect check_nums "10 - 25" is 35
  expect check_nums "10 - 20 - 30" is "10&20"
  m_trunc = match "10 - 20 - 30"
    "{a as number} - {b as number}" -> a + b
    else -> -999
  end
  expect m_trunc is -999

  # Minimum capture length is 0+ runes
  m_empty1 = match "KEY="
    "KEY={v}" -> "val=[{v}]"
    else -> "no"
  end
  expect m_empty1 is "val=[]"
  m_empty2 = match "<b></b>"
    "<{t}>{body}</{t}>" -> "{t}:{body}"
    else -> "no"
  end
  expect m_empty2 is "b:"

  # Single-quoted raw strings match brace literals literally
  m_raw = match '{"ok": true}'
    '{"ok": true}' -> "raw-json"
    else -> "no"
  end
  expect m_raw is "raw-json"

  # Fixed rune widths handle multi-byte UTF-8 runes properly
  expect check_fixed_and_raw "äöü" is "äö|ü"
  m_date = match "2026-04-19"
    "{y: 4}-{m: 2}-{d: 2}" -> "{y}/{m}/{d}"
    else -> "bad"
  end
  expect m_date is "2026/04/19"
  m_end = match "foobarXY"
    "{...}{tag: 2}" -> tag
    else -> "bad"
  end
  expect m_end is "XY"
  m_pair = match "1234"
    "{a: 2}{b: 2}" -> "{a}-{b}"
    else -> "bad"
  end
  expect m_pair is "12-34"

  # Strict number parsing rejects whitespace, underscores, NaN, Inf
  m_n1 = match "ID=42"
    "ID={n as number}" -> n
    else -> -1
  end
  expect m_n1 is 42
  m_n2 = match "ID=-3.5"
    "ID={n as number}" -> n
    else -> 0
  end
  expect m_n2 is -3.5
  m_n3 = match "ID= 42"
    "ID={n as number}" -> n
    else -> -1
  end
  expect m_n3 is -1
  m_n4 = match "ID=1_000"
    "ID={n as number}" -> n
    else -> -1
  end
  expect m_n4 is -1
  m_n5 = match "ID=NaN"
    "ID={n as number}" -> n
    else -> -1
  end
  expect m_n5 is -1
  m_n6 = match "ID=Inf"
    "ID={n as number}" -> n
    else -> -1
  end
  expect m_n6 is -1

  # Union captures (including numeric unions) fall through on mismatch
  m_u1 = match "HTTP 404"
    "HTTP {c as HttpCode}" -> c + 1
    else -> 0
  end
  expect m_u1 is 405
  m_u2 = match "HTTP 418"
    "HTTP {c as HttpCode}" -> c + 1
    else -> 0
  end
  expect m_u2 is 0

  # Backreferences enforce structural equality and inherit types
  m_b1 = match "<a>hello</a>"
    "<{tag}>{body}</{tag}>" -> "{tag}:{body}"
    else -> "mismatch"
  end
  expect m_b1 is "a:hello"
  m_b2 = match "<a>hello</b>"
    "<{tag}>{body}</{tag}>" -> "{tag}:{body}"
    else -> "mismatch"
  end
  expect m_b2 is "mismatch"
  m_b3 = match "07:7"
    "{n as number}:{n}" -> n + 10
    else -> -1
  end
  expect m_b3 is 17
  m_b4 = match "7:8"
    "{n as number}:{n}" -> n + 10
    else -> -1
  end
  expect m_b4 is -1
  m_b5 = match "abab"
    "{a: 2}{a: 2}" -> a
    else -> "no"
  end
  expect m_b5 is "ab"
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

		// Non-text target passed dynamically
		badTargetDyn := `
to run_match x
  res = match x
    "A" -> "ok"
    else -> "other"
  end
  say res
end
run_match 123
`
		if _, err := EvalProgram(badTargetDyn, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "'match' requires text or a list of text, got number") {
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
  res = match line
    "{h as number}:{m as number}:{s as number},{...:3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
  -> res
end

to parse_srt_spaced line returns text
  res = match line
    "{h as number}:{m as number}:{s as number},{...: 3 as number} --> {...}" -> "{h}:{m}:{s}"
    else -> "no"
  end
  -> res
end

to parse_env_log line returns text
  res = match line
    "[{... as Env}] {... as Code} {msg}" -> msg
    else -> "no"
  end
  -> res
end

to parse_id_backtrack line returns text
  res = match line
    "id={... as number}-{rest}" -> rest
    else -> "no"
  end
  -> res
end

to parse_trailing_num line returns text
  res = match line
    "prefix:{... as number}" -> "ok"
    else -> "no"
  end
  -> res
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
  w1 = match "äöü-123"
    "{key:3 as text}-{...:3 as number}" -> key
    else -> "no"
  end
  expect w1 is "äöü"
  w2 = match "👍🎉🚀rest"
    "{...:3}{tail}" -> tail
    else -> "no"
  end
  expect w2 is "rest"

  # 3. Adjacent placeholders separated by fixed width
  w3 = match "DE893704"
    "{...:2}{bank as number}" -> bank
    else -> -1
  end
  expect w3 is 893704
  w4 = match "480ms"
    "{...:3 as number}{unit:2 as text}" -> unit
    else -> "no"
  end
  expect w4 is "ms"
  w5 = match "abcd"
    "{...:2}{...:2}" -> "ok"
    else -> "no"
  end
  expect w5 is "ok"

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
  b_ok = match "<h1>Hallo</h1>"
    "<{tag}>{body}</{tag}>" -> body
    else -> "no"
  end
  expect b_ok is "Hallo"
  b_no = match "<h1>Hallo</h2>"
    "<{tag}>{body}</{tag}>" -> body
    else -> "no"
  end
  expect b_no is "no"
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
