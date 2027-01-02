"""Procedural enamel corrosion material (Phase C, Stufe 1.5).

Pure numpy math helpers + bpy material baking. No top-level side effects.
"""
import math

import numpy as np
import bpy


def enamel_params(wear: str) -> dict:
    """Monotonically increasing wear parameters for ('fresh','played','weathered')."""
    table = {
        "fresh": dict(rust_amount=0.05, chip_amount=0.02, grime=0.05),
        "played": dict(rust_amount=0.35, chip_amount=0.25, grime=0.30),
        "weathered": dict(rust_amount=0.75, chip_amount=0.60, grime=0.70),
    }
    if wear not in table:
        raise ValueError(f"wear must be one of {tuple(table)}")
    return dict(table[wear])


def _organic(u, seed, n=5):
    """Deterministic organic variation in [0.3, 1.0] along u (seeded harmonics)."""
    rng = np.random.default_rng(seed)
    freqs = rng.uniform(2.0, 12.0, n)
    phases = rng.uniform(0.0, 2.0 * math.pi, n)
    amps = rng.uniform(0.3, 1.0, n)
    s = np.zeros_like(u, dtype=np.float32)
    for f, p, a in zip(freqs, phases, amps):
        s += a * np.sin(2.0 * math.pi * f * u + p)
    s = s / np.sqrt(n)
    return 0.3 + 0.7 * 0.5 * (1.0 + s)


def weld_rust_mask(u, v, seed=1):
    """Rust mask: strong near weld ends (v<=0.08 / v>=0.92), ~zero mid-span (v=0.5)."""
    u = np.asarray(u, dtype=np.float32)
    v = np.asarray(v, dtype=np.float32)
    d = np.minimum(v, 1.0 - v)
    end = np.clip(1.0 - d / 0.18, 0.0, 1.0)
    org = _organic(u, seed)
    return np.clip(end * org, 0.0, 1.0)


def chip_mask(u, v, seed=1, thresh=0.65):
    """Sharp paint-chipping mask in [0, 1]."""
    u = np.asarray(u, dtype=np.float32)
    v = np.asarray(v, dtype=np.float32)
    rng = np.random.default_rng(seed)
    n = 40
    cx = rng.uniform(0.0, 1.0, n)
    cy = rng.uniform(0.0, 1.0, n)
    r = rng.uniform(0.01, 0.06, n)
    m = np.zeros_like(u, dtype=np.float32)
    for x, y, rr in zip(cx, cy, r):
        m += np.exp(-((u - x) ** 2 + (v - y) ** 2) / (2.0 * rr ** 2))
    m = np.clip(m, 0.0, 1.0)
    return np.where(m > thresh, 1.0, 0.0).astype(np.float32)


def _make_image(name, arr, colorspace):
    """Create a packed bpy image from an (H, W, 4) float32 RGBA array."""
    img = bpy.data.images.new(name, width=arr.shape[1], height=arr.shape[0], alpha=True)
    img.colorspace_settings.name = colorspace
    img.pixels.foreach_set(arr.ravel().astype(np.float32))
    img.pack()
    return img


def bake_enamel_material(name, r, g, b, wear="played", seed=1, sz=64):
    """Bake a procedural enamel material with base/orm/norm textures."""
    p = enamel_params(wear)
    u = np.linspace(0.0, 1.0, sz, dtype=np.float32)
    v = np.linspace(0.0, 1.0, sz, dtype=np.float32)
    uu, vv = np.meshgrid(u, v, indexing="xy")

    rust = weld_rust_mask(uu, vv, seed)
    chips = chip_mask(uu, vv, seed, thresh=0.65)
    grime = p["grime"]

    base = np.empty((sz, sz, 4), dtype=np.float32)
    base[..., 0] = r + (0.85 * r - r) * rust + (0.15 - r) * chips
    base[..., 1] = g + (0.55 * g - g) * rust + (0.10 - g) * chips
    base[..., 2] = b + (0.30 * b - b) * rust + (0.08 - b) * chips
    base[..., 3] = 1.0
    base = np.clip(base, 0.0, 1.0)

    orm = np.empty((sz, sz, 4), dtype=np.float32)
    orm[..., 0] = 1.0
    orm[..., 1] = np.clip(0.45 + 0.35 * rust + 0.15 * grime, 0.0, 1.0)
    orm[..., 2] = np.clip(0.10 + 0.25 * rust, 0.0, 1.0)
    orm[..., 3] = 1.0

    norm = np.empty((sz, sz, 4), dtype=np.float32)
    norm[..., 0] = 0.5
    norm[..., 1] = 0.5
    norm[..., 2] = 1.0
    norm[..., 3] = 1.0

    img_base = _make_image(f"{name}_base", base, "sRGB")
    img_orm = _make_image(f"{name}_orm", orm, "Non-Color")
    img_norm = _make_image(f"{name}_norm", norm, "Non-Color")

    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    out.location = (400, 0)
    bsdf = nt.nodes.new("ShaderNodeBsdfPrincipled")
    bsdf.location = (200, 0)
    nt.links.new(bsdf.outputs["BSDF"], out.inputs["Surface"])

    def tex(img, loc):
        n = nt.nodes.new("ShaderNodeTexImage")
        n.location = loc
        n.image = img
        return n

    base_tex = tex(img_base, (-200, 100))
    nt.links.new(base_tex.outputs["Color"], bsdf.inputs["Base Color"])

    orm_tex = tex(img_orm, (-200, 0))
    sep = nt.nodes.new("ShaderNodeSeparateColor")
    sep.location = (-200, -100)
    nt.links.new(orm_tex.outputs["Color"], sep.inputs["Color"])
    nt.links.new(sep.outputs["Green"], bsdf.inputs["Roughness"])
    nt.links.new(sep.outputs["Blue"], bsdf.inputs["Metallic"])

    norm_tex = tex(img_norm, (-200, -200))
    nmap = nt.nodes.new("ShaderNodeNormalMap")
    nmap.location = (-200, -300)
    nt.links.new(norm_tex.outputs["Color"], nmap.inputs["Color"])
    nt.links.new(nmap.outputs["Normal"], bsdf.inputs["Normal"])

    mat.use_backface_culling = True
    return mat


def run_tests():
    passed = 0
    failed = 0
    assertions = []

    def check(cond, msg):
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append(f"PASS: {msg}")
        else:
            failed += 1
            assertions.append(f"FAIL: {msg}")

    # Monotonic enamel_params: fresh < played < weathered
    f = enamel_params("fresh")
    pl = enamel_params("played")
    w = enamel_params("weathered")
    for key in ("rust_amount", "chip_amount", "grime"):
        check(f[key] < pl[key] < w[key], f"monotonic {key}: fresh<played<weathered")
        check(0.0 <= f[key] <= 1.0, f"{key} in [0,1]")

    # weld_rust_mask: strong at v=0.04, near zero at v=0.50
    u = np.linspace(0.0, 1.0, 128, dtype=np.float32)
    v04 = np.full_like(u, 0.04)
    v50 = np.full_like(u, 0.50)
    m04 = weld_rust_mask(u, v04, seed=1)
    m50 = weld_rust_mask(u, v50, seed=1)
    check(float(np.mean(m04)) > 0.35, f"weld_rust_mask mean v=0.04 > 0.35 (got {float(np.mean(m04)):.3f})")
    check(float(np.mean(m50)) < 0.15, f"weld_rust_mask mean v=0.50 < 0.15 (got {float(np.mean(m50)):.3f})")
    check(bool(np.all((m04 >= 0.0) & (m04 <= 1.0))), "weld_rust_mask in [0,1]")

    # Distinct output across seed=1 vs seed=7
    m1 = weld_rust_mask(u, v04, seed=1)
    m7 = weld_rust_mask(u, v04, seed=7)
    check(bool(np.any(m1 != m7)), "weld_rust_mask differs across seed=1 vs seed=7")

    # bake_enamel_material builds valid Principled BSDF with 3 linked image textures
    mat = bake_enamel_material("test_enamel", 0.68, 0.24, 0.13, "weathered", 1, 16)
    nt = mat.node_tree
    bsdf = next((n for n in nt.nodes if n.type == "BSDF_PRINCIPLED"), None)
    out = next((n for n in nt.nodes if n.type == "OUTPUT_MATERIAL"), None)
    check(bsdf is not None, "Principled BSDF node exists")
    check(out is not None, "OUTPUT_MATERIAL node exists")
    check(bool(nt.links and any(l.from_node == bsdf and l.to_node == out for l in nt.links)), "BSDF linked to OUTPUT_MATERIAL")
    imgs = [n for n in nt.nodes if n.type == "TEX_IMAGE"]
    check(len(imgs) == 3, f"3 linked image textures (got {len(imgs)})")
    check(mat.use_backface_culling is True, "use_backface_culling True")
    base_img = next((n.image for n in imgs if n.image and n.image.name == "test_enamel_base"), None)
    if base_img is not None:
        arr = np.asarray(base_img.pixels, dtype=np.float32).reshape(16, 16, 4)
        rch = arr[..., 0]
        gch = arr[..., 1]
        check(bool(np.any(rch > gch)), "base color r > g non-grayscale")
        check(bool(np.any(rch > 0.0)), "base image not solid black (pixels populated)")
    else:
        check(False, "base image present")

    return {"passed": passed, "failed": failed, "assertions": assertions}
