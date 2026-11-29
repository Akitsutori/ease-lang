# README Syntax Audit & Test Matrix

This overview tracks each syntax rule in [`README.md`](../README.md) with **1 happy path + 10 negative cases** per category.

- **Runtime negative checks (`is error`)**: Directly executable in [`examples/syntax_spec.ease`](syntax_spec.ease) via `ease test examples/syntax_spec.ease`.
- **Lexer / parser / typecheck negative checks**: Syntactically or statically invalid programs caught by `NewLexer(...).Tokenize()` or `ParseProgram(...)` (covered in `internal/ease/ease_test.go`).

---

## 1. Lexical Structure (`README.md`)
- **Happy Path**: Unicode identifier `größe_1 = 42`, comments `# ...`, escapes `\n \t \" \\ \{`, interpolation `"Hi {name}: {1 + 2}"`, raw string `'{"id": 7}'` (1:1 without interpolation or escapes), strict `+` (`"a" + "b"`, `1 + 2`)
- **Negative Cases**:
  1. Unterminated string: `"hello`
  2. Multi-line string literal: `"hello\nworld"`
  3. Unterminated raw string `'...'`: `'hello`
  4. Non-atomic interpolation: `"{hero}"` (runtime `TypeError`)
  5. Empty interpolation: `"{}"`
  6. Unterminated interpolation: `"{x + 1"`
  7. Invalid expression inside interpolation: `"{1 + }"`
  8. Illegal character outside string: `@x = 1`
  9. Leading dot number: `.5`
  10. Trailing dot number: `5.`
  11. Mixed `+` coercion rejected: `"41" + 1`, `1 + "41"`, `"user: " + u`, `"items: " + (sequence 1, 2)` (`TypeError`)

## 2. Variables & Constants (`README.md`)
- **Happy Path**: `x = 10`, `x = x + 5`, `def pi = 3.14`
- **10 Negative Cases**:
  1. Legacy `let x = 1`
  2. Legacy `var x = 1`
  3. Legacy `set x = 1`
  4. Reassigning a constant: `def pi = 3.14` + `pi = 4`
  5. Keyword as variable name: `if = 5`
  6. Type keyword as variable name: `text = "hi"`
  7. Type keyword as variable name: `number = 5`
  8. `def` constant missing value: `def pi =`
  9. Assignment missing RHS: `x =`
  10. Assignment to literal: `1 = 2`

## 3. Functions (`to ... end`) & Arity-Based Calls (`README.md`)
- **Happy Path**: `to add a b returns number ... end`, `add 2 3`, `to mock_fetch client path` (no commas in parameter lists or calls)
- **10 Negative Cases**:
  1. Missing `end` at EOF: `to f x\n -> x + 1`
  2. Missing `end` before `test`: `to f x\n -> x\ntest\n expect 1 is 1\nend`
  3. Legacy bracketed parameters: `to f [a b]\n -> a\nend`
  4. Legacy parenthesized call: `add(1, 2)`
  5. Commas in parameters/calls: `to f a, b` / `f 1, 2`
  6. Nested `to` inside `to`
  7. Keyword as parameter name: `to f if\n -> 1\nend`
  8. Too few arguments (`add 1` -> `is error` in `.ease`)
  9. Too many arguments (`add 1 2 3` -> `is error` in `.ease`)
  10. Unknown function (`unbekannt 1` -> `is error` in `.ease`)

## 4. Records (`def`), `with` Copies & Unions (`README.md`)
- **Happy Path**: `def ticket = "vip" | "standard"`, `def outcome = status | ErrorMessage`, `def player ... end`, `player with name = "Aria"`, `hero.name`
- **10 Negative Cases**:
  1. `def` record missing `end`
  2. Logic (`to ... end`) inside `def`
  3. Statement (`say 1`) inside `def`
  4. Union with trailing pipe: `def u = "a" |`
  5. Multiline `with` missing `end`
  6. `with` missing `=`: `hero with hp 10`
  7. `with` on non-record (`42 with x = 1` -> `is error` in `.ease`)
  8. `with` with unknown field (`hero with mana = 50` -> `is error` in `.ease`)
  9. `with` with invalid union value (`hero with state = "flying"` -> `is error` in `.ease`)
  10. Missing field access (`hero.mana` -> `is error` in `.ease`)

## 5. Guards (`if`) (`README.md`)
- **Happy Path**: `if ... -> <value|stop> ... end`, `if <cond>\n  stmts...\n[else\n  stmts...]\nend`, `if cond -> <value|stop>`
- **Negative Cases**:
  1. Bare `if` without condition: `if\n x > 0\nend`
  2. `if` missing condition before `->`: `if -> 1`
  3. Orphan `else` without `if`
  4. `if` block missing `end`
  5. Single-line `if cond ->` missing value/`stop` or statement after `->` (`if x > 0 -> say x`)
  6. Legacy `check` keyword (`check x > 0 -> "ok"`) or `fail` (`fail "..."`)
  7. Top-level value return in `if`: `if x > 0 -> "A"`
  8. `-> stop` outside `for each`/`take`: `if x > 0 -> stop`
  9. Legacy `check:` with colon or bare precondition checklist without `->`
  10. Non-condition value in `if` (`if "yes" -> "ok"` -> `is error` in `.ease`)

## 6. Type Checks (`is`, `is not`) & Logic (`README.md`)
- **Happy Path**: `is`, `is not`, `<`, `<=`, `>`, `>=`, `and`, `or`, `not`, `is text`, `is number`, `is sequence`, `is set`, `is bag`, `is map`
- **10 Negative Cases**:
  1. `x is bool` (`bool` does not exist)
  2. `x is not bool`
  3. `x == 1` / `x != 1` / `x is-not 1` (removed legacy operators)
  4. `x is` missing RHS
  5. `and (1 > 0)` missing LHS
  6. `not 42` (`is error` in `.ease`)
  7. `1 and (1 > 0)` (`is error` in `.ease`)
  8. `(1 > 0) or 1` (`is error` in `.ease`)
  9. `"a" < 1` (`is error` in `.ease`)
  10. `(1 > 0) < (1 < 0)` (`is error` in `.ease`)

## 7. Strict `as` Contract & Unified Formats (`as json` / `as csv`) (`README.md`)
- **Happy Path**: `"42" as number`, `42 as text`, `"vip" as ticket`, `raw = '{"id": 7, "name": "Guest", "role": "admin"}' as json; raw as api_user`, `u as json`, `rows as csv`
- **10 Negative Cases**:
  1. Unknown Unicode type: `x as ö` (Parse/TypeError)
  2. Typo suggestion: `x as api_usre` (Parse/TypeError with suggestion)
  3. Alias `as string` (Parse/TypeError hinting `text`)
  4. `as bool` / `as boolean` (Parse/TypeError: boolean is not a built-in type)
  5. Constant after `as`: `x as pi` (forward `def`/union references are allowed)
  6. Raw text passed directly to `as <def>`: `'{"id": 7, ...}' as api_user` (`is error` in `.ease`)
  7. Missing mandatory field on `as <def>` (no silent defaults): `Missing field 'api_user.name'` (`is error` in `.ease`)
  8. Record/list passed to `as text` or `{...}` interpolation (`is error` in `.ease`)
  9. Invalid number / union / JSON in `as json` (`"abc" as number`, `"pending" as ticket`, `'{broken' as json` -> `is error` in `.ease`)
  10. Wrong JSON shape / field type (`arr = '[1, 2]' as json; arr as api_user`, `bad = '{"id": "abc", ...}' as json; bad as api_user` -> `is error` in `.ease`)

## 8. Containers (`sequence`, `set`, `bag`, `map`), `<Verb> <Container>`, `filter ... where` & `for each` Loops (`README.md`)
- **Happy Path**: `sequence 10, 25, 40`, `first scores`, `last scores`, `get scores (it.index)`, `update scores 1 99`, `sequence of number`, `sequence of player with ... end`, `set "a", "b"`, `bag "a", "a", "b"`, `map of number by text\n  "Ada" -> 10\nend`, `insert`, `update`, `remove`, `has_key`, `keys`, `values`, `filter orders where it.status is "paid" and it.amount > 50`, `filter users where contains it.email "@example.com"`, `split`/`join`/`trim`/`replace`, `load path [as text|json|csv|bytes]`, `save path data [as text|json|csv|bytes]`, `get row 1`, `get row "Header"`, `update cloud with x = it.x + it.vx`, `update cloud where it.state is "active" with x = it.x + it.vx`, `for each\n  ...\nend` (`it.index` 1-based, `if ... -> stop`), `for each in range 1 10`, `for each in xs ... end` (`it`, `it.index`), `for each in xs -> it * 2`
- **10 Negative Cases**:
  1. Legacy list literal `[1, 2, 3]` or `list 1, 2, 3`
  2. Legacy indexing `scores[0]`, `scores.0`, `scores.1`, or `scores with .1 = 99` (`SyntaxError`)
  3. `sequence of bool` / `set of bool` / `bag of bool` / `map of bool by text`
  4. `sequence of unknown_type` / `map of number by sequence of text` (non-hashable key)
  5. `sequence of number with x = 1 end`
  6. Single-line filled map literal `map of number by text "Ada" -> 10` or `map "Ada" -> 10` (`SyntaxError`)
  7. `for each` missing `end`
  8. Legacy `loop ... end` or `repeat 3 ... end`
  9. Named loop variable (`for each x in xs ... end`) or `def` field named `index`
  10. Runtime errors (`get xs 99`, `get "hi" 99`, `get xs 0`, `sequence 10, "hi"`, `append typed "bad"`, `for each in 42`, `for each\n  say it.index\nend` without exit `TypeError`, `get xs 1.5`, `42 as csv`, `save p (sequence 256) as bytes`, malformed/duplicate CSV -> `is error` in `.ease`)

## 9. Built-in Tests (`test`) & Imports (`import`) (`README.md`)
- **Happy Path**: `test ... end`, `test "label" ... end`, `expect ... is ...`, `expect ... is error`, `-> error.type / error.message end`, `import network` (`network:fetch`, `network:send`, `network.network`), `import screen` (`screen:present`, `screen.screen`, `screen.frame_state`), `import "./file.ease" as mod` (`mod:verb`, `mod.def`, `mod.const`, `as mod.def`, `is mod.def`)
- **Negative Cases**:
  1. `test` missing `end`
  2. Nested `test` inside `to`
  3. Nested `test` inside `for each`
  4. Legacy `test:` with colon
  5. `expect "label"` / `if "label"` missing `end`
  6. Error assertions require `expect ... is error` (`1 / 0 is error` without `expect`)
  7. `import nonexistent_mod` / missing `.ease` file (`ImportError`)
  8. `import "network"` (string without `as alias`) or non-relative / cyclic `.ease` import
  9. `import network` inside `to`
  10. `import` missing module name (`import\n`), `mod.fn` dot call (`TypeError` hinting `mod:fn`), `mod = 1`, `mod with ...`

## 10. Pattern Matching & Structured Extraction (`match ... end`)
- **Happy Path**: `match cmd\n "PING" -> "PONG"\nend`, `match cmd\n "PING"\n say "pong"\nend`, `res = match s\n "PORT={p as number}" -> p\n else -> 0\nend`, `entries = match lines\n "[{lvl as LogLevel}] {msg} ({...})" -> LogRecord with level = lvl, msg = msg\nend`, fixed rune widths `"{y: 4}-{m: 2}-{d: 2}"`, raw literal `'{"ok": true}'`, backreferences `"<{tag}>{body}</{tag}>"` / `"{n as number}:{n}"`, loop exit `match cmd\n "quit" -> stop\nend`
- **Negative Cases**:
  1. Adjacent variable-length placeholders (`"{a}{b}"`, `"{...}{b}"`, `"{a}{...}"`, `"{...}{...}"`)
  2. Invalid fixed width (`"{a: 0}{b}"`, `"{a: 1.5}{b}"`) or reserved `{it}` capture
  3. Empty `match` block without pattern arms or missing `end`
  4. `match` expression on `text` without `else`
  5. Top-level value return in `match` (`"A" -> 1`) or unassigned top-level sequence `match`
  6. Statement/side-effect after `->` (`"PING" -> say "ok"`, `"KEY={v}" -> v = "new"`)
  7. Non-text / `sequence of number` target in `match`
  8. Direct `def` record or `bool`/`csv`/`bytes`/`string` target in `{x as Type}`
  9. Conflicting repeated capture types (`"{n as number}-{n as text}"`, `"{n}-{n as number}"`)
  10. Mixed incompatible sequence branch return types (`number` vs `text`, `RecA` vs `RecB`) or mutating immutable capture variable in effect arm (`"KEY={v}"\n v = "new"`)

## 11. Safe Cast Fallbacks (`<expr> as <type> or <fallback>`)
- **Happy Path**: `raw as number or 0`, `ask "Port?" as number or -1`, `"404" as HttpCode or 200`, `raw as Level or "INFO"`, `(sequence "10", "bad", "20") as number or 0`, `filter (lines as number or 0) where it > 0`, `raw as number or 8080 + 1`
- **10 Negative Cases**:
  1. Wrong fallback literal type: `raw as number or "abc"` (`TypeError`)
  2. Sequence passed as fallback: `lines as number or (sequence 0)` (`TypeError`)
  3. Union fallback typo / invalid literal: `raw as Level or "TYPO"` (`TypeError` with hint)
  4. Plain unannotated `text` var for closed union: `fb = "INFO"; raw as Level or fb` (`TypeError`)
  5. Condition expression as fallback: `raw as number or (1 > 0)` (`TypeError`)
  6. `def` record contract with `or`: `raw_map as api_user or default_user` (`TypeError`)
  7. Record-only union with `or`: `raw_map as RecUnion or rec` (`TypeError`)
  8. `load` with `or`: `load "./data.csv" as csv or 0`, `load "./a.txt" as text or ""`, or chained `as` (`x as A as B`, `x as number or y as number`) (`TypeError`)
  9. Forbidden target types: `raw as bool or 0`, `raw as string or ""`, `raw as unknown or 0` (`TypeError`)
  10. Runtime non-suppression: bare `"abc" as number`, bare `(sequence "a", "b") as number`, `(1 / 0) as number or 0` -> `is error` in `.ease`

## 12. Data-Parallel Workers (`swarm for each in`)
- **Happy Path**: `xs = swarm for each in range 1 5\n -> it * 2\nend`, `to f xs returns sequence of number\n -> swarm for each in xs\n if it < 0 -> 0\n -> it\n end\nend`, `filter (swarm for each in range 1 5\n -> it * it\nend) where it > 10`, nested `swarm for each in`s, statement `swarm for each in xs\n say it\nend`
- **10 Negative Cases**:
  1. Unbounded `swarm for each\n 1\nend` (`SyntaxError`)
  2. Named variable `swarm for each x in xs ... end` (`SyntaxError`)
  3. Bare function argument `sum swarm for each in range 1 5\n it\nend` (`SyntaxError`)
  4. `-> stop` directly inside `swarm for each in` (`TypeError`)
  5. Mutating outer variable `total = total + it` inside `swarm for each in` (`TypeError` / `RuntimeError`)
  6. `ask "..."` inside `swarm for each in` (`TypeError` / `RuntimeError`)
  7. Non-sequence/non-range iterable `swarm for each in 42 ... end` or `swarm for each in "abc" ... end` (`TypeError`)
  8. Condition returned from worker `swarm for each in xs\n -> it > 1\nend` (`TypeError`)
  9. Mixed result types across worker branches (`number` vs `text`, `TypeError`)
  10. Downstream field typo `filter res where it.missing is 1` or `sum text_res` (`TypeError`)

## 13. Background Workers & Typed Inboxes (`spawn`, `inbox`, `put`, `take`, `close`)
- **Happy Path**: `ch = inbox of ClientEvent`, `spawn produce ch`, `spawn mod:emit ch 10`, `put ch val`, `take ch\n say it.kind\n if it.val > 10 -> stop\nend`, `close ch` (idempotent)
- **10 Negative Cases**:
  1. `spawn 1 + 2` / `spawn say "hi"` (non-call `SyntaxError`)
  2. `ch = inbox number` (missing `of`, `SyntaxError`)
  3. `ch = inbox of bool` / `inbox of csv` / `inbox of unknown` (`TypeError`)
  4. `put ch "bad"` on `inbox of number` (`TypeError`)
  5. `put ch "TYPO"` on union inbox (`TypeError`)
  6. `put xs 1` on non-inbox (`TypeError`)
  7. `close x` / `take xs ... end` on non-inbox (`TypeError`)
  8. `take ch\n say it.missing\nend` (`TypeError` via inferred `ElemType`)
  9. `take ch` missing `end` (`SyntaxError`)
  10. `put closed_ch "late"` -> `RuntimeError` (`Cannot 'put' into a closed inbox`)

## 14. `inbox`-Driven TCP & HTTP Servers (`std/network`, `tests/13_net_sockets.ease`, `examples/07_http_server.ease`)
- **Happy Path**: `requests = inbox of network.http_request`, `port = network:serve_http 0 requests`, `network:reply_text req 200 "ok"`, `network:reply_json req 200 rec`, `clients = inbox of network.tcp_client`, `network:serve_tcp 0 clients`, `network:tcp_send client "msg\n"`, `close requests` / `close clients` / `close client.lines`
- **Negative / Safety Cases**:
  1. Port out of range (`-1`, `65536`) or non-integer port (`RuntimeError`)
  2. Non-inbox passed to `serve_http` / `serve_tcp` (`TypeError`)
  3. Invalid HTTP status code (`< 100` or `> 599`) in `reply_text` / `reply_json` (`RuntimeError`)
  4. Sending to a closed `tcp_client` via `tcp_send` (`RuntimeError`)
  5. `InboxValue.AddOnClose` runs callbacks once on `close` (and immediately if already closed)
  6. Headless `--check` mode returns `0` from `serve_http` / `serve_tcp` without blocking
  7. Runtime shutdown (`ev.Close()`) closes open listeners/connections and unblocks servers cleanly
