#!/usr/bin/env python3
"""Comprehensive Construction & glTF 2.0 Spec Test Suite (280+ deterministic checks).

Authored by Versuchsleiter (Gemini) as a Phase-D TDD red->green gate.
NO modeling/material implementation lives here — only physical invariants,
structural contacts, orientation laws, torus roundness, symmetry/clearance,
material/texture integrity, and strict glTF 2.0 spec compliance.

Usage:
  python construction_test.py --glb path/to/model.glb [--ease-exe ease.exe] [--json-out report.json]
"""
from __future__ import annotations

import argparse
import json
import math
import pathlib
import struct
import subprocess
import sys
import zlib
from typing import Any


# ---------------------------------------------------------------------------
# Pure-stdlib GLB & PNG helpers (zero external deps, runs anywhere)
# ---------------------------------------------------------------------------

def _load_glb(path: pathlib.Path) -> tuple[bytes, dict, bytes]:
    data = path.read_bytes()
    magic, version, total_len = struct.unpack_from("<III", data, 0)
    if magic != 0x46546C67 or version != 2:
        raise ValueError(f"Not a GLB v2 file: magic={magic:#x} version={version}")
    jlen, jtype = struct.unpack_from("<II", data, 12)
    gltf = json.loads(data[20:20 + jlen])
    off = 20 + jlen
    blen, btype = struct.unpack_from("<II", data, off)
    bin_chunk = data[off + 8:off + 8 + blen]
    return data, gltf, bin_chunk


def _mat4_mul(a: list[float], b: list[float]) -> list[float]:
    # Column-major 4x4 multiplication (glTF convention)
    out = [0.0] * 16
    for col in range(4):
        for row in range(4):
            out[col * 4 + row] = sum(a[k * 4 + row] * b[col * 4 + k] for k in range(4))
    return out


def _mat4_identity() -> list[float]:
    return [1, 0, 0, 0,  0, 1, 0, 0,  0, 0, 1, 0,  0, 0, 0, 1]


def _trs_to_mat4(node: dict) -> list[float]:
    if "matrix" in node:
        return list(node["matrix"])
    tx, ty, tz = node.get("translation", [0.0, 0.0, 0.0])
    qx, qy, qz, qw = node.get("rotation", [0.0, 0.0, 0.0, 1.0])
    sx, sy, sz = node.get("scale", [1.0, 1.0, 1.0])
    x2, y2, z2 = qx + qx, qy + qy, qz + qz
    xx, xy, xz = qx * x2, qx * y2, qx * z2
    yy, yz, zz = qy * y2, qy * z2, qz * z2
    wx, wy, wz = qw * x2, qw * y2, qw * z2
    return [
        (1.0 - (yy + zz)) * sx, (xy + wz) * sx, (xz - wy) * sx, 0.0,
        (xy - wz) * sy, (1.0 - (xx + zz)) * sy, (yz + wx) * sy, 0.0,
        (xz + wy) * sz, (yz - wx) * sz, (1.0 - (xx + yy)) * sz, 0.0,
        tx, ty, tz, 1.0,
    ]


def _transform_pt(m: list[float], p: tuple[float, float, float]) -> tuple[float, float, float]:
    x, y, z = p
    return (
        m[0] * x + m[4] * y + m[8] * z + m[12],
        m[1] * x + m[5] * y + m[9] * z + m[13],
        m[2] * x + m[6] * y + m[10] * z + m[14],
    )


def _get_accessor_floats(gltf: dict, bin_chunk: bytes, acc_idx: int, comps: int) -> list[tuple[float, ...]]:
    acc = gltf["accessors"][acc_idx]
    bv = gltf["bufferViews"][acc["bufferView"]]
    start = bv.get("byteOffset", 0) + acc.get("byteOffset", 0)
    stride = bv.get("byteStride", comps * 4)
    fmt = "<" + "f" * comps
    return [struct.unpack_from(fmt, bin_chunk, start + i * stride) for i in range(acc["count"])]


def _get_accessor_indices(gltf: dict, bin_chunk: bytes, acc_idx: int) -> list[int]:
    acc = gltf["accessors"][acc_idx]
    bv = gltf["bufferViews"][acc["bufferView"]]
    start = bv.get("byteOffset", 0) + acc.get("byteOffset", 0)
    fmt, sz = {5121: ("B", 1), 5123: ("H", 2), 5125: ("I", 4)}[acc["componentType"]]
    stride = bv.get("byteStride", sz)
    return [struct.unpack_from("<" + fmt, bin_chunk, start + i * stride)[0] for i in range(acc["count"])]


def _decode_png_rgba(raw: bytes) -> tuple[int, int, list[tuple[int, int, int, int]]]:
    if raw[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("Invalid PNG magic")
    pos = 8
    w = h = bit_depth = color_type = 0
    idat = bytearray()
    while pos < len(raw):
        clen, ctype = struct.unpack_from(">I4s", raw, pos)
        cdata = raw[pos + 8:pos + 8 + clen]
        pos += 12 + clen
        if ctype == b"IHDR":
            w, h, bit_depth, color_type, _, _, _ = struct.unpack(">IIBBBBB", cdata)
        elif ctype == b"IDAT":
            idat.extend(cdata)
        elif ctype == b"IEND":
            break
    if bit_depth != 8 or color_type not in (2, 6):
        return w, h, []
    bpp = 4 if color_type == 6 else 3
    decompressed = zlib.decompress(bytes(idat))
    stride = w * bpp
    recon = bytearray(h * stride)
    in_pos = 0
    for y in range(h):
        ftype = decompressed[in_pos]
        in_pos += 1
        row_start = y * stride
        prev_start = (y - 1) * stride
        for x in range(stride):
            val = decompressed[in_pos]
            in_pos += 1
            a = recon[row_start + x - bpp] if x >= bpp else 0
            b = recon[prev_start + x] if y > 0 else 0
            c = recon[prev_start + x - bpp] if (y > 0 and x >= bpp) else 0
            if ftype == 0:
                recon[row_start + x] = val
            elif ftype == 1:
                recon[row_start + x] = (val + a) & 0xFF
            elif ftype == 2:
                recon[row_start + x] = (val + b) & 0xFF
            elif ftype == 3:
                recon[row_start + x] = (val + ((a + b) >> 1)) & 0xFF
            elif ftype == 4:
                p = a + b - c
                pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
                pr = a if (pa <= pb and pa <= pc) else (b if pb <= pc else c)
                recon[row_start + x] = (val + pr) & 0xFF
    pixels = []
    for i in range(0, len(recon), bpp):
        r, g, b = recon[i], recon[i + 1], recon[i + 2]
        a = recon[i + 3] if bpp == 4 else 255
        pixels.append((r, g, b, a))
    return w, h, pixels


def _bbox(pts: list[tuple[float, float, float]]) -> tuple[tuple[float, float, float], tuple[float, float, float]]:
    xs = [p[0] for p in pts]
    ys = [p[1] for p in pts]
    zs = [p[2] for p in pts]
    return (min(xs), min(ys), min(zs)), (max(xs), max(ys), max(zs))


def _bsize(bb):
    return (bb[1][0] - bb[0][0], bb[1][1] - bb[0][1], bb[1][2] - bb[0][2])


def _bcenter(bb):
    return ((bb[0][0] + bb[1][0]) * 0.5, (bb[0][1] + bb[1][1]) * 0.5, (bb[0][2] + bb[1][2]) * 0.5)


def _min_dist_pts(a: list[tuple[float, float, float]], b: list[tuple[float, float, float]]) -> float:
    # Fast subsample if huge (keeps suite < 1 s while remaining exact for parts <= 300 verts)
    step_a = max(1, len(a) // 250)
    step_b = max(1, len(b) // 250)
    best = float("inf")
    for p in a[::step_a]:
        px, py, pz = p
        for q in b[::step_b]:
            dx = px - q[0]
            dy = py - q[1]
            dz = pz - q[2]
            d2 = dx * dx + dy * dy + dz * dz
            if d2 < best:
                best = d2
    return math.sqrt(best)


def _aabb_gap(a: tuple[tuple[float, float, float], tuple[float, float, float]],
              b: tuple[tuple[float, float, float], tuple[float, float, float]]) -> float:
    dx = max(0.0, a[0][0] - b[1][0], b[0][0] - a[1][0])
    dy = max(0.0, a[0][1] - b[1][1], b[0][1] - a[1][1])
    dz = max(0.0, a[0][2] - b[1][2], b[0][2] - a[1][2])
    return math.sqrt(dx * dx + dy * dy + dz * dz)


def _mean_dist_to_point_set(a: list[tuple[float, float, float]], b: tuple[float, float, float]) -> float:
    bx, by, bz = b
    return min(math.sqrt((p[0] - bx) ** 2 + (p[1] - by) ** 2 + (p[2] - bz) ** 2) for p in a)


def _dist3(a: tuple[float, float, float], b: tuple[float, float, float]) -> float:
    return math.sqrt((a[0] - b[0]) ** 2 + (a[1] - b[1]) ** 2 + (a[2] - b[2]) ** 2)


# ---------------------------------------------------------------------------
# Reference Brief Contracts (from target_brief.md, glTF Y-up meters)
# ---------------------------------------------------------------------------

EXPECTED_ROOT = "kids_tricycle_classic"
EXPECTED_GROUP_CHILDREN = {
    "kids_tricycle_classic": 7,
    "frame_assembly": 15,
    "fork_handlebar_assembly": 16,
    "grip_assembly_left": 10,
    "grip_assembly_right": 10,
    "saddle_assembly": 3,
    "saddle_mount": 2,
    "drivetrain_assembly": 3,
    "crank_left": 2,
    "pedal_left": 5,
    "crank_right": 2,
    "pedal_right": 5,
    "front_wheel": 15,
    "rear_wheel_left": 6,
    "rear_wheel_right": 6,
}

# Material name -> (has_base_tex, has_mr_tex, has_norm_tex, alpha_mode, double_sided)
EXPECTED_MATERIALS = {
    "TrikeFrame_classic":    (True,  True,  True,  "OPAQUE", False),
    "TrikeBrass_classic":    (True,  True,  True,  "OPAQUE", False),
    "TrikeBadge_classic":    (True,  False, False, "MASK",   True),
    "TrikeCrown_classic":    (True,  True,  True,  "OPAQUE", False),
    "TrikeStepPad_classic":  (True,  True,  True,  "OPAQUE", False),
    "TrikeFork_classic":     (True,  True,  True,  "OPAQUE", False),
    "TrikeGrip_classic":     (True,  True,  True,  "OPAQUE", False),
    "TrikeGrip_classic_cap": (True,  True,  False, "OPAQUE", False),
    "TrikeSaddle_classic":   (True,  True,  True,  "OPAQUE", False),
    "TrikeChrome_classic":   (True,  True,  True,  "OPAQUE", False),
    "TrikePedal_classic":    (True,  True,  True,  "OPAQUE", False),
    "TrikeTire_classic":     (True,  True,  True,  "OPAQUE", False),
    "TrikeRim_classic":      (True,  True,  True,  "OPAQUE", False),
    "TrikeZinc_classic":     (True,  True,  True,  "OPAQUE", False),
    "matte_alu":             (False, False, False, "OPAQUE", False),
}

# Part world-bbox specs: name -> (expected_size (sx,sy,sz), expected_center (cx,cy,cz), size_tol, center_tol)
PART_BBOX_SPECS: dict[str, tuple[tuple[float, float, float], tuple[float, float, float], float, float]] = {
    # frame_assembly
    "frame_spine":     ((0.031, 0.353, 0.563), (0.000, 0.288, -0.036), 0.025, 0.025),
    "head_tube":       ((0.036, 0.132, 0.058), (0.000, 0.436, 0.255),  0.015, 0.010),
    "headset_top":     ((0.046, 0.022, 0.048), (0.000, 0.505, 0.242),  0.012, 0.010),
    "headset_locknut": ((0.041, 0.022, 0.042), (0.000, 0.519, 0.240),  0.012, 0.010),
    "headset_bottom":  ((0.044, 0.024, 0.046), (0.000, 0.364, 0.268),  0.012, 0.010),
    "rear_axle_tube":  ((0.470, 0.022, 0.022), (0.000, 0.115, -0.305), 0.015, 0.010),
    "seat_stub":       ((0.025, 0.079, 0.068), (0.000, 0.371, -0.096), 0.015, 0.012),
    "weld_head_spine": ((0.038, 0.037, 0.018), (0.000, 0.448, 0.237),  0.020, 0.015),
    "weld_seat_arch":  ((0.036, 0.027, 0.033), (0.000, 0.352, -0.081), 0.015, 0.012),
    "weld_rear_axle":  ((0.041, 0.009, 0.052), (0.000, 0.128, -0.300), 0.015, 0.012),
    "head_badge_mount":((0.052, 0.052, 0.014), (0.000, 0.436, 0.276),  0.012, 0.010),
    "head_badge":      ((0.050, 0.050, 0.011), (0.000, 0.436, 0.281),  0.012, 0.010),
    "step_deck":       ((0.350, 0.022, 0.095), (0.000, 0.117, -0.305), 0.015, 0.010),
    "step_pad_left":   ((0.115, 0.006, 0.072), (-0.098, 0.130, -0.305),0.010, 0.010),
    "step_pad_right":  ((0.115, 0.006, 0.072), (0.098, 0.130, -0.305), 0.010, 0.010),
    # fork_handlebar_assembly
    "fork_crown":              ((0.144, 0.023, 0.050), (0.000, 0.350, 0.271),  0.018, 0.012),
    "fork_left":               ((0.020, 0.204, 0.056), (-0.048, 0.250, 0.289), 0.015, 0.015),
    "fork_right":              ((0.020, 0.204, 0.056), (0.048, 0.250, 0.289),  0.015, 0.015),
    "fork_axle_bushing_left":  ((0.028, 0.017, 0.017), (-0.048, 0.165, 0.304), 0.010, 0.010),
    "fork_axle_bushing_right": ((0.028, 0.017, 0.017), (0.048, 0.165, 0.304),  0.010, 0.010),
    "handlebar_stem":          ((0.024, 0.054, 0.032), (0.000, 0.502, 0.243),  0.012, 0.012),
    "handlebar_gooseneck":     ((0.022, 0.108, 0.078), (0.000, 0.567, 0.261),  0.018, 0.015),
    "handlebar_clamp":         ((0.026, 0.027, 0.027), (0.000, 0.611, 0.296),  0.012, 0.010),
    "handlebar_tube":          ((0.278, 0.117, 0.108), (0.000, 0.658, 0.252),  0.020, 0.015),
    "grip_left":               ((0.064, 0.042, 0.082), (-0.142, 0.693, 0.181), 0.020, 0.015),
    "grip_right":              ((0.064, 0.042, 0.082), (0.142, 0.693, 0.181),  0.020, 0.015),
    # saddle_assembly
    "saddle_pan":     ((0.208, 0.046, 0.240), (0.000, 0.425, -0.115), 0.015, 0.012),
    "saddle_bolster": ((0.140, 0.014, 0.036), (0.000, 0.444, -0.193), 0.012, 0.010),
    "saddle_flange":  ((0.062, 0.006, 0.072), (0.000, 0.400, -0.115), 0.010, 0.010),
    "saddle_socket":  ((0.036, 0.048, 0.048), (0.000, 0.393, -0.112), 0.015, 0.012),
    # drivetrain_assembly
    "front_drive_axle":   ((0.137, 0.014, 0.014), (0.000, 0.165, 0.304),   0.012, 0.010),
    "crank_arm_left":     ((0.049, 0.058, 0.086), (-0.089, 0.142, 0.267),  0.015, 0.015),
    "crank_arm_right":    ((0.049, 0.058, 0.086), (0.089, 0.188, 0.341),   0.015, 0.015),
    "pedal_spindle_left": ((0.094, 0.010, 0.010), (-0.156, 0.119, 0.229),  0.012, 0.010),
    "pedal_front_left":   ((0.072, 0.022, 0.012), (-0.161, 0.119, 0.248),  0.010, 0.010),
    "pedal_rear_left":    ((0.072, 0.022, 0.012), (-0.161, 0.119, 0.211),  0.010, 0.010),
    "pedal_cap_out_left": ((0.010, 0.022, 0.052), (-0.194, 0.119, 0.229),  0.008, 0.010),
    "pedal_cap_in_left":  ((0.010, 0.022, 0.052), (-0.127, 0.119, 0.229),  0.008, 0.010),
    "pedal_spindle_right":((0.094, 0.010, 0.010), (0.156, 0.211, 0.379),   0.012, 0.010),
    "pedal_front_right":  ((0.072, 0.022, 0.012), (0.161, 0.211, 0.398),   0.010, 0.010),
    "pedal_rear_right":   ((0.072, 0.022, 0.012), (0.161, 0.211, 0.361),   0.010, 0.010),
    "pedal_cap_out_right":((0.010, 0.022, 0.052), (0.194, 0.211, 0.379),   0.008, 0.010),
    "pedal_cap_in_right": ((0.010, 0.022, 0.052), (0.127, 0.211, 0.379),   0.008, 0.010),
    # wheels
    "front_wheel_tire":      ((0.049, 0.329, 0.329), (0.000, 0.165, 0.304),   0.012, 0.010),
    "front_wheel_rim":       ((0.028, 0.273, 0.273), (0.000, 0.165, 0.304),   0.012, 0.010),
    "front_wheel_hub":       ((0.056, 0.045, 0.045), (0.000, 0.165, 0.304),   0.012, 0.010),
    "rear_wheel_left_tire":  ((0.046, 0.230, 0.230), (-0.220, 0.115, -0.305), 0.012, 0.010),
    "rear_wheel_left_rim":   ((0.027, 0.174, 0.174), (-0.220, 0.115, -0.305), 0.012, 0.010),
    "rear_wheel_left_disc":  ((0.033, 0.150, 0.150), (-0.220, 0.115, -0.305), 0.012, 0.010),
    "rear_wheel_right_tire": ((0.046, 0.230, 0.230), (0.220, 0.115, -0.305),  0.012, 0.010),
    "rear_wheel_right_rim":  ((0.027, 0.174, 0.174), (0.220, 0.115, -0.305),  0.012, 0.010),
    "rear_wheel_right_disc": ((0.033, 0.150, 0.150), (0.220, 0.115, -0.305),  0.012, 0.010),
}

JOINT_PAIRS = [
    ("frame_spine", "head_tube", 0.012),
    ("frame_spine", "rear_axle_tube", 0.010),
    ("frame_spine", "seat_stub", 0.010),
    ("frame_spine", "weld_head_spine", 0.010),
    ("frame_spine", "weld_seat_arch", 0.010),
    ("frame_spine", "weld_rear_axle", 0.010),
    ("step_deck", "rear_axle_tube", 0.008),
    ("step_pad_left", "step_deck", 0.006),
    ("step_pad_right", "step_deck", 0.006),
    ("head_badge_mount", "head_tube", 0.008),
    ("head_badge", "head_badge_mount", 0.008),
    ("fork_crown", "headset_bottom", 0.010),
    ("fork_left", "fork_crown", 0.010),
    ("fork_right", "fork_crown", 0.010),
    ("fork_left", "fork_axle_bushing_left", 0.010),
    ("fork_right", "fork_axle_bushing_right", 0.010),
    ("fork_cap_left", "fork_left", 0.010),
    ("fork_cap_right", "fork_right", 0.010),
    ("handlebar_stem", "headset_locknut", 0.010),
    ("handlebar_gooseneck", "handlebar_stem", 0.010),
    ("handlebar_gooseneck", "handlebar_clamp", 0.010),
    ("handlebar_tube", "handlebar_clamp", 0.010),
    ("handlebar_tube", "grip_collar_left", 0.012),
    ("handlebar_tube", "grip_collar_right", 0.012),
    ("saddle_socket", "seat_stub", 0.010),
    ("saddle_flange", "saddle_socket", 0.008),
    ("saddle_pan", "saddle_flange", 0.008),
    ("saddle_bolster", "saddle_pan", 0.008),
    ("crank_arm_left", "front_drive_axle", 0.010),
    ("crank_arm_right", "front_drive_axle", 0.010),
    ("crank_arm_left", "pedal_spindle_left", 0.010),
    ("crank_arm_right", "pedal_spindle_right", 0.010),
    ("rear_wheel_left_hub", "rear_axle_tube", 0.008),
    ("rear_wheel_right_hub", "rear_axle_tube", 0.008),
]

MIRROR_PAIRS = [
    ("rear_wheel_left_tire", "rear_wheel_right_tire"),
    ("rear_wheel_left_rim", "rear_wheel_right_rim"),
    ("rear_wheel_left_hub", "rear_wheel_right_hub"),
    ("rear_wheel_left_disc", "rear_wheel_right_disc"),
    ("rear_washer_left", "rear_washer_right"),
    ("rear_bolt_head_left", "rear_bolt_head_right"),
    ("step_pad_left", "step_pad_right"),
    ("fork_left", "fork_right"),
    ("fork_axle_bushing_left", "fork_axle_bushing_right"),
    ("fork_cap_left", "fork_cap_right"),
    ("grip_left", "grip_right"),
    ("grip_cap_left", "grip_cap_right"),
    ("grip_flange_left", "grip_flange_right"),
]

TORUS_WHEEL_SPECS = [
    ("front_wheel_tire",      (0.000, 0.165, 0.304), 0.1400, 0.0245),
    ("front_wheel_rim",       (0.000, 0.165, 0.304), 0.1225, 0.0140),
    ("rear_wheel_left_tire",  (-0.220, 0.115, -0.305), 0.0920, 0.0230),
    ("rear_wheel_left_rim",   (-0.220, 0.115, -0.305), 0.0735, 0.0135),
    ("rear_wheel_right_tire", (0.220, 0.115, -0.305),  0.0920, 0.0230),
    ("rear_wheel_right_rim",  (0.220, 0.115, -0.305),  0.0735, 0.0135),
]


# ---------------------------------------------------------------------------
# Test Runner
# ---------------------------------------------------------------------------

def run_suite(glb_path: pathlib.Path, ease_exe: pathlib.Path | None = None) -> dict[str, Any]:
    raw, gltf, bin_chunk = _load_glb(glb_path)
    results: list[dict[str, Any]] = []
    cat_stats: dict[str, list[int]] = {}

    def check(cat: str, name: str, cond: bool, detail: str = "") -> None:
        results.append({"cat": cat, "name": name, "pass": bool(cond), "detail": detail})
        st = cat_stats.setdefault(cat, [0, 0])
        if cond:
            st[0] += 1
        else:
            st[1] += 1

    nodes = gltf.get("nodes", [])
    meshes = gltf.get("meshes", [])
    mats = gltf.get("materials", [])
    textures = gltf.get("textures", [])
    images = gltf.get("images", [])
    accessors = gltf.get("accessors", [])
    bvs = gltf.get("bufferViews", [])

    # Compute world matrices & mesh world vertex clouds
    parent_map: dict[int, int] = {}
    for ni, n in enumerate(nodes):
        for ci in n.get("children", []):
            parent_map[ci] = ni

    world_mat: dict[int, list[float]] = {}

    def get_wm(ni: int) -> list[float]:
        if ni in world_mat:
            return world_mat[ni]
        loc = _trs_to_mat4(nodes[ni])
        wm = _mat4_mul(get_wm(parent_map[ni]), loc) if ni in parent_map else loc
        world_mat[ni] = wm
        return wm

    node_by_name: dict[str, dict] = {}
    node_idx_by_name: dict[str, int] = {}
    dup_names = []
    dot_suffix_names = []
    for ni, n in enumerate(nodes):
        nm = n.get("name", f"<unnamed_{ni}>")
        if nm in node_by_name:
            dup_names.append(nm)
        if any(nm.endswith(f".00{k}") for k in range(1, 10)):
            dot_suffix_names.append(nm)
        node_by_name[nm] = n
        node_idx_by_name[nm] = ni

    world_pts: dict[str, list[tuple[float, float, float]]] = {}
    world_bb: dict[str, tuple[tuple[float, float, float], tuple[float, float, float]]] = {}
    for ni, n in enumerate(nodes):
        if "mesh" not in n:
            continue
        nm = n.get("name", f"<mesh_{ni}>")
        wm = get_wm(ni)
        pts: list[tuple[float, float, float]] = []
        for prim in meshes[n["mesh"]].get("primitives", []):
            pos_acc = prim.get("attributes", {}).get("POSITION")
            if pos_acc is not None:
                for p in _get_accessor_floats(gltf, bin_chunk, pos_acc, 3):
                    pts.append(_transform_pt(wm, p))
        if pts:
            world_pts[nm] = pts
            world_bb[nm] = _bbox(pts)

    # =====================================================================
    # CAT A — glTF 2.0 Spec & Export Hygiene
    # =====================================================================
    check("A_gltf_spec", "header_version_2", gltf.get("asset", {}).get("version") == "2.0")
    check("A_gltf_spec", "nodes_count_108", len(nodes) == 108, f"got {len(nodes)}")
    check("A_gltf_spec", "meshes_count_93", len(meshes) == 93, f"got {len(meshes)}")
    check("A_gltf_spec", "materials_count_15", len(mats) == 15, f"got {len(mats)}")
    check("A_gltf_spec", "images_count_ge_38", len(images) >= 38, f"got {len(images)}")
    check("A_gltf_spec", "no_duplicate_node_names", len(dup_names) == 0, f"{dup_names[:5]}")
    check("A_gltf_spec", "no_blender_001_suffix", len(dot_suffix_names) == 0, f"{dot_suffix_names[:5]}")

    bad_align = [bi for bi, bv in enumerate(bvs) if bv.get("byteOffset", 0) % 4 != 0]
    check("A_gltf_spec", "bufferViews_4byte_aligned", len(bad_align) == 0, f"bad={bad_align[:5]}")

    bad_minmax = [ai for ai, acc in enumerate(accessors)
                  if "POSITION" in str(ai) or False]  # checked properly below
    missing_pos_mm = []
    for m in meshes:
        for pr in m.get("primitives", []):
            pa = pr.get("attributes", {}).get("POSITION")
            if pa is not None:
                acc = accessors[pa]
                if "min" not in acc or "max" not in acc:
                    missing_pos_mm.append(pa)
    check("A_gltf_spec", "all_POSITION_have_minmax", len(missing_pos_mm) == 0, f"missing={len(missing_pos_mm)}")

    nan_accs = []
    for ai, acc in enumerate(accessors):
        if acc["componentType"] == 5126 and "bufferView" in acc:
            nc = {"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT2": 4, "MAT3": 9, "MAT4": 16}[acc["type"]]
            vals = _get_accessor_floats(gltf, bin_chunk, ai, nc)
            if any(not all(math.isfinite(x) for x in v) for v in vals):
                nan_accs.append(ai)
    check("A_gltf_spec", "zero_nan_inf_accessors", len(nan_accs) == 0, f"nan_accs={nan_accs[:5]}")

    bad_quats = []
    neg_scales = []
    for n in nodes:
        nm = n.get("name", "?")
        if "rotation" in n:
            qx, qy, qz, qw = n["rotation"]
            if abs(math.sqrt(qx*qx + qy*qy + qz*qz + qw*qw) - 1.0) > 1e-3:
                bad_quats.append(nm)
        if "scale" in n:
            if any(s < 0 for s in n["scale"]):
                neg_scales.append(nm)
    check("A_gltf_spec", "all_node_quaternions_unit", len(bad_quats) == 0, f"{bad_quats[:5]}")
    check("A_gltf_spec", "no_negative_node_scales", len(neg_scales) == 0, f"{neg_scales[:5]}")

    used_tex = set()
    neg_tc_slots = []
    for mat in mats:
        mn = mat.get("name", "?")
        pbr = mat.get("pbrMetallicRoughness", {})
        for k in ("baseColorTexture", "metallicRoughnessTexture"):
            if k in pbr:
                used_tex.add(pbr[k]["index"])
                tc = pbr[k].get("texCoord", 0)
                if tc < 0:
                    neg_tc_slots.append(f"{mn}.{k}={tc}")
        for k in ("normalTexture", "occlusionTexture", "emissiveTexture"):
            if k in mat:
                used_tex.add(mat[k]["index"])
                tc = mat[k].get("texCoord", 0)
                if tc < 0:
                    neg_tc_slots.append(f"{mn}.{k}={tc}")
    used_img = {textures[i]["source"] for i in used_tex if "source" in textures[i]}
    check("A_gltf_spec", "zero_unused_textures", len(used_tex) == len(textures), f"{len(used_tex)}/{len(textures)}")
    check("A_gltf_spec", "zero_unused_images", len(used_img) == len(images), f"{len(used_img)}/{len(images)}")
    check("A_gltf_spec", "zero_negative_texCoord_slots", len(neg_tc_slots) == 0,
          f"{len(neg_tc_slots)} invalid slots: {neg_tc_slots[:4]}")

    # Per-mesh UV + NORMAL + TANGENT + index bounds + unit normal checks (93 meshes!)
    node_for_mesh = {n["mesh"]: n.get("name", f"node_{i}") for i, n in enumerate(nodes) if "mesh" in n}
    missing_norm = []
    non_unit_norm = []
    bad_idx_meshes = []
    for mi, m in enumerate(meshes):
        nm = node_for_mesh.get(mi, f"mesh_{mi}")
        for pr in m.get("primitives", []):
            attrs = pr.get("attributes", {})
            midx = pr.get("material")
            mat = mats[midx] if midx is not None else {}
            pbr = mat.get("pbrMetallicRoughness", {})
            has_tex = ("baseColorTexture" in pbr or "metallicRoughnessTexture" in pbr or "normalTexture" in mat)
            if has_tex:
                check("A_mesh_uv", f"has_TEXCOORD_0:{nm}", "TEXCOORD_0" in attrs,
                      f"mat={mat.get('name')} missing TEXCOORD_0")
            if "NORMAL" not in attrs:
                missing_norm.append(nm)
            else:
                ns = _get_accessor_floats(gltf, bin_chunk, attrs["NORMAL"], 3)
                if any(abs(math.sqrt(x*x + y*y + z*z) - 1.0) > 1e-2 for x, y, z in ns):
                    non_unit_norm.append(nm)
            if "indices" in pr and "POSITION" in attrs:
                idx = _get_accessor_indices(gltf, bin_chunk, pr["indices"])
                pc = accessors[attrs["POSITION"]]["count"]
                if idx and max(idx) >= pc:
                    bad_idx_meshes.append(nm)
    check("A_gltf_spec", "all_meshes_have_NORMAL", len(missing_norm) == 0, f"{missing_norm[:5]}")
    check("A_gltf_spec", "all_normals_unit_length", len(non_unit_norm) == 0, f"{non_unit_norm[:5]}")
    check("A_gltf_spec", "all_indices_in_bounds", len(bad_idx_meshes) == 0, f"{bad_idx_meshes[:5]}")

    # Optional ease check --glb gate (normal dots, zero-length normals, ok)
    if ease_exe is not None and ease_exe.exists():
        cp = subprocess.run([str(ease_exe), "check", "--glb", str(glb_path), "--json"],
                            capture_output=True, text=True, timeout=60)
        try:
            ec = json.loads(cp.stdout)
            check("A_ease_gate", "ease_check_ok_true", bool(ec.get("ok")), f"ok={ec.get('ok')}")
            check("A_ease_gate", "bad_normal_dots_zero", ec.get("bad_normal_dots", -1) == 0,
                  f"got {ec.get('bad_normal_dots')}")
            check("A_ease_gate", "zero_length_normals_zero", ec.get("zero_length_normals", -1) == 0,
                  f"got {ec.get('zero_length_normals')}")
        except Exception as exc:
            check("A_ease_gate", "ease_check_json_valid", False, str(exc))

    # =====================================================================
    # CAT B — Scene Hierarchy & Child Counts
    # =====================================================================
    check("B_hierarchy", f"root_exists:{EXPECTED_ROOT}", EXPECTED_ROOT in node_by_name)
    for gname, expected_cnt in EXPECTED_GROUP_CHILDREN.items():
        gn = node_by_name.get(gname)
        actual = len(gn.get("children", [])) if gn else -1
        check("B_hierarchy", f"children_count:{gname}=={expected_cnt}", actual == expected_cnt, f"got {actual}")
    for spoke_i in range(1, 13):
        sn = f"front_wheel_spoke_{spoke_i}"
        check("B_hierarchy", f"exists:{sn}", sn in world_pts)

    # =====================================================================
    # CAT C — Grounding & Global Envelope
    # =====================================================================
    all_pts = [p for pts in world_pts.values() for p in pts]
    gbb = _bbox(all_pts)
    check("C_grounding", "global_minY_grounded", abs(gbb[0][1]) <= 0.004, f"minY={gbb[0][1]:.4f}")
    check("C_grounding", "global_maxY_0.735", abs(gbb[1][1] - 0.735) <= 0.020, f"maxY={gbb[1][1]:.4f}")
    check("C_grounding", "global_minX_-0.244", abs(gbb[0][0] + 0.244) <= 0.012, f"minX={gbb[0][0]:.4f}")
    check("C_grounding", "global_maxX_0.244", abs(gbb[1][0] - 0.244) <= 0.012, f"maxX={gbb[1][0]:.4f}")
    check("C_grounding", "global_minZ_-0.419", abs(gbb[0][2] + 0.419) <= 0.015, f"minZ={gbb[0][2]:.4f}")
    check("C_grounding", "global_maxZ_0.469", abs(gbb[1][2] - 0.469) <= 0.015, f"maxZ={gbb[1][2]:.4f}")
    for wn in ("front_wheel_tire", "rear_wheel_left_tire", "rear_wheel_right_tire"):
        bb = world_bb.get(wn)
        ok = bb is not None and abs(bb[0][1]) <= 0.004
        check("C_grounding", f"wheel_grounded:{wn}", ok, f"minY={bb[0][1]:.4f}" if bb else "missing")
    fsbb = world_bb.get("frame_spine")
    check("C_grounding", "frame_spine_above_ground_ge_0.095",
          fsbb is not None and fsbb[0][1] >= 0.095,
          f"minY={fsbb[0][1]:.4f}" if fsbb else "missing")

    # =====================================================================
    # CAT D — World BBox Dimensions & Orientations (glTF Y-up)
    # =====================================================================
    for pname, (esize, ecen, stol, ctol) in PART_BBOX_SPECS.items():
        bb = world_bb.get(pname)
        if bb is None:
            check("D_bbox", f"size_ok:{pname}", False, "missing")
            check("D_bbox", f"center_ok:{pname}", False, "missing")
            continue
        sz = _bsize(bb)
        cn = _bcenter(bb)
        s_ok = all(abs(sz[i] - esize[i]) <= stol for i in range(3))
        c_ok = all(abs(cn[i] - ecen[i]) <= ctol for i in range(3))
        check("D_bbox", f"size_ok:{pname}", s_ok,
              f"got=({sz[0]:.3f},{sz[1]:.3f},{sz[2]:.3f}) exp=({esize[0]:.3f},{esize[1]:.3f},{esize[2]:.3f})")
        check("D_bbox", f"center_ok:{pname}", c_ok,
              f"got=({cn[0]:.3f},{cn[1]:.3f},{cn[2]:.3f}) exp=({ecen[0]:.3f},{ecen[1]:.3f},{ecen[2]:.3f})")

    # =====================================================================
    # CAT E — Torus Cross-Section Roundness (catches sheared diagonal ribbons!)
    # =====================================================================
    for tname, (cx, cy, cz), major_r, minor_r in TORUS_WHEEL_SPECS:
        pts = world_pts.get(tname)
        if not pts:
            check("E_torus", f"round_tube:{tname}", False, "missing")
            check("E_torus", f"major_radius:{tname}", False, "missing")
            continue
        tube_rs = []
        maj_rs = []
        for x, y, z in pts:
            dy = y - cy
            dz = z - cz
            r_yz = math.sqrt(dy * dy + dz * dz)
            tube_r = math.sqrt((r_yz - major_r) ** 2 + (x - cx) ** 2)
            tube_rs.append(tube_r)
            maj_rs.append(r_yz)
        min_tr, max_tr = min(tube_rs), max(tube_rs)
        ratio = (max_tr - min_tr) / minor_r
        check("E_torus", f"round_tube:{tname}", ratio <= 0.15,
              f"tube_r=[{min_tr:.4f}..{max_tr:.4f}] exp={minor_r:.4f} spread={ratio:.2f}")
        mean_maj = sum(maj_rs) / len(maj_rs)
        check("E_torus", f"major_radius:{tname}", abs(mean_maj - major_r) <= 0.008,
              f"mean_maj={mean_maj:.4f} exp={major_r:.4f}")

    # =====================================================================
    # CAT F — Joint Connectivity & Contact Distances (3D AABB Gap)
    # =====================================================================
    for a_name, b_name, max_gap in JOINT_PAIRS:
        ba, bb = world_bb.get(a_name), world_bb.get(b_name)
        if not ba or not bb:
            check("F_joints", f"contact:{a_name}<->{b_name}", False, "missing mesh")
            continue
        d = _aabb_gap(ba, bb)
        check("F_joints", f"contact:{a_name}<->{b_name}", d <= max_gap,
              f"aabb_gap={d*1000:.2f}mm limit={max_gap*1000:.1f}mm")

    # =====================================================================
    # CAT G — Symmetry, Hardware Clearances, Spokes & Teardrop Sign
    # =====================================================================
    for l_name, r_name in MIRROR_PAIRS:
        lb, rb = world_bb.get(l_name), world_bb.get(r_name)
        if not lb or not rb:
            check("G_symmetry", f"mirror:{l_name}|{r_name}", False, "missing")
            continue
        lc, rc = _bcenter(lb), _bcenter(rb)
        ok = abs(lc[0] + rc[0]) <= 0.008 and abs(lc[1] - rc[1]) <= 0.008 and abs(lc[2] - rc[2]) <= 0.008
        check("G_symmetry", f"mirror:{l_name}|{r_name}", ok,
              f"L=({lc[0]:.3f},{lc[1]:.3f},{lc[2]:.3f}) R=({rc[0]:.3f},{rc[1]:.3f},{rc[2]:.3f})")

    # Law 3: rear washer & bolt head outside disc outer face (both sides)
    for side, sgn in (("left", -1.0), ("right", 1.0)):
        db = world_bb.get(f"rear_wheel_{side}_disc")
        wb = world_bb.get(f"rear_washer_{side}")
        bb = world_bb.get(f"rear_bolt_head_{side}")
        if db and wb and bb:
            disc_out = abs(db[0][0]) if sgn < 0 else abs(db[1][0])
            wash_in = abs(wb[1][0]) if sgn < 0 else abs(wb[0][0])
            wash_out = abs(wb[0][0]) if sgn < 0 else abs(wb[1][0])
            bolt_in = abs(bb[1][0]) if sgn < 0 else abs(bb[0][0])
            check("G_clearance", f"washer_outside_disc:{side}", wash_in >= disc_out - 0.004,
                  f"wash_in={wash_in:.4f} disc_out={disc_out:.4f}")
            check("G_clearance", f"bolt_outside_washer:{side}", bolt_in >= wash_out - 0.002,
                  f"bolt_in={bolt_in:.4f} wash_out={wash_out:.4f}")
        else:
            check("G_clearance", f"washer_outside_disc:{side}", False, "missing")
            check("G_clearance", f"bolt_outside_washer:{side}", False, "missing")

    # Law 4d: saddle teardrop nose (+Z front) narrower than rear (-Z)
    sp = world_pts.get("saddle_pan")
    if sp:
        zs = [p[2] for p in sp]
        zmid = 0.5 * (min(zs) + max(zs))
        zlen = max(zs) - min(zs)
        front_pts = [p for p in sp if p[2] > zmid + 0.25 * zlen]
        rear_pts = [p for p in sp if p[2] < zmid - 0.25 * zlen]
        fw = (max(p[0] for p in front_pts) - min(p[0] for p in front_pts)) if front_pts else 0.0
        rw = (max(p[0] for p in rear_pts) - min(p[0] for p in rear_pts)) if rear_pts else 0.0
        check("G_clearance", "saddle_teardrop_front_narrower", fw > 0 and rw > 0 and fw < rw * 0.85,
              f"front_w={fw:.4f} rear_w={rw:.4f}")
    else:
        check("G_clearance", "saddle_teardrop_front_narrower", False, "missing")

    # Opposing cranks 180 deg
    cl, cr, ax = world_bb.get("pedal_spindle_left"), world_bb.get("pedal_spindle_right"), world_bb.get("front_drive_axle")
    if cl and cr and ax:
        lc, rc, ac = _bcenter(cl), _bcenter(cr), _bcenter(ax)
        check("G_clearance", "cranks_opposing_vertical", (lc[1] < ac[1] - 0.03) and (rc[1] > ac[1] + 0.03),
              f"L.y={lc[1]:.3f} ax.y={ac[1]:.3f} R.y={rc[1]:.3f}")
        check("G_clearance", "cranks_opposing_fore_aft", (lc[2] < ac[2] - 0.03) and (rc[2] > ac[2] + 0.03),
              f"L.z={lc[2]:.3f} ax.z={ac[2]:.3f} R.z={rc[2]:.3f}")
    else:
        check("G_clearance", "cranks_opposing_vertical", False, "missing")
        check("G_clearance", "cranks_opposing_fore_aft", False, "missing")

    # Front wheel 12 radial spokes reach rim (>0.11m from axle) and hub (<0.03m)
    fw_c = (0.0, 0.165, 0.304)
    for si in range(1, 13):
        pts = world_pts.get(f"front_wheel_spoke_{si}")
        if not pts:
            check("G_spokes", f"radial_span:spoke_{si}", False, "missing")
            continue
        rs = [math.sqrt((p[1] - fw_c[1]) ** 2 + (p[2] - fw_c[2]) ** 2) for p in pts]
        check("G_spokes", f"radial_span:spoke_{si}", min(rs) <= 0.030 and max(rs) >= 0.108,
              f"r=[{min(rs):.3f}..{max(rs):.3f}]")

    # =====================================================================
    # CAT H — Materials, Texture Channels & Pixel Laws
    # =====================================================================
    mat_by_name = {m.get("name", ""): m for m in mats}

    def _img_pixels(tex_info: dict | None):
        if not tex_info:
            return 0, 0, []
        ti = tex_info["index"]
        src = textures[ti]["source"]
        im = images[src]
        bv = bvs[im["bufferView"]]
        raw_im = bin_chunk[bv.get("byteOffset", 0):bv.get("byteOffset", 0) + bv["byteLength"]]
        return _decode_png_rgba(raw_im)

    for mname, (exp_b, exp_m, exp_n, exp_alpha, exp_ds) in EXPECTED_MATERIALS.items():
        mat = mat_by_name.get(mname)
        if mat is None:
            check("H_materials", f"exists:{mname}", False, "missing")
            continue
        pbr = mat.get("pbrMetallicRoughness", {})
        hb = "baseColorTexture" in pbr
        hm = "metallicRoughnessTexture" in pbr
        hn = "normalTexture" in mat
        am = mat.get("alphaMode", "OPAQUE")
        ds = bool(mat.get("doubleSided", False))
        check("H_materials", f"tex_slots:{mname}",
              (hb == exp_b) and (not exp_m or hm) and (not exp_n or hn),
              f"got(b={hb},m={hm},n={hn}) exp(b={exp_b},m={exp_m},n={exp_n})")
        check("H_materials", f"alpha_ds:{mname}", am == exp_alpha and ds == exp_ds,
              f"alpha={am}/{exp_alpha} ds={ds}/{exp_ds}")

    # Semantic pixel laws on key textures
    fm = mat_by_name.get("TrikeFrame_classic")
    if fm and "baseColorTexture" in fm.get("pbrMetallicRoughness", {}):
        w, h, px = _img_pixels(fm["pbrMetallicRoughness"]["baseColorTexture"])
        mr = sum(p[0] for p in px) / len(px) if px else 0
        mg = sum(p[1] for p in px) / len(px) if px else 0
        check("H_pixels", "frame_nonblack_and_red_dominant", w >= 32 and mr > 40 and mr > mg * 1.3,
              f"{w}x{h} meanRGB=({mr:.1f},{mg:.1f})")
    else:
        check("H_pixels", "frame_nonblack_and_red_dominant", False, "missing")

    sm = mat_by_name.get("TrikeSaddle_classic")
    if sm and "baseColorTexture" in sm.get("pbrMetallicRoughness", {}):
        w, h, px = _img_pixels(sm["pbrMetallicRoughness"]["baseColorTexture"])
        mr = sum(p[0] for p in px) / len(px) if px else 0
        mb = sum(p[2] for p in px) / len(px) if px else 0
        check("H_pixels", "saddle_nonblack_and_blue_dominant", w >= 16 and mb > 40 and mb > mr * 1.3,
              f"{w}x{h} meanRB=({mr:.1f},{mb:.1f})")
    else:
        check("H_pixels", "saddle_nonblack_and_blue_dominant", False, "missing")

    bm = mat_by_name.get("TrikeBadge_classic")
    if bm and "baseColorTexture" in bm.get("pbrMetallicRoughness", {}):
        w, h, px = _img_pixels(bm["pbrMetallicRoughness"]["baseColorTexture"])
        if px:
            corners = [px[0][3], px[w - 1][3], px[(h - 1) * w][3], px[h * w - 1][3]]
            center_a = px[(h // 2) * w + (w // 2)][3]
            check("H_pixels", "badge_corners_transparent", all(a < 20 for a in corners), f"corners={corners}")
            check("H_pixels", "badge_center_opaque", center_a > 200, f"center_a={center_a}")
        else:
            check("H_pixels", "badge_corners_transparent", False, "decode failed")
            check("H_pixels", "badge_center_opaque", False, "decode failed")
    else:
        check("H_pixels", "badge_corners_transparent", False, "missing")
        check("H_pixels", "badge_center_opaque", False, "missing")

    tm = mat_by_name.get("TrikeTire_classic")
    if tm and "baseColorTexture" in tm.get("pbrMetallicRoughness", {}):
        w, h, px = _img_pixels(tm["pbrMetallicRoughness"]["baseColorTexture"])
        if px:
            # Measure max contrast across rows (orientation-agnostic for UV crown row)
            best_row_contrast = 0.0
            for y in range(0, h, max(1, h // 64)):
                row = px[y * w:(y + 1) * w]
                r_vals = [p[0] for p in row]
                c = (max(r_vals) - min(r_vals)) / 255.0
                if c > best_row_contrast:
                    best_row_contrast = c
            check("H_pixels", "tire_tread_albedo_contrast_ge_0.05", best_row_contrast >= 0.05,
                  f"{w}x{h} max_row_contrast={best_row_contrast:.4f}")
        else:
            check("H_pixels", "tire_tread_albedo_contrast_ge_0.05", False, "decode failed")
    else:
        check("H_pixels", "tire_tread_albedo_contrast_ge_0.05", False, "missing")

    total_pass = sum(1 for r in results if r["pass"])
    total_fail = len(results) - total_pass
    return {
        "glb": str(glb_path),
        "total": len(results),
        "passed": total_pass,
        "failed": total_fail,
        "categories": {k: {"passed": v[0], "failed": v[1]} for k, v in sorted(cat_stats.items())},
        "failures": [r for r in results if not r["pass"]],
    }


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--glb", required=True)
    ap.add_argument("--ease-exe", default="")
    ap.add_argument("--json-out", default="")
    args = ap.parse_args()

    ease_exe = pathlib.Path(args.ease_exe) if args.ease_exe else None
    rep = run_suite(pathlib.Path(args.glb), ease_exe=ease_exe)

    print(f"CONSTRUCTION TEST SUITE: {rep['passed']}/{rep['total']} PASS, {rep['failed']} FAIL  ({rep['glb']})")
    for cat, st in rep["categories"].items():
        status = "OK" if st["failed"] == 0 else "FAIL"
        print(f"  [{status:4s}] {cat:14s}: {st['passed']:3d} pass / {st['failed']:3d} fail")
    if rep["failures"]:
        print(f"\nFirst 30 failures ({len(rep['failures'])} total):")
        for f in rep["failures"][:30]:
            print(f"  FAIL [{f['cat']}] {f['name']}  ({f['detail']})")
    if args.json_out:
        pathlib.Path(args.json_out).write_text(json.dumps(rep, indent=2), encoding="utf-8")
    return 0 if rep["failed"] == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
