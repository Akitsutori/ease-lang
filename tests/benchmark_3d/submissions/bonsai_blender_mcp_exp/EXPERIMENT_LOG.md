# Experiment Log: Bonsai 2.5 27B — Blender Lab MCP Comparison Experiment

## 1. Research Question & Primary Metrics
This experiment compares two 3D toolchains using the **same subject model** (`Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf`), the **same `llama-server`**, the **same target brief** ([target_brief.md](target_brief.md)), and the **same methodological guidance**:
- **Baseline:** **Ease** ([bonsai_tricycle_exp](../bonsai_tricycle_exp/EXPERIMENT_LOG.md)) — `llms.txt` + `skills/ease-3d-assets/SKILL.md` + `ease test` / `ease preview`
- **Comparison:** **Blender Lab MCP** (this experiment) — [blender_playbook.md](blender_playbook.md) + Blender Python (`bpy`) executed and validated via the official Blender Lab MCP server

**Primary Target Metrics (user priorities):**
1. **Token cost:** Prompt tokens, completion tokens, total tokens, system overhead per turn, and retry share (tokens wasted on failed attempts).
2. **Time:** LLM inference time (`llm_secs`), MCP/Blender/test execution time (`tool_secs`), and total time per module/phase.
3. **Error rate:** `Pass@1` rate (modules passing on the first attempt), turn error rate (`failed turns / total turns`), cutoffs (`finish=length`), and error class distribution ([ERROR_LOG.md](ERROR_LOG.md)).

**Secondary Control Metrics (quality parity):**
- `ease check --glb <out>.glb --compare kids_tricycle_classic_game.glb --json` (`nodes`, `meshes`, `materials`, `bad_normal_dots`, `zero_length_normals`, `bbox_delta`, `rms_dist`, `hausdorff_dist`)
- `go run ./tests/benchmark_3d/grade3d.go` (0–100)
- `ease preview -cull` (2×2 studio sheet + close-ups)

---

## 2. Exact Baseline (`bonsai_tricycle_exp`, measured from JSON logs)

| Phase | Turns | Prompt Tok | Comp Tok | Total Tok | LLM Time (s) | Avg TPS | Cutoffs | Error Rate / Pass@1 |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| Phase A (`SKILL.md` v1, T01–T12) | 12 | 318,841 | 49,810 | 368,651 | 981.66 | 50.7 | 0 | Pass@1: `1/4` (`frame`) |
| Phase B (`SKILL.md` v2/v2.1, T13–T24) | 12 | 318,729 | 40,427 | 359,156 | 826.95 | 48.9 | 0 | Pass@1: `0/3` |
| **Stage 1 total (`v1_solid.glb`, T01–T24)** | **24** | **637,570** | **90,237** | **727,807** | **1,808.61** | **49.9** | **0** | **Pass@1: `1/7` (14.3%) · Turn error rate: `17/24` (70.8%)** |
| Phase C (Material modules + integration, T25–T33) | 9 | 143,900 | 33,843 | 177,743 | 518.60 | 65.3 | 0 | Pass@1: `0/4` (0.0%) · Turn error rate: `5/9` (55.6%) |
| Phase D (Laws & self-audit, T34–T44) | 11 | 189,010 | 47,189 | 236,199 | 859.00 | 54.9 | 1 | `finish=length` at T36 |
| **Total (T01–T44)** | **44** | **970,480** | **171,269** | **1,141,749** | **3,186.20** | **53.8** | **1** | **Stage 1–D: `98/100`, `RMS 3.31 mm`** |

### Baseline per Module (`bonsai_tricycle_exp`)

| Module | Turns | Prompt Tok | Comp Tok | Total Tok | LLM Time (s) |
|---|---:|---:|---:|---:|---:|
| `S1_domain` | 5 | 134,422 | 21,235 | 155,657 | 424.95 |
| `S1_wheels` | 3 | 78,507 | 10,964 | 89,471 | 232.60 |
| `S1_frame` | 1 | 25,719 | 3,904 | 29,623 | 71.33 |
| `S1_fork_handlebar` | 6 | 163,905 | 27,589 | 191,494 | 569.06 |
| `S1_saddle` | 2 | 51,775 | 5,832 | 57,607 | 135.43 |
| `S1_drivetrain` | 3 | 79,261 | 9,690 | 88,951 | 168.34 |
| `S1_main` | 4 | 103,981 | 11,023 | 115,004 | 206.90 |
| `PC_corrosion` | 2 | 31,343 | 7,202 | 38,545 | 120.47 |
| `PC_rubber_tread` | 2 | 30,866 | 6,747 | 37,613 | 100.29 |
| `PC_badge_decal` | 2 | 30,197 | 5,632 | 35,829 | 82.60 |
| `PC_domain_integration` | 3 | 51,494 | 14,262 | 65,756 | 215.23 |
| `PD_frame_laws` | 2 | 33,587 | 8,182 | 41,769 | 170.13 |
| `PD_self_audit` | 1 | 21,189 | 6,144 | 27,333 | 120.50 |
| `PD_wheels_law3` | 2 | 33,029 | 7,785 | 40,814 | 136.22 |
| `PD_fork_law5` | 2 | 35,433 | 9,929 | 45,362 | 155.79 |
| `PD_rubber_law6` | 4 | 65,772 | 15,149 | 80,921 | 276.34 |

---

## 3. Controlled Parameters & Reproducibility
- **Model:** `<LLAMA_MODELS>/Ternary-Bonsai-2.5-27B-Q2_0-mtp.gguf`
- **Server:** `<LLAMA_SERVER_BIN>` (verified on `127.0.0.1:9931`)
- **Exact server flags:** `-c 32768 -ctk q8_0 -ctv q8_0 -np 1 -ngl 99 -fa on --spec-type draft-mtp --spec-draft-n-max 2 --reasoning on --reasoning-format deepseek --reasoning-budget 2048`
- **Sampling:** `temperature=0.2`, `seed=42`, `max_tokens=6144`
- **Target brief:** `target_brief.md` (`17,734 B`, SHA-256 `6D097915D0B5057E9EED1E4988443B9AD5B281B9F6612583AD4D228BA7D502BA`)
- **Reference GLB:** `../kids_tricycle/kids_tricycle_classic_game.glb` (`2,266,260 B`, SHA-256 `F2AEE8050EB3D13EBB2E7378F56DDA7F44D2B2B0FA0C79417568C9A0E35D4358`)
- **Playbook:** `blender_playbook.md` (instead of `llms.txt` + `SKILL.md` — system prompt token difference is tracked separately)
- **Retry limit:** Max 6 retry turns per module (matching baseline; extended transparently in Phase D to reach a complete verified end state).
- **Authorship:** 100% of modeling/material Python (`bpy`) code is authored by Bonsai. The experimenter strictly builds prompts, executes tests/exports via Blender MCP/CLI, feeds back exact errors/test failures, logs metrics, and writes the standalone test suite ([construction_test.py](construction_test.py)).

---

## 4. Environment & Smoke-Test Matrix
- **Infrastructure checks (all smoke tests executed live):**
  - `llama-server`: **READY** (port `9931`, identical flags to Ease baseline).
  - Official Antigravity **Blender** plugin: **INSTALLED**.
  - **Blender 5.3.1 portable:** `<BLENDER_PATH>` (Python `3.13.13`, `numpy 2.3.4`), configured via `BLENDER_PATH` environment variable.
  - **Official `blender-mcp` `v1.0.3` client venv (`<BLENDER_MCP_VENV>`):** **INSTALLED** (26 MCP tools exposed).
  - **Smoke tests:**
    - `smoke_test_bpy.py` → `meta/smoke_test.glb` (`10,484 B`, `0.044 s`) → `ease check --glb` (`ok: true`, `0` normal errors, `minY = 2.77e-17`, Base+MR+Norm) → `ease preview -cull` (`meta/smoke_test_preview.png`, visually OK).
    - MCP stdio `get_python_api_docs("bmesh.ops.create_cone")` → **PASS** (`1,085` chars).
    - `blmcp.tools_helpers.blender_cli.run_blender_cli` (`mcp_exec.py --mode direct`) → **PASS** (`0.84 s`).
    - MCP stdio `*_for_cli` (`execute_blender_code_for_cli`, `get_blendfile_summary_path_info_for_cli`) → **FAIL (upstream Windows stdio hang in `blender-mcp` `v1.0.3`, timeout after 15–120 s)** — `subprocess.run` without detached `stdin`. Live socket mode (`execute_blender_code` against a running Blender + add-on) bypasses this.
    - **Headless Live MCP (`blender --online-mode --background meta/empty.blend --command blender_mcp` + `mcp_exec.py --mode live`):** **PASS (`0.067 s`, `status: ok`, `ver: 5.3.1`, `background: true`, `objs: ["Camera", "Cube", "Light"]`)** — official built-in headless add-on mode; 12× faster than `--mode direct` with no Windows stdio hang.
  - **Blender Lab MCP add-on in Blender 5.3.1:** **INSTALLED & ACTIVE (headless daemon during experiment)**.

---

## 5. Turn-by-Turn Log (Blender Lab MCP)

| Turn | Module | Prompt Tok | Comp Tok | LLM Time (s) | Tool/MCP Time (s) | TPS | Finish | Result | Error Class / Change |
|---:|---|---:|---:|---:|---:|---:|---|---|---|
| 1 | `domain.py` | 14,467 | 6,144 | 114.80 | 0.027 | 53.5 | `length` | FAIL (Cutoff) | `MCP` (`B01`): −43.2% prompt tokens vs. Ease T1 (`25,454`), but truncated before end of `build_materials` due to verbose docstrings/comments + `6,959` chars of reasoning. |
| 2 | `domain.py` (Retry 1) | 14,174 | 5,380 | 92.89 | 0.544 | 57.9 | `stop` | FAIL (`API`) | `API` (`B02`): `StopIteration` at line 106 — `n.type == 'MATERIAL_OUTPUT'` instead of `'OUTPUT_MATERIAL'`. |
| 3 | `domain.py` (Retry 2) | 16,831 | 5,569 | 97.07 | 0.189 | 57.4 | `stop` | FAIL (`API`) | `B02` fixed (raw traceback)! Next error `API` (`B03`): `Node type ShaderNodeImage undefined` instead of `ShaderNodeTexImage`. |
| 4 | `domain.py` (Retry 3) | 16,812 | 5,462 | 97.74 | 0.074 | 55.9 | `stop` | FAIL (`API`) | `B03` fixed! Next error `API` (`B04`): `socket.connect(...)` instead of `nt.links.new(from_sock, to_sock)`. |
| 5 | `domain.py` (Retry 4) | 16,858 | 5,363 | 81.82 | 0.064 | 65.5 | `stop` | FAIL (`API`) | `B04` fixed! Next error `API` (`B05`): `sep.outputs['G']` instead of `'Green'`/`'Blue'` (ambiguous playbook wording `G`/`B` — analogous to Ease `E19`). |
| 6 | `domain.py` (Retry 5) | 16,843 | 5,580 | 86.24 | 0.035 | 64.7 | `stop` | **PASS (7/7)** | **1st module green!** Total `domain.py`: 6 turns, `129,483` tok (−16.8% vs. Ease `155,657`), **`570.56 s` LLM (+34.3% vs. Ease `424.95 s`)**, `0.933 s` MCP. |
| 7 | `parts/wheels.py` | 14,341 | 5,486 | 81.06 | 0.043 | 67.7 | `stop` | FAIL (`API`) | `API` (`B07`): `NameError: name 'build_materials' is not defined` in `run_tests()` (missing import). |
| 8 | `parts/wheels.py` (Retry 1) | 16,861 | 5,741 | 89.68 | 0.099 | 64.0 | `stop` | FAIL (`API`) | `B07` fixed! Next error `API` (`B08`): `FRONT_WHEEL` is a `dict` (5 keys), unpacked as `*FRONT_WHEEL` into `gltf_to_blender_pos(x,y,z)`. |
| 9 | `parts/wheels.py` (Retry 2) | 17,107 | 5,496 | 82.98 | 0.099 | 66.2 | `stop` | FAIL (`API`) | `B08` fixed! Next error `API` (`B09`): `Vector(x, y, z)` instead of `Vector((x, y, z))`. |
| 10 | `parts/wheels.py` (Retry 3) | 16,918 | 5,496 | 82.17 | 0.079 | 66.9 | `stop` | FAIL (`API`) | `B09` fixed! Next error `API` (`B10`): `bm.verts.add(v)` instead of `bm.verts.new(v)`. |
| 11 | `parts/wheels.py` (Retry 4) | 16,980 | 5,478 | 83.62 | 0.064 | 65.5 | `stop` | FAIL (`API`) | `B10` fixed! Next error `API` (`B11`): forgot `bm.verts.ensure_lookup_table()` before `bm.verts[...]` (despite explicit hint in T11). |
| 12 | `parts/wheels.py` (Retry 5) | 16,912 | 5,847 | 86.26 | 0.093 | 67.8 | `stop` | FAIL (`API`) | `B11` fixed! Next error `API` (`B12`): `parent.children.append(child)` (read-only tuple instead of `child.parent = parent`). |
| 13 | `parts/wheels.py` (Retry 6) | 17,036 | 6,024 | 93.56 | 0.108 | 64.4 | `stop` | **FAIL (LIMIT)** | `B12` fixed! Next error `API` (`B13`): `parent.collection` does not exist on `bpy.types.Object`. **Retry limit (6/6) reached → module aborted.** |
| — | **Methodology shift → Phase B** | — | — | — | — | — | — | — | Analogous to Ease `SKILL.md` v2 (from Turn 13): `blender_playbook.md` **v2** with `Top-10 bpy Trap Guards` (`B01`–`B13`). **MCP prompt overhead caveat:** Our runner does *not* inject the 26 MCP tool JSON schemas into Bonsai's prompt — real native MCP tool calling would add further prompt tokens. |
| 14 | `parts/wheels.py` (v2 restart) | 14,932 | 5,758 | 99.14 | 0.017 | 58.1 | `stop` | FAIL (`SYN`) | `SYN` (`B14`): `SyntaxError: unmatched ')'` at line 45. |
| 15 | `parts/wheels.py` (v2 Retry 1) | 17,899 | 5,677 | 88.41 | 0.039 | 64.2 | `stop` | FAIL (`API`) | `B14` fixed — **all `B07`–`B13` eliminated by Playbook v2!** Only `API` (`B15`): `Matrix` assigned directly to `obj.rotation_euler` (missing `.to_euler()`). |
| 16 | `parts/wheels.py` (v2 Retry 2) | 17,810 | 5,577 | 86.75 | 0.022 | 64.3 | `stop` | FAIL (`API`) | `B15` fixed! Next error `API` (`B16`): `obj.materials.append(mat)` instead of `obj.data.materials.append(mat)`. |
| 17 | `parts/wheels.py` (v2 Retry 3) | 17,740 | 5,926 | 93.22 | 0.036 | 63.6 | `stop` | FAIL (`API`) | `B16` fixed — **all 3 wheels built, `run_tests()` reached!** Only `API` (`B17`): `fw_tire.update_world_matrices()` does not exist (must be `bpy.context.view_layer.update()`). |
| 18 | `parts/wheels.py` (v2 Retry 4) | 17,741 | 5,573 | 81.57 | 0.052 | 68.3 | `stop` | FAIL (`TST`) | **0 runtime errors (`status: ok`)!** `4/8 PASS` — `B18`: `run_tests()` indexed `obj.children[0]`/`[5]` instead of lookup by name (sorted alphabetically in Blender → read `hub`/`tire` instead of `tire`/`bolt`). |
| 19 | `parts/wheels.py` (v2 Retry 5) | 17,925 | 5,798 | 90.10 | 0.059 | 64.3 | `stop` | FAIL (`API`) | First hit `.001` collision (persistent MCP scene cleaned), then `B19` in cleanup: `ReferenceError: StructRNA removed` before accessing `obj.data.type`. |
| 20 | `parts/wheels.py` (v2 Retry 6) | 18,011 | 4,263 | 65.02 | 0.060 | 65.6 | `stop` | **PASS (8/8)** | **2nd module green!** `front minY=0.0005`, `rear minY=0.0000`, bolts exactly `±[0.2375..0.2445]`. (`wheels` total: Phase A `7T` FAIL + Phase B `7T` PASS = **`14T`** vs. Ease `3T`.) |
| 21 | `parts/frame.py` | 15,392 | 4,753 | 70.03 | 0.072 | 67.9 | `stop` | FAIL (`API`) | `API` (`B20`): `bmesh.ops.create_cylinder` does not exist (must use `bmesh.ops.create_cone(..., radius1=r, radius2=r, depth=h)`). *(Ease `frame.ease` was Pass@1.)* |
| 22 | `parts/frame.py` (Retry 1) | 16,971 | 4,700 | 71.70 | 0.072 | 65.6 | `stop` | FAIL (`API`) | `B20` fixed! Next error `API` (`B21`): `bmesh.ops.create_torus` does not exist in `bmesh` (must be built via vertex/face loop). |
| 23 | `parts/frame.py` (Retry 2) | 16,920 | 4,907 | 73.42 | 0.065 | 66.8 | `stop` | FAIL (`TST`) | **0 runtime errors (`17/20 PASS`)!** `B22` (like `B18`): `parent.children[13]/[14]/[1]` alphabetically instead of lookup by `.name`. *(Version check verified: Blender `5.3.1` + add-on `1.0.3` + `blender-mcp 1.0.3` match exactly — all missing names are 2-bit hallucinations.)* |
| 24 | `parts/frame.py` (Retry 3) | 17,150 | 4,981 | 75.22 | 0.111 | 66.2 | `stop` | FAIL (`AXS`) | `20/21 PASS`! Only `B23`: `head_badge forward-facing rot X ~79.7deg`. |
| 25 | `parts/frame.py` (Retry 4) | 17,172 | 5,123 | 76.55 | 0.098 | 66.9 | `stop` | **PASS (21/21)** | **3rd module green!** (`frame`: **`5T`** / `108,069` tok / **`366.92 s`** vs. Ease `frame.ease`: `1T` / `29,623` tok / `71.33 s` — **+414% time**.) |
| 26 | `parts/fork_handlebar.py` | 15,353 | 5,713 | 80.27 | 0.066 | 71.2 | `stop` | FAIL (`GEO`/`TST`) | **First 0-runtime-error Turn 1 (`71.2 tok/s`)!** `6/11 PASS`: `B24` (20 grip parts parented to `root` instead of `grip_assembly_left/right` → 36 instead of 16), `B25` (`fork_left/right` x-check read `location.x=0` instead of vertex mean). |
| 27 | `parts/fork_handlebar.py` (Retry 1) | 18,004 | 5,799 | 88.14 | 0.108 | 65.8 | `stop` | **PASS (11/11)** | **4th module green — in only 2 turns!** `fork_handlebar`: **`2T`** / **`44,869` tok (−76.6%)** / **`168.41 s` (−70.4%)** vs. Ease (`6T` / `191,494` tok / `569.06 s`). |
| 28 | `parts/saddle.py` | 14,673 | 3,782 | 56.09 | 0.075 | 67.4 | `stop` | FAIL (`API`) | `API` (`B26`): `bmesh.ops.bevel(..., cut_length=0.012)` — invalid keyword (must be `offset=0.012, affect='EDGES'`). |
| 29 | `parts/saddle.py` (Retry 1) | 15,996 | 3,787 | 56.61 | 0.082 | 66.9 | `stop` | FAIL (`API`) | `B26` fixed! Next error `API` (`B27`): `create_cone(..., radius=..., angle=...)` — invalid keywords (`radius1`, `radius2`; no `angle`). |
| 30 | `parts/saddle.py` (Retry 2) | 16,015 | 3,815 | 56.88 | 0.066 | 67.1 | `stop` | FAIL (`API`) | **All assertions passed!** Only cleanup failed `API` (`B28`, like `B19`): `obj.data.type == 'MESH'` instead of `obj.type == 'MESH'`. |
| 31 | `parts/saddle.py` (Retry 3) | 16,002 | 3,813 | 54.93 | 0.062 | 69.4 | `stop` | FAIL (`SYN`) | `B28` fixed! Cleanup bug (`B29`) initially misread as indentation (`_remove_obj(root)` inside `for child` loop). |
| 32 | `parts/saddle.py` (Retry 4) | 15,962 | 3,813 | 57.93 | 0.062 | 65.8 | `stop` | FAIL (`SYN`) | `B29` unchanged (same `3,813` comp tokens). |
| 33 | `parts/saddle.py` (Retry 5) | 15,981 | 3,813 | 53.59 | 0.088 | 71.2 | `stop` | FAIL (`API`) | **Textbook finding (`B29`):** `meshes.remove(mesh, do_unlink=True)` also deletes the owning `Object` (T31–T33 identical `3,813` comp tokens). |
| 34 | `parts/saddle.py` (Retry 6) | 16,003 | 3,773 | 52.90 | 0.088 | 71.3 | `stop` | FAIL (`GEO`) | `B29` fixed (`3/4 PASS`, 0 runtime errors)! `B30`: `saddle_pan` scaled by half (`z=[0.414..0.436]` instead of `[0.402..0.448]`, length `0.12` instead of `0.24`). |
| 35 | `parts/saddle.py` (Retry 7) | 16,068 | 3,867 | 57.49 | 0.063 | 67.3 | `stop` | FAIL (`TST`) | **`saddle_pan` geometry exact (`z=[0.4023..0.4477]`, `y=[-0.005..0.235]`)!** Only `B31` (`TST`): `pan.bound_box` is local instead of `pan.matrix_world @ Vector(v)` (+ `B32`: rear-facing taper). |
| 36 | `parts/saddle.py` (Retry 8) | 16,098 | 3,880 | 56.87 | 0.064 | 68.2 | `stop` | **PASS (5/5)** | **5th module green!** (`saddle`: **`9T`** / `177,269` tok / **`505.09 s`** vs. Ease `saddle.ease`: `2T` / `57,607` tok / `135.43 s`.) |
| 37 | `parts/drivetrain.py` | 15,366 | 4,342 | 65.75 | 0.025 | 66.0 | `stop` | FAIL (`API`) | `API` (`B33`): `a.distance(b)` does not exist on `mathutils.Vector` (must use `(b - a).length`). |
| 38 | `parts/drivetrain.py` (Retry 1) | 16,505 | 4,289 | 63.87 | 0.033 | 67.2 | `stop` | FAIL (`API`) | **Full drivetrain built!** Only `API` (`B34`) in test (line 160): `matrix_world.location` does not exist (must be `matrix_world.translation`). |
| 39 | `parts/drivetrain.py` (Retry 2) | 16,454 | 3,790 | 56.30 | 0.048 | 67.3 | `stop` | FAIL (`GEO`) | **0 runtime errors (`7/10 PASS`)!** `B35` (5 pedal parts not parented to `pedal`) + `B36` (double offset `0.165+0.119=0.284` + right side not mirrored 180°). |
| 40 | `parts/drivetrain.py` (Retry 3) | 16,968 | 4,569 | 67.63 | 0.023 | 67.6 | `stop` | FAIL (`TST`) | **Full hierarchy green (5 pedal children each)!** Only `TST` (`B37`): test read `pedal_left/right` Empty `(0,0,0)` instead of `pedal_spindle_left/right`. |
| 41 | `parts/drivetrain.py` (Retry 4) | 16,780 | 4,597 | 69.92 | 0.029 | 65.7 | `stop` | **PASS (10/10)** | **6th module green!** (`drivetrain`: **`5T`** / `103,855` tok / **`323.47 s`** vs. Ease `drivetrain.ease`: `3T` / `88,951` tok / `168.34 s`.) |
| 42 | `main.py` | 14,694 | 3,115 | 44.90 | 0.086 | 69.4 | `stop` | FAIL (`API`) | `API` (`B38`): `mats` not passed to the 7 builders (`lambda: build_frame_assembly()`). |
| 43 | `main.py` (Retry 1) | 15,312 | 2,232 | 32.23 | 2.726 | 69.2 | `stop` | **EXPORT OK (6/7)** | **`bonsai_blender_game_v1_solid.glb` (`960,140 B`) exported!** `108` nodes / `93` meshes / `15` materials. Live MCP export crashed (`B39`: no `active_object`), worked via `--mode direct`. `minY=-0.300 m`, `bad_normal_dots=750`, **`grade3d.go=87/100`**. |
| 44 | `materials/corrosion.py` | 3,432 | 4,810 | 71.40 | 0.042 | 67.4 | `stop` | FAIL (`API`) | **−77.3% prompt tokens!** But `API` (`B40`): `nt.nodes.new("OUTPUT_MATERIAL")` instead of `"ShaderNodeOutputMaterial"` (`n.type` vs. `bl_idname`). |
| 45 | `materials/corrosion.py` (Retry 1) | 5,817 | 4,908 | 66.63 | 0.042 | 73.7 | `stop` | FAIL (`API`) | `B40` fixed (`73.7 tok/s`)! Next error `API` (`B41`): `out.location = (400, 0, 0)` (shader node location is 2D `(x, y)`). |
| 46 | `materials/corrosion.py` (Retry 2) | 5,811 | 4,792 | 65.63 | 0.021 | 73.0 | `stop` | FAIL (`API`) | `B41` fixed! Next error `API` (`B42`): `bsdf.outputs["Surface"]` instead of `bsdf.outputs["BSDF"]`. |
| 47 | `materials/corrosion.py` (Retry 3) | 5,811 | 4,977 | 69.80 | 0.041 | 71.3 | `stop` | FAIL (`API`) | **Material fully baked!** Only test `API` (`B43`, line 183): `l.source`/`l.target` instead of `l.from_node`/`l.to_node`. |
| 48 | `materials/corrosion.py` (Retry 4) | 5,781 | 4,865 | 61.69 | 0.023 | 78.9 | `stop` | FAIL (`TST`) | **`14/16 PASS` (`78.9 tok/s`, rust `0.501` vs. `0.000`)!** Only `B44` (line 184): `n.type == "ShaderNodeTexImage"` instead of `"TEX_IMAGE"` (`bl_idname` vs. `type` duality). |
| 49 | `materials/corrosion.py` (Retry 5) | 5,790 | 4,794 | 58.58 | 0.054 | 81.8 | `stop` | FAIL (`MAT`) | **`15/16 PASS` (`81.8 tok/s`)!** Math test caught **`B45`** (`MAT`): `_make_image` omitted `img.pixels.foreach_set(...)` → all 3 textures were **completely black (`0.0`)**. |
| 50 | `materials/corrosion.py` (Retry 6) | 5,792 | 4,987 | 63.73 | 0.036 | 78.2 | `stop` | **PASS (17/17)** | **1st material module green!** (`corrosion`: **`7T`** / **`72,568` tok (+88.3%)** / **`457.46 s` (+279.7%)** vs. Ease `2T` / `38,545` tok / `120.47 s`.) |
| 51 | `materials/rubber_tread.py` | 3,471 | 3,776 | 47.25 | 0.066 | 79.9 | `stop` | FAIL (`API`) | `79.9 tok/s`, only `7,247` total tokens! But `API` (`B46`): `nmap.normal_strength = 5.5` instead of `nmap.inputs['Strength'].default_value = 5.5`. |
| 52 | `materials/rubber_tread.py` (Retry 1) | 4,748 | 3,780 | 48.38 | 0.053 | 78.1 | `stop` | FAIL (`MAT`) | **`5/6 PASS` (0 runtime errors)!** Test caught `B47` (`MAT`, analogous to Ease `E34`): crown albedo contrast `< 0.075`. |
| 53 | `materials/rubber_tread.py` (Retry 2) | 4,788 | 3,787 | 46.98 | 0.039 | 80.6 | `stop` | FAIL (`TST`) | **`5/6 PASS` (`80.6 tok/s`)!** `B48`: `meshgrid(indexing='ij')` + `arr[64, :, :3]` sampled exact integer groove `u=0.5` (`0.5×28=14.0`) instead of crown `arr[:, 64, :3]`. |
| 54 | `materials/rubber_tread.py` (Retry 3) | 4,822 | 3,787 | 46.45 | 0.054 | 81.5 | `stop` | **PASS (6/6)** | **2nd material module green!** (`rubber_tread`: **`4T`** / **`32,959` tok (−12.4% vs. Ease `37,613`)** / `189.06 s` — incl. Law 6 contrast.) |
| 55 | `materials/badge_decal.py` | 3,419 | 3,193 | 41.31 | 0.058 | 77.3 | `stop` | FAIL (`API`) | `API` (`B49`): NumPy broadcast parens bug at line 21 (`(r <= 0.45)[:, None]` instead of `((r >= 0.36) & (r <= 0.45))[..., None]`). |
| 56 | `materials/badge_decal.py` (Retry 1) | 4,213 | 3,207 | 41.73 | 0.024 | 76.8 | `stop` | FAIL (`API`) | `B49` fixed! Repeat `B43`/`B50`: `l.source`/`l.target` instead of `l.from_node`/`l.to_node`. |
| 57 | `materials/badge_decal.py` (Retry 2) | 4,185 | 3,334 | 41.09 | 0.059 | 81.1 | `stop` | **PASS (9/9)** | **3/3 material modules green!** (`badge_decal`: **`3T`** / **`22,553` tok (−37.1% vs. Ease `35,829`)** / `124.13 s`.) |
| 58 | `domain.py` (Phase C integration) | 6,813 | 5,551 | 72.96 | 0.062 | 76.1 | `stop` | **EXPORT v2 (8/9)** | **`bonsai_blender_game_v2.glb` (`1,211,104 B`, `grade3d.go=90/100`)!** **Phase C total:** `15T` / **`139,241` tok (−21.7% vs. Ease `177,743`)** / **`843.62 s` (+62.7% vs. Ease `518.60 s`)** / `11/15` failed. |
| 59 | `parts/frame.py` (Phase D) | 6,344 | 5,811 | 79.29 | 0.085 | 73.3 | `stop` | FAIL (`API`) | `API` (`B51`): `t.length()` instead of `t.length` (property on `mathutils.Vector`). |
| 60 | `parts/frame.py` (Phase D Retry 1) | 6,746 | 5,539 | 68.18 | 0.086 | 81.2 | `stop` | FAIL (`API`) | `B51` fixed! Next error `API` (`B52`, line 67): `bm.uvs.new()` does not exist on `BMesh` (must use `bm.loops.layers.uv.verify()`). |
| 61 | `parts/frame.py` (Phase D Retry 2) | 7,041 | 5,816 | 76.76 | 0.083 | 75.8 | `stop` | FAIL (`API`) | `B52` fixed (UV layer + `_spine_tube` tangent added)! Next error `API` (`B58`, line 147): `pts[i] + off` (`tuple + Vector` instead of `Vector(pts[i]) + off`). |
| 62 | `parts/frame.py` (Phase D Retry 3) | 6,853 | 5,699 | 73.28 | 0.134 | 77.8 | `stop` | **PASS (26/26)** | **`frame.py` Phase D green!** `frame_spine` Z-up fixed, `rear_axle_tube` horizontal (`X >= 0.45`), `step_deck` flat (`X >= 0.34`, `Z <= 0.03`), `weld_head_spine` & UVs included. |
| 63 | `parts/wheels.py` (Phase D) | 7,420 | 5,725 | 75.22 | 0.035 | 76.1 | `stop` | FAIL (`API`) | `API` (`B59`, line 27): `verts[i][j].loops` (`BMVert` has no `.loops`; use `face.loops`). |
| 64 | `parts/wheels.py` (Phase D Retry 1) | 6,806 | 5,997 | 77.05 | 0.039 | 77.8 | `stop` | FAIL (`API`) | `B59` fixed — **all 3 wheels built!** Only test `API` (`B60`, repeat `B51`): `.length()` instead of `.length` (line 173). |
| 65 | `parts/wheels.py` (Phase D Retry 2) | 6,991 | 5,907 | 75.82 | 0.054 | 77.9 | `stop` | **GEO 100% OK** (`47/61` TST) | **`B53`/`B54`/`B55` fully resolved!** Live MCP confirmed: **`tire_r = [0.0245..0.0245]` (spread `0.0000`)**, **`uvs=1` on all 27 meshes**, **all 12 spokes radial `[0.014..0.120 m]`**. Only 2 test-helper bugs (`B61`: `spoke_center=(0,0,0)` & `max(z)-min(z)` instead of `tube_r`). |
| 66 | `parts/fork_handlebar.py` (Phase D) | 7,555 | 6,144 | 82.34 | 0.000 | 74.6 | `length` | FAIL (Cutoff) | `MCP` (`B62`): 2nd cutoff (`6,144` comp tokens) — verbose reasoning/comments/duplicated UV loops in `fork_handlebar.py`. |
| 67 | `parts/fork_handlebar.py` (Phase D Retry 1) | 7,686 | 6,144 | 83.04 | 0.000 | 74.0 | `length` | FAIL (Cutoff) | `MCP` (`B63`): 3rd cutoff (`5,284` chars reasoning + `10,541` chars code, cut off 30 lines before end of `run_tests()`). |
| 68 | `parts/fork_handlebar.py` (Phase D Retry 2) | 4,163 | 5,817 | 72.38 | 0.031 | 80.4 | `stop` | FAIL (`API` TST) | **−46% prompt tokens, `finish=stop`!** Only `run_tests()` (line 185) `B64`: `__import__('materials').build_materials()` instead of `domain.build_materials()`. |
| 69 | `parts/fork_handlebar.py` (Phase D Retry 3) | 6,846 | 5,820 | 77.02 | 0.082 | 75.6 | `stop` | FAIL (`API`) | `B64` & `B65` fixed! Next bug `API` (`B66`, line 12): `uv[lp].uv` instead of **`lp[uv].uv`** (`BMLayerItem` is not subscriptable). |
| 70 | `parts/fork_handlebar.py` (Phase D Retry 4) | 6,761 | 4,261 | 54.89 | 0.083 | 77.6 | `stop` | FAIL (`API`) | `B66` fixed (`fork_crown` clean)! Repeat `B11`/`B67` in `_sweep` (line 105): forgot `bm.verts.ensure_lookup_table()`. |
| 71 | `parts/fork_handlebar.py` (Phase D Retry 5) | 6,810 | 5,829 | 74.31 | 0.103 | 78.4 | `stop` | FAIL (`GEO`/`API`) | `B67` fixed! `B68` in `_sweep` (lines 102–103): `for i in range(n): j = (i+1) % n` wraps an open 2-point curve (`face already exists`). |
| 72 | `parts/fork_handlebar.py` (Phase D Retry 6) | 6,800 | 5,835 | 74.68 | 0.107 | 78.1 | `stop` | FAIL (`API`) | `B68` fixed (`_sweep` geometry + UVs complete)! Only `B69` (line 112): `obj.location = pos` (`NameError`, `pos` undefined in `_sweep`). |
| 73 | `parts/fork_handlebar.py` (Phase D Retry 7) | 6,754 | 5,829 | 73.65 | 0.072 | 79.1 | `stop` | FAIL (`GEO`/`API`) | `B69` fixed! Code read caught all 4 remaining bugs at once (`B70`): `_cone` cap loop, `_sphere` `bm.ops.create_uvsphere(segments=...)`, `grip_cap` wrong material, missing `collection.objects.link(obj)`. |
| 74 | `parts/fork_handlebar.py` (Phase D Retry 8) | 6,986 | 5,647 | 73.07 | 0.120 | 77.3 | `stop` | **GEO 100% OK** (`B71` TST) | **0 runtime errors during build!** Live MCP confirmed: **`root: 16, gl: 10, gr: 10, crown_z_span: 0.0233 m` (ref `0.023 m`), `uvs_bad: []`.** Only test repeated `B18`/`B71` (`root.children[14]/[15]`). |
| 75 | `parts/drivetrain.py` (Phase D) | 6,073 | 5,121 | 69.03 | 0.027 | 74.2 | `stop` | FAIL (`API`) | Repeat `B65`/`B72` (line 16): `for loop in bm.loops:` (`BMLoopSeq` is not iterable). |
| 76 | `parts/drivetrain.py` (Phase D Retry 1) | 6,164 | 4,605 | 59.11 | 0.030 | 77.9 | `stop` | **GEO 100% OK** (`B73` TST) | **`B56`/`B72` fully resolved!** Only test repeated `B28`/`B73` (line 186: `grand.data.type == 'MESH'`). Live MCP verified geometry/UVs. |
| 77 | `parts/saddle.py` (Phase D) | 5,323 | 4,745 | 63.23 | 0.140 | 75.0 | `stop` | **GEO 100% OK** (`B74` TST) | **Built cleanly on Turn 1 (0 runtime errors)!** Only test hit `B74` (`MeshPolygon` has no `.loops`, line 200). Live MCP verified `saddle_bolster`, `saddle_flange` & UVs. |
| 78 | `materials/badge_decal.py` (Phase D) | 4,536 | 3,530 | 45.59 | 0.061 | 77.4 | `stop` | **PASS (13/13)** | **Pass@1!** `B57` fixed (`tex.outputs['Alpha']` → `GREATER_THAN` `0.5` → `bsdf.inputs['Alpha']`). |
| — | **Phase D Intervention (`>200` Test Suite + glTF 2.0 Gate)** | — | — | — | — | — | — | **TDD RED→GREEN** | On explicit user instruction, introduced [construction_test.py](construction_test.py) with **367 deterministic & glTF 2.0 spec checks** (Ref `367/367`, Ease `v4` `357/367`, Blender `v2` **`219/367`, `148 FAIL`**). Exposed **40× `texCoord: -1`**, **91/91 missing mesh UVs**, **6× broken torus cross-sections**, **12× floating tangential spokes**, **90 rad instead of 90° in drivetrain**, and **`badge_center_a=38`**. |

> **Experimenter Commentary & Observations:**
> - **Why `bpy` was initially more expensive & slower despite −43% prompt size:** Longer Python completion blocks (~`5.5k` vs. `~4.0k` tok/turn) plus the one-error-at-a-time runtime cascade (`B02`–`B13`) erased the prompt advantage after just two modules.
> - **No version mismatch (verified):** Blender `5.3.1`, add-on `1.0.3`, `blender-mcp 1.0.3`, and `mcp 1.30.0` match exactly. None of the hallucinated identifiers (`ShaderNodeImage`, `create_cylinder`, `create_torus`, `MATERIAL_OUTPUT`, …) ever existed in Blender 2.8–5.x.
> - **Strong effect of targeted guards (`Playbook v2` + `bmesh` checklist):** Starting with `fork_handlebar.py` (**2 turns, −76.6% tokens, −70.4% time vs. Ease**), error counts dropped sharply once real `bmesh` traps were explicit in context.
> - **Systemic difference in API introspection:** Although the official MCP server provides `get_python_api_docs` / `search_api_docs`, each lookup incurs extra roundtrips and prompt tokens — and native tool calling adds all 26 MCP tool JSON schemas to every prompt.
> - **Subtle Python/`bpy` traps:** `obj.children` is sorted alphabetically (`B18`, `B22`), and `bpy.data.meshes.remove(mesh, do_unlink=True)` deletes the owning `Object` (`B29` — initially misdiagnosed as indentation, corrected after code read).
> - **Wall-clock to first export:** Ease exported `bonsai_tricycle_game_v1_solid.glb` in **~45 min** wall-clock (`30.1 min` LLM time); Blender MCP was still on `saddle.py` (two modules before `main.py`) at ~`62.5 min`.
> - **Forensic construction audit of `v1_solid.glb` ("exploded bicycle", ~0.5 / 10 construction quality):** Despite `108/108` nodes and **`87/100`** in `grade3d.go`, the model was structurally collapsed:
>   1. **`frame_spine`:** Y and Z swapped (`height y = [-0.300..+0.238]`) — buried **30 cm underground**, disconnected from both head tube and saddle.
>   2. **`rear_axle_tube`:** standing **vertically** (`x = [-0.011..+0.011]`, `y = [-0.120..+0.350]`) instead of spanning horizontally between the rear wheels.
>   3. **`fork_crown`:** standing **on edge** (`y = [0.278..0.422]`) instead of flat horizontally.
>   4. **`step_deck`:** half width and tilted 90° (`x = [-0.087..+0.087]` instead of `±0.175`).
>   5. **`bad_normal_dots = 750`:** 7 meshes inverted / missing UVs (`crank_arm_*`, `pedal_spindle_*`, `front_drive_axle`, `handlebar_gooseneck`, `handlebar_tube`), tires visibly corrupted in `-cull` render.
>   - **Methodological lesson:** Node count and `grade3d.go` (`87/100`) mask catastrophic assembly errors — only **contact/orientation/coaxiality tests + `-cull` renders** expose them. The primary root cause is Blender `Z-up` vs. glTF `Y-up` axis confusion (`B06`, `frame_spine`, `rear_axle_tube`, `fork_crown`, `step_deck`, `saddle_pan`), which Ease avoids systemically via native 1:1 Y-up.
> - **Why the earlier pipeline missed glTF 2.0 validation errors (Phase D audit):**
>   1. **40× `"texCoord": -1` & 91/91 missing `TEXCOORD_0` (plus 90× missing `TANGENT`):** No `parts/*.py` module created a `bmesh` UV layer (`bm.loops.layers.uv.verify()`), causing Blender 5.3's glTF exporter to emit invalid `"texCoord": -1` on every texture reference.
>   2. **Pipeline blind spot:** `main.py:run_tests()` only checked `b'glTF'` magic bytes, and `grade3d.go` only checked node counts/maps (`90/100`). `ease check --glb` returned `ok: false` (`bad_normal_dots=750`), but only listed meshes with normal issues (`7` instead of `91`) and was not wired as a blocking export gate.
>   3. **Remediation — [construction_test.py](construction_test.py) (`367` checks, calibrated to `367/367` on reference):**
>      - **`A_gltf_spec` / `A_mesh_uv` / `A_ease_gate` (112 checks):** header, 4-byte alignment, NaN/Inf, min/max, unit quats/normals, **`texCoord >= 0`**, **`TEXCOORD_0` on all 91 textured meshes**, `ease check` `ok == true` & `bad_normal_dots == 0`.
>      - **`B_hierarchy` (28):** root + 7 assemblies + exact child counts + 12 spokes + zero `.001` duplicates.
>      - **`C_grounding` (10):** global envelope + all 3 wheels at `y=0` + `frame_spine >= 0.095 m`.
>      - **`D_bbox` (104):** world BBox sizes & centers in glTF Y-up vs. `target_brief.md` (caught **90 rad instead of 90°** in `drivetrain.py`, half-sized boxes in `frame.py`/`saddle.py`/`drivetrain.py`, and upright `fork_crown`).
>      - **`E_torus` (12):** circular cross-section roundness on all 3 tires & rims (**caught:** `wheels.py:_torus` used `cos(b)` on all 3 axes → flat diagonal ribbon, spread `1.36–1.41`).
>      - **`F_joints` (34):** 3D AABB gap distance at every weld/bearing/joint (`frame_spine` had `363–379 mm` gap to `head_tube`).
>      - **`G_symmetry` / `G_clearance` / `G_spokes` (32):** L/R mirroring, Law 3 washer/bolt clearance, 180° cranks, saddle taper, **12 radial spokes** (**caught:** all 12 floated tangentially at `r=[0.083..0.088 m]`).
>      - **`H_materials` / `H_pixels` (35):** 15 materials, texture slots, `alphaMode=MASK`, PNG pixel checks (**caught:** `TrikeBadge_classic` exported as `BLEND` instead of `MASK` with `center_a=38`).
>      - **Calibration (before any Bonsai fix):** Reference **`367/367` (`100%`)**, Ease `v4` **`357/367` (`97.3%`, 0 glTF/UV/normal/torus/joint/spoke errors)**, Blender `v2` **`219/367` (`59.7%`, `148 FAIL`)**.

---

## 6. Head-to-Head Scorecard — **Stage 1 (`v1_solid.glb`, COMPLETED)**

| Metric | Ease (`v1_solid.glb`) | Blender Lab MCP (`v1_solid.glb`) | Delta |
|---|---:|---:|---:|
| Turns | `24` | **`43`** | **+79.2%** |
| Prompt tokens (Bonsai only) | `637,570` | **`706,037`** | **+10.7%** |
| Completion tokens (Bonsai only) | `90,237` | **`208,891`** | **+131.5%** |
| **Total tokens (Bonsai only)** | **`727,807`** | **`914,928`** | **+25.7%** |
| **LLM time** | **`1,808.61 s` (`30.1 min`)** | **`3,213.34 s` (`53.6 min`)** | **+77.7%** |
| Wall-clock to export | **`~45 min`** | **`~88 min`** | **+95%** |
| Tool/MCP time | *not logged* | `6.01 s` | — |
| Turn error rate | `17 / 24` (`70.8%`) | **`36 / 43` (`83.7%`)** | **+12.9 pp** |
| Cutoffs (`finish=length`) | `0` | **`1`** (`T1 domain.py`) | +1 |
| Nodes / Meshes / Materials | `108 / 93 / 15` | `108 / 93 / 15` | exact |
| **`grade3d.go` score** | **`98 / 100`** | **`87 / 100`** | **−11 pts** |
| `bad_normal_dots` | **`0`** | **`750`** (7 broken meshes) | +750 |
| Grounding `minY` | **`1.11e-16 m`** | **`-0.300 m`** | −300 mm |
| `bbox_delta` (% diag.) | **`1.17 mm` (`0.09%`)** | **`300.0 mm` (`23.97%`)** | **256×** |
| `rms_dist` (12,000 BVH) | **`3.46 mm` (`0.28%`)** | **`23.59 mm` (`1.88%`)** | **6.8×** |
| `hausdorff_dist` | **`72.7 mm` (`5.81%`)** | **`388.9 mm` (`31.08%`)** | **5.3×** |
| Visual finding | [Preview](../bonsai_tricycle_exp/bonsai_tricycle_preview_v1_solid.png): complete tricycle | [Preview](bonsai_blender_preview_v1_solid.png): `frame_spine` 30 cm underground, `rear_axle_tube` vertical, tires corrupted | clearly worse |

> **Experimenter Summary — Stage 1:**
> - **Strict separation verified:** Neither `llms.txt` nor `SKILL.md` was ever injected into Bonsai's prompts in the Blender experiment (`build_requests.py` loads only `blender_playbook.md` + `target_brief.md`). There is no paradigm leak.
> - **Test methodology (logged honestly):** Instead of `given` property-based testing, Stage 1 Blender used deterministic `run_tests()` assertions (BBox, hierarchy, mirroring).
> - **Conclusion:** For a local 2-bit model, **Ease outperformed Blender Lab MCP on every Stage 1 metric** — fewer tokens (**−20.5%**), nearly half the LLM time (**−43.7%**), lower error rate, **0 normal errors** (vs. `750`), **exact grounding** (vs. `-0.300 m`), and **`98/100`** vs. **`87/100`**.

---

## 7. Final Overall Scorecard (COMPLETED — `Ease v4` vs. `Blender Lab MCP v3`)

### 7.1 Impact of Phase D Intervention (`367`-Test Suite + glTF 2.0 Gate)

| Metric | Blender `v2.glb` (before test suite) | **Blender `v3.glb` (after intervention)** | Ease `v4.glb` | Reference |
|---|---:|---:|---:|---:|
| **`construction_test.py`** | `219 / 367` (`148 FAIL`) | **`367 / 367` (`100.0%, 0 FAIL`)** | `357 / 367` (`10 FAIL`) | `367 / 367` |
| `texCoord: -1` slots | `40` (invalid glTF) | **`0`** | `0` | `0` |
| Missing `TEXCOORD_0` | `91 / 91` | **`0 / 91`** | `0 / 91` | `0 / 91` |
| `ease check --glb` `ok` | `false` | **`true`** | `true` | `true` |
| `bad_normal_dots` | `750` | **`0`** | `0` | `0` |
| Grounding `minY` | `-0.300 m` | **`2.78e-17 m`** | `1.11e-16 m` | `0.000 m` |
| `bbox_delta` (% diag.) | `300.0 mm` (`23.97%`) | **`1.17 mm` (`0.09%`)** | `1.17 mm` (`0.09%`) | `0` |
| `vol_delta` | `75.6%` | **`0.46%`** | — | `0` |
| `rms_dist` (12,000 BVH) | `23.59 mm` (`1.88%`) | **`3.25 mm` (`0.26%`)** | `3.31 mm` (`0.26%`) | `0` |
| `hausdorff_dist` | `388.9 mm` (`31.08%`) | **`49.33 mm` (`3.94%`)** | `72.7 mm` (`5.81%`) | `0` |
| **`grade3d.go` score** | `90 / 100` (Geo `20/25`) | **`95 / 100` (Geo `25/25`, PBR `30/35`)** | `98 / 100` (PBR `33/35`) | `98 / 100` |
| Visual finding | [Preview v2](bonsai_blender_preview_v2.png): exploded, flat-ribbon tires | [Preview v3](bonsai_blender_preview_v3.png): complete, round, flush tricycle | complete | reference |

### 7.2 Phase-by-Phase Comparison: Token Cost, Time & Error Rate (Bonsai tokens only)

| Phase | Toolchain | Turns | Prompt Tok | Comp Tok | Total Tok | LLM Time (s) | MCP Time (s) | Cutoffs | Strict Error Rate |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| **Stage 1** (`v1_solid`) | Ease (`T01–T24`) | `24` | `637,570` | `90,237` | `727,807` | `1,808.61` | — | `0` | `70.8%` (`17/24`) |
| **Stage 1** (`v1_solid`) | Blender (`T01–T43`) | **`43`** | **`706,037`** | **`208,891`** | **`914,928`** (`+25.7%`) | **`3,213.34`** (`+77.7%`) | `6.02` | `1` | `83.7%` (`36/43`) |
| **Phase C** (Materials) | Ease (`T25–T33`) | `9` | `143,900` | `33,843` | `177,743` | `518.60` | — | `0` | `55.6%` (`5/9`) |
| **Phase C** (Materials) | Blender (`T44–T58`) | **`15`** | **`74,693`** | **`64,548`** | **`139,241`** (`−21.7%`) | **`843.62`** (`+62.7%`) | `0.67` | `0` | `73.3%` (`11/15`) |
| **Phase D** (Laws / Test Suite) | Ease (`T34–T59`, 26T) | `26` | `493,555` | `111,764` | `605,319` | `2,080.06` | — | `4` | `84.6%` (`22/26`) |
| **Phase D** (367 Tests) | Blender (`T59–T78`, 20T) | **`20`** | **`130,658`** | **`109,821`** | **`240,479`** (`−60.3%`) | **`1,427.92`** (`−31.4%`) | `1.37` | `2` | `90.0%` (`18/20`)¹ |
| **TOTAL** | **Ease (`59T` → `v4.glb`)** | **`59`** | **`1,275,025`** | **`235,844`** | **`1,510,869`** | **`4,407.26` (`73.5 min`)** | — | **`4`** | **`74.6%`** |
| **TOTAL** | **Blender MCP (`78T` → `v3.glb`)** | **`78`** (`+32.2%`) | **`911,388`** (`−28.5%`) | **`383,260`** (`+62.5%`) | **`1,294,648`** (`−14.3%`) | **`5,484.88` (`91.4 min`, `+24.5%`)** | **`8.06`** | **`3`** | **`83.3%`** |

*¹ Note: In Phase D, `wheels.py` (`T65`), `fork_handlebar.py` (`T74`), `drivetrain.py` (`T76`), and `saddle.py` (`T77`) were verified geometrically in live MCP; their inline `run_tests()` functions each still had 1 small API/test bug (`B61`/`B71`/`B73`/`B74`), so they are strictly counted as failed turns. Final end-to-end verification was executed via [construction_test.py](construction_test.py) (`367/367 PASS`).*

### 7.3 Code Size & Line-Count Comparison (measured on final source files)

*(Total = all lines including blanks/comments; **SLOC** = non-empty, non-`#`-comment lines, split into **Impl** = modeling/material/export logic and **Tst** = inline `test` blocks / `run_tests()`.)*

| Module | Ease Total | Ease SLOC (`Impl` / `Tst`) | Ease Bytes | Blender Total | Blender SLOC (`Impl` / `Tst`) | Blender Bytes | Delta Total | Delta SLOC |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `domain` | `177` | `128` (`113` / `15`) | `7,242` | `214` | `185` (`157` / `28`) | `8,884` | `+20.9%` | `+44.5%` |
| `parts/wheels` | `82` | `77` (`53` / `24`) | `4,473` | `252` | `205` (`147` / `58`) | `11,227` | **`+207.3%`** | **`+166.2%`** |
| `parts/frame` | `131` | `122` (`66` / `56`) | `7,154` | `255` | `223` (`170` / `53`) | `10,016` | `+94.7%` | `+82.8%` |
| `parts/fork_handlebar`¹ | `235` | `226` (`202` / `24`) | `7,889` | `194` | `176` (`161` / `15`) | `8,662` | `−17.4%` | `−22.1%` |
| `parts/saddle` | `79` | `74` (`68` / `6`) | `3,382` | `210` | `179` (`104` / `75`) | `8,158` | **`+165.8%`** | **`+141.9%`** |
| `parts/drivetrain` | `64` | `60` (`38` / `22`) | `3,019` | `208` | `167` (`108` / `59`) | `8,812` | **`+225.0%`** | **`+178.3%`** |
| `materials/corrosion` | `100` | `89` (`52` / `37`) | `3,740` | `199` | `162` (`113` / `49`) | `7,842` | `+99.0%` | `+82.0%` |
| `materials/rubber_tread` | `147` | `136` (`53` / `83`) | `4,332` | `134` | `109` (`79` / `30`) | `4,734` | `−8.8%` | `−19.9%` |
| `materials/badge_decal` | `55` | `51` (`32` / `19`) | `1,735` | `90` | `80` (`51` / `29`) | `4,317` | `+63.6%` | `+56.9%` |
| `main` | `53` | `49` (`32` / `17`) | `2,139` | `116` | `97` (`70` / `27`) | `4,024` | `+118.9%` | `+98.0%` |
| **TOTAL (10 product modules)** | **`1,123`** | **`1,012`** (`709` / `303`) | **`45,105`** | **`1,872`** | **`1,583`** (`1,160` / `423`) | **`76,676`** | **`+66.7%` (`1.67×`)** | **`+56.4%` (`1.56×`)** |

*¹ `fork_handlebar.py` and `rubber_tread.py` only have fewer lines because they were aggressively compacted to stay under `max_tokens=6144` — measured in **bytes**, **every single one** of the 10 Blender modules is larger (`+9.8%` and `+9.3%`, overall **`+70.0%`**, **`1.70×`**).*
- **Implementation SLOC (`Impl`):** Ease **`709`** vs. Blender **`1,160`** (**`+63.6%`, `1.64×`**). This aligns almost 1:1 with Blender's **`+62.5%`** higher completion-token usage (`383,260` vs. `235,844`).
- **Separate test/audit files (excluded from product code totals):**
  - Ease `construction_test.ease`: `231` lines (`179` SLOC, `8,992 B`) · `bonsai_self_audit.ease`: `22` lines (`20` SLOC, `9,299 B`) · `domain_v1_solid.ease`: `171` lines (`122` SLOC, `6,853 B`)
  - Blender `construction_test.py`: `838` lines (`702` SLOC, `41,174 B`) — standalone stdlib test suite including GLB/PNG parser (367 checks + `ease check` gate)

> **Overall Conclusion:**
> 1. **Quality parity achieved:** Only after the **Phase D methodological intervention (`367`-test suite + glTF 2.0 gate)** did Blender Lab MCP achieve structural and geometric parity — slightly outperforming Ease `v4` on **`RMS 3.25 mm` / `Hausdorff 49.33 mm` / `367/367`** (vs. `RMS 3.31 mm` / `Hausdorff 72.7 mm` / `357/367`), with a slightly lower `grade3d.go` score (`95` vs. `98`, PBR `30/35` vs. `33/35`).
> 2. **Token cost:** Across **all phases**, Blender MCP used **−14.3% total tokens** (`1.29M` vs. `1.51M`, due to −28.5% smaller prompts without `llms.txt`+`SKILL.md`), **BUT +62.5% more completion tokens** (`383k` vs. `236k`, reflecting `bpy` verbosity). **Up to the first usable product (`v1_solid.glb`)**, **Ease was substantially cheaper** (`728k` vs. `915k`, **−20.5%**) — and Blender `v1`/`v2` remained structurally unusable until Phase D (`texCoord: -1`, exploded frame).
> 3. **Time & error rate:** **Ease clearly won on time and error rate** — **`73.5 min` vs. `91.4 min` LLM time (−19.6%)**, **`59` vs. `78` turns (−24.4%)**, **`74.6%` vs. `83.3%` strict turn error rate**, and **first usable GLB in `~45 min` wall-clock** (vs. `~88 min` broken `v1` in Blender). *Caveat:* Our Blender runner did **not** inject the 26 MCP tool JSON schemas into Bonsai's prompt; native tool calling would further reduce Blender's prompt-token advantage.
> 4. **Key takeaway:** With a local 2-bit model, the decisive factors are **(a) coordinate-system alignment (`Y-up` 1:1 vs. `Z-up↔Y-up`)**, **(b) target-language conciseness**, and **(c) a strict construction & glTF 2.0 validation suite** — without the 367 tests, `grade3d.go = 90/100` would have passed a completely exploded, schema-invalid asset.
