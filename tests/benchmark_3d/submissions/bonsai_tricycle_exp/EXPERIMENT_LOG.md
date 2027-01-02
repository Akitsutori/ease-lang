# Experiment Log: Bonsai 2.5 27B — GLB-to-Ease Reconstruction (Stage 1)

## 1. Introduction & Motivation
With `llms.txt` and `skills/ease-3d-assets/SKILL.md`, **Ease** provides compact guides that enable language models to produce modular, PBR-calibrated 3D assets as `.glb`. While large cloud models already demonstrate this quality (see reference asset `kids_tricycle`), it remained an open question whether a heavily quantized, **locally hosted 16 GB GPU model** (`Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf`, 2-bit ternary) can also generate strong Ease 3D code under methodical guidance.

In an earlier one-shot benchmark on `llms.txt`, Bonsai achieved only `Check@1: 9/20` and `Pass@1: 7/20`. This experiment systematically tests whether **iterative, compiler-assisted, methodical guidance** by a larger model (Gemini) closes that gap for 3D asset authoring.

## 2. Hypothesis, Hypothesis Tree & Success Criteria
| **H0 (Main Gating Hypothesis):** *With* exact structural, dimensional, rotational, material, and hierarchy specifications from a real `.glb` plus methodical guidance, `Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf` can produce compilable, modular Ease 3D code. If H0 fails, Stage 2 (free text/image-to-3D) is skipped immediately. **→ RESULT: CONFIRMED (`7/7` modules green, `98/100` `grade3d.go`, `RMS = 3.46 mm`).** |

### Hypothesis Tree (Explicit Branches & Interventions)
Every new observation or intervention is recorded as its own sub-hypothesis and tracked separately — nothing is silently folded in:

| ID | Sub-hypothesis / Intervention | Status | Evidence / Note |
|---|---|---|---|
| **H1** | A compact structural brief (`glbbrief`, 17.7 KB, incl. Euler angles & averaged texture colors) replaces raw glTF JSON (75.6 KB) accurately enough for reconstruction. | **confirmed** | `108/108` nodes, `93/93` meshes, `15/15` materials, `bbox_delta = 1.17 mm` (`0.09%`), `RMS = 3.46 mm` (`0.28%`). Only fine contours (e.g. teardrop saddle → `Hausdorff = 72.7 mm`) and texture weathering are lost in the brief. |
| **H2** | Bottom-up decomposition (`domain.ease` → `parts/*.ease` → `main.ease`) + `ease test` feedback converges in ≤ 6 retries per module. | **confirmed** | All 7 files green in 1–6 turns (`domain`: 5, `wheels`: 3, `frame`: 1, `fork_handlebar`: 6, `saddle`: 2, `drivetrain`: 3, `main`: 4). |
| **H2a** | Targeted Ease syntax hints from Gemini (e.g. `def` purity, `swarm over`, single-line `with`, `bakePbr` wrapper) unblock the very next turn. | **confirmed** | Every hint given was applied accurately in the following turn. |
| **H2b** | Compiler checks alone are insufficient: silent logic/geometry bugs (e.g. grayscale `pbr:rgb s s s`, inverted X signs) slip through and require explicit review/assertions. | **confirmed** | Demonstrated in Turn 2 (colors) and Turn 6 (rear-wheel offsets). |
| **H2c** | _(Ablation)_ Raw compiler feedback *without* explanatory syntax hints from Gemini suffices for convergence. | **confirmed** | Repeatedly successful: T8 (`wheels`), T11 (`fork_handlebar`), T17 (`saddle`), T20 (`drivetrain`), T22 & T23 (`main`). |
| **H2d** | _(Phase B shift / `SKILL.md` v2.1)_ TDD + `given` property tests + strict domain modeling improve test coverage and reduce common error classes (`E04`, `E09`, `E14`, `E16`). | **tentatively confirmed** | Phase B restarts: `saddle` (2 turns, **17 invariant asserts**, 0× `E04`/`E09`/`E14`/`E16`), `drivetrain` (3 turns, `def Side` + `given side is Side`), `main` (0 syntax errors on first try!). |
| **H3** | `-c 32768` (`q8_0` KV cache, `-np 1`) suffices for full module outputs despite 25.5–28.0k system prompt tokens. | **confirmed** | **24 / 24 turns** ended with `finish=stop` (`0` cutoffs). |
| **H4** | _(Deferred branch)_ Vision input (`mmproj-Q8_0.gguf` + `ease preview`) reduces silent geometry/sign errors (H2b). | _open (not mixed)_ | To be tested only after completing the text-only baseline. |
| **H5** | _(Stage 2 — downstream)_ Free text/image-to-3D without GLB coordinates. | _gated by H6_ | Deferred by user decision until procedural material modules (**Stage 1.5 / H6**) are validated. |
| **H6** | _(Stage 1.5 — Phase C / `SKILL.md` v2.3)_ With optional `materials/*.ease` pattern, mathematical texture assertions (`given`, seam/tread contrast, seed variation), and a concrete material spec, Bonsai produces believable, mathematically tested procedural texture modules (`corrosion.ease`, `rubber_tread.ease`, `badge_decal.ease`) without viewing `kids_tricycle/materials/`. | **confirmed (with visual polish note)** | All 3 modules green in **exactly 2 turns each** (`39/39` asserts, `67–69 tok/s`). Close-up QA: **crisp "1" badge** with zero dark fringes, **real weld-seam rust/chips** on frame & fork end! However, **tire tread on dark rubber (`37,39,42`) remained visually flat** despite passing `crown_delta`. |
| **H7** | _(Phase D — `SKILL.md` v2.4: Mechanical-engineer prior & self-audit)_ With physical construction laws (continuous curves, coaxial stems, perpendicular welds, hardware clearance, visible material contrast) and numeric boundary domains (`Unit01`), Bonsai can **independently discover construction defects in its own model, express them as `test` invariants (`H7a`), and fix them (`H7b`)**. | **confirmed (`H7a` partial, `H7b` full)** | **H7a (blind):** self-identified `rear_washer`, `gooseneck` coaxiality, fork weld rings & grip hardware (hit `finish=length` at `max_tokens=6144` → `I05`). **H7b (test-first fixes):** **`construction_test.ease` `24/24` PASS**, all 6 defects (`E32`–`E37`) fixed visually & mathematically in **`bonsai_tricycle_game_v3.glb`**, **`rms_dist` dropped to `3.31 mm` (`0.26%`).** |

- **Measurable Success Criteria for H0:**
  1. **Executability:** All Ease modules (`domain.ease`, `parts/*.ease`, `main.ease`) pass `ease test` with zero compiler or assertion errors.
  2. **Strict authorship:** 100% of Ease code is authored by Bonsai; Gemini never edits modeling code directly.
  3. **Geometric & PBR fidelity:** Exported `.glb` is measured objectively against `kids_tricycle_classic_game.glb` (`ease check --glb --compare`, `grade3d.go` 0–100, `ease preview -cull`).
  4. **Effort:** Transparent tracking of tokens, runtime, retries per file, and recurring error classes.

## 3. Methodology & Experimental Setup
### Two-Stage Design
- **Stage 1 (this experiment — reconstruction):** Translating a compact GLB structural brief (`target_brief.md`) into modular Ease 3D code, isolating language, syntax, API, and assembly competence from open-ended creative 3D design.
- **Stage 2 (optional, after Stage 1 succeeds):** Free-form design from text description and/or reference photos (requires `mmproj` vision projector).

### Role Separation & Data-Leak Protection
- **Bonsai (subject):** Writes **every line** of Ease code. Has *no* access to the original source under `tests/benchmark_3d/submissions/kids_tricycle/`.
- **Gemini (experimenter):** Decomposes the problem bottom-up (`SKILL.md` §2: `domain.ease` → assemblies → `main.ease`), builds prompts, runs compiler/inspection tools, and returns exact error messages + brief methodological review hints.

### Reusable Repository Tools
- **`tests/benchmark_3d/glbbrief`:** Extracts a compact Markdown brief from any `.glb` (node hierarchy, rounded position/Euler rotation/scale, local & world bounding boxes, triangle counts, averaged PBR colors from embedded PNG textures).
- **`tests/benchmark_3d/llmturn`:** Sends structured chat requests to `llama-server`, logs prompt/completion tokens, runtime, `tokens_per_sec`, `finish_reason`, and reasoning traces to `logs/`, and extracts the fenced ```ease block.
- **Verification:** `ease test <file.ease>`, `ease check --glb <out>.glb --compare <ref>.glb --json`, `go run ./tests/benchmark_3d/grade3d.go`, `ease preview <out>.glb -cull`.

### Controlled Parameters & Abort Policy
- **Context budget:** Deliberately started at `32,768` tokens (`q8_0` KV cache, `-np 1`) to adjust only from real measurements.
- **Retry limit:** Max 5–6 retry turns per file before marking a component failed.
- **Modality:** Text-only, since the vision projector (`Ternary-Bonsai-2.5-27B-mmproj-Q8_0.gguf`) is not present locally in `<LLAMA_MODELS>/`.

## 4. Execution & Infrastructure
### Target Asset
- **Reference `.glb`:** `tests/benchmark_3d/submissions/kids_tricycle/kids_tricycle_classic_game.glb` (game-LOD export)
  - File size: `2,266,260` bytes | Raw glTF JSON chunk: `75,644` bytes (~18,900 chars, too large raw for efficient prompts)
  - Structure: `108` nodes | `93` meshes | `15` materials | `9,388` triangles
  - World bounds: `min=(-0.244, 0.000, -0.419)`, `max=(0.244, 0.735, 0.469)`, `size=(0.488, 0.735, 0.888)`
- **Compact brief:** [`target_brief.md`](target_brief.md) (`17,734` bytes)
- **System base:** `llms.txt` + `skills/ease-3d-assets/SKILL.md` + `target_brief.md`
- **Reproducibility fingerprints (SHA-256) & sampling:**
  - `llms.txt`: `06680A9DB724852552115F8CA577A67D4671959D99AAED0B3B1904B85294E803`
  - `SKILL.md` **v1 (Phase A, Turns 1–12)**: `A757DAC7DA243A7C8A0A8D65236CD659955D4AA1CE4EBD0ED2390A3C5FAE54AB`
  - `SKILL.md` **v2 (Phase B, Turns 13–14)**: `38D0005C1204C336D3DFCD5BB5599409D91C0C0F94B435C032F16890A1B3D867` (`27,159` bytes)
  - `SKILL.md` **v2.1 (Turns 15–24 — fix `E19` in `given` example)**: `1B63F75BBA4EDE8F08D2FAC0E232EA0AACC7DCA99C355E78E1E9AFAF3406A5F2`
  - `SKILL.md` **v2.2 (post-Stage 1 — optional `materials/*.ease` pattern + `E22`–`E24`)**: `CA5B2FFF6C46A008DBC9AF8B54704963260C4DF463BC45F37CE9187F18730E99`
  - `SKILL.md` **v2.3 (Phase C / Stage 1.5, from Turn 25 — math texture & curve assertions)**: `5DBA75692B647536A600FDDA4B63A81E4E83A1C22DA2F9A9E966B0F15880EC5` (`28,364` bytes)
  - `SKILL.md` **v2.4 (Phase D, from Turn 36 — mechanical-engineer prior / Physical Construction Laws + `Unit01` boundary)**: `65ABBEB301E2779DA8B7E1E281019C5EE20F0CEA132B3FBD81A851C3D4445205` (`29,754` bytes)

### Explicit Methodology Shift: Phase B → Phase C / Stage 1.5 (from Turn 25)
- **Goal (H6):** Test whether Bonsai can build reusable, mathematically tested procedural material modules (`materials/corrosion.ease`, `materials/rubber_tread.ease`, `materials/badge_decal.ease`) and wire them into the existing tricycle (without access to `kids_tricycle/materials/`).
- **Context optimization (logged transparently):** Standalone material modules (`materials/*.ease`) are prompted **without** `target_brief.md` (only `llms.txt` + `SKILL.md` v2.3 + module spec), saving ~4–5k prompt tokens and testing reusability.
- **Error-correction rule (search-space constraint):** Every fix starts from the **failing test or compiler diagnostic** — no blind tweaking. Silent logic/texture bugs are first captured by an explicit test assertion (`E27`/`E29`), then targetedly fixed.
- **Server restart:** Restarted cleanly after an earlier host reboot (`11,348 / 16,311 MiB` VRAM, identical flags).
  - `target_brief.md`: `6D097915D0B5057E9EED1E4988443B9AD5B281B9F6612583AD4D228BA7D502BA`
  - `kids_tricycle_classic_game.glb`: `F2AEE8050EB3D13EBB2E7378F56DDA7F44D2B2B0FA0C79417568C9A0E35D4358`
  - Sampling (`llmturn` defaults): `temperature=0.2`, `seed=42`, `max_tokens=6144`

### Explicit Methodology Shift: Phase A → Phase B (from Turn 13)
- **Boundary:** After Turn 12 (`parts/fork_handlebar.ease` completed its first three tries under **Phase A / v1**). From **Turn 13**, Bonsai was prompted exclusively with **`SKILL.md` v2**.
- **Rationale (evidence from `ERROR_LOG.md` & H2d):**
  1. **Strict domain modeling first** (§1 #5: closed unions, `def` domains, pure constants before geometry functions).
  2. **Test-First (TDD) & property-based tests with `given`** (§2: invariants for mirroring, grounding `y = 0`, contact distance `<= 2 mm`, non-grayscale albedo).
  3. **Targeted doc gaps closed from Phase A:** `E03` (imports), `E04` (header imports), `E05` (`swarm over (grid ...)`), `E07` (no newline after `with`), `E09` (no inline `if`), `E14` (`screen.Prop3D`/`Group3D`), `E15` (`sweep` radii length), `E16` (`Material3D.color` hex `text` vs. `PBRSample.color`).
- **Measurement goal for Phase B (vs. Phase A):** Do retry count, syntax errors (`E01`–`E16`), and silent geometry/sign defects drop on `parts/saddle.ease`, `parts/drivetrain.ease`, and `main.ease`?

### Hardware & Inference Server
- **GPU:** NVIDIA GeForce RTX 5060 Ti (`16,311 MiB` VRAM; `~1,744 MiB` idle baseline)
- **Model:** `<LLAMA_MODELS>/Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf`
- **Server:** `<LLAMA_SERVER_BIN>`
- **Launch flags:**
  ```text
  --port 9931 -c 32768 -ctk q8_0 -ctv q8_0 -np 1 -ngl 99 -fa on --spec-type draft-mtp --spec-draft-n-max 2 --reasoning on --reasoning-format deepseek --reasoning-budget 2048
  ```
- **Measured VRAM usage:** `10,881 / 16,311 MiB` (~5.4 GB headroom)

### Directory Layout
- `target_brief.md` — generated GLB structural brief
- `requests/` — exact JSON prompt per turn
- `logs/` — full server responses, reasoning, token metrics, and timings
- `*.ease`, `parts/*.ease`, `materials/*.ease` — 100% Bonsai-authored Ease code
- `EXPERIMENT_LOG.md` — this full experiment log
- [`ERROR_LOG.md`](ERROR_LOG.md) — separate error & stumbling-block log (fed back into `llms.txt` / `SKILL.md` / compiler hints)

## 5. Turn-by-Turn Log & Results

| Turn | Target File | Prompt Tok | Comp Tok | Time (s) | TPS | Finish | Result | Error / Change |
|---:|---|---:|---:|---:|---:|---|---|---|
| 1 | `domain.ease` | 25,454 | 3,550 | 97.44 | 36.4 | `stop` | FAIL (TypeError) | Clean Ease syntax. `def` called user function `p3` (line 36); `build_materials` returned only `frame` instead of `TrikeMats`; 3 unused imports. |
| 2 | `domain.ease` (Retry 1) | 26,630 | 4,578 | 85.47 | 53.6 | `stop` | FAIL (SyntaxError) | All `def` literals fixed; all 15 hex colors converted to RGB accurately. Missing `import pbr`, wrong `loop over` with `->` for grid build, grayscale bug `pbr:rgb s s s`, extra `end` after `with`. |
| 3 | `domain.ease` (Retry 2) | 27,583 | 4,666 | 87.76 | 53.2 | `stop` | FAIL (SyntaxError) | `import pbr`, `swarm over` grids, and RGB modulation fixed. Only 1 error left: newline right after `-> TrikeMats with` (line 154) left `to build_materials` unclosed. |
| 4 | `domain.ease` (Retry 3) | 27,386 | 4,636 | 83.18 | 55.7 | `stop` | FAIL (TypeError) | All syntax errors resolved. Last error (`SKILL.md` §4 #9): `bake_solid_pbr` returned `screen:bakePbr` directly instead of wrapping in `screen.Material3D with ...`. |
| 5 | `domain.ease` (Retry 4) | 27,369 | 3,805 | 71.12 | 53.5 | `stop` | **PASS (8/8)** | First file 100% green by Bonsai! All 15 materials (14 PBR maps + alpha badge + `matte_alu`) and all constants tested. |
| 6 | `parts/wheels.ease` | 25,555 | 3,591 | 63.21 | 56.8 | `stop` | FAIL (SyntaxError) | Very strong 3D geometry (exact `torus` radii, 12 spokes @ 30°)! Errors: missing `import screen`/`import math`, `if ... then ... else ... end` expression (disallowed in Ease), unparenthesized `dom:p3` in `with`, uninitialized `dom.TrikeMats` in test, **inverted X signs** on `rear_hub`/`washer`/`bolt`. |
| 7 | `parts/wheels.ease` (Retry 1) | 26,702 | 3,673 | 66.38 | 55.3 | `stop` | FAIL (SyntaxError) | Imports, parens, rim size (`0.0735`), X signs & test fixed; replaced inline `if` at line 13, missed lines 28, 29 & 41 (local patching instead of full-file scan). |
| 8 | `parts/wheels.ease` (Retry 2) | 26,250 | 3,700 | 103.01 | 35.9 | `stop` | **PASS (7/7)** | **H2c confirmed!** Raw error for line 28 alone sufficed → fixed all 3 lines (28, 29, 41) cleanly. 2nd assembly green (3 turns vs. 5). |
| 9 | `parts/frame.ease` | 25,719 | 3,904 | 71.33 | 54.7 | `stop` | **PASS@1 (2/2)** | **First one-shot pass!** All 15 frame props incl. `screen:sweep` spine, headset, step deck, and `head_badge` green on Turn 1. |
| 10 | `parts/fork_handlebar.ease` | 25,837 | 4,543 | 80.67 | 56.3 | `stop` | FAIL (SyntaxError) | Invented `screen:prop with` / `screen:group with` instead of `screen.Prop3D with` / `screen.Group3D with` (`E14`); also newline after `with` (`E07`) & short `sweep` radii list (`E15`). |
| 11 | `parts/fork_handlebar.ease` (Retry 1) | 27,109 | 4,628 | 87.66 | 52.8 | `stop` | FAIL (TypeError) | **H2c confirmed again!** Raw error for line 13 alone fixed **every** `screen:prop` & `screen:group` in the file! Remaining test error: `Material3D.color` passed `screen.Color` instead of hex `text` (`E16`). |
| 12 | `parts/fork_handlebar.ease` (Retry 2) | 27,247 | 4,536 | 84.44 | 53.7 | `stop` | FAIL (SyntaxError) | **End of Phase A (`SKILL.md` v1).** Test type error fixed; last syntax error: paren typo `(dom:p3 0.126) 0.699 0.209)` at line 143 (`E17`). |
| — | **Methodology shift → Phase B** | — | — | — | — | — | — | From Turn 13: prompted exclusively with **`SKILL.md` v2** (SHA-256 `38D0005C...`: TDD + `given` tests + strict domain modeling + `ERROR_LOG` fixes). |
| 13 | `parts/fork_handlebar.ease` (Retry 3) | 27,848 | 4,535 | 115.49 | 39.3 | `stop` | FAIL (Runtime/Scope) | **Phase B / v2 started** (`prompt_tok=27,848`, ~4.9k free; cache rebuild). Paren typo line 143 fixed! Next error: `Unknown variable "sx"` (line 17) — declared inside `if ... else ... end` (`E18`). |
| 14 | `parts/fork_handlebar.ease` (Retry 4) | 27,865 | 4,666 | 86.45 | 54.0 | `stop` | FAIL (SyntaxError) | Scope fix & all 5 `sweep` radii clean! New error was **our own doc bug (`E19`)**: inline union in `given side is "left" \| "right"` is invalid in Ease (requires `def Side = ...`). |
| 15 | `parts/fork_handlebar.ease` (Retry 5) | 27,999 | 4,681 | 114.35 | 40.9 | `stop` | **PASS (5/5)** | **4th file green!** First real `given side is Side` property test (mirror symmetry), all 5 `sweep` radii, 14 props + 2 grip assemblies. |
| 16 | `parts/saddle.ease` | 25,636 | 2,908 | 84.14 | 34.6 | `stop` | FAIL (SyntaxError) | **Strong v2.1 effect!** 0× `E04`/`E09`/`E14`/`E16`, custom `def` union + 19 invariant asserts! Only error: newline after `sequence` (`E20`) + `dom.TrikeMats with\n` in test. |
| 17 | `parts/saddle.ease` (Retry 1) | 26,139 | 2,924 | 51.29 | 57.0 | `stop` | **PASS (17/17)** | **5th file green!** Only 2 turns (H2c raw error, 51 s), **17 invariant asserts** passing! |
| 18 | `parts/drivetrain.ease` | 26,118 | 3,207 | 54.75 | 58.6 | `stop` | FAIL (SyntaxError) | `def Side`, `given side is Side` & `sweep` radii clean! Commas in function calls (`E21`), `if` scope (`E18`), `pedal_group` in `props` instead of `groups`, `dom.TrikeMats` (`E12`), inline `if` (`E09`). |
| 19 | `parts/drivetrain.ease` (Retry 1) | 26,712 | 3,240 | 55.82 | 58.0 | `stop` | FAIL (SyntaxError) | All 5 fixes applied (commas, scope, `groups`, `build_materials`, inline `if`). Only 1 test error left: `expect` inside `if` (line 53). |
| 20 | `parts/drivetrain.ease` (Retry 2) | 26,431 | 3,243 | 57.76 | 56.1 | `stop` | **PASS (5/5)** | **6th file green!** Only 3 turns (incl. `def Side` + `given side is Side` property test). |
| 21 | `main.ease` | 25,895 | 2,798 | 52.39 | 53.4 | `stop` | FAIL (TypeError) | **0 syntax errors on first try (`SKILL.md` v2.1)!** Only `screen.Sun3D` got `position` instead of `direction` (`E22`). |
| 22 | `main.ease` (Retry 1) | 26,011 | 2,798 | 52.03 | 53.8 | `stop` | FAIL (TypeError) | `Sun3D.direction` fixed immediately! Next field name: `Environment3D` has no `intensity` (`E23`). |
| 23 | `main.ease` (Retry 2) | 26,002 | 2,629 | 47.91 | 54.9 | `stop` | FAIL (TypeError) | `Environment3D` fixed immediately! Third missing record field in `SKILL.md` §0: `Camera3D.target` (`E24`). |
| 24 | `main.ease` (Retry 3) | 26,073 | 2,798 | 54.58 | 51.3 | `stop` | **PASS (8/8)** | **7 of 7 files green!** Exported `bonsai_tricycle_game.glb` (`813,836` bytes), glTF 2.0 + PBR maps + 7 root groups verified. |
| — | **Methodology shift → Phase C / Stage 1.5** | — | — | — | — | — | — | From Turn 25: `SKILL.md` **v2.3** (SHA-256 `5DBA7569...`), `materials/*.ease` + mathematical texture assertions (**H6**). |
| 25 | `materials/corrosion.ease` | 15,088 | 3,605 | 67.80 | 53.2 | `stop` | FAIL (SyntaxError) | **Compact context (`15k` without brief)!** True 3-frequency heightmap, `WearLevel` union, 4 math tests incl. `given wear is WearLevel`! Small bugs: Python tuple `(116, 56, 30)` (`E26`), duplicate `def EnamelParams`, `bakePbr` field into `texture =`, and **inverted `smoothstep`** in `weld_rust_mask` (`E27`). |
| 26 | `materials/corrosion.ease` (Retry 1) | 16,255 | 3,597 | 52.67 | 68.3 | `stop` | **PASS (18/18)** | **High throughput (`68.3 tok/s`, 2 turns)!** All 4 mathematical texture test blocks (incl. `given wear is WearLevel`, seam vs. center rust, seed variation & non-grayscale) green! |
| 27 | `materials/rubber_tread.ease` | 14,957 | 3,354 | 49.94 | 67.2 | `stop` | FAIL (SyntaxError) | `49.9 s`, `67.2 tok/s`! Great 4 test blocks (`crown_delta > 0.2` vs. `wall_delta < 0.1`, `given mode is RubberMode`). Errors: `math:abs` instead of global `abs` (`E28`), direct `bakePbr` (`E08`), **inverted `crown_mask`** (`E29` — same pattern as `E27`). |
| 28 | `materials/rubber_tread.ease` (Retry 1) | 15,909 | 3,393 | 50.35 | 67.4 | `stop` | **PASS (10/10)** | **2nd material module green (2 turns, `67.4 tok/s`)!** All 4 test blocks incl. torus crown-vs-sidewall contrast (`crown_delta > 0.2`, `wall_delta < 0.1`), seed variation & `given mode is RubberMode`! |
| 29 | `materials/badge_decal.ease` | 14,919 | 2,798 | 41.79 | 67.0 | `stop` | FAIL (SyntaxError) | `41.8 s`, `67.0 tok/s`! Even respected the no-dark-fringe rule (`a = 0` with opaque base color!). Only commas in `sd_box` (`E21`) + `max dx dy` SDF formula. |
| 30 | `materials/badge_decal.ease` (Retry 1) | 15,278 | 2,834 | 40.81 | 69.4 | `stop` | **PASS (11/11)** | **3 of 3 material modules green — each in exactly 2 turns (~41–53 s, 67–69 tok/s)!** All 39 mathematical texture asserts passed. |
| 31 | `domain.ease` (Phase C integration) | 17,519 | 4,668 | 72.29 | 64.6 | `stop` | FAIL (TypeError) | All 3 modules imported & wired cleanly! Only error: local variable `badge` shadowed import alias `badge` (`E30`). |
| 32 | `domain.ease` (Integration Retry 1) | 16,919 | 4,796 | 72.70 | 66.0 | `stop` | FAIL (TypeError) | Alias shadowing fixed! Only 1 test line: `make_badge_mat win 16.name` parsed as `16.name` (`E31`). |
| 33 | `domain.ease` (Integration Retry 2) | 17,056 | 4,798 | 70.25 | 68.3 | `stop` | **PASS (11/11)** | **Integration complete!** `domain.ease` (`11/11`) + `main.ease` (`8/8`) exported `bonsai_tricycle_game_v2.glb` (`1,378,792 B`). |
| — | **Phase C.1 — Test-First Defect-Fix Loop** | — | — | — | — | — | — | Fixes `E32` (`weld_head_spine` misaligned), `E33` (`rear_washer` clipping), `E34` (invisible tire tread), **`E35` (saddle ↔ frame spine collision)**, and **`E36` (kink/inflection in `frame_spine`: slope spikes to `3.21`)** strictly **test-first** via new property/concavity/clearance/contrast tests (`I04`). |
| 34 | `parts/frame.ease` (`E32` fix + test) | 16,585 | 4,155 | 88.73 | 46.8 | `stop` | FAIL (TypeError) | Unused `given weld_angle` in test; simultaneously introduced **`construction_test.ease` (Laws 1–6, property-based TDD gate)** authored by experimenter. |
| 35 | `parts/frame.ease` (`E32`+`E35`+`E36`) | 17,002 | 4,027 | 81.40 | 49.5 | `stop` | **PASS (5/5)** | **All 3 frame defects solved in 1 turn!** Parametric `spine_pos t` (strictly concave, 0 kinks, >20 mm saddle clearance), `weld_head_spine` `rotX = 90°` + `given t is SpineT` test! |
| 36 | `bonsai_self_audit.ease` (**H7a**) | 21,189 | 6,144 | 120.50 | 51.0 | `length` | PARTIAL (`finish=length`) | **Self-detected blindly:** `rear_washer` (`E33`), straight/non-coaxial `gooseneck` (`E37`), fork weld rings, grip spokes inside flange! Hit `6,144` token cap → incomplete `.ease` output; some axis false positives (2-bit limit). |
| 37 | `parts/wheels.ease` (**Law 3 / `E33`**) | 16,526 | 3,894 | 72.92 | 53.4 | `stop` | FAIL (SyntaxError) | `rear_washer`/`bolt` fix + clearance test in place; `given side is Side` placed below setup lines (`E38`). |
| 38 | `parts/fork_handlebar.ease` (**Law 5 / `E37`**) | 17,791 | 4,966 | 71.32 | 69.6 | `stop` | FAIL (SyntaxError) | Cubic `gooseneck_pos t` included (`69.6 tok/s`)! Only paren typo `(dom:p3 0.048) ...` at line 93 (`E17`). |
| 39 | `materials/rubber_tread.ease` (**Law 6 / `E34`**) | 16,477 | 3,805 | 78.88 | 48.2 | `stop` | FAIL (SyntaxError) | All compiles except 1 nested `expect` in test (line 102). |
| 40 | `parts/wheels.ease` (Retry `E38`) | 16,503 | 3,891 | 63.30 | 61.5 | `stop` | **OK** (blocked only by `rubber_tread:102`) | `wheels.ease` itself clean — imports incomplete `rubber_tread.ease` via `domain.ease`. |
| 41 | `parts/fork_handlebar.ease` (Retry `E17`) | 17,642 | 4,963 | 84.47 | 58.8 | `stop` | ready (waiting on `rubber_tread`) | Paren typo fixed; verified alongside `rubber_tread.ease` via `construction_test.ease`. |
| 42 | `materials/rubber_tread.ease` (Retry line 102) | 16,413 | 3,790 | 78.06 | 48.6 | `stop` | FAIL (TypeError) | Flat `expect` fixed; 1 unused `given u is Unit01` left (line 110). |
| 43 | `materials/rubber_tread.ease` (Retry line 110) | 16,397 | 3,782 | 59.04 | 64.1 | `stop` | FAIL (Test) | Compiles! **Own `Law 6` test caught `crown_delta = 0.493 < 0.65` (`* 0.5` amplitude at line 15)!** Simultaneously `construction_test.ease`: **21/22 PASS** (Laws 1–5 all green). |
| 44 | `materials/rubber_tread.ease` (Amplitude fix) | 16,485 | 3,772 | 60.36 | 62.5 | `stop` | **PASS (12/12)** | **ALL GREEN!** `rubber_tread` `12/12`, **`construction_test.ease` `24/24`**, `main.ease` `8/8` → **`bonsai_tricycle_game_v3.glb`** (`1,487,040 B`)! |
| — | **Phase E (`v4`) — Polish & Construction Tests** | — | — | — | — | — | — | Following user inspection of `v3`: fixes **`E39`** (tread crispness), **`E40`** (`weld_head_spine` exact tangent orthogonality), **`E41`** (rear spine gap), **`E42`** (`seat_stub` + `weld_seat_arch` coaxial to saddle), **`E43`** (teardrop saddle via `extrude`), **`E44`** (smooth 21-pt handlebar arc) + token tracking. |
| 45 | `parts/frame.ease` (`45_frame_e40_e42.json`) | 17,736 | 4,867 | 89.9 | 54.1 | `stop` | FAIL | `SyntaxError` line 102 (`end` reserved) |
| 45b | `parts/frame.ease` (`45b_frame_fix.json`) | 20,801 | 2,899 | 67.7 | 42.8 | `stop` | FAIL | `frame.ease` `E40` deg/rad + `construction_test` Law 2 (`wsa.position.x = -0.000868`, `E42`) |
| 45c | `parts/frame.ease` (`45c_frame_fix.json`) | 24,353 | 4,894 | 107.7 | 45.4 | `stop` | **PASS** | `frame` **17/17**, `construction_test` **29/29** (`E40`–`E42`) |
| 46 | `parts/saddle.ease` (`46_saddle_teardrop.json`) | 16,682 | 6,144 | 109.0 | 56.4 | `length` | FAIL | **`E45`:** 2-bit repetition loop in test + `holes`/missing `import math`/`SaddlePanY` (`E49`) |
| 46b | `parts/saddle.ease` (`46b_saddle_fix.json`) | 17,788 | 3,349 | 71.2 | 47.0 | `stop` | FAIL | `TypeError` line 16 (`nz =` read-only) + constant `rear^2+nose^2` formula |
| 46c | `parts/saddle.ease` (`46c_saddle_fix.json`) | 21,082 | 3,308 | 75.9 | 43.6 | `stop` | FAIL | Teardrop shape correct; `SyntaxError` line 77 (`and <=` in `expect`, `E48`) |
| 46d | `parts/saddle.ease` (`46d_saddle_fix.json`) | 26,125 | 2,649 | 74.4 | 35.6 | `stop` | **PASS** | `saddle` **19/19** (`E43`) |
| 47 | `parts/fork_handlebar.ease` (`47_fork_handlebar_curve.json`) | 18,238 | 5,490 | 102.7 | 53.5 | `stop` | FAIL | 21-pt curve clean; **`E17` (3rd time)** line 112 `fork_right` |
| 47b | `parts/fork_handlebar.ease` (`47b_fork_fix.json`) | 22,258 | 5,490 | 90.0 | 61.0 | `stop` | FAIL | Identical copy loop (`comp_tok=5490`, `E17` 4th time) |
| 47c | `parts/fork_handlebar.ease` (`47c_fork_fix.json`) | 22,402 | 5,518 | 79.7 | 69.2 | `stop` | **PASS** | `fork_handlebar` **14/14** via pre-binding `fork_r_top/bot` (`E44`) |
| 48 | `materials/rubber_tread.ease` (`48_rubber_sharp_512.json`) | 16,876 | 6,144 | 90.7 | 67.8 | `length` | FAIL | Implementation clean; **`E45`:** unrolled `u0..u100` instead of loop |
| 48b | `materials/rubber_tread.ease` (`48b_rubber_fix.json`) | 17,648 | 3,072 | 49.1 | 62.6 | `length` | FAIL | `max_tokens=3072` slightly too short (`reasoning_budget=2048`) |
| 48c | `materials/rubber_tread.ease` (`48c_rubber_fix.json`) | 17,648 | 3,934 | 56.8 | 69.3 | `stop` | FAIL | `SyntaxError` line 140 (`step` reserved, **`E47`**) |
| 48d | `materials/rubber_tread.ease` (`48d_rubber_fix.json`) | 20,512 | 2,879 | 65.7 | 43.8 | `stop` | FAIL | 10/11 suites green (`construction_test` **42/42**); `E46` Nyquist aliasing (8/16 samples vs. 32 lugs) |
| 48e | `materials/rubber_tread.ease` (`48e_rubber_nyquist.json`) | 24,396 | 3,938 | 90.5 | 43.5 | `stop` | **PASS** | `rubber_tread` **13/13** (**11/11 suites, 167/167 assertions**) |

*(Note: Between completion of Turn 44 and start of Turn 45 there was a ~39-minute idle pause on `llama-server`.)*

## 6. Interim Observations & Error Analysis
1. **Strong syntax start despite 2-bit quantization:** From Turn 1, Bonsai used idiomatic Ease syntax (`def`, `to`, `with`, `->`, `end`, `test`/`expect`/`is`) without Python/JS reflexes (`==`, `return`, `{}`).
2. **Higher real tokenizer overhead than estimated:** `llms.txt` + `SKILL.md` + `target_brief.md` take **25,454 tokens** (~78% of 32,768), making per-file modular authoring essential.
3. **Fast prefix-cached retry loop:** Turns 2–4 ran stably at **53–56 tok/s** (~83–88 s per iteration), monotonically shrinking errors.
4. **Systematic Stage 1 error classes:**
   - **First-pass completeness:** Truncating record return values (1 vs. 15 materials), caught immediately in review.
   - **Ease-specific rules:** `def` purity (no user calls), `swarm over (grid ...)` instead of `loop over` + `->`, no newline right after `with`, explicit `screen.Material3D with ...` wrapping around `screen:bakePbr`.
   - **Silent logic bugs (test/review only):** Grayscale `pbr:rgb s s s` would have compiled cleanly with wrong textures.

## 7. Final Evaluation & Comparison

### Stage 1 Effort (24 turns, 100% Bonsai code)
- **Total turns:** `24` (0 cutoffs, 24× `finish=stop`)
- **Prompt tokens:** `637,570` | **Completion tokens:** `90,237`
- **Total inference time:** `1,808.6 s` (~30.1 min) | **Avg speed:** `49.9 tok/s`
- **Modules (7/7 green):** `domain.ease` (5T, 8/8), `parts/wheels.ease` (3T, 7/7), `parts/frame.ease` (1T, 2/2), `parts/fork_handlebar.ease` (6T, 5/5), `parts/saddle.ease` (2T, 17/17), `parts/drivetrain.ease` (3T, 5/5), `main.ease` (4T, 8/8).

### Deterministic `.glb` Check (`ease check --glb --compare` & `grade3d.go`)

| Metric | Reference (`kids_tricycle_classic_game.glb`) | Bonsai (`bonsai_tricycle_game.glb`) | Assessment |
|---|---:|---:|---|
| File size | `2,266,260 B` | `813,836 B` | smaller (256-px maps) |
| Nodes / Meshes / Materials | `108` / `93` / `15` | **`108` / `93` / `15`** | **100% exact match** |
| Images | `38` | `40` | incl. Base, Rough/Met, Normal |
| Triangles | `9,388` (game LOD) | `29,768` (default export) | default without `--glb-max-error` |
| `bad_normal_dots` / `zero_length_normals` | `0` / `0` | **`0` / `0`** | clean |
| Grounding (`minY`) | `7.45e-9 m` | **`1.11e-16 m`** | exact at `y = 0` |
| `bbox_delta` (% diagonal) | — | **`1.17 mm` (`0.09%`)** | nearly identical |
| `rms_dist` (12,000 BVH samples) | — | **`3.46 mm` (`0.28%`)** | very high accuracy |
| `hausdorff_dist` (max deviation) | — | `72.7 mm` (`5.81%`) | mostly simplified bevel saddle |
| `area_delta` / `vol_delta` | — | `5.5%` / `13.8%` | slightly blockier saddle/grips |
| **`grade3d.go` score** | — | **`98 / 100`** | Structure 20/20, Geometry 25/25, PBR 33/35, Hygiene 20/20 |

### Visual QA (`-cull`, 2×2 studio sheet)
- **Bonsai render:** [`bonsai_tricycle_preview.png`](bonsai_tricycle_preview.png)
- **Reference render:** [`ref_classic_preview.png`](ref_classic_preview.png)
- **Finding:** Immediately recognizable as the same classic kids' tricycle (vermilion arched frame, brass headset, cream fork/handlebar, cobalt grips & step pads, brick-red 180° pedals, 12-spoke front wheel, disc rear wheels, badge). Expected Stage 1 gaps from a text-only brief without contours/textures: boxy beveled saddle, flat grip flanges, no "1" numeral on badge, smooth micro-noise maps instead of rust/tread weathering.

### Phase C / Stage 1.5 Results (Procedural Material Modules, Turns 25–33)
- **Effort:** `9` turns, `143,900` prompt tokens, `33,843` completion tokens, **`518.6 s` (~8.6 min)**, avg **`65.3 tok/s`**.
- **Modules (3/3 green, 2 turns each):** `materials/corrosion.ease` (`18/18`), `materials/rubber_tread.ease` (`10/10`), `materials/badge_decal.ease` (`11/11`), integrated into `domain.ease` (`11/11`) + `main.ease` (`8/8`).
- **File size / texture density:** `bonsai_tricycle_game_v1_solid.glb` (`813,836 B`) → **`bonsai_tricycle_game_v2.glb` (`1,378,792 B`, +69%)**; e.g. `TrikeFrame_classic` normal map `4.8 KB → 45.1 KB`, MR map `0.57 KB → 33.6 KB`.
- **Deterministic grading:** `108/108` nodes, `93/93` meshes, `15/15` materials, `0` normal errors, `bbox_delta = 1.17 mm`, `RMS = 3.46 mm`, `grade3d.go = 98/100`.
- **Visual QA (2×2 + close-ups):**
  - [`bonsai_tricycle_preview_v2.png`](bonsai_tricycle_preview_v2.png) vs. [`bonsai_tricycle_preview_v1_solid.png`](bonsai_tricycle_preview_v1_solid.png)
  - [`bonsai_closeup_badge_head.png`](bonsai_closeup_badge_head.png): **brass badge with crisp upright "1", serif & foot, clean alpha cutout without dark fringes!** Seam rust and paint chips clearly visible on head tube & fork end (chips slightly blotchy).
  - [`bonsai_closeup_tire.png`](bonsai_closeup_tire.png): **tire tread still visually too weak** on dark albedo `(37,39,42)` — confirming that math tests (`crown_delta > 0.2`) and close-up QA must go together.
- **Code review (domain modeling & boundaries across all 10 Bonsai files):**
  - **Closed unions (`def X = "a" | "b"`):** 5× in Phase B/C (`0×` in Phase A); `Side` duplicated and `SaddlePart` unused.
  - **Bounded numeric domains (`def X = number >= a and <= b`):** **`0 / 10` files** (only `math:clamp` / `expect`).
  - **`given` property tests:** **4 / 10 files** (discrete enums only, **0×** continuous ranges like `Unit01`).
  - **Constant reuse:** `domain.ease` defines dimensions cleanly, though `parts/*.ease` repeats several literals.

### Phase D / `v3` Results (Physical Construction Laws & Self-Audit)
- **Export:** **`bonsai_tricycle_game_v3.glb`** (`1,487,040 B`, +83% vs. `v1_solid` `813,836 B`).
- **Tests:** **`construction_test.ease` `24/24` PASS** (Laws 1–6 incl. `given`), `rubber_tread` `12/12`, `wheels` `9/9`, `frame` `5/5`, `fork_handlebar` `6/6`, `main` `8/8`.
- **BVH check vs. `kids_tricycle_classic_game.glb`:** `108/108` nodes, `93/93` meshes, `15/15` materials, `0` normal errors, **`rms_dist = 3.31 mm` (`0.26%`, improved from `3.46 mm`)**, `area_delta = 5.38%`, `vol_delta = 13.72%`, `bbox_delta = 2.33 mm`, **`grade3d.go = 98/100`**.
- **Visual verification of all 6 fixed defects:**
  - [`bonsai_tricycle_preview_v3.png`](bonsai_tricycle_preview_v3.png): smooth concave frame arch (`E36`), clear space beneath saddle (`E35`).
  - [`bonsai_v3_closeup_head_stem.png`](bonsai_v3_closeup_head_stem.png): `weld_head_spine` perpendicular to frame tube (`E32`), curved centered gooseneck rising coaxially from headset into clamp (`E37`), crisp "1" badge.
  - [`bonsai_v3_closeup_tire.png`](bonsai_v3_closeup_tire.png): 28 crisp tread lugs clearly visible on crown with smooth sidewall (`E34`).
  - [`bonsai_v3_closeup_rear_saddle.png`](bonsai_v3_closeup_rear_saddle.png): brass washer + alu bolt head completely **outside** rear disc without clipping (`E33`).

### Phase E / `v4` Summary (User QA Findings `E39`–`E44`, Turns 45–48e)
- **Phase E effort:** **`15` turns**, `304,545` prompt tokens, `64,575` completion tokens, **`1,221.1 s` (~20.4 min)**, avg **`52.9 tok/s`**.
- **Total effort across ALL phases (`logs/*.json`):** **`59` turns**, **`1,275,025` prompt tokens**, **`235,844` completion tokens**, **`1,510,869` total tokens**, **`4,407.3 s` (~73.5 min)**, avg **`53.5 tok/s`**.

### Version Progression (`v1_solid` → `v2` → `v3` → `v4`, BVH vs. `kids_tricycle_classic_game.glb`)

| Metric | `v1_solid` | `v2` (PBR) | `v3` (Laws 1–6) | **`v4` (Phase E)** |
|---|---:|---:|---:|---:|
| File | `bonsai_tricycle_game_v1_solid.glb` | `bonsai_tricycle_game_v2.glb` | `bonsai_tricycle_game_v3.glb` | **`bonsai_tricycle_game_v4.glb`** |
| Size (bytes) | `813,836` | `1,378,792` | `1,487,040` | **`1,436,444`** |
| Nodes / Meshes / Mats | `108 / 93 / 15` | `108 / 93 / 15` | `108 / 93 / 15` | **`108 / 93 / 15`** |
| Triangles (default) | `29,768` | `29,768` | `30,044` | `30,656` |
| `bad_normal_dots` / `zero` | `0 / 0` | `0 / 0` | `0 / 0` | **`0 / 0`** |
| `bbox_delta` | `1.17 mm` | `1.17 mm` | `2.33 mm` | `2.33 mm` (`0.19%`) |
| `rms_dist` (12,000 samples) | `3.46 mm` | `3.46 mm` | **`3.31 mm`** | `4.16 mm` (`0.33%`) |
| **`hausdorff_dist`** | `72.7 mm` (`5.81%`) | `72.7 mm` | — | **`42.1 mm` (`3.37%`, −42%)** |
| **`area_delta`** | `5.5%` | `5.5%` | `5.38%` | **`1.35%`** |
| **`vol_delta`** | `13.8%` | `13.8%` | `13.72%` | **`1.77%` (~8× better)** |
| `grade3d.go` | `98 / 100` | `98 / 100` | `98 / 100` | **`98 / 100`** |
| Tests (`ease test`) | `52 / 52` | `91 / 91` | `124+` (`construction 24/24`) | **`167 / 167` (`construction 42/42`)** |

### Visual Verification `v4` (`-cull`, 2×2 + 6 targeted close-ups)
- [`bonsai_tricycle_preview_v4.png`](bonsai_tricycle_preview_v4.png): cohesive silhouette with arched frame spine, teardrop saddle, and smooth handlebar arc.
- [`bonsai_v4_closeup_head_stem.png`](bonsai_v4_closeup_head_stem.png): `weld_head_spine` **orthogonal to tube tangent** (`78.6°`, not `90°`, `E40`), crisp "1" badge, coaxial gooseneck.
- [`bonsai_v4_closeup_rear_axle_seat.png`](bonsai_v4_closeup_rear_axle_seat.png): **no rear gap** (`E41`), `seat_stub` + `weld_seat_arch` **dead-center coaxial** into `saddle_socket` (`E42`), brass washer + alu bolt clear outside disc.
- [`bonsai_v4_closeup_saddle.png`](bonsai_v4_closeup_saddle.png) & [`bonsai_v4_closeup_saddle_top.png`](bonsai_v4_closeup_saddle_top.png): true **teardrop shape** with narrow nose forward (`+Z`) and wide rear (`-Z`, `E43`); *minor remainders:* slight point on nose tip, tiny corner overhang on `saddle_bolster`.
- [`bonsai_v4_closeup_handlebar.png`](bonsai_v4_closeup_handlebar.png): **smooth, kink-free 21-point Bézier handlebar arc** with zero V-kink at clamp (`E44`).
- [`bonsai_v4_closeup_tire.png`](bonsai_v4_closeup_tire.png): **32 crisp chevron lugs** on crown with smooth sidewall (`E39`); *minor remainder:* slightly soft up close at `256 px` (~4 mm/texel).

### Conclusion & Stage 2 Recommendation
**H0, H6, H7b, and Phase E (`E39`–`E44`) are fully achieved (`H7a` partial — `I05`).** All **11 test suites (`167 / 167` assertions)** pass. Moving from beveled block saddle + kinked bar + offset welds to **`bonsai_tricycle_game_v4.glb`** cut **Hausdorff distance by 42%** (`72.7 → 42.1 mm`), **area error from 5.5% to 1.35%**, and **volume error from 13.8% to 1.77%**.

---

## 8. Phase F: Game-LOD Export Sweep (Ease Baseline for BlenderMCP Comparison)

Isolated parameter sweep (one flag per step) on `main.ease` via `ease.exe run --headless` — `bonsai_tricycle_game_v4.glb` remained unchanged. *(Side note: all 4 flags are implemented in `cmd/ease/main.go` lines 569–605; `ease run --help` line 676 did not yet list `--glb-max-rel-error` and `--glb-thin-radius`.)*

| Variant | Export Flags | Bytes | Triangles | vs. `v4` | `badN`/`zeroN` | `rms_mm` | `haus_mm` | `area%` | `vol%` | `grade3d.go` |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| **Reference** | `kids_tricycle_classic_game.glb` | `2,266,260` | `9,388` | — | `0/0` | — | — | — | — | — |
| **`v4` Default** | *(no LOD flags)* | `1,436,444` | `30,656` | `100.0%` | `0/0` | `4.16` | `42.12` | `1.35%` | `1.77%` | **`98/100`** |
| **`lod_e001`** | `--glb-max-error 0.001` | `1,184,936` | **`6,974`** | **`−77.3%`** | `0/0` | `4.38` | `42.75` | **`0.11%`** | **`1.81%`** | **`98/100`** |
| `lod_e002` | `--glb-max-error 0.002` | `1,095,096` | `4,102` | `−86.6%` | `0/0` | `4.42` | `42.94` | `1.24%` | `6.21%` | **`98/100`** |
| **`lod_e002_rel`** | `0.002` + `--glb-max-rel-error 0.015` | **`1,133,228`** | **`7,140`** | **`−76.7%`** | `0/0` | **`4.11`** | `42.94` | **`0.15%`** | `4.70%` | **`98/100`** |
| `lod_e002_rel_thin` | `+ --glb-thin-radius 0.004` | `1,133,228` | `7,140` | `−76.7%` | `0/0` | `4.11` | `42.94` | `0.15%` | `4.70%` | **`98/100`** |
| `lod_e003_rel_thin` | `0.003` + `rel 0.015` + `thin 0.004` | `1,098,980` | `6,566` | `−78.6%` | `0/0` | `4.14` | `42.94` | `0.00%` | `6.55%` | `94/100` (`Non-Box` 93→55) |

### Key Findings — Phase F
1. **Recommended game-LOD profiles:**
   - **`bonsai_tricycle_game_lod_e001.glb`** (`6,974` tris, `1,184,936 B`, `area% = 0.11%`, `vol% = 1.81%`, `98/100`) — **25.7% fewer triangles and 47.7% smaller** than the hand-authored reference.
   - **`bonsai_tricycle_game_lod_e002_rel.glb`** (`7,140` tris, `1,133,228 B`, **`rms = 4.11 mm`**, slightly better than `v4` default `4.16 mm`, `98/100`).
2. **`--glb-thin-radius 0.004` had zero effect** on this asset (identical byte and triangle count to `lod_e002_rel`).
3. **Visual LOD check (`-cull`):** [`bonsai_lod_e001_preview.png`](bonsai_lod_e001_preview.png), [`bonsai_lod_e002_preview.png`](bonsai_lod_e002_preview.png), [`bonsai_lod_e002_rel_preview.png`](bonsai_lod_e002_rel_preview.png), [`bonsai_lod_e001_closeup_head.png`](bonsai_lod_e001_closeup_head.png), [`bonsai_lod_e002_rel_closeup_head.png`](bonsai_lod_e002_rel_closeup_head.png) — virtually indistinguishable from `v4` default even in head-tube/badge/stem close-ups.

### Handoff Baseline for **Blender Lab MCP** Comparison
- **Stage 2 (free text/image-to-3D in Ease): PAUSED** pending comparison against **Blender Lab MCP** (see [`../bonsai_blender_mcp_exp/EXPERIMENT_LOG.md`](../bonsai_blender_mcp_exp/EXPERIMENT_LOG.md)).
- **Ease baseline headline metrics (100% `Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf`):**
  - `59` turns | `1,275,025` prompt tokens | `235,844` completion tokens | `1,510,869` total tokens | `4,407.3 s` (~73.5 min) | avg `53.5 tok/s`
  - **11 / 11 test suites (`167 / 167` assertions)** | `0/0` normal errors | **`98/100` (`grade3d.go`)**
  - **Best game LOD:** `lod_e001` (`6,974` tris, `1.18 MB`, `rms 4.38 mm`, `haus 42.75 mm`, `vol 1.81%`) or `lod_e002_rel` (`7,140` tris, `1.13 MB`, `rms 4.11 mm`, `haus 42.94 mm`, `vol 4.70%`).
