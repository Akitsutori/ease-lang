---
name: ease-graphics
description: Domain playbook for building high-contrast 2D and 3D interactive games, simulations, and HUDs in Ease using `screen`, `synth`, and `system`. Assumes `llms.txt` is already loaded.
---

# Ease Graphics & Interactive Demo Playbook

Use this playbook alongside `llms.txt` when generating 2D/3D games, visual simulations, or interactive apps in Ease. Focus on clean domain state, high visual contrast, and zero anonymous inline boilerplate.

> **3D:** `llms.txt` covers the language only. For any 3D work also load `ease-3d-assets` (§0 lists all mesh, material, camera and export signatures).

> **Platform note:** 2D (`screen:draw`, `screen:blit`, `Sprite`), Browser WebGL 2 (2D + 3D), and Windows OpenGL 3.3 Core (2D + 3D) are fully supported; Linux desktop 3D (`screen:render`) is currently a no-op stub. However, both `screen:exportGlb` and `screen:exportPng` run purely in memory without a display or GPU, so `.glb` and `.png` export work headless on Linux as well.

---

## 1. Canonical Frame Loop & Fixed-Timestep Architecture

Always separate **minimal domain truth** (immutable `def` state) from **rendering projection** (`build_world` / `draw_hud`). Never store `Prop3D` or `Shape` lists inside game state — derive them from state each frame.

```ease
import screen
import synth
import system

to start
    win       = screen.Screen with width = 1280, height = 720, title = "Ease Demo", fps = 60, cursor = "locked"
    tex       = screen:texture win (build_grid_texture)
    state     = init_state (system:clock)
    prev_keys = sequence of text

    loop
        screen:clear win "#03050c"
        screen:render win (build_world state tex)
        draw_hud win state

        frame = screen:show win
        if frame.status is "closed" or contains frame.keys "escape" -> stop

        if contains frame.keys "r" and not (contains prev_keys "r")
            state = init_state (system:clock)
        else
            state = step_state state frame prev_keys
        end
        prev_keys = frame.keys
    end
end
```

* **Fixed 60 FPS (`fps = 60`):** Use discrete tick-based velocities and cooldowns (`cooldown = max 0 (cooldown - 1)`). Do not thread a `dt` variable through gameplay logic; reserve `fps = "unlimited"` strictly for benchmarking.
* **Window close & quit:** Always check `frame.status is "closed" or contains frame.keys "escape" -> stop`.

---

## 2. Input Handling (Keyboard, Edge Detection, Locked 3D Look)

`frame = screen:show win` returns `screen.FrameState` with:
* `frame.keys` (`sequence of text`): currently held keys (`"w"`, `"a"`, `"s"`, `"d"`, `"space"`, `"up"`, `"down"`, `"left"`, `"right"`). Use `loop over frame.keys` for continuous movement.
* `frame.key` (`text`): reflects the latest held key (not a guaranteed 1-frame pulse). For true one-shot toggles, jumps, or resets, use **edge detection** (`contains frame.keys "r" and not (contains prev_keys "r")`) or an explicit `inbox of screen.Event` via `screen:open`.
* `frame.mouse_x`, `frame.mouse_y`, `frame.mouse_down` (`1` while held), `frame.wheel_y`.

**Locked 3D Mouse Look (`cursor = "locked"`):**
Always guard the first frame with `state.last_mx >= 0` so initial cursor centering never causes a camera jump (`import math`):

```ease
yaw   = state.yaw
pitch = state.pitch
if state.last_mx >= 0
    yaw   = yaw + (frame.mouse_x - state.last_mx) * 0.0022
    pitch = math:clamp (pitch - (frame.mouse_y - state.last_my) * 0.0022) -1.35 1.35
end
```

**Zero-Trig Hitscan & 3D-to-2D HUD Markers:**
* Use `dir = screen:aim cam` for normalized camera forward vectors (never re-implement trig for aiming).
* Use `p = screen:project cam win target_pos` for 2D markers/health bars over 3D objects; skip drawing when `p.x <= -5000` (behind near plane).

---

## 3. 3D Art Direction, Contrast & Lighting Recipes

Ease renders `World3D` with a 1024×1024 soft shadow map, HDR `RGBA16F` framebuffer, 4-level multi-scale bloom pyramid (threshold `> 0.85`), and ACES Filmic tonemapping.

### Recipe A: High-Contrast Night / Cyberpunk Neon
* **Keep 90% of surfaces dark** so bloom and point lights pop instead of washing out:
  * `Sun3D`: low intensity (`0.20–0.30`), `shadows = "soft"`.
  * `Environment3D`: `sky = "#020208"`, `horizon = "#060414"`, `ambient = 0.06`, `fog = 0.015–0.022`, `bloom = 0.75–0.85`, `exposure = 1.1`, `tonemap = "aces"`.
  * **Dark glossy grid floor:** `color = "#02040a"`, `emissive = "#06b6d4"`, `glow = 0.9`, `roughness = 0.2`, `metalness = 0.78`, `pattern = "grid"`.
  * **Neon-outlined crates/pillars:** `color = "#050814"`, `pattern = "edge"`, `emissive = "#06b6d4"` or `"#ec4899"`, `glow = 1.6–2.4`.
  * **Avoid white-out:** Saturated neon colors clip to white above `glow = 3.5`. Keep thin glowing rings (`screen:torus 4.0 0.06`) at `glow = 1.7–2.6`.

### Recipe B: Daylight / Architectural / Gallery
* `Sun3D`: `direction = (pt -0.45 -0.80 -0.35)`, `color = "#fff7ed"`, `intensity = 1.4`, `shadows = "soft"`.
* `Environment3D`: `sky = "#0f172a"` (or light `#cbd5e1`), `ambient = 0.28`, `fog = 0.008`, `bloom = 0.25`, `tonemap = "aces"`.

### Composite Entities (No Plain Single-Color Pills)
Build recognizable 3D objects from 2–3 `Prop3D` primitives derived from one domain record:
* **Bot / Drone:** Dark metallic core (`screen:capsule` or `screen:sphere`, `glow = 0`) + thin glowing `screen:torus` visor/halo (`glow = 1.8`).
* **Volumetric Beams & Laser Tracers:** Use `Material3D` with `blend = "add"`, `opacity = 0.22–0.85`, and `glow = 1.8–2.4`. Distance fog darkens tracers naturally; pair with a 2–4 frame temporary `screen.Light3D` at the muzzle or impact point.

---

## 4. Textures, Sprites & Procedural Masks

* **Procedural GPU Textures (`32×32` to `128×128`):** Build a `grid w h of screen.Color` (`r`/`g`/`b` = `Channel with 0`, `a` = `Channel with 255` default) instead of manual `r * 65536 + g * 256 + b` bit-packing, and upload **once** before the loop via `tex = screen:texture win my_grid`. Keep procedural GPU textures in the `32×32–128×128` range; for larger artwork, load PNG/JPEG files.
* **Procedural Texture Masks (`math:pnoise` + `screen:exportPng`):** Use `math:pnoise x y px py` for seamlessly tileable 2D value noise (`[0, 1]`, periods `px`, `py`) when generating rust, water, scratch, or roughness maps. Export headless via `screen:exportPng pixels path` — `grid of number` writes an 8-bit grayscale PNG (`0..255`), and `grid of screen.Color` writes an RGBA PNG (up to `4096×4096`).
* **Photorealistic PBR Maps (`roughness_map`, `metalness_map`, `normal_map`, `screen:normals`):**
  * Generate a seamless height/mask grid (`grid of number`, e.g. `64×64` or `128×128`) using `math:pnoise` inside `swarm over` for parallel speed.
  * Convert heights directly to a tangent-space normal map via `norm_tex = screen:texture win (screen:normals heights 2.5)` -> `normal_map = norm_tex`.
  * Upload grayscale `roughness_map` and `metalness_map` as `grid of screen.Color` (`screen.Color with r = v, g = v, b = v`) via `screen:texture` — never pass raw `0..255` `grid of number` directly to `screen:texture` (which expects packed RGB).
  * `screen:exportGlb` automatically packs `roughness_map` (G) and `metalness_map` (B) into glTF 2.0's `metallicRoughnessTexture` and embeds `normal_map` as `normalTexture`; note that `pattern = "noise"` / `"grid"` are live-shader-only and are not exported to `.glb`.
* **PNG/JPEG File Textures:** Load via `bytes = system:load path as bytes` and upload via `tex = screen:texture win bytes`. Never hardcode disk paths inside `test` blocks — use `import testing` + `testing:memfs`.
* **2D Backgrounds & Animated Sprite Sheets (`screen.Sprite`):**
  ```ease
  pose = (floor (state.tick / 8) % 6) + 1
  screen:draw win (screen.Sprite with x = px, y = py, width = 64, height = 64, texture = hero_tex, frame = pose, frames = 6)
  ```
* **Full-Screen Pixel Fields (`screen:blit`):** For cellular automata or Eulerian fluids, render a `grid` via `screen:blit win pixels` before `screen:draw` HUD overlays.

---

## 5. Declarative 3D Assets & glTF Export (`.glb`)
For game-asset budgets (`<= 5.000` tris, `1` mesh, `1` material) and the `ease check --glb --max-tris --max-meshes --max-materials --top` gate, see `skills/ease-3d-assets/SKILL.md` §7.

> **Standalone 3D Game Assets:** For photorealistic `.glb` props, procedural PBR weathering (`256×256`–`512×512`), and multi-file asset composition, use `skills/ease-3d-assets/SKILL.md` instead of the game-loop recipes above.

* **Right-Handed Coordinate System:** `+X` right, `+Y` up, `+Z` toward viewer; `yaw = 0` looks along `-Z` (1:1 with glTF 2.0, Blender, and Godot).
* **Hierarchical Composition (`screen.Group3D`):** Use `Group3D` (`name`, `position`, `rotation`, `scale`, `props`, `groups`) for sub-assemblies, hinged doors, and radial repeats — avoid manual `rotate_y` trigonometry.
* **CAD / Furniture Primitives:**
  * `screen:bevel w h d r`: chamfered boxes (e.g. `r = 0.002` for 2 mm furniture edges).
  * `screen:lathe profile segs`: revolved columns, trays, and hollow flowerpots from `sequence of screen.Point2D` (`x` radius, `y` height).
  * `screen:extrude outline holes depth`: free 2D silhouettes (`sequence of Point2D`) with optional `sequence of screen.Ring2D` cutouts for curved legs, brackets, and door glass frames.
* **Clean Engine Export (`screen:exportGlb`):** Name every `Group3D`, `Prop3D`, and `Material3D` (`name = "..."`; identical materials are automatically deduplicated in glTF). Omit floor, lights, and root rotation for standalone game assets, and verify triangle counts, bounds, and node/material names inside `test` blocks using `testing:memfs`.

---

## 6. Clean 2D HUD, Typography & Audio Feedback

* **Name your primitives & reuse prototypes:** Define small helpers (`to p2 x y returns screen.Point2D`, `to pt x y z returns screen.Point3D`) and style prototypes (`xh = screen.Line with width = 2, color = col, alpha = 0.9, blend = "add"`), then batch draws using `sequence a, b, c` (wrapping after trailing commas, never `end`) or typed record blocks `sequence of screen.Box with ... end` instead of repeating anonymous inline `screen:draw` calls.
* **Three Font Families (`screen.Label.font`):**
  * `font = "serif"`: titles, banners, victory overlays.
  * `font = "sans"`: control hints, status callouts.
  * `font = "mono"`: numeric telemetry (FPS, score, HP, timers).
* **HUD Readability:** Always place text over a dark semi-transparent `screen.Box` (`alpha = 0.72`). Use `blend = "add"` on `Circle` / `Line` for crosshairs, hit-markers, and impact sparks.
* **Non-Blocking Audio (`import synth`):** Trigger layered SFX via `spawn synth:play ShotNoise` + `spawn synth:play ShotPunch` (`repeat = "once"`) so audio never blocks the 60 FPS loop.

---

## 7. Mandatory Testability Pattern

Every graphics file must include an inline `test "..." ... end` block verifying pure state transitions, hitscan/collision math, and bounds clamping — without opening a window:

```ease
test "player movement stays within arena bounds"
    st = init_state 0
    next = move_player st 999 0
    expect next.pos.x <= ArenaLimit
end
```
