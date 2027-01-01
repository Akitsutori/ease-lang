---
name: ease-3d-assets
description: Domain playbook for building photorealistic, modular, game-ready 3D assets and `.glb` exports in Ease using `screen`, `math`, `system`, and `testing`. Assumes `llms.txt` is already loaded.
---

# Ease 3D Game Asset & `.glb` Playbook

Use this playbook alongside `llms.txt` when generating standalone 3D props, furniture, vehicles, or architectural assets in Ease. Focus on **real-world silhouettes**, **crisp multi-octave PBR weathering**, **derived flush joints**, and **clean `.glb` exports** — never blocky single-color primitives.

> **Coordinate system:** Right-handed (`+X` right, `+Y` up, `+Z` toward viewer, `1.0` unit = `1.0` meter), 1:1 with glTF 2.0 and Blender. Rest the asset's lowest contact surface cleanly at `y = 0`.

---

## 1. Macro → Meso → Micro Asset Discipline (Anti-Roblox Rules)

Never build an asset out of 5–10 unchamfered `screen:box` blocks. Decompose every asset into three detail tiers inside named `screen.Group3D` sub-assemblies:

1. **Macro (Silhouette & Proportions):** Define all real-world dimensions in meters as top-level `def` constants (`TotalW = 3.12`, `PostH = 2.00`, `SeatH = 0.45`). Derive every joint position mathematically from those constants so parts meet flush (`y = leg_h / 2`, `z = -depth / 2`) — never guess coordinates.
2. **Meso (Profiled & Chamfered Parts):**
   - Use `screen:bevel w h d r` (e.g. `r = 0.003..0.008` for steel/wood, `r = 0.012` for molded plastic) instead of `screen:box` so edges catch specular highlights.
   - Use `screen:extrude outline holes depth` (meter-scale UVs) or `screen:extrude_uv outline holes depth "normalized"` (`0..1` UVs) for non-rectangular silhouettes: tapered/trapezoidal backrests, arched roofs, curved ribs, gusset plates, window mullions, and brackets.
   - Use `screen:offset_curve pts thickness` to turn an open `screen:bezier` polyline into a closed thin shell outline (e.g. bent plywood blades, sheet-metal lips), and `screen:bezier_at p0 p1 p2 p3 t` to place rivets, bolts, and brackets flush on curved surfaces using `sample.position` and `sample.normal`.
   - Use `screen:lathe profile segs` for turned legs, pipes, nozzles, flanges, bolts, and finials.
   - Use `screen:sweep path radii segs` for seamless crooked wooden handles, curved twigs/branches, cables, pipes, and lamp arms (`path`: `sequence of screen.Point3D`, `radii`: `sequence of number`) — smooth normals and continuous `v = 0..1` UVs with zero segment seams.
   - Use `screen:sweep_profile profile path scales twists` to sweep any closed 2D cross-section (`profile`) along a 3D spine with per-step scaling and twist (ideal for wrapped leather straps using `screen:helix_path`, chamfered ribbons, or stylized horns).
   - Use `screen:loft rings heights` to interpolate a smooth closed 3D skin across horizontal `Ring2D` cross-sections at given Y heights (ideal for lanterns, organic vessels, tapered bristle flares, and armor plates).
   - **Glowing & Double-Sided Materials:** Set `Material3D.emissive_map = tex` (with `glow > 0`) for procedural emissive runes, screens, or veins; set `Material3D.sided = "double"` on thin ribbons, straps, or cutout cards so glTF emits `doubleSided: true`.
   - **Auto Alpha-Cutout (Hair, Bristles, Foliage, Fences):** Build an RGBA `grid of screen.Color` with `a = 0` in transparent gaps and `a = 255` on solid strands while keeping `Material3D.opacity = 1.0`. Both live shaders and `screen:exportGlb` automatically emit `alphaMode = "MASK"` (`alphaCutoff = 0.5`) and `doubleSided = true`.
3. **Micro (Hardware & Storytelling):** Add mounting brackets, base plates, corner gussets, bolt heads, trim caps, and subtle intentional wear (e.g. a missing backrest with its empty bracket visible, or a 3–5° tilt on a loose part). Aim for **35–120 named `Prop3D`s** grouped semantically (`frame`, `roof`, `hardware`, `seats`).

---

## 2. Calibrated PBR Materials (`import pbr`), Single-Pass Baking (`screen:bakePbr`), & `math:fbm`

Prefer **`import pbr`** for standard weathered materials instead of hand-coding 40 lines of noise per material:
* `pbr:wood win name sz r g b wear` (matte solid timber, roughness `0.86..0.98`, cracks)
* `pbr:plywood win name sz r g b wear` (fine uniform birch veneer, subtle scratches & grime, roughness `0.82..0.98`)
* `pbr:metal win name sz r g b rust_amount` (neutral weathered zinc/steel + two-tone rust)
* `pbr:painted_metal win name sz r g b chip_amount` (chipped paint revealing oxidized metal)
* `pbr:concrete win name sz tone wear` (aggregate & damp wear pits)
* `pbr:rust win name sz intensity` (heavy corroded iron/wire)
* `pbr:leather win name sz r g b wear` (pebbled worn leather, roughness `0.48..0.86`)
* `pbr:brass win name sz tarnish` (satin antique brass with patina tarnish)
* `pbr:glow_rune win name sz base_r base_g base_b gr gg gb intensity` (dark base with glowing procedural `emissive_map` veins)

For custom materials, use native **`math:fbm x y octaves px py`** (fast in Go & WASM; `px, py >= 1` for seamless tiling) plus **`math:fract`**, **`math:saturate`**, **`math:smoothstep`** (note: `abs`, `min`, `max`, `floor`, `round` are global built-ins, not `math:abs`), and bake all 4 maps in **one pass** via `screen:bakePbr win name samples normal_strength` using `grid sz sz of screen.PBRSample`.

> **Extrude UV Modes:** `screen:extrude` emits **1:1 meter-scale UVs** (`"meters"`, `u` = contour arc length, `v` = depth) with automatic world-position jitter to prevent copy-paste seams. When mapping a full `[0..1]` procedural texture across a small curved part (e.g. a `0.50 m` shovel blade), use `screen:extrude_uv outline holes depth "normalized"` so the entire texture spans `[0..1]` without stretching. Adjust tile density via `Material3D.uv_scale`.

### 3-Frequency Heightmap Rule ("No-Sterile-Surface")

Never leave any material with a flat/smooth normal map. Every material's `heights` grid should combine three frequency tiers (`screen:normals heights strength` with `strength = 3.5..8.0`):
1. **Macro:** Structural form (corrugation waves, wood planks/grain, panel seams).
2. **Meso:** Wear & relief (chipped paint height step, dents, grime crusts).
3. **Micro:** High-frequency surface grain (`fbm (u * 28.0) (v * 28.0) 28 28` blended across **100%** of the surface — including painted steel, molded plastic, and weathered glass — so no square centimeter looks sterile under PBR/Matcap lighting).

### Copy-Ready Weathering Helpers (Sharp Paint Chipping + Vertical Rain Streaks)

```ease
to fbm x y px py returns number
    n1 = math:pnoise x y px py
    n2 = math:pnoise (x * 2.0 + 3.1) (y * 2.0 + 1.7) (px * 2) (py * 2)
    n3 = math:pnoise (x * 4.0 + 7.3) (y * 4.0 + 5.9) (px * 4) (py * 4)
    n4 = math:pnoise (x * 8.0 + 11.7) (y * 8.0 + 9.3) (px * 8) (py * 8)
    -> n1 * 0.50 + n2 * 0.28 + n3 * 0.14 + n4 * 0.08
end

# Sharp paint-chipping mask: narrow ramp (0..1) + dark rim + height step for screen:normals.
to chip_mask u v px py thresh returns number
    n = fbm (u * px) (v * py) px py
    -> math:clamp ((n - thresh) * 14.0) 0.0 1.0
end

# Anisotropic vertical rain/grime streaks (high X frequency, low Y frequency).
to streak_mask u v sx sy returns number
    n = fbm (u * sx + 1.9) (v * sy + 4.3) sx sy
    -> math:clamp ((n - 0.48) * 3.5) 0.0 1.0
end
```

* **Paint-chip height & rim:** Where `chip_mask` transitions (`0.1 < cm and cm < 0.9`), darken albedo by `0.55` to form a crisp peeled-paint rim, and set `height = (1.0 - cm) * 0.65 + fine_grain * 0.35` so `screen:normals heights 4.0` catches crisp specular edges around every flake.
* **PBR Calibration Table (sRGB `0..255` albedo, `0..1` roughness/metalness):**
  * **Painted Steel (intact → chipped rust):** Albedo `40..175` (never `255`), Paint `roughness = 0.38, metalness = 0.08` → Rust `roughness = 0.92, metalness = 0.02`.
  * **Galvanized / Bare Metal (zinc, chrome, brass):** Albedo `145..215`, clean `roughness = 0.16..0.28, metalness = 0.88..0.95` paired with dirt/oxidation patches (`roughness = 0.85, metalness = 0.05`) for high-contrast specular highlights.
  * **Weathered Wood:** Albedo `70..165`, `roughness = 0.55..0.82, metalness = 0.0`.
  * **Dirty Glass:** `opacity = 0.38..0.48`, `roughness = 0.12` (clean) to `0.78` (streaks), `metalness = 0.0`.
* **Channel Rules:** Always pass `grid of screen.Color` (`r = v, g = v, b = v`) to `screen:texture` for `roughness_map` and `metalness_map`, and `screen:normals heights strength` for `normal_map`.

### Sawtooth Wood Grain & Cracks (Matte Natural Wood)

Avoid blurry `sin` stripes for wood. Use domain-warped **sawtooth annual rings** (`phase - floor phase`) plus sharp dark longitudinal cracks that cut into both albedo and heightmap (`roughness = 0.72..0.96`, `metalness = 0.0`):

```ease
to wood_fiber u v returns number
    warp = fbm (u * 3.0 + 1.1) (v * 3.0 + 2.7) 3 3
    phase = u * 5.0 + warp * 2.8 + v * 1.2
    ring = phase - (floor phase)
    latewood = math:clamp ((ring - 0.72) * 3.6) 0.0 1.0
    fibers = fbm (u * 28.0 + warp * 1.5) (v * 3.0) 28 3
    -> math:clamp ((1.0 - latewood) * 0.65 + fibers * 0.35) 0.0 1.0
end
```

---

## 3. Corrugated, Tapered & Structural Geometry Patterns

Prefer `screen:extrude` and `screen:lathe` over flat boxes whenever a part has profile or curvature:

```ease
# Tapered trapezoidal backrest extruded to thickness 0.036 m
to make_tapered_backrest mat returns screen.Prop3D
    outline = sequence (p2 -0.17 -0.22), (p2 0.17 -0.22), (p2 0.14 0.22), (p2 -0.14 0.22)
    mesh = screen:extrude outline (sequence of screen.Ring2D) 0.036
    -> screen.Prop3D with name = "backrest", mesh = mesh, material = mat
end

# Corrugated arch roof profile (sinusoidal ribs baked into the 2D extrude outline!)
to make_corrugated_arch radius thick amp waves segs depth mat returns screen.Prop3D
    pts = sequence of screen.Point2D
    loop over range 0 segs
        t = it / segs
        ang = t * math.pi
        r = radius + amp * (math:sin (t * math.tau * waves))
        pts = append pts (p2 (math:cos ang * r) (math:sin ang * r))
    end
    loop over range 0 segs
        t = (segs - it) / segs
        ang = t * math.pi
        r = (radius - thick) + amp * (math:sin (t * math.tau * waves))
        pts = append pts (p2 (math:cos ang * r) (math:sin ang * r))
    end
    mesh = screen:extrude pts (sequence of screen.Ring2D) depth
    -> screen.Prop3D with name = "corrugated_roof", mesh = mesh, rotation = (pt 0 (math.pi * 0.5) 0), material = mat
end
```

---

## 4. Multi-File Modular Asset Layout

For complex hero assets, split code across clean modules in a folder (`my_asset/`):
* `materials.ease`: `fbm`, masks, and `build_materials win tex_sz` returning a `Materials` record.
* `parts.ease`: reusable sub-assembly builders (`build_frame`, `build_roof`, `build_bench`) returning `screen.Group3D`.
* `main.ease`: imports `./materials.ease as mats` and `./parts.ease as parts`, defines `build_asset_world`, exports `.glb`, runs optional studio preview, and holds the `test` suite.

---

## 5. Clean `.glb` Export vs. Studio Preview

Keep `build_asset_world win tex_sz` pure (no ground plane, no lights, no root spin) so `screen:exportGlb` writes a clean engine-ready asset:

```ease
to preview_world asset_world returns screen.World3D
    sun = screen.Sun3D with direction = (pt -0.45 -0.85 -0.35), color = "#fff7ed", intensity = 1.5, shadows = "soft"
    env = screen.Environment3D with sky = "#475569", horizon = "#1e293b", ambient = 0.42, fog = 0.01, bloom = 0.15, exposure = 1.05, tonemap = "aces"
    cam = screen.Camera3D with position = (pt 2.4 1.6 3.0), yaw = 0.62, pitch = -0.22, fov = 48
    floor = screen.Prop3D with name = "studio_floor", mesh = (screen:box 10 0.04 10), position = (pt 0 -0.02 0), material = (screen.Material3D with color = "#334155", roughness = 0.85)
    -> asset_world with camera = cam, sun = sun, environment = env, props = (sequence floor)
end
```

> **IBL Tip:** Metallic surfaces (`metalness > 0.7`) reflect `Environment3D.sky` and `horizon` analytically. Use a bright `sky` (`#475569`–`#94a3b8`) in studio previews so chrome, zinc, and brass shine instead of looking dark.

---

## 6. Mandatory Headless Verification: Mathematical `test`s + `ease preview`

Split verification cleanly between **deterministic math** (in `test` blocks) and **visual look-dev** (via `ease preview`):

1. **Mathematical Geometry & Contact Assertions (`test` block — fast, zero-GPU):**
   Use `test` blocks with `testing:memfs` (`tex_sz = 32`) to assert exact spatial invariants mathematically:
   - Contact/flush checks: verify rivets, bolts, and brackets lie within `<= 2 mm` of their target `screen:bezier_at` surface position, and handles sit inside their socket bounds.
   - Grounding & dimensions: verify lowest Y is `0.00` and total height/width match the spec.
   - Valid glTF 2.0 export (`"glTF"` magic, `metallicRoughnessTexture`, `normalTexture`).

2. **Visual Look-Dev (`ease preview`):**
   ```bash
   ease preview my_asset.ease -out preview.png
   ```
   Renders a headless 2×2 studio contact sheet (**Front, Right, Back, 3/4 Iso**) without opening a visible window. Use this for what numbers cannot judge: grain scale, color balance/tints under IBL, roughness/plastic sheen, and overall silhouette.

```ease
test "asset GLB exports valid glTF 2.0 with PBR maps and named groups"
    testing:memfs
    win = screen.Screen with width = 320, height = 240, title = "test", fps = 60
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
