# Ease 3D Asset Capability Benchmark (EASE vs. Blender MCP)

This suite measures whether an LLM using **EASE (`llms.txt` + `skills/ease-3d-assets/SKILL.md`)** produces game-ready `.glb` 3D assets faster, with fewer tokens, and at equal or higher visual fidelity than **Blender MCP**.

## 3-Axis Evaluation Protocol

| Axis | What is Measured | How it is Measured |
|---|---|---|
| **1. Efficiency** | Total input + output tokens, tool/retry turns, wall-clock seconds to valid `.glb` | Recorded per run; EASE source token estimate & build time reported by `grade3d.go` |
| **2. Deterministic `.glb` Quality (0–100)** | Hierarchy depth, part count, triangle count, non-box geometry ratio, PBR maps, texture resolution, `y = 0` grounding | Automated Go grader: `go run ./tests/benchmark_3d/grade3d.go` |
| **3. Visual Quality (1–10 Rubric)** | Silhouette, Detail Density, Material Realism, Part Fit (no floating/clipping), Overall Grade | 4-view studio render (3/4 Hero, Front, Side, Close-Up) in **both** EASE viewport and neutral glTF viewer/Blender |

## Prompts (`tests/benchmark_3d/prompts/`)

1. `01_weathered_bus_stop.md` — Weathered teal steel bus shelter with corrugated galvanized arch roof, grimy glass panels, and 6 red seats (hard-surface + weathering benchmark).
2. `02_street_lamp.md` — Ornate cast-iron street lamp with turned base, curved arm, and ribbed glass lantern (lathe + extrude + glass/metal PBR).
3. `03_wooden_workbench.md` — Carpenter's workbench with mortised frame, plank top, wooden vise screw, lower shelf, and metal brackets (wood grain + hardware).
4. `04_fire_hydrant.md` — Cast-iron fire hydrant with lathe body, bolted flange base, side nozzles, pentagon caps, and chipped red paint (lathe + paint-chipping PBR).
5. `05_market_stall.md` — Multi-part timber market stall with awning frame, counter, crates, and hanging sign (multi-file modular composition).

## Quick Usage

```powershell
# Grade an Ease 3D asset (compiles, runs tests, exports .glb, scores 0-100):
go run ./tests/benchmark_3d/grade3d.go -ease examples/35_bus_stop_pbr.ease

# Grade any standalone .glb (e.g. exported from Blender MCP):
go run ./tests/benchmark_3d/grade3d.go -glb path/to/asset.glb
```
