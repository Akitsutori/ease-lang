---
name: ease-3d-assets
description: High-signal playbook for building faithful, modular, PBR-calibrated 3D assets and `.glb` exports in Ease. Assumes `llms.txt` is loaded.
---

# Ease 3D Asset & `.glb` Playbook

Coordinate system: **Right-handed** (`+X` right, `+Y` up, `+Z` toward viewer, `1.0` = `1.0 m`, glTF 2.0 / Blender 1:1). Rest lowest contact point at `y = 0`.

---

## 0. API Reference (3D)

`llms.txt` covers the language only; all 3D signatures live here. `screen.<Type>` records are built with `with`.

**Types**
- `World3D` (`camera`, `sun`, `environment`, `props`, `groups`, `lights`), - `Sun3D` (`direction`, `color`, `intensity`, `shadows`), `Environment3D` (`sky`, `horizon`, `ambient`, `fog`, `bloom`, `exposure`, `tonemap`), `Camera3D` (`position`, `yaw`, `pitch`, `roll`, `fov`)
- `Group3D` (opt `name`, `position`, `rotation`, `scale`, `props`, `groups`), `Prop3D` (opt `name`, `mesh`, `material`, `position`, `rotation`, `scale`)
- `Material3D` (opt `name`, `color` **hex `text`** e.g. `"#ad3e20"` — NOT `screen.Color`, `roughness`, `metalness`, `emissive`, `glow`, `opacity`, `pattern` `"solid"|"grid"|"checker"|"noise"|"edge"`, `blend`, `texture`, `roughness_map`, `metalness_map`, `normal_map`, `emissive_map`, `sided`, `uv_scale`, `alpha_mode` `"auto"|"opaque"|"mask"|"blend"`)
- Construct `screen.Prop3D with ...` and `screen.Group3D with ...` (record literals, **never** `screen:prop` / `screen:group`).
- Ease renderers only, omitted from `.glb`: `Material3D` fields `detail_normal_map`, `detail_roughness_map`, `detail_scale`, `height_map`, `parallax_depth` (see §5)
- `Ring2D` (`points`), `UVMode` (`"meters"|"normalized"`), `SidedMode` (`"single"|"double"`), `PBRSample` (`color`, `height`, `roughness`, `metalness`)

**Camera:** `screen:aim cam`->Point3D, `screen:project cam win p`->Point2D (behind: -10000), `screen:render win world`.

**Meshes** (all return Mesh3D)
- `screen:box w h d`, `sphere r`, `cylinder r h`, `capsule r h`, `torus R r`, `bevel w h d r`, `disc r segs`
- `screen:lathe prof segs`, `extrude out holes d` (UVs in `"meters"`), `extrude_uv out holes d uv_mode`
- `screen:sweep path radii segs` (`radii` length must match `path` length), `sweep_profile prof path scales twists`, `loft rings heights`
- `screen:patch w h sx sy arch cup twist wave`, `surface grid_pt3`, `deform mesh arch cup twist wave`, `displace mesh amp`
- `screen:decal_patch lathe_prof y0 y1 angle span offset` (cutout overlay on a lathe wall; radians, 0 = front)
- `screen:helix_path r h turns steps` returns `sequence of Point3D` (sweep paths)

**Textures & export:** `screen:texture win src`->handle, `screen:normals heights str`->`grid of Color`, `screen:bakePbr win name samples norm_str`->Material3D (single pass over a `grid of PBRSample`), `screen:exportGlb world path`->bytes.

**`pbr` presets** (return a calibrated `screen.Material3D`): `wood`, `plywood`, `leather`, `metal`, `painted_metal`, `brass`, `concrete`, `rust`, `glow_rune` (arguments in §5). Helpers: `rgb r g b`, `rgba r g b a`, `sample col h rough met`. Smart layers: `SurfaceCtx` (`u`, `v`, `curvature`, `ao`, `normal_y`, `height_y`, `seed`), `pbr:layer a b mask`, `corrosion`/`corrosion_mask`, `edge_wear`/`edge_wear_mask`, `moss`/`moss_mask`, `dust`/`dust_mask`.

**CLI:**
- `ease check --glb asset.glb [--json] [--max-tris N] [--max-meshes N] [--max-materials N] [--top N] [--compare hero.glb] [--max-hausdorff-ratio R] [--max-bbox-ratio R] [--max-area-ratio R] [--max-volume-ratio R]` — validates glTF 2.0 chunks, triangle count, bounds, embedded image sizes, `badNormalDots`, and `zeroLengthNormals`. Optional budget flags fail with exit `1` when exceeded; `--top N` prints the largest triangle groups (`wheel_spoke_1..12` → `wheel_spoke_*`); `--compare hero.glb` measures bidirectional BVH point-to-triangle Hausdorff/RMS distance, bbox delta, surface-area delta, and signed-volume delta against a reference GLB without GPU rendering.
- `ease run --glb-max-error <meters> [--glb-max-rel-error <ratio>] [--glb-thin-radius <meters>] [--glb-suffix <s>] file.ease` — exports chordal-error-bounded game-LOD `.glb` files (scaling `torus`, `sphere`, `cylinder`, `capsule`, `lathe`, and `sweep` incl. 3D+radius RDP spine simplification, while keeping low-poly shapes intact and hero `.ease`/`.glb` files untouched). Use `--glb-max-rel-error` (e.g. `0.015` = 1.5%) so small circular features (badges, headset rings, hubs) stay round instead of turning hexagonal, and `--glb-thin-radius` (e.g. `0.004`) so wires/spokes collapse to open 4-sided tubes. Zero limits preserve exact hero defaults.
- `ease preview file.ease|file.glb [-out preview.png] [-size px] [-zoom f] [-cull] [-single] [-yaw deg] [-pitch deg] [-dist m] [-target x,y,z]` — renders a headless 2×2 studio sheet or single targeted close-up directly from `.ease` or `.glb`. Pass `-cull` for glTF backface-culling parity! Tiled materials (`uv_scale`) need periodic noise `math:fbm (u*px) (v*py) oct px py`.

---

## 1. Mandatory Pre-Flight Decomposition (Before First Line of Code)

Never jump straight into coding or default to a generic template. List 4 items first:

1. **Silhouette:** Exact primary shape per zone (teardrop vs. cone vs. cylinder vs. box).
2. **Parts list:** Every visible sub-part + exact mount/contact point (e.g. collar, side arms, beads, lantern + chain, wrap + leaves, pommel).
3. **Materials & UV axis:** Per zone: Hex albedo, `metalness`, `roughness`, **fiber/grain direction** (`u` = circumference, `v` = height/length).
4. **Centerline rule:** For curved/bent objects, define ONE spline function (`to shaft_pos t returns screen.Point3D`). Derive **every** attached ring, wrap, bead, pommel, and bracket from `shaft_pos t` — never hardcode offsets.
5. **Strict Domain Modeling (`domain.ease` first):** Before writing geometry functions, define closed unions for variants/sides/states (e.g. `def Side = "left" | "right"`), constrained numeric domains (`def Unit01 = number >= 0.0 and <= 1.0`, `def Radius = number > 0.0`), and pure `def` dimension/anchor constants (record literals only — no user-function calls inside `def`). Never pass raw unchecked strings or magic offsets through sub-assemblies.

### Physical Construction Laws (Think Like a Mechanical Engineer)
Never roll arbitrary coordinates and hope the preview looks right. Before writing or fixing an assembly, verify **constructibility** with mathematical invariants:
1. **Continuous curves & kink freedom:** Define curved frames/tubes via ONE pure spline function `to curve_pos t returns screen.Point3D` (`t` in `Unit01`). Derive attached mounts, stubs, and weld rings from `curve_pos t`. Assert strictly monotonic slope/smooth curvature (`given t is TInterior`) so no accidental S-bend or kink appears.
2. **Coaxial stems & perpendicular weld rings:** Steering stems exit the headset coaxially before bending smoothly forward (small `dz/dy` at `t = 0`). Every `torus` weld ring wraps **perpendicular** to the tube it joins (check the axis of its thin bounding dimension against the tube tangent).
3. **Non-penetration & stacked-hardware clearance:** Stacked fasteners (washer, nut, bolt head) sit at `|x| - half_w >= host_outer_face` — never buried inside a disc or bracket. Seats, fenders, and racks clear underlying curved tubes across their full overlap range (`top_of_tube < bottom_of_seat`).
4. **Visible material contrast:** On dark rubbers/paints, verify **both** height-map delta and final RGB albedo contrast in tests, then confirm with one `-cull -single` close-up render.

---

## 2. Bottom-Up Modular Workflow (Part → Sub-Assembly → Scene)

Do **not** build complex assets as one monolith. Small details vanish at 12 px in a full-scene preview; isolated part previews render them at full `768×768`.

### 3-Tier Directory Layout (`my_asset/`)
- **Tier 1 — Atom Parts (`parts/*.ease`) & Reusable Materials (`materials/*.ease`, optional):** Reusable single objects (`nail.ease`, `screw.ease`, `tin_can.ease`, `horseshoe.ease`, `board.ease`, `lantern.ease`) and — when the prompt calls for specific weathering, treads, grain, or decals — pure procedural material modules (`corrosion.ease`, `rubber_tread.ease`, `enamel_metal.ease`, `badge_decal.ease`).
  - Export **pure** functions (`to build_lantern silver_mat glow_mat returns screen.Group3D`, or `to bake_tread win name sz returns screen.Material3D`).
  - **No top-level `main` call** inside importable part/material files (prevents side-effect exports/renders on `import`).
  - Include a `test` block asserting dimensions, bounds, and contact points (for parts) or non-constant PBR variation (for materials).
- **Tier 2 — Sub-Assemblies (`sub/*.ease`):** Import verified atoms (`import "../parts/horseshoe.ease" as hs`), verify flush joints/contacts with `test` + `ease preview`.
- **Tier 3 — Hero Scene (`main.ease`):** Pure composition of Tier 1/2 groups + `build_asset_world win tex_sz` + top-level `main` exporting `.glb` and calling `screen:render`.

### Tier-1 Part API Rule: Always Expose Variation Parameters
Reusable organic or repeated parts (leaves, planks, rivets, stones, twigs) must **never** return identical clones. Expose deterministic variation parameters:
- **Geometry:** `scale_f`, `seed`, feature count (e.g. `to build_leaf_mesh scale_f seed hole_pairs returns screen.Mesh3D`).
- **Material:** `seed`, wear/yellowing factor, UV offset (`to build_leaf_mat win name sz seed yellowing uv_ox uv_oy returns screen.Material3D`).
- Main scenes should build **2–3 material variants** (young/mid/aged or clean/worn) so repeated parts never look copy-pasted.

### Test-First (TDD) & Property-Based (`given`) Tests (Before Implementation)
Do **not** defer tests until after geometry is written — lock invariants first so silent sign, grounding, and color bugs cannot slip past the compiler:
1. Write `test` blocks with leading **`given`** parameters referencing named `def` unions or ranges (e.g. `def Side = "left" | "right"`, then `given side is Side`; never inline `"left" | "right"` in `given`; or `given seed is number >= 1.0 and <= 10.0`) **before** implementing each part function.
2. Assert **mirroring/sign invariants** (left `x < 0` vs. right `x > 0`, outward vs. inward hardware offsets), **grounding (`y = 0`)**, **contact distance (`<= 2 mm`)**, **non-grayscale albedo** for painted materials, **procedural texture invariants** (e.g. corrosion/wear masks higher at seam/weld ends than mid-span, periodic tread/grain contrast between crown and sidewall, `alpha = 0` outside cutouts and `255` on anchors, distinct output across `seed`s), **curved spline endpoint/symmetry invariants**, and **deterministic variation across `seed`s**.
3. Run `ease test` red → implement the minimal module → confirm green before moving to the next tier.

### Verification Loop Per Tier (Deterministic Math First — No Vision-Token Waste)
Do **not** rely on image preview diffing to catch geometry or triangulation bugs; it is expensive and misses missing back/top triangles. Verify with **deterministic checks** first:
1. Run `ease test parts/<part>.ease` asserting: bounding box/grounding (`y = 0`), hole/feature counts, distinct coordinates across different `seed`s, contact distance `<= 2 mm`.
2. Run `ease test main.ease` asserting valid glTF 2.0 export (`glTF` magic, expected material names, `metallicRoughnessTexture`, `normalTexture`).
3. Run `ease check --glb asset.glb --top 12` (add `--max-tris`, `--max-meshes`, `--max-materials` for game targets) asserting `badNormalDots=0`, `zeroNormals=0`, expected bounds, budget compliance, and image sizes — catches inverted/inside-out meshes and runaway tessellation before rendering.
4. For decals, tire treads, seams, and final QA, render the **exported `.glb`** directly with backface culling enabled: `ease preview asset.glb -cull -out preview.png` (and targeted close-ups via `-single -yaw <deg> -pitch <deg> -dist <m> -target <x,y,z>`). Note: live Ease OpenGL windows disable culling by default, so `.ease` previews alone can hide inverted faces.

---

## 3. Mesh3D Constructor Matrix (Never Default to Raw Boxes)

| Target Shape | Constructor | Rule / Pitfall |
|---|---|---|
| Block, plank, post, plate | `screen:bevel w h d r` | `r = 0.003..0.008` (metal/wood), `0.012` (plastic). Never unchamfered `box`. |
| Turned part (collar, pommel, lantern, pipe, bolt) | `screen:lathe profile segs` | `Point2D`: `x >= 0` radius, `y` height. |
| Flat profile, leaf, bracket, arch, curved sheet | `screen:extrude` / `screen:extrude_uv` | Use `"normalized"` UV mode on small parts (`< 0.6 m`). |
| Doubly-curved organic sheet (leaf, petal, banner, cloth, sail) | `screen:patch w h segs_x segs_y arch cup twist wave` | `[0..1]` UVs; pair with RGBA alpha-cutout (`a = 0` → `alphaMode = "MASK"`, `doubleSided = true`). |
| Arbitrary freeform 3D surface (draped cloth, laundry, drooping leaves, terrain) | `screen:surface grid_of_point3d` | Build any `grid cols rows of screen.Point3D` via `swarm over` using gravity droop, folds, `math:fbm`, or waves. |
| Bent/twisted version of any mesh (`extrude`, `bevel`, `box`) | `screen:deform mesh arch cup twist wave` | Non-destructive 3D bend/cup/twist/wave across local `(x, y)` bounds. |
| Organic rocky/dented/crumpled displacement on any mesh | `screen:displace mesh amount` | Deterministic 3D normal-space noise displacement (rocks, dents, pillows, cloth). |
| Bent thin shell (blade, guard, fender) | `screen:bezier` + `screen:offset_curve` | Sample mounts with `screen:bezier_at` (`sample.position`, `sample.normal`). |
| Bent shaft, forged arm, twig, cable, hose | `screen:sweep path radii segs` | Continuous smooth normals, zero segment seams. |
| Bulbous / fluted organic body (straw, pumpkin, vessel) | `screen:loft rings heights` | Pass star-fluted `Ring2D`s (see §5). |
| Thin round badge, dial, lid, circular decal | `screen:disc r segs` | Facing `+Z`, planar `[0..1]×[0..1]` UVs, real circular silhouette (no square alpha-mask corners). |
| Torus ring, tire, O-ring, gasket | `screen:torus R r` | Always keep `scale = (1, 1, 1)` for OpenGL/glTF parity (vertex shader offsets `scale.y` along tube normal). |
| Tight cloth/wire wrap around a handle | Stacked `screen:torus` coils | **Do not** use `sweep_profile` with flat rectangles on tight helices — parallel transport twists the ribbon. |
| Ribbon, horn, curved chamfered rail | `screen:sweep_profile prof path scales twists` | Best on gentle curves; set `sided = "double"` on thin ribbons. |

---

## 4. Top-11 Ease Syntax & Type Guardrails (Zero-Retry Rules)

1. **No built-in param names:** Never name parameters `count`, `size`, `type`, `kind` (use `total`, `sz`, `mode`, `shape`).
2. **Assign every non-void call:** `n = screen:exportGlb world "out.glb"` (bare call is a compile error).
3. **`grid` syntax:** Fixed literals use `grid X Y of T with <val> end`; dynamic procedural textures use `swarm over (grid sz sz of T) -> helper ((it.x - 1) / sz) ((it.y - 1) / sz) ...` (1-based `it.x`/`it.y`). Never populate a grid with a multi-line `loop over` containing `->`.
4. **Global math built-ins & imports:** Use `abs`, `min`, `max`, `floor`, `round` — **`math:abs` does not exist**. Import only what the file actually calls (`import math`, `import screen`, `import pbr` when using `pbr:*`; add `system`/`testing`/`text` only if used in a `test` block).
5. **Typed `PBRSample` return:** Inside `to fn ... returns screen.PBRSample`, return `screen.PBRSample with color = (pbr:rgb r g b), height = ..., roughness = ..., metalness = ...` directly (`PBRSample.color` is `screen.Color`, while `Material3D.color` is hex `text`).
6. **Sequence mixing, `with` & `if` syntax:** Use `append seq item` for single props. Never put a newline directly after `with` (keep fields comma-separated on the same line, wrap only after `,`, no closing `end`). Never write inline `x = if c then a else b end` — assign a default first, then override inside `if c ... end`. Keep `def` constants 100% pure (literals/records only — no user-function calls).
7. **Preview entry point:** `ease preview file.ease` requires a top-level `main` call inside the target `.ease` file that calls `screen:render` or `screen:exportGlb`. Previewing `.glb` skips baking completely and runs in milliseconds.
8. **WASM parity:** Build small `Ring2D` lists with `append` rather than multi-element inline record literals inside stdlib-style helpers.
9. **Qualified `returns screen.<Rec>`:** Returning `-> screen:extrude_uv ...` or `-> base with ...` (where `base` came from `screen:bakePbr`) directly can fail typecheck; construct `-> screen.Mesh3D with ...` / `-> screen.Material3D with ...` explicitly.
10. **No `expect` inside `if`/`loop` and no `else if`:** Keep `expect` at top level of `test` blocks (use guard clauses or boolean accumulators), and write separate `if ... end` blocks instead of `else if`.
11. **`ease.exe` vs `go run ./cmd/ease`:** Rebuilt `ease.exe` embeds stdlib & host stub (`-tags embedwasmhost`); after changing `internal/desktop/` or `internal/ease/`, use `go run ./cmd/ease` or rebuild `ease.exe` so stale binaries do not run old engine code.

---

## 5. PBR Materials (`import pbr`), Native `math:fbm` & UV Direction

### Built-In Presets (Single-Pass Baked, Prefer First)
- `pbr:wood win name sz r g b wear` — matte solid timber (`roughness 0.86..0.98`, cracks)
- `pbr:plywood win name sz r g b wear` — fine uniform veneer (`roughness 0.82..0.98`)
- `pbr:leather win name sz r g b wear` — pebbled worn leather (`roughness 0.48..0.86`)
- `pbr:metal win name sz r g b rust` — weathered steel/zinc + two-tone rust
- `pbr:painted_metal win name sz r g b chip` — chipped paint over oxidized metal
- `pbr:brass win name sz tarnish` — satin antique brass + patina
- `pbr:concrete win name sz tone wear` — mineral aggregate + damp pits
- `pbr:rust win name sz intensity` — heavy corroded iron/wire
- `pbr:glow_rune win name sz br bg bb gr gg gb int` — dark base + glowing `emissive_map` veins

### Composable Form-Aware Smart Materials (`pbr.SurfaceCtx` + `pbr:layer`)
Stack reusable weathering layers instead of rewriting noise per asset:
```ease
ctx = pbr.SurfaceCtx with u = u, v = v, curvature = curv, ao = ao, normal_y = ny, height_y = hy, seed = 1.0
s0 = pbr:layer base_s (pbr:corrosion ctx) (pbr:corrosion_mask ctx 0.65)
s1 = pbr:layer s0 (pbr:edge_wear ctx 188 192 198) (pbr:edge_wear_mask ctx 0.55)
s2 = pbr:layer s1 (pbr:moss ctx) (pbr:moss_mask ctx 0.45)
s3 = pbr:layer s2 (pbr:dust ctx) (pbr:dust_mask ctx 0.30)
```
Bake the stacked `grid sz sz of screen.PBRSample` once via `screen:bakePbr`. Keep reusable surface patterns (e.g. rust/corrosion masks, tire treads along `torus` `v = 0 / 1`, decals) in optional `materials/*.ease` modules so multiple parts/assets can import and share them **when the prompt asks for those surface details** — do not force weathering onto clean assets.

### Custom Material Rules
- Use **native `math:fbm x y octaves px py`** (`px, py >= 1` for seamless tiling) + `math:fract`, `math:saturate`, `math:smoothstep`. Bake all 4 maps in one pass via `screen:bakePbr win name samples normal_strength`.
- **3-Frequency Heightmap Rule:** Every normal map combines Macro (form/ribs/planks) + Meso (chips/dents/creases) + Micro (`math:fbm (u * 28.0) (v * 28.0) 3 28 28` across **100%** of the surface).
- **UV Axis Match:** On `loft`/`sweep`/`lathe`, `u` wraps around circumference and `v` runs along length/height. **Never put horizontal `pbr:wood` grain on vertical straw/bristles.**
- **Alpha-Cutout Anchor Rule:** On any alpha-cutout `screen:patch` (leaf, feather, banner, sign), the visible attachment point is where `alpha = 255` begins — **not** `v = 0`. Export that offset (`def LeafAttachV = 0.16`), seat stems/mounts there (+ small overlap), and assert `alpha == 255` at the anchor in `test`.
- **Lean Patch Topology:** Keep `screen:patch` grids sparse (`10×12` for leaves/petals/cloth) — curves come from vertex bending, organic silhouette edges come from the RGBA alpha mask.
- **Layered Organic Composition:** Never place repeated foliage/parts in a uniform spoke wheel. Mix inner small/mid fill elements with tall upright heroes and long drooping outer elements.
- **Thin & Glowing Surfaces:**
  - `emissive_map = tex` (with `glow > 0`) for glowing runes, screens, veins.
  - `sided = "double"` for thin leaves, ribbons, cards (`doubleSided: true` in `.glb`).
  - Auto alpha-cutout: RGBA `grid of screen.Color` with `a = 0` gaps + `opacity = 1.0` → automatic `alphaMode = "MASK"`, `doubleSided = true`.
- **PBR Calibration:** Painted steel (`albedo 40..175`, `rough 0.38`, `metal 0.08` → rust `0.92`/`0.02`); bare metal (`145..215`, `rough 0.16..0.28`, `metal 0.88..0.95`); weathered wood (`70..165`, `rough 0.55..0.88`, `metal 0.0`); dirty glass (`opacity 0.38..0.48`, `rough 0.12..0.78`).

### Sharp Detail at 256 px: UV Tiling + Decals
A 256 px texture stretched once around a 1.8 m drum is ~7 mm per texel. Do not upscale; split the look:
- **Tile what repeats** (paint, steel, wood, general rust): `mat with uv_scale = (screen.Point2D with x = 3.0, y = 2.0)`. Previews sample with REPEAT and `.glb` gets `KHR_texture_transform`. There is no `uv_offset`.
- **Seamless noise:** the multiplier and the period must be the same integer: `math:fbm (u * px + seed) (v * py + seed) 4 px py`. Divide frequencies by the tile count to keep feature size.
- **Never tile height-dependent masks** (rim wear, dirt at the bottom, one-off logos); they would repeat. Put them on decals.
- **Decals:** `screen:decal_patch profile y0 y1 angle span offset` hugs a `lathe` profile with `[0..1]` UVs (`angle` in radians, 0 = front; `span = math.tau` wraps round; `offset` 0.0015..0.0025, stack with different offsets). Bake albedo only with an alpha cutout (`screen:texture` + scalar `roughness`/`metalness`).
- **No dark fringes:** keep the decal colour in transparent texels and vary only `a` (0 or 255).
- A `screen:surface` mesh with a cutout texture gets no baked vertex AO in `.glb`.
- Reusing one baked material with another `uv_scale` (wall and lid) shares the images and costs no extra bytes.
- Hide repetition with a few blotch decals at irregular spots. Check close up: `ease preview asset.ease -out close.png -zoom 2.5`.

### Soft Decals, Detail Maps, Parallax
- **Soft overlays** (dust, soot, run-off): `mat with alpha_mode = "blend"` and vary the texture `a` smoothly. Blend props write no depth, cast no shadow and draw in scene order, so list the upper decal last. Exports as `BLEND`.
- **Detail maps:** `detail_normal_map` + `detail_roughness_map` (grayscale, 128 = unchanged) tile `detail_scale` times over the mesh UVs, independent of `uv_scale`. Strength near 1 suits paint; pitted rust takes about 7. The alpha of `normal_map` weights the detail per texel, so rust gets it fully while sound paint stays smooth.
- **Parallax:** `height_map` (white = surface) with `parallax_depth` in metres. Subtle at 1-2 mm: it shows close up and at grazing angles, never on the silhouette.
- **Not in `.glb`:** glTF has no detail or height maps. For a file-only deliverable, bake pores into albedo/normal or model real depth.
- **Avoid comic outlines:** do not darken chip edges in albedo and keep normal strength about 2; the step in the normal map already reads as an edge.

### Primitive UV Cheat Sheet (Verify Before Writing Texture Math)
| Primitive | `u` axis | `v` axis | Critical Rule |
|---|---|---|---|
| `torus R r` | Around major circle | Around tube cross-section | **`v = 0` / `1` = outer tread crown** (`dist = min v (1.0 - v)`), `v = 0.25 / 0.75` = smooth sidewalls, `v = 0.5` = inner bead against rim. |
| `cylinder r h` | Side: circumference; Cap: planar X | Side: height; Cap: planar Z | Both OpenGL and glTF use **planar `[0..1]×[0..1]`** UVs on caps (`cx*0.5+0.5, cz*0.5+0.5`). |
| `disc r segs` | Planar X `[0..1]` | Planar Y `[0..1]` | Thin circular `+Z` badge/decal; flip `mv = 1.0 - v` if texture row `y = 1` is top of image. |
| `box` / `bevel` | Face horizontal `[0..1]` | Face vertical `[0..1]` | On `+Z` front face, `v = 0` is bottom; flip `mv = 1.0 - v` for upright text/emblems. |
| `loft` / `sweep` / `lathe` | Around circumference | Along length/height | Keep noise frequencies **isotropic** (e.g. lower `u`, higher `v` on long tubes) to avoid stretched rust; `BuildLoftMeshData` auto-orients rings CCW from `+Y` (`signed_area_xz < 0`). |

### Copy-Ready: Fluted Organic Ring + Longitudinal Straw (`loft`)
```ease
to fluted_ring radius flute_amp flutes segs phase returns screen.Ring2D
    pts = sequence of screen.Point2D
    loop over range 0 (segs - 1)
        a = (it / segs) * math.tau
        r = radius + flute_amp * (math:sin (a * flutes + phase))
        # (sin a, cos a) yields CCW rings viewed from +Y (signed_area_xz < 0); BuildLoftMeshData also auto-orients.
        pts = append pts (screen.Point2D with x = (math:sin a) * r, y = (math:cos a) * r)
    end
    -> screen.Ring2D with points = pts
end

# Longitudinal fibers: high U frequency (circumference), low V frequency (length).
to straw_sample u v returns screen.PBRSample
    ridge = 0.5 + 0.5 * (math:sin (u * math.tau * 22.0 + (math:fbm (u * 8.0) (v * 3.0) 2 8 3) * 2.2))
    fib = math:fbm (u * 64.0 + 1.3) (v * 6.0 + 2.7) 4 64 6
    ao = 0.76 + (math:smoothstep 0.0 0.22 v) * 0.24
    s = (0.48 + ridge * 0.34 + fib * 0.18) * ao
    -> screen.PBRSample with color = (pbr:rgb (math:lerp 148 246 s) (math:lerp 86 184 s) (math:lerp 26 74 s)), height = (ridge * 0.6 + fib * 0.4), roughness = (math:lerp 0.62 0.88 (1.0 - fib)), metalness = 0.0
end
```

### Copy-Ready: Sharp Paint Chipping & Vertical Streaks
```ease
to chip_mask u v px py thresh returns number
    -> math:clamp (((math:fbm (u * px) (v * py) 4 px py) - thresh) * 14.0) 0.0 1.0
end

to streak_mask u v sx sy returns number
    -> math:clamp (((math:fbm (u * sx + 1.9) (v * sy + 4.3) 4 sx sy) - 0.48) * 3.5) 0.0 1.0
end
```
Darken albedo by `0.55` where `0.1 < cm and cm < 0.9` and set `height = (1.0 - cm) * 0.65 + micro * 0.35`.

---

## 6. Clean `.glb` Export vs. Studio Preview & Tests

- Keep `build_asset_world win tex_sz` pure (no floor, no lights, no root spin).
- **IBL tip:** In studio previews, use bright `Environment3D.sky` (`#475569`–`#94a3b8`) so high-`metalness` surfaces reflect sky/horizon instead of turning black.
- **Visual sheet (optional, for human review):** `ease preview my_asset.ease -out preview.png` (2×2 Front/Right/Back/Iso sheet, headless).
- **Math `test` block (mandatory, fast, zero-GPU):** Remember `import system`, `import testing`, and `import text` at top of file. Assert grounding (`y = 0`), part dimensions, variation across `seed`s, flush contact (`<= 2 mm`), and valid glTF 2.0 export:

```ease
test "valid glTF 2.0 export with PBR maps"
    testing:memfs
    win = screen.Screen with width = 320, height = 240, title = "t", fps = 60
    w = build_asset_world win 32
    n = screen:exportGlb w "asset.glb"
    expect n > 1000
    raw = system:load "asset.glb" as bytes
    expect (get raw 1) is 103
    expect (get raw 2) is 108
    expect (get raw 3) is 84
    expect (get raw 4) is 70
    txt = text:recover raw "utf-8" "?"
    expect contains txt "metallicRoughnessTexture"
    expect contains txt "normalTexture"
end
```

---

## 7. Game-LOD & Export-Budgets (Measure Before Optimizing)

Before simplifying silhouettes or replacing spokes with alpha cards, **measure the exported `.glb`** — primitive tessellation in `internal/ease/gltf_export.go` is usually far more expensive than visible detail (e.g. tire treads are already textures at 0 extra triangles).

### Current Default Triangle Costs (`internal/ease/gltf_export.go`)
| Constructor | Default Tessellation | Triangles per Prop | Game-Budget Watch-Out |
|---|---|---:|---|
| `screen:torus R r` | `48 × 20` | **`1.920`** | Biggest hidden cost: even tiny weld rings or grip flanges emit `1.920` tris each. |
| `screen:sphere r` | `32 × 22` | **`1.408`** | Avoid for small end caps, bolts, or rivets. |
| `screen:capsule r h` | `20 × 15` | `~600` | Overkill for tiny pins. |
| `screen:cylinder r h` | `20` sides + caps | `80` | Adds up quickly on `24–50` spokes (`1.920–4.000` tris). |
| `screen:lathe` / `sweep` | caller `segs` | varies | Reduce `segs` and path point count for `game` builds. |

### Fast, Low-Cost Verification Workflow
1. **Use two bake resolutions:** Pass `tex_sz = 32` or `64` inside `test` blocks and geometry iterations (`< 2 s`), reserving `256` / `512` for final `.glb` exports.
2. **Keep `hero` and `game` separate via export-time LOD:** Model once at full precision and export game variants with `ease run --headless --glb-max-error 0.002 --glb-suffix _game my_asset.ease` so hero `.glb` files remain untouched.
3. **Gate budget & geometric fidelity deterministically (milliseconds, zero vision tokens):** Run `ease check --glb asset_game.glb --max-tris 5000 --compare asset.glb --max-hausdorff-ratio 0.005 --max-bbox-ratio 0.005 --top 12` (add `--json` or call `desktop.InspectGLB` / `desktop.CompareGLB` in Go tests) to verify triangle budgets, `bad_normal_dots`, `zero_length_normals`, Hausdorff/RMS surface error, bounds, area, and signed volume.
4. **Do one final rendered check for perceptual parity:** Pure geometric metrics catch silhouette, shift, shrink, collapse, and winding bugs cheaply, but cannot *guarantee* perceptual/shading equivalence — always inspect one `ease preview asset_game.glb -cull` render against the hero reference before shipping.
5. **Still planned (not yet implemented):** A generic `ease pack-glb --merge --atlas` packer (single mesh + texture atlas) and `ease preview --compare`; do not invoke those flags before they land.
```
