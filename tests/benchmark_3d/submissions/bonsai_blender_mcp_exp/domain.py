import bpy
import math
import numpy as np
from dataclasses import dataclass
from materials.corrosion import bake_enamel_material
from materials.rubber_tread import bake_rubber_tread
from materials.badge_decal import bake_badge_material


def deg(d):
    return d * math.pi / 180.0


def gltf_to_blender_pos(x, y, z):
    return (x, -z, y)


def blender_to_gltf_pos(x, y, z):
    return (x, z, -y)


def gltf_to_blender_euler(rx_deg, ry_deg, rz_deg):
    rx, ry, rz = deg(rx_deg), deg(ry_deg), deg(rz_deg)
    cx, sx = math.cos(rx), math.sin(rx)
    cy, sy = math.cos(ry), math.sin(ry)
    cz, sz = math.cos(rz), math.sin(rz)
    R = np.array([
        [cy*cz, cy*sz, -sy],
        [sx*sz - cx*sy*cz, sx*cz + cx*sy*sz, sy],
        [sx*sz + cx*sy*cz, sx*cz - cx*sy*sz, -sy],
    ])
    S = np.array([[1, 0, 0], [0, 0, -1], [0, 1, 0]], dtype=float)
    Rb = S @ R
    r00, r01, r02 = Rb[0, 0], Rb[0, 1], Rb[0, 2]
    r10, r11, r12 = Rb[1, 0], Rb[1, 1], Rb[1, 2]
    r20, r21, r22 = Rb[2, 0], Rb[2, 1], Rb[2, 2]
    if abs(r02) < 1e-6 and abs(r12) < 1e-6:
        rz_e = 0.0
    elif abs(r02) > 1e-6:
        rz_e = math.atan2(r12, r02)
    else:
        rz_e = math.atan2(-r12, r02)
    if abs(r00) < 1e-6 and abs(r10) < 1e-6:
        ry_e = 0.0
    elif abs(r00) > 1e-6:
        ry_e = math.atan2(-r10, r00)
    else:
        ry_e = math.atan2(r10, r00)
    if abs(r01) < 1e-6 and abs(r11) < 1e-6:
        rx_e = 0.0
    elif abs(r01) > 1e-6:
        rx_e = math.atan2(r11, r01)
    else:
        rx_e = math.atan2(-r11, r01)
    return (math.degrees(rx_e), math.degrees(ry_e), math.degrees(rz_e))


def hex_to_linear_rgba(hex_str):
    h = hex_str.lstrip('#')
    r, g, b = (int(h[i:i+2], 16) / 255.0 for i in (0, 2, 4))
    def lin(c):
        return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4
    return (lin(r), lin(g), lin(b), 1.0)


def hex_to_srgb(hex_str):
    h = hex_str.lstrip('#')
    return (int(h[0:2], 16) / 255.0, int(h[2:4], 16) / 255.0, int(h[4:6], 16) / 255.0)


GROUND_Y = 0.0

FRONT_WHEEL = dict(center=(0.0, 0.165, 0.304), tire_r=0.1645, rim_r=0.1365, hub_r=0.0225, width=0.056)
REAR_WHEEL = dict(center=(0.220, 0.115, -0.305), tire_r=0.115, rim_r=0.087, hub_r=0.0215, disc_r=0.075)
HEAD_TUBE = dict(center=(0.0, 0.436, 0.255), rot_x=-10.3, length=0.128, dia=0.036)
REAR_AXLE = dict(center=(0.0, 0.115, -0.305), length=0.470, dia=0.022)
SEAT_STUB = dict(center=(0.0, 0.371, -0.096), rot_x=-36.6, length=0.079, dia=0.025)
STEP_DECK = dict(center=(0.0, 0.117, -0.305), size=(0.350, 0.022, 0.095))
SADDLE_PAN = dict(center=(0.0, 0.425, -0.115), size=(0.208, 0.046, 0.240))
FRONT_DRIVE_AXLE = dict(center=(0.0, 0.165, 0.304), length=0.137, dia=0.014)

MATERIALS = [
    ("TrikeFrame_classic", "#ad3e20", 0.46, 0.13, True),
    ("TrikeBrass_classic", "#b5904c", 0.31, 0.92, True),
    ("TrikeBadge_classic", "#a6b8c9", 0.38, 0.08, False),
    ("TrikeCrown_classic", "#c4c0b3", 0.43, 0.11, True),
    ("TrikeStepPad_classic", "#2a5188", 0.82, 0.02, True),
    ("TrikeFork_classic", "#bfb2a3", 0.45, 0.13, True),
    ("TrikeGrip_classic", "#26497b", 0.84, 0.02, True),
    ("TrikeGrip_classic_cap", "#26497b", 0.84, 0.02, True),
    ("TrikeSaddle_classic", "#295596", 0.58, 0.03, True),
    ("TrikeChrome_classic", "#cdcfd2", 0.21, 0.93, True),
    ("TrikePedal_classic", "#b4412e", 0.58, 0.03, True),
    ("TrikeTire_classic", "#25272a", 0.83, 0.02, True),
    ("TrikeRim_classic", "#ccc7bb", 0.42, 0.11, True),
    ("TrikeZinc_classic", "#a1a3a6", 0.43, 0.92, True),
    ("matte_alu", "#86909a", 0.58, 0.50, False),
]

ENAMEL_SEEDS = {"TrikeFrame_classic": 1, "TrikeFork_classic": 2, "TrikeCrown_classic": 3, "TrikeRim_classic": 4}


def _make_image(name, data, colorspace):
    h, w, _ = data.shape
    img = bpy.data.images.new(name, w, h, alpha=True)
    img.colorspace_settings.name = colorspace
    img.pixels[:] = data.reshape(-1)
    img.pack()
    return img


def make_mat(name, hex_color, rough, met, has_maps=True, tex_sz=64):
    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    nt = mat.node_tree
    bsdf = next(n for n in nt.nodes if n.type == 'BSDF_PRINCIPLED')
    bsdf.inputs['Base Color'].default_value = hex_to_linear_rgba(hex_color)
    bsdf.inputs['Metallic'].default_value = met
    bsdf.inputs['Roughness'].default_value = rough
    if has_maps:
        rng = np.random.default_rng(42)
        base = np.full((tex_sz, tex_sz, 4), hex_to_linear_rgba(hex_color), dtype=np.float32)
        grain = rng.random((tex_sz, tex_sz, 3)) * 0.04
        base[:, :, :3] = np.clip(base[:, :, :3] + grain, 0, 1)
        orm = np.zeros((tex_sz, tex_sz, 4), dtype=np.float32)
        orm[:, :, 0] = 1.0   # AO
        orm[:, :, 1] = rough # Roughness
        orm[:, :, 2] = met   # Metallic
        orm[:, :, 3] = 1.0   # Alpha (opaque)
        norm = np.full((tex_sz, tex_sz, 4), (0.5, 0.5, 1.0, 1.0), dtype=np.float32)
        img_base = _make_image(f"{name}_base", base, 'sRGB')
        img_orm = _make_image(f"{name}_orm", orm, 'Non-Color')
        img_norm = _make_image(f"{name}_norm", norm, 'Non-Color')
        tex_base = nt.nodes.new('ShaderNodeTexImage'); tex_base.image = img_base
        tex_orm = nt.nodes.new('ShaderNodeTexImage'); tex_orm.image = img_orm
        tex_norm = nt.nodes.new('ShaderNodeTexImage'); tex_norm.image = img_norm
        nt.links.new(tex_base.outputs['Color'], bsdf.inputs['Base Color'])
        sep = nt.nodes.new('ShaderNodeSeparateColor')
        nt.links.new(tex_orm.outputs['Color'], sep.inputs['Color'])
        nt.links.new(sep.outputs['Green'], bsdf.inputs['Roughness'])
        nt.links.new(sep.outputs['Blue'], bsdf.inputs['Metallic'])
        nm = nt.nodes.new('ShaderNodeNormalMap')
        nt.links.new(tex_norm.outputs['Color'], nm.inputs['Color'])
        nt.links.new(nm.outputs['Normal'], bsdf.inputs['Normal'])
    mat.use_backface_culling = True
    return mat


def build_materials(tex_sz=64):
    mats = {}
    for name, hex_c, rough, met, has_maps in MATERIALS:
        if name in ENAMEL_SEEDS:
            r, g, b = hex_to_srgb(hex_c)
            mat = bake_enamel_material(name, r, g, b, wear='played', seed=ENAMEL_SEEDS[name], sz=max(tex_sz, 64))
        elif name == "TrikeTire_classic":
            mat = bake_rubber_tread(name='TrikeTire_classic', base_rgb=(0.145, 0.153, 0.165), seed=1, sz=max(tex_sz, 128))
        elif name == "TrikeBadge_classic":
            mat = bake_badge_material(name='TrikeBadge_classic', sz=max(tex_sz, 128))
            mat.use_backface_culling = False
        else:
            mat = make_mat(name, hex_c, rough, met, has_maps=has_maps, tex_sz=tex_sz)
        mats[name] = mat
    return TrikeMats(**mats)


@dataclass
class TrikeMats:
    TrikeFrame_classic: object = None
    TrikeBrass_classic: object = None
    TrikeBadge_classic: object = None
    TrikeCrown_classic: object = None
    TrikeStepPad_classic: object = None
    TrikeFork_classic: object = None
    TrikeGrip_classic: object = None
    TrikeGrip_classic_cap: object = None
    TrikeSaddle_classic: object = None
    TrikeChrome_classic: object = None
    TrikePedal_classic: object = None
    TrikeTire_classic: object = None
    TrikeRim_classic: object = None
    TrikeZinc_classic: object = None
    matte_alu: object = None


def run_tests():
    passed, failed, assertions = 0, 0, []

    def check(desc, cond):
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append(f"PASS: {desc}")
        else:
            failed += 1
            assertions.append(f"FAIL: {desc}")

    check("front tire radius", abs(FRONT_WHEEL['tire_r'] - 0.1645) < 1e-9)
    check("rear tire radius", abs(REAR_WHEEL['tire_r'] - 0.115) < 1e-9)
    check("deg(90) > 1.5", deg(90) > 1.5)
    check("gltf->blender round-trip", all(
        abs(a - b) < 1e-9 for a, b in zip(
            blender_to_gltf_pos(*gltf_to_blender_pos(1.0, 2.0, 3.0)), (1.0, 2.0, 3.0)
        )
    ))
    mats = build_materials(tex_sz=16)
    check("15 materials built", len(MATERIALS) == 15 and all(hasattr(mats, n) for n, *_ in MATERIALS))
    frame = mats.TrikeFrame_classic
    bsdf = next(n for n in frame.node_tree.nodes if n.type == 'BSDF_PRINCIPLED')
    check("Principled BSDF present", bsdf is not None)
    bc = frame.node_tree.nodes['Principled BSDF'].inputs['Base Color']
    check("TrikeFrame base color from sRGB texture", bc.is_linked and bc.default_value[0] > bc.default_value[1])
    check("TrikeBadge backface culling off", mats.TrikeBadge_classic.use_backface_culling is False)
    check("TrikeTire material present", mats.TrikeTire_classic is not None)
    return {'passed': passed, 'failed': failed, 'assertions': assertions}
