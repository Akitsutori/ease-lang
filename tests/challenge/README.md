# EASE `llms.txt` Challenge

This standalone `uv` project under `tests/challenge/` evaluates whether smaller local AI models can produce idiomatic, compilable, and functionally correct EASE code for open-ended tasks (such as Advent of Code / *Dusty Shed*) **using only [`llms.txt`](../../llms.txt)**—without tool calling or compiler feedback.

## Scope vs. `tests/benchmark/`

- **`tests/benchmark/`** targets individual language constructs across 14 isolated arenas with a deterministic Go grader and a Google AI Studio runner.
- **`tests/challenge/`** provides a reproducible end-to-end evaluation on real-world problem statements using a local `llama.cpp` server, helping surface gaps, misunderstandings, and compression opportunities in `llms.txt` (limit: `< 16,000` characters).

## Prerequisites & Model Cache

- [`uv`](https://docs.astral.sh/uv/) (Python project with no external dependencies; runs completely offline)
- Compiled `ease` binary (`ease` or `ease.exe`) in the repository root (or passed via `--ease-bin`)
- `llama-server` (and optionally `llama-cli`) from `llama.cpp` (passed via `--llama-bin` or configured in the runner)
- **Model cache (`HF_HOME`):** Set the `HF_HOME` environment variable (or pass `--hf-home <path-to-hf-cache>`) to control where GGUF models are stored.
- By default, the script runs with **`--offline`** so no models are downloaded unexpectedly.

### Inspect Cached Models / Pre-fetch a Model

```powershell
$env:HF_HOME = "<path-to-hf-cache>"
<path-to-llama-server> --cache-list
```

To download a specific model into the cache once (or run `run_challenge.py` directly with `--allow-download`):

```powershell
$env:HF_HOME = "<path-to-hf-cache>"
<path-to-llama-cli> -hf <user>/<model>:<quant> -p "hi" -n 1
```

## Running the Challenge

### 1. Pilot Run (Default: `gemma-4-12b-it-GGUF:Q5_K_M`, budgets `256` & `512`, `ctx=10240`)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter0_baseline `
  --llama-bin <path-to-llama-server> `
  --hf-home <path-to-hf-cache>
```

### 2. Customizing Parameters (e.g., Budgets, Trials & Multiple Models)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter1_llms_fix `
  --llama-bin <path-to-llama-server> `
  --hf-home <path-to-hf-cache> `
  --models "unsloth/gemma-4-12b-it-GGUF:Q5_K_M,unsloth/gemma-4-E4B-it-GGUF:BF16,unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS,unsloth/Ministral-3-14B-Reasoning-2512-GGUF:Q5_K_M" `
  --budgets "256,512" `
  --trials 2 `
  --ctx-size 10240
```

Verified model IDs for the 5-model suite (fits in 16 GB VRAM):
- `unsloth/gemma-4-12b-it-GGUF:Q5_K_M`
- `unsloth/gemma-4-E4B-it-GGUF:BF16`
- `unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS`
- `unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS`
- `unsloth/Ministral-3-14B-Reasoning-2512-GGUF:Q5_K_M`

### 3. Python Control Group (Ceiling Baseline without `llms.txt`)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter0_python_control `
  --lang python `
  --llama-bin <path-to-llama-server> `
  --hf-home <path-to-hf-cache> `
  --models "unsloth/gemma-4-12b-it-GGUF:Q5_K_M,unsloth/gemma-4-E4B-it-GGUF:BF16,unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS,unsloth/Ministral-3-14B-Reasoning-2512-GGUF:Q5_K_M" `
  --budgets "256,512" `
  --trials 2 `
  --ctx-size 10240
```

### 4. Grammar-Constrained Decoding (GBNF) with Local Models

With `--grammar ease.gbnf`, local `llama.cpp` generations in Turn 2 can be formally constrained to valid EASE syntax:
- Prevents bracket/semicolon syntax (`{ ... }`, `;`) from Python/Go/JS and enforces `end`-terminated blocks.
- Uses a Trie-DFA to exclude reserved keywords, built-ins, stdlib modules, and common foreign keywords (`while`, `return`, `void`, `main`, `for_each`, etc.) from being emitted as identifiers.
- Enforces exact built-in/stdlib arities and named `with` fields on records.

To regenerate the grammar after language or compiler changes (from the repository root):

```powershell
go run ./tests/benchmark/local/gen_gbnf/main.go
```

**Why Two-Pass Reasoning -> GBNF?** Because `llama-server` runs with `--reasoning on` and applying a GBNF constraint directly suppresses `<think>` tokens or collides with the thinking format, `run_challenge.py` automatically splits Turn 2 into two passes when `--grammar` is set:
1. **Pass 2a (Unconstrained Reasoning):** Thinks freely within `--budgets` (`reasoning_content`) and produces planning notes.
2. **Pass 2b (Strict GBNF Code Generation):** Passes those planning notes with `chat_template_kwargs: {"enable_thinking": false}`, active `ease.gbnf`, and `stop: ["```"]` so syntactically valid EASE code is emitted directly.

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter_gbnf `
  --llama-bin <path-to-llama-server> `
  --hf-home <path-to-hf-cache> `
  --models "unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS" `
  --budgets "512" `
  --trials 1 `
  --grammar ease.gbnf `
  --ctx-size 10240
```

*(Accepts paths relative to either the repository root, such as `ease.gbnf`, or `tests/challenge/`, such as `../../ease.gbnf`.)*

Key flags:
- `--tag <name>`: Creates a dedicated result directory under `tests/challenge/results/<tag>_<timestamp>/` and automatically saves `llms_snapshot.txt` for direct before/after comparison.
- `--llama-bin <path>`: Path to the `llama-server` executable.
- `--hf-home <path>`: Path to the `HF_HOME` model cache directory.
- `--ease-bin <path>`: Path to the compiled `ease` binary (defaults to `ease.exe` in the repository root).
- `--grammar <path>`: Enables Two-Pass Reasoning -> GBNF in Turn 2 (only with `--lang ease`) and saves a copy as `grammar_snapshot.gbnf` in the result directory.
- `--budgets 256,512`: Restarts `llama-server` per `(model, budget)` with `--reasoning on --reasoning-format deepseek --reasoning-budget <N>` (since `llama-server` ignores the per-request field in the JSON body) and verifies exact thinking tokens via `/tokenize`.
- `--budget-message "..."`: Optional text injected at the budget cutoff (default: empty, so the thinking token limit is strictly respected).
- `--ctx-size 10240`: Minimal setup (~5k `llms.txt` + ~0.5k puzzle + thinking + code) with `-ctk q8_0 -ctv q8_0` for 16 GB VRAM.
- `--allow-download`: Disables `--offline` if missing models should be downloaded automatically.

## Test Protocol (per Trial)

1. **Turn 1:** `llms.txt` + `"Learn this programming language."`
2. **Turn 2:** Puzzle text ([`puzzles/dusty_shed_d1.txt`](puzzles/dusty_shed_d1.txt)) + prompt requesting a complete, idiomatic EASE solution in a ```` ```ease ... ``` ```` block (no tools, single attempt, no compiler feedback).
3. **Evaluation:** `ease check --json`, `ease ast --json`, and `ease run --json --ci` (verifying the sample output `186276`). All results, `llms_snapshot.txt` (plus `grammar_snapshot.gbnf` when `--grammar` is used), `.ease` files, server logs, and `report.md` are saved under `tests/challenge/results/<tag>_<timestamp>/` (gitignored).

## The 5 Evaluation Categories

1. **Correctness:** Valid EASE syntax and types (`ease check`), error-free execution (`ease run`), and exact output on the sample data (`186276`).
2. **Completeness:** Self-contained runnable program including sample data, frequency counting, top-3 selection, multiplication, and output—without `TODO` gaps or truncated responses.
3. **Idiomaticity:** Uses idiomatic EASE patterns from `llms.txt` (`bag` + `count`, `set`, `sort ... by -...`, 1-line projections, `def` records, verb-first `to` names, `test` block) rather than a 1:1 Python/C translation.
4. **Cognitive Simplicity:** Clear, linear data flow, shallow nesting, minimal mutable state, and readable names.
5. **Conciseness:** Lean solution without unnecessary boilerplate or dead helper functions, while remaining readable.
