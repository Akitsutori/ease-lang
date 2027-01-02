# Blender Lab MCP & `bpy` Asset Playbook v2 (Phase B — Comparison Experiment)

> Controlled methodological equivalent to `skills/ease-3d-assets/SKILL.md` v2 for `bonsai_blender_mcp_exp`.
> Updated after Phase A (Turns 1–13) with explicit `bpy` API trap guards derived from `ERROR_LOG.md` (`B01`–`B13`).

## 0. Top-10 `bpy` Trap Guards (ZERO-RETRY RULES)

1. **Concise output (`max_tokens=6144`):** Minimal docstrings, terse comments, no redundant blank lines so the full module ends with `finish=stop`.
2. **Shader node names & linking:** Output node type is `'OUTPUT_MATERIAL'` (NOT `'MATERIAL_OUTPUT'`). Image texture node is `'ShaderNodeTexImage'` (NOT `'ShaderNodeImage'`). Always link with `nt.links.new(src_socket, dst_socket)` (sockets have NO `.connect()` method).
3. **`ShaderNodeSeparateColor` sockets:** Exact output keys are `'Red'`, `'Green'`, `'Blue'` (NOT `'R'`, `'G'`, `'B'`). Set ORM alpha `orm[:, :, 3] = 1.0` and AO `orm[:, :, 0] = 1.0`.
4. **Image colorspace:** Write sRGB floats directly into `'sRGB'` images (do NOT double-gamma with `hex_to_linear_rgba` into an `'sRGB'` image).
5. **`mathutils.Vector`:** Always pass a tuple: `Vector((x, y, z))` (NOT `Vector(x, y, z)`).
6. **`bmesh` vertices & indexing:** Use `bm.verts.new(vec)` and `bm.faces.new((v0, v1, v2, v3))` (NOT `.add()`). Always call `bm.verts.ensure_lookup_table()` before indexing `bm.verts[i]`. Always call `bmesh.ops.recalc_face_normals(bm, faces=bm.faces)` before `bm.to_mesh(mesh)` and `bm.free()`.
7. **Parenting & collection linking:** `parent.children` is a **read-only tuple** (NO `.append()`). `bpy.types.Object` has NO `.collection` attribute. Always link via `bpy.context.scene.collection.objects.link(obj)` and parent via `child.parent = parent`.
8. **World bounding box reading:** Call `bpy.context.view_layer.update()` after moving/parenting objects before reading `obj.matrix_world`.
9. **`domain.py` exports are dicts (not tuples):** `FRONT_WHEEL = dict(center=(0.0,0.165,0.304), tire_r=0.1645, rim_r=0.1365, hub_r=0.0225, width=0.056)`, `REAR_WHEEL = dict(center=(0.220,0.115,-0.305), tire_r=0.115, rim_r=0.087, hub_r=0.0215, disc_r=0.075)`, `HEAD_TUBE`, `REAR_AXLE`, `SEAT_STUB`, `STEP_DECK`, `SADDLE_PAN`, `FRONT_DRIVE_AXLE`. Always import every symbol you use (e.g. `build_materials`).
10. **Rotations (avoid `domain.gltf_to_blender_euler` bug `B06`):** Set Blender rotations directly using `mathutils.Matrix.Rotation(rad, 4, 'X'|'Y'|'Z')` or radians around Blender Z-up axes (`+X` right, `+Y` forward = `-glTF_Z`, `+Z` up = `+glTF_Y`).

---

## 0. Coordinate System & MCP Safety Rules

1. **Axis convention (CRITICAL):**
   - `target_brief.md` uses **glTF 2.0 right-handed Y-up** (`+X` right, `+Y` up, `+Z` toward viewer, `1 unit = 1 m`, ground `y = 0`).
   - **Blender internal space is right-handed Z-up** (`+X` right, `+Y` forward/into-screen, `+Z` up).
   - Provide **one** canonical conversion helper in `domain.py` and use it everywhere:
     - `def gltf_to_blender_pos(x, y, z): return (x, -z, y)` (matches Blender's glTF exporter `export_yup=True` exactly: `(x, y, z)_blender → (x, z, -y)_gltf`).
     - Verify round-trip in `domain.py` tests: `blender_to_gltf(gltf_to_blender_pos(x, y, z)) == (x, y, z)`.
   - Convert **rotations** consistently! Do not mix Y-up Euler angles blindly with Z-up Blender objects without converting through a matrix or helper.
2. **MCP Server Safety (NEVER BREAK THE SESSION):**
   - **NEVER** call `bpy.ops.wm.read_factory_settings(...)` — it unloads the Blender Lab MCP add-on and terminates the session.
   - To clear the scene safely, remove objects/meshes/materials/images from `bpy.data` (`for obj in list(bpy.data.objects): bpy.data.objects.remove(obj, do_unlink=True)`).
3. **Output format:**
   - Return **ONE** fenced ```` ```python ```` code block containing the complete target module.
   - No top-level side effects (no scene wipe, export, or render) inside importable `domain.py`, `parts/*.py`, or `materials/*.py`.
   - Every module must expose a callable `run_tests()` function returning `{"passed": int, "failed": int, "assertions": list[str]}` (or raising `AssertionError` on failure), runnable directly inside Blender via MCP.

---

## 1. Mandatory Bottom-Up Modular Workflow

Mirror `bonsai_tricycle_exp` tier-for-tier:
- `domain.py` — axis helpers, `def`-style constants (`NamedTuple`/`dataclass(frozen=True)`/enums), all 15 PBR materials (Principled BSDF), shared `TrikeMats` container, `run_tests()`.
- `parts/wheels.py` — `front_wheel`, `rear_wheel_left`, `rear_wheel_right` (with mirror/sign invariants & clearance assertions).
- `parts/frame.py` — `frame_assembly` (`frame_spine` spline curve/tube, `head_tube`, headset, `rear_axle_tube`, `seat_stub`, welds, `head_badge_mount`, `head_badge`, `step_deck`, `step_pad_left/right`).
- `parts/fork_handlebar.py` — `fork_handlebar_assembly` (crown, welds, fork blades, bushings, caps, stem, curved gooseneck, clamp, handlebar tube, left/right grip assemblies).
- `parts/saddle.py` — `saddle_assembly` (`saddle_pan`, `saddle_bolster`, `saddle_mount`).
- `parts/drivetrain.py` — `drivetrain_assembly` (`front_drive_axle`, left/right cranks & pedals).
- `materials/*.py` *(Phase C)* — `corrosion.py`, `rubber_tread.py`, `badge_decal.py` (pure numpy/math procedural image generation into `bpy.data.images` + Principled BSDF wiring, with deterministic math tests).
- `main.py` — clears scene safely (never `read_factory_settings`), builds all 5 assemblies, verifies world bounds & grounding (`minY = 0` in glTF), exports `.glb` with `bpy.ops.export_scene.gltf(..., export_format='GLB', export_yup=True, export_apply=True, export_texcoords=True, export_normals=True, export_materials='EXPORT')`.

---

## 2. Blender `bpy` & glTF 2.0 Guardrails

1. **Prefer `bmesh` / `bpy.data` over fragile `bpy.ops` context calls:** `bpy.ops.mesh.*` depends on active object, mode, and view context (`poll()` errors). Create geometry cleanly with `bmesh.new()` → `bm.to_mesh(mesh)` → `bm.free()`, and link objects directly to a `bpy.data.collections` group (`collection.objects.link(obj)`).
2. **Hierarchy & naming:** Mirror exact node/mesh names from `target_brief.md` using `bpy.types.Object` Empty parents (or Collections + parent Empty objects so glTF 2.0 preserves the exact `108` node hierarchy!). Remember: **Collections alone do not become glTF parent nodes** — use parent Empty objects (`bpy.data.objects.new(name, None)` with `child.parent = parent`).
3. **Materials for glTF 2.0 (`Principled BSDF`):**
   - Verified runtime: **Blender 5.3.1** (Python `3.13.13`, `numpy 2.3.4`). `mat.use_nodes = True` emits a Blender 6.0 deprecation warning (harmless in 5.3.1, or check `if not mat.use_nodes:` / `mat.node_tree`).
   - Locate the `Principled BSDF` node by `n.type == 'BSDF_PRINCIPLED'`.
   - Use Blender 4.x/5.x safe socket names (`Base Color`, `Metallic`, `Roughness`, `Normal`, `Alpha`).
   - Set `mat.use_backface_culling = True` on opaque solid materials (default `False` exports `doubleSided: true` in glTF).
   - For glTF-exported textures (`[base, mr, norm]`), pack/save generated `bpy.data.images` (`img.pack()`) and link `ShaderNodeTexImage`:
     - Base color image: `colorspace_settings.name = 'sRGB'` → `Base Color`
     - Metallic-Roughness image: `colorspace_settings.name = 'Non-Color'` → `ShaderNodeSeparateColor` → `sep.outputs['Green']` to `bsdf.inputs['Roughness']`, `sep.outputs['Blue']` to `bsdf.inputs['Metallic']` (glTF ORM packing!)
     - Normal map image: `colorspace_settings.name = 'Non-Color'` → `ShaderNodeNormalMap` → `Normal`
   - For `TrikeBadge_classic` (`alpha=MASK`, `doubleSided`): set `use_backface_culling = False`, connect `Alpha`, and configure glTF alpha mask (`alpha_mode` / threshold compatibly).
4. **Hex to linear color:** glTF `Base Color` expects linear RGB in `Principled BSDF` (convert sRGB hex channels `c = c/255` via sRGB-to-linear transfer function).
5. **Apply smooth shading & valid normals:** Call `bmesh.ops.recalc_face_normals(bm, faces=bm.faces)` before `bm.to_mesh(mesh)` so `badNormalDots = 0` and `zeroLengthNormals = 0`.
6. **Avoid `object.scale` traps:** Keep mesh vertex dimensions in meters and `scale = (1, 1, 1)` where possible, or apply scale before export.

---

## 3. Physical Construction Laws & Test-First (TDD) Invariants

Before claiming any module is done, `run_tests()` must deterministically assert:
1. **Continuous curves & kink freedom:** Define curved frames/tubes via ONE pure spline function `curve_pos(t)` (`t ∈ [0, 1]`). Assert smooth monotonic slope / zero accidental kinks across interior samples.
2. **Coaxial stems & perpendicular weld rings:** Steering stems exit the headset coaxially before curving forward (`|dz/dy|` small at `t = 0`). Every torus weld ring wraps perpendicular to the tube axis it joins.
3. **Non-penetration & stacked-hardware clearance:** Stacked fasteners (washer, bolt head) sit outside the outer face of the wheel disc (`|x| - half_w >= disc_outer_face`). Seats clear underlying curved frame tubes across their full overlap range (`top_of_tube < bottom_of_seat`).
4. **Visible material contrast:** On dark rubbers/paints, verify **both** height-map delta and final RGB albedo contrast in tests, then visually verify with a targeted close-up render (`ease preview -cull -single`).
5. **Mirroring, grounding, and color sanity:** Assert left (`x < 0`) vs. right (`x > 0`), lowest wheel point `minY ≈ 0` (in glTF coordinates), contact distance `<= 2 mm`, and non-grayscale albedo for colored materials.
