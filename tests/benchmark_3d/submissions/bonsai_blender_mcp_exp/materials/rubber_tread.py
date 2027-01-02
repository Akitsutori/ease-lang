import math
import numpy as np
import bpy

N_LUGS = 28


def _noise(u, v, seed):
    s = float(seed)
    return (
        0.5 * np.sin(u * 13.0 + s * 1.7) * np.cos(v * 9.0 + s * 2.3)
        + 0.5 * np.sin(u * 7.0 - s * 3.1) * np.cos(v * 13.0 + s * 0.9)
    ) / 2.0


def tread_height(u, v, seed=1):
    u = np.asarray(u, dtype=np.float64)
    v = np.asarray(v, dtype=np.float64)
    t = (u * N_LUGS) % 1.0
    rib = 1.0 - abs(t - 0.5) * 2.0
    chevron = 0.5 * (1.0 - abs(((u * N_LUGS) % 1.0) - 0.5))
    pattern = 0.75 * rib + 0.25 * chevron
    crown = np.exp(-((v - 0.5) ** 2) / (2.0 * 0.12 ** 2))
    noise = _noise(u, v, seed) * 0.05 * crown
    height = 0.5 + (pattern - 0.5) * crown + noise
    return np.clip(height, 0.0, 1.0)


def _make_image(name, sz, arr, colorspace):
    img = bpy.data.images.new(name, width=sz, height=sz, alpha=True)
    img.colorspace_settings.name = colorspace
    img.pixels.foreach_set(arr.ravel().astype(np.float32))
    img.pack()
    return img


def bake_rubber_tread(name='TrikeTire_classic', base_rgb=(0.145, 0.153, 0.165), seed=1, sz=128):
    u = np.linspace(0.0, 1.0, sz, endpoint=False)
    v = np.linspace(0.0, 1.0, sz, endpoint=False)
    uu, vv = np.meshgrid(u, v, indexing='xy')
    h = tread_height(uu, vv, seed)

    base = np.zeros((sz, sz, 4), dtype=np.float32)
    for c in range(3):
        base[:, :, c] = base_rgb[c] + 0.08 * h - 0.04 * (1.0 - h)
    base[:, :, 3] = 1.0

    orm = np.zeros((sz, sz, 4), dtype=np.float32)
    orm[:, :, 0] = 1.0
    orm[:, :, 1] = 0.83
    orm[:, :, 2] = 0.02
    orm[:, :, 3] = 1.0

    norm = np.full((sz, sz, 4), 0.5, dtype=np.float32)
    norm[:, :, 0] = 0.5 + (h - 0.5) * 0.35
    norm[:, :, 1] = 0.5
    norm[:, :, 2] = 1.0

    img_base = _make_image(name + '_base', sz, base, 'sRGB')
    img_orm = _make_image(name + '_orm', sz, orm, 'Non-Color')
    img_norm = _make_image(name + '_norm', sz, norm, 'Non-Color')

    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    out = nt.nodes.new('ShaderNodeOutputMaterial')
    out.location = (600, 0)
    bsdf = nt.nodes.new('ShaderNodeBsdfPrincipled')
    bsdf.location = (300, 0)
    nt.links.new(bsdf.outputs['BSDF'], out.inputs['Surface'])

    img_node = nt.nodes.new('ShaderNodeTexImage')
    img_node.location = (-100, 200)
    img_node.image = img_base
    nt.links.new(img_node.outputs['Color'], bsdf.inputs['Base Color'])

    orm_node = nt.nodes.new('ShaderNodeTexImage')
    orm_node.location = (-100, 0)
    orm_node.image = img_orm
    sep = nt.nodes.new('ShaderNodeSeparateColor')
    sep.location = (100, 0)
    nt.links.new(orm_node.outputs['Color'], sep.inputs['Color'])
    nt.links.new(sep.outputs['Green'], bsdf.inputs['Roughness'])
    nt.links.new(sep.outputs['Blue'], bsdf.inputs['Metallic'])

    norm_node = nt.nodes.new('ShaderNodeTexImage')
    norm_node.location = (-100, -200)
    norm_node.image = img_norm
    nmap = nt.nodes.new('ShaderNodeNormalMap')
    nmap.location = (100, -200)
    nmap.inputs['Strength'].default_value = 5.5
    nt.links.new(norm_node.outputs['Color'], nmap.inputs['Color'])
    nt.links.new(nmap.outputs['Normal'], bsdf.inputs['Normal'])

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
            assertions.append('PASS: ' + msg)
        else:
            failed += 1
            assertions.append('FAIL: ' + msg)

    u = np.linspace(0.0, 1.0, 1000, endpoint=False)
    crown = tread_height(u, 0.5, seed=1)
    wall = tread_height(u, 0.05, seed=1)
    check(crown.max() - crown.min() >= 0.65, 'crown_delta >= 0.65')
    check(wall.max() - wall.min() <= 0.10, 'wall_delta <= 0.10')

    h1 = tread_height(u, 0.5, seed=1)
    h5 = tread_height(u, 0.5, seed=5)
    check(np.any(np.abs(h1 - h5) > 1e-6), 'seed=1 vs seed=5 distinct')

    mat = bake_rubber_tread(name='TrikeTire_classic', seed=1, sz=128)
    tex_nodes = [n for n in mat.node_tree.nodes if n.type == 'TEX_IMAGE']
    check(len(tex_nodes) == 3, '3 TEX_IMAGE nodes')
    base_img = [n for n in tex_nodes if n.image.name.endswith('_base')][0].image
    arr = np.array(base_img.pixels, dtype=np.float32).reshape(128, 128, 4)
    check(arr.max() > 0.05, 'base image not solid black')
    crown_row = arr[64, :, :3]
    contrast = float(crown_row.max() - crown_row.min())
    check(contrast >= 0.085, 'crown albedo contrast >= 0.085')

    return {'passed': passed, 'failed': failed, 'assertions': assertions}
