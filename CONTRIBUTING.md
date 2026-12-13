# Contributing to Ease

Thank you for your interest in **Ease**! This guide covers the repository layout, local setup and CI commands, and the language design invariants every change must preserve.

---

## 1. Repository Layout

Ease lives in a single, self-contained Go module:

```text
.
├── cmd/ease/                  # CLI entrypoint (run, serve, check, test, build, ast, tokens, repl, lsp, dap, version)
├── cmd/ease-wasm-host/        # Standalone wazero WASM host stub embedded into slim `wasm-exe` binaries
├── internal/ease/             # Lexer, parser, typechecker, evaluator, containers (`set`/`bag`/`map`/`grid`),
│   │                          # `match`, `swarm`/`inbox`, `serve`, LSP/DAP, Ebitengine `screen`, WASM compiler & tests
│   └── std/                   # Embedded `std/*.ease` modules (`network`, `random`, `screen`, `synth`, `system`)
├── editors/vscode/            # VS Code extension (`extension.js`, grammar, `build_vsix.go` packager)
├── tools/ci/                  # Unified CI & release pipeline (`gofmt`, `go vet`, `go test`, `.ease` suite, `llms.txt` gate)
├── tests/                     # Feature tests (`01`–`19`), `conformance/`, `negative/`, and `benchmark/`
├── examples/                  # Runnable examples (`00`–`15`, `051_network`, `fibonacci`, `showcase`, `syntax_spec`)
├── llms.txt                   # Canonical single-file language specification (checked by CI)
└── .github/workflows/         # `ci.yml` (Linux `-race` + Windows) and `release.yml`
```

### High-Value Contribution Areas

| Area | Key Files | Typical Tasks |
| :--- | :--- | :--- |
| **Standard Library (`std/`)** | `internal/ease/std/*.ease`, `internal/ease/stdlib.go` | Add clean `def` blueprints backed by minimal Go host bridges |
| **Parser & Diagnostics** | `internal/ease/parser*.go`, `errors.go` | Improve error messages, source spans, and recovery hints |
| **Typechecker & Containers** | `internal/ease/typecheck*.go`, `containers.go` | Extend static validation, union narrowing, and container semantics |
| **Evaluator & Built-ins** | `internal/ease/eval*.go`, `builtins.go` | Add well-tested built-in verbs, tighten edge cases, preserve limits |
| **WASM & Tooling** | `internal/ease/wasm_*.go`, `lsp*.go`, `dap.go` | Improve WASM lowering, `ease lsp` navigation, or `ease dap` stepping |
| **Examples & Tests** | `examples/*.ease`, `tests/**/*.ease`, `internal/ease/*_test.go` | Expand conformance, negative, and regression coverage |

---

## 2. Prerequisites & Local Setup

- **Go**: Version declared in [`go.mod`](go.mod) (`go 1.27.4`).
- **Node.js** (optional locally, used in CI): v20+ for WASM host parity and `editors/vscode/extension.js` syntax checks.
- **Linux system packages** (required by Ebitengine for `go build` / `go test`):
  ```bash
  sudo apt-get update && sudo apt-get install -y --no-install-recommends \
    libc6-dev libgl1-mesa-dev libxcursor-dev libxi-dev \
    libxinerama-dev libxrandr-dev libxxf86vm-dev libasound2-dev pkg-config
  ```
- **Windows**: No extra OS libraries are needed beyond Go.

### Running CI & Building Locally

Run the full CI pipeline (formatting, `go vet`, `go test`, CLI build, `tests/*.ease`, `examples/*.ease`, packaging smoke tests, and the `llms.txt` gate) with one command:

```bash
go run ./tools/ci -race -vscode   # Linux (drop -race on Windows; add -vscode to also build the .vsix)
```

> **How `wasm-exe` embedding works:** `go run ./tools/ci` automatically compiles `./cmd/ease-wasm-host` and embeds it into the `ease` binary via `-tags embedwasmhost`. A plain `go build ./cmd/ease` (without that tag) works in dev mode and rebuilds the host stub via the Go toolchain on demand when needed.

**Local stdlib override:** Pass `EASE_STD=internal/ease/std` from the repository root (or `EASE_STD=1` inside a directory with `./std/`) to test `std/*.ease` edits without rebuilding.

### CLI Reference

```text
ease run <file.ease> [--json] [--ci] [--trace]
ease serve <file.ease> [--port <n>] [--watch] [--debug] [--debug-port <n>] [--json]
ease check <file.ease> [--json]
ease test <file.ease> [--json] [--verbose] [--trace]
ease build <file.ease> [--target exe|wasm|wasm-exe|bundle] [-o <out>]
ease ast <file.ease> [--json]
ease tokens <file.ease>
ease repl
ease lsp
ease dap
ease version
```

Shorthand: `ease <file.ease>` is equivalent to `ease run <file.ease>`.

---

## 3. Language Design Invariants (Read Before Opening a PR)

1. **Uniform Bracket-Free, Comma-Free Arity-Based Calls**: Call verbs directly (`add 2 3`, `sum_squares range 1 5`) and declare parameters with `to <verb> param1 param2` — never `fn(...)` call syntax or `[params]` lists. Parentheses `(...)` are strictly for expression grouping and compound arguments (`fib (n - 1)`). Commas are reserved for `sequence`/`set`/`bag` literals and single-line `with` updates. **Do not use underscores in new built-in or stdlib verb names** (avoids Python-syntax bias for LLMs).
2. **Containers & 1-Based Indexing**: `sequence` (`first`, `last`, `get xs i [or fb]`, `update xs pos val`) and `grid` (`get g x y [or fb]`, `update g x y val`) are 1-based; record fields use `.` (`player.hp`). `set` (unique hashable items), `bag` (multiset), `map` (persistent HAMT `map of <Val> by <Key>`), and `grid` (2D `(x, y)`) follow strict typechecker rules documented in [`llms.txt`](llms.txt).
3. **Logic-Free Data Blueprints (`def`), Constrained Domains & Required Fields**: Keep `def` declarations pure data structures with constrained number bounds (`number >= 0`), composable text patterns (`"{Digit: 4}"`, no regex), union constraints (`"a" | "b"`), and explicit required fields (`number`, `text`, domain types, or required-field records — never fake `0`/`""` dummies). Behavior belongs exclusively in verbs (`to ... end`), and Ease enforces **one canonical syntax per concept**.
4. **Strict Boundary Between Parsing, Shape & `match`**:
   - Format parsing (`as json`, `as csv`) is strictly separated from `as <type>` shape validation (chained `as` is forbidden). `as <type>` enforces every declared `def` field without default-filling (`<def> with ...` handles defaults), and `{...}` / `as text` interpolation only accepts atomic (`text`, `number`) values.
   - `match` supports typed captures (`{name}`, `{name: N}`, `{name as number|Union}`) and anonymous wildcards (`{...}`, `{...: N}`, `{... as <type>}`); unused single `{name}` captures are statically rejected (use `{...}`).
5. **No Legacy Syntax Regressions & Arrow Law**: Do not reintroduce `do`, `fail`, `decode_json`, `encode_json`, `push`, `raises`, `let`, `var`, `set x = ...` (assignment keyword; `set` is now exclusively the container type), `report`, `return`, `check`, `test:`, `check "..."`, `[a b]` parameter blocks, or `[]` list literals/indexing. Preserve the Arrow Law (`-> <value>`, `-> stop`, or `-> end` only — never statements after `->`).
6. **Declarative Top-Level, Scope Symmetry & `llms.txt` Integrity Gate**:
   - Normal `.ease` files allow only declarative items (`import`, `def`, `to`, `test`) and explicit entrypoints (`say` or void `to` / module calls) at top level — never top-level variables or control flow. Both `to` procedures and `test` blocks are isolated from `step` / REPL mutable variables (sharing only `def` constants).
   - `test ... end` blocks run hermetically: top-level entry calls do **not** execute during `ease test`, and screen/audio/net run in headless mode.
   - Any syntax, keyword, or built-in change must keep [`llms.txt`](llms.txt) in sync. CI enforces `< 16,000` chars, **100 % keyword/built-in coverage**, and a passing `VERIFIED EXAMPLE`.

---

## 4. AI & Human Contribution Protocol (Zero Reward-Hacking)

Ease explicitly welcomes both human engineers and coding AIs — under strict, verifiable engineering rules:

1. **Never Tamper with the Thermometer (Zero Test/Fuzzer Weakening):**
   Never weaken, delete, or swap fuzz inputs, test values (such as `"3.14"`), quality thresholds (`TestParityGeneratorQuality >= 95%`), or negative assertions for more convenient values just to make a test pass. Every discovered divergence is a real bug: fix the root cause in the compiler/runtime or escalate openly to the maintainer.
2. **Full 5-Layer Symmetry & Full Precision:**
   Every language change must land synchronously across all 5 layers: (1) Lexer/Parser + anti-hallucination hints, (2) Typechecker including parameter specialization & `knownVariants` indirection, (3) Go Evaluator, (4) WASM Backend (`wasm_compile`, `wasm_codegen`, `wasm_rt`) with full IEEE-754 `f64` precision matching Go, and (5) LSP & [`llms.txt`](llms.txt).
3. **Orthogonality Over Point-Patches:**
   No local `if`-patches for individual test cases! Always check all orthogonal axes: single value vs. container (`sequence`/`set`/`map`/`grid`), literal vs. variable vs. parameter, literal union vs. domain type vs. mixed union.
4. **Subtraction Before Addition (Anti-Bloat):**
   Before adding code or documentation to [`llms.txt`](llms.txt) (`< 16,000` chars), check what redundancy can be removed or extracted into a shared helper.
5. **Mandatory Adversarial Verification:**
   Required before completion: a green `go run ./tools/ci` (including 3-way parity Go / Node-WASM / `wasm-exe`, `TestMetamorphicLiteralIndirection`, and Differential Fuzzing). Silent `if err != nil { return }` loops without a validity-rate gate are forbidden.
6. **Radical Diff Transparency:**
   In your final report, openly disclose all edge cases, any modified existing assertions (with justification!), and key design decisions.

---

## 5. Pull Request Checklist

- [ ] `go run ./tools/ci` passes (on Linux with `-race`; include `-vscode` when touching `editors/vscode/`).
- [ ] New language features include Go unit tests in `internal/ease/*_test.go` and `.ease` coverage in `tests/` or `examples/`.
- [ ] Syntax, keyword, or built-in changes are reflected in [`llms.txt`](llms.txt) (and pass the `llms.txt` gate).
- [ ] Cross-platform cleanliness verified (`filepath`, `.exe` suffix only when `runtime.GOOS == "windows"`).

### Go Code Quality Gates (`tools/lint`)
- **Early Returns (`easeifelse`)**: Avoid `else { ... }` blocks immediately after an `if` branch ending in `return`, `continue`, `break`, or `goto` (unless `else` uses a variable declared in the `if` init).
- **Complexity & Nesting (`easecog`)**: New Go functions must stay within `cognitive_complexity <= 50` and `max_nesting <= 5`. Prefer shallow early returns and cohesive helpers; flat `switch` cases are not penalized for nesting.
- **Shrinking Baseline**: Legacy functions exceeding these thresholds are pinned in `tools/lint/baseline.go`. Refactoring a pinned function below its baseline requires updating or removing its baseline entry (`tools/lint` enforces this automatically).

---

## 6. VS Code Extension

The VS Code extension (LSP, DAP debugging, syntax highlighting, run/test commands, and `.vsix` packaging) is documented in [`editors/vscode/README.md`](editors/vscode/README.md).
