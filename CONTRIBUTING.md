# Contributing to Ease

Thank you for your interest in **Ease**! This guide explains the repository architecture, where you can make meaningful contributions, local setup requirements, and the language design invariants that every change must preserve.

---

## 1. Architecture & Where to Contribute

The entire Ease toolchain lives in a single, self-contained Go module:

```text
.
├── cmd/ease/main.go             # CLI entrypoint (run, check, test, build, ast, tokens, repl, lsp, version)
├── cmd/ease/main_test.go        # CLI subprocess tests (system.arguments, system:exit codes & stderr)
├── internal/ease/
│   ├── token.go                 # Token types and reserved keywords
│   ├── lexer.go                 # Scanner (numbers, strings with {interpolation}, raw '...', # comments, operators)
│   ├── ast.go                   # AST node definitions for declarations, statements, and expressions
│   ├── parser.go                # Core parser, statement parsing & diagnostic helpers
│   ├── parser_decl.go           # Two-pass signature collection, imports, defs/unions, functions & test blocks
│   ├── parser_expr.go           # Precedence-climbing expressions, calls, `with`/`where`/`as`, lists & inboxes
│   ├── parser_match.go          # `match` pattern, statement & expression parsing
│   ├── typecheck.go             # Core static typecheck validator, scope setup & expression dispatcher
│   ├── typecheck_flow.go        # Function return/`void` consistency, statement flow & condition narrowing
│   ├── typecheck_match.go       # `match` pattern binding, target classification & list-match inference
│   ├── typecheck_concurrency.go # `swarm loop`, `spawn`, `inbox`, `put`/`take`/`close` static checks
│   ├── typecheck_cast.go        # `as` target/format validation (`json`/`csv`/`bytes`), `save` rules & `or` fallbacks
│   ├── typecheck_unions.go      # Union type resolution, 3 compile-time guardrails, narrowing & exhaustiveness
│   ├── checker.go               # Data-driven soft-assert test runner (`test` blocks, `is error`, context reports)
│   ├── eval.go                  # Tree-walking evaluator, statement execution & user/module function calls
│   ├── eval_env.go              # Thread-safe hot-swappable `Env`, scopes, mutability & assignment analysis
│   ├── eval_ops.go              # `match` list evaluation, immutable `with` cloning, `is` & vector arithmetic
│   ├── values.go                # Runtime value representations, formatting, freezing & structural equality
│   ├── match.go                 # Full-string pattern matching and typed extraction engine (`match`)
│   ├── swarm.go                 # Bounded data-parallel `swarm loop` worker pool and deterministic ordering
│   ├── inbox.go                 # Typed concurrent FIFO `inbox`, `spawn` workers, service isolation & lifecycle cleanup
│   ├── builtins.go              # Fixed-arity built-in verbs (`ask`, `count`, `range`, file I/O, HTTP/screen/random/synth dispatch)
│   ├── net_builtins.go          # `inbox`-driven HTTP & TCP server host bridges (`serve_http`, `reply_*`, `serve_tcp`, `tcp_send`)
│   ├── random_builtins.go       # Goroutine-safe randomness bridges via `math/rand/v2` (`roll`, `pick`, `shuffle`)
│   ├── synth.go                 # Retro chiptune waveform synthesizer & headless validation (`synth:play`)
│   ├── service.go               # `ease serve` supervisor, fail-fast checks, `--watch` hot-code-swap & graceful shutdown
│   ├── debug_server.go          # Opt-in `127.0.0.1` loopback debug socket (`:status`, `:funcs`, `:reload`, live eval)
│   ├── debug.go                 # Thread-safe `DebugController` (breakpoints, stepping, scopes, variables, watch eval)
│   ├── dap.go                   # Debug Adapter Protocol (`ease dap`) stdio server for VS Code stepping
│   ├── lsp.go                   # Language Server Protocol (`ease lsp`) diagnostics, outline, completion & cache
│   ├── lsp_nav.go               # LSP Go-to-Definition, Hover & Find References (local & cross-file)
│   ├── cast.go                  # Strict `as` casting, `or` fallback coercion, JSON/CSV formatting & parsing
│   ├── screen.go                # Ebitengine main-thread renderer (60/"unlimited" TPS, shapes, `screen.event` inbox, `--ci` simulation)
│   ├── stdlib.go                # Embedded `std/*.ease` loader (`//go:embed`) and `EASE_STD` disk override
│   ├── bundle.go                # Standalone executable packer (`EASE_BUNDLE_V1`)
│   ├── wasm_enc.go              # Pure-Go WebAssembly 1.0 binary encoder (sections, LEB128, opcodes)
│   ├── wasm_rt.go               # WASM linear-memory allocator, string/list/math runtime & host imports
│   ├── wasm_compile.go          # Ease-to-WASM bundle compiler (`--target wasm`), validation & data layout
│   ├── wasm_codegen.go          # Ease AST-to-WASM bytecode lowering & non-blocking `ease_step` state machine
│   ├── wasm_assets.go           # Static HTML5 Canvas host (`index.html`, `ease_host.js`) & WebAudio synth
│   ├── logo.go                  # Embedded Ease brand mark/banner helpers
│   ├── errors.go                # Structured `EaseError` diagnostics with source snippets and hints
│   ├── version.go               # Toolchain version metadata
│   ├── ease_test.go             # Core Go test suite (lexer, parser, arity calls, evaluator, `check`, `swarm`/`inbox`)
│   ├── ease_match_test.go       # Pattern matching (`match`) statement, expression & capture Go tests
│   ├── ease_io_modules_test.go  # File I/O (`load`/`save`/CSV), `ask` EOF, UTF-8/NFC, file modules & bundle Go tests
│   ├── typecheck_test.go        # Static typecheck, union narrowing, exhaustiveness & format-model Go tests
│   ├── cast_json_test.go        # JSON/CSV `as` casts, `or` fallbacks & list coercion Go tests
│   ├── net_test.go              # HTTP/TCP inbox server concurrency and lifecycle Go tests
│   ├── random_test.go           # `random:roll`, `pick`, `shuffle` & concurrency Go tests
│   ├── screen_test.go           # Screen config, color/shape parsing, and headless `screen.event` inbox Go tests
│   ├── synth_test.go            # Synthesizer note parsing, headless rendering & concurrency Go tests
│   ├── spawn_inbox_test.go      # `spawn` / `inbox` worker isolation and backpressure Go tests
│   ├── swarm_test.go            # `swarm loop` ordering, isolation and error-reporting Go tests
│   ├── serve_test.go            # `ease serve` hot-reload, debug socket & lifecycle Go tests
│   ├── wasm_test.go             # Pure-Go WASM validation, Node.js WebAssembly execution & golden tests
│   ├── lsp_test.go              # LSP server diagnostics and protocol Go tests
│   ├── dap_test.go              # DAP stepping debugger, breakpoints, scopes & watch evaluation Go tests
│   ├── logo_test.go             # Logo/CLI banner Go tests
│   └── std/
│       ├── network.ease         # `network` stdlib module (HTTP client + `inbox`-driven HTTP & TCP servers)
│       ├── random.ease          # `random` stdlib module (`roll`, `pick`, `shuffle`)
│       ├── screen.ease          # `screen` stdlib module (`fps_mode`, `event`, 2D shapes, `open` & `present`)
│       ├── synth.ease           # `synth` stdlib module (`wave_kind`, `melody`, `play`)
│       └── system.ease          # `system` stdlib module (`arguments`, `ok`, `exit`, `command`, `process_report`, `run`)
├── examples/                    # Runnable examples (00–11, fibonacci, showcase) and reference specs
├── tests/                       # Language feature test files (01–16) executed via `ease test`
└── .github/workflows/ci.yml     # Cross-platform CI pipeline (Ubuntu Linux with -race, and Windows)
```

### High-Value Contribution Areas

| Area | Key Files | Typical Tasks |
| :--- | :--- | :--- |
| **Standard Library (`std/`)** | `internal/ease/std/*.ease`, `internal/ease/stdlib.go`, `eval.go` | Add clean Ease record blueprints (`def`) backed by minimal Go host bridges (e.g., `file`, `time`, `math`) |
| **Parser & Diagnostics** | `internal/ease/parser*.go`, `errors.go` | Improve beginner-friendly error messages, source spans, and actionable recovery hints |
| **Typechecker** | `internal/ease/typecheck*.go` | Extend static validation, union narrowing, format contracts, and concurrency checks |
| **Evaluator & Built-ins** | `internal/ease/eval*.go`, `builtins.go` | Add well-tested built-in verbs, tighten edge-case handling, and keep runtime limits safe |
| **Graphics & Input (`screen`)** | `internal/ease/screen.go`, `std/screen.ease` | Extend drawing primitives or input events while preserving deterministic `--ci` headless behavior |
| **Examples & Feature Tests** | `examples/*.ease`, `tests/*.ease`, `internal/ease/ease*_test.go` | Expand regression coverage, edge-case specs, and clear real-world examples |
| **Docs & Developer Tooling** | `README.md`, `CONTRIBUTING.md`, `.github/workflows/` | Keep the BNF grammar and docs aligned with the parser, improve CI, or add editor syntax support |

---

## 2. Prerequisites & Local Setup

- **Go**: Version declared in [`go.mod`](go.mod) (`go 1.27.4`).
- **Linux additional system packages** (required by Ebitengine for `go build` and `go test`):
  ```bash
  sudo apt-get update
  sudo apt-get install -y libc6-dev libgl1-mesa-dev libxcursor-dev libxi-dev \
    libxinerama-dev libxrandr-dev libxxf86vm-dev libasound2-dev pkg-config
  ```
- **Windows**: No extra OS system libraries are needed beyond Go.

### Building, CLI Reference & Running Checks Locally

**Linux / macOS:**

```bash
go vet ./...
go test -race -v ./...
go build -o ease ./cmd/ease

for f in tests/*.ease; do ./ease test "$f"; done
./ease run examples/06_window.ease --ci
./ease run examples/07_http_server.ease --ci
./ease run examples/08_haunted_hotel.ease --ci
./ease test examples/08_haunted_hotel.ease
```

**Windows (PowerShell):**

```powershell
go vet ./...
go test -v ./...
go build -o ease.exe .\cmd\ease

Get-ChildItem tests\*.ease | ForEach-Object { .\ease.exe test $_.FullName }
.\ease.exe run examples\06_window.ease --ci
.\ease.exe run examples\07_http_server.ease --ci
.\ease.exe run examples\08_haunted_hotel.ease --ci
.\ease.exe test examples\08_haunted_hotel.ease
```

**Local stdlib override:** Pass `EASE_STD=internal/ease/std` from the repository root (or `EASE_STD=1` when running inside a directory with `./std/`) to test changes to `std/network.ease` or `std/screen.ease` without rebuilding embedded files.

**CLI Reference:**

```text
ease run <file.ease> [--json] [--ci] [--trace]       Run an Ease program (optionally running tests/headless CI, tracing, or emitting JSON)
ease serve <file.ease> [--port <n>] [--watch] [--debug] [--debug-port <n>] [--json]
                                                     Run a persistent service with crash-isolated workers, live hot-reload & opt-in loopback debug port
ease check <file.ease> [--json]                      Parse and type-check without executing
ease test <file.ease> [--json] [--verbose] [--trace] Run all 'test' assertions
ease build <file.ease> [-o <out>]                    Package an Ease program into a standalone executable
ease ast <file.ease> [--json]                        Inspect parsed defs, functions, checks, and statements (or full AST JSON)
ease tokens <file.ease>                              Inspect lexer tokens with line/column positions
ease repl                                            Start interactive Ease REPL
ease lsp                                             Start Language Server (stdio JSON-RPC for editors)
ease version                                         Print Ease CLI version
```

Shorthand: `ease <file.ease>` is equivalent to `ease run <file.ease>`.

---

## 3. Language Design Invariants (Read Before Opening a PR)

Ease intentionally optimizes for cognitive simplicity and syntactic uniformity. Please uphold these invariants across all contributions:

1. **Uniform Bracket-Free, Comma-Free Arity-Based Calls**: Call verbs directly by name (`add 2 3`, `sum_squares range 1 5`) and declare parameters with `to <verb> param1 param2` — never introduce `fn(...)` call syntax, commas between arguments/parameters, or `[params]` parameter lists. Parentheses `(...)` are strictly for expression grouping and compound arguments (e.g., `add (1 + 2) 3`, `fib (n - 1)`). Commas are reserved for `sequence` literals (`sequence 1, 2, 3`) and single-line `with` updates (both record fields and sequence positional updates).
2. **1-Based Plain-English Lookups for Sequences and Dot Notation for Records**: Index sequences 1-based (`first xs`, `last xs`, `get xs i [or fb]`) and access record fields consistently with `.` (`player.hp`). Build sequences with `sequence 1, 2, 3` or `sequence of <type>` and update positions with `update xs pos val`.
3. **Logic-Free Data Blueprints (`def`)**: Keep `def` declarations pure data structures with defaults and union constraints (`"a" | "b"`). Behavior belongs exclusively in verbs (`to ... end`).
4. **Strict Boundary Between Parsing, Shape & Meaning (Zero Implicit Magic)**:
   - Explicit format conversion (`as json`, `as csv`) is strictly separated from `as <type>` shape validation (and chained `as` is forbidden).
   - `as <type>` enforces **shape / type conformity** only on structured `map`/`record` values (raw `text` -> `TypeError`), requires **every field declared in `def`** without default-filling (`Missing field '<type>.<field>'`), and restricts `as text` + `{...}` interpolation to atomic (`text`, `number`) values. Default filling belongs exclusively to `<def> with ...`.
   - `to ...` + `if` handles **domain validity** (business rules, ranges, invariants).
5. **No Legacy Syntax Regressions & Arrow Law**: Do not reintroduce `do`, `fail`, `decode_json`, `encode_json`, `push`, `raises`, `let`, `var`, `set`, `report`, `return`, `check`, `test:`, `check "..."`, `check:`, `[a b]` parameter blocks, or `[]` list literals/indexing. Preserve the Arrow Law (`-> <value>`, `-> stop`, or `-> end` only — never statements/side effects after `->`; `to` functions without `-> <value>` are `void` procedures).
6. **Tests & Docs Ship Together**: Every change to lexing, parsing, evaluation, or standard modules must include Go unit tests in `internal/ease/ease_test.go`, corresponding `.ease` coverage in `tests/` or `examples/`, and an exact update to the BNF grammar and docs in `README.md` if syntax changed.

---

## 4. Pull Request Checklist

- [ ] `go vet ./...` passes with zero warnings.
- [ ] `go test -v ./...` passes completely (with `-race` on Linux).
- [ ] All `tests/*.ease` files and offline `examples/*.ease` files pass `ease test`.
- [ ] Any syntax or built-in changes are accurately reflected in `README.md` (including the BNF grammar).
- [ ] Cross-platform cleanliness verified (use `filepath`, append `.exe` only when `runtime.GOOS == "windows"`).
