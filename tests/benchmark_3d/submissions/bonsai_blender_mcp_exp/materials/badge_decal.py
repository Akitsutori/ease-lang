"""materials/badge_decal.py — procedural vintage tricycle badge (alpha-mask)."""
import numpy as np
import bpy

RIM = np.array([0.09, 0.13, 0.30])    # dark blue
CREAM = np.array([0.93, 0.88, 0.74])  # cream
DIGIT = np.array([0.10, 0.14, 0.30])  # dark blue digit


def _digit_mask(X, Y):
    stem = (np.abs(X) <= 0.055) & (Y >= -0.16) & (Y <= 0.16)
    top = (np.abs(X) <= 0.11) & (Y >= 0.10) & (Y <= 0.16)
    foot = (np.abs(X) <= 0.13) & (Y >= -0.16) & (Y <= -0.10)
    return stem | top | foot


def badge_rgba(sz=128):
    x = (np.arange(sz) - sz / 2 + 0.5) / sz
    X, Y = np.meshgrid(x, x, indexing='xy')
    r = np.hypot(X, Y)
    rim = ((r >= 0.36) & (r <= 0.45))[..., None]
    color = np.where(rim, RIM, CREAM)
    digit = _digit_mask(X, Y)[..., None]
    color = np.where(digit, DIGIT, color)
    alpha = np.where(r <= 0.45, 1.0, np.where(r > 0.46, 0.0, (0.46 - r) / 0.01))
    rgba = np.empty((sz, sz, 4), dtype=np.float32)
    rgba[..., :3] = color.astype(np.float32)
    rgba[..., 3] = alpha.astype(np.float32)
    return rgba


def bake_badge_material(name='TrikeBadge_classic', sz=128):
    img = bpy.data.images.new(name + '_rgba', width=sz, height=sz, alpha=True)
    img.colorspace_settings.name = 'sRGB'
    img.pixels.foreach_set(badge_rgba(sz).ravel().astype(np.float32))
    img.pack()
    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    out = nt.nodes.new('ShaderNodeOutputMaterial')
    bsdf = nt.nodes.new('ShaderNodeBsdfPrincipled')
    tex = nt.nodes.new('ShaderNodeTexImage')
    tex.name = img.name
    tex.image = img
    tex.location = (-300, 0)
    bsdf.location = (0, 0)
    out.location = (300, 0)
    nt.links.new(tex.outputs['Color'], bsdf.inputs['Base Color'])
    # Force glTF alphaMode='MASK': threshold alpha > 0.5 via math node.
    math_node = nt.nodes.new('ShaderNodeMath')
    math_node.operation = 'GREATER_THAN'
    math_node.inputs[1].default_value = 0.5
    math_node.location = (-100, -150)
    nt.links.new(tex.outputs['Alpha'], math_node.inputs[0])
    nt.links.new(math_node.outputs['Value'], bsdf.inputs['Alpha'])
    nt.links.new(bsdf.outputs['BSDF'], out.inputs['Surface'])
    mat.use_backface_culling = False
    return mat


def run_tests():
    checks = []
    rgba = badge_rgba(128)
    checks.append(('shape', rgba.shape == (128, 128, 4) and rgba.dtype == np.float32))
    checks.append(('corner_alpha', float(rgba[0, 0, 3]) == 0.0))
    checks.append(('corner_not_black', float(rgba[0, 0, :3].max()) > 0.05))
    checks.append(('center_alpha', float(rgba[64, 64, 3]) == 1.0))
    x = (np.arange(128) - 63.5) / 128
    X, Y = np.meshgrid(x, x, indexing='xy')
    m = _digit_mask(X, Y)
    checks.append(('digit_present', bool(m.sum() > 100)))
    checks.append(('digit_contrast', float(np.abs(rgba[m, :3] - CREAM).max()) > 0.3))
    mat = bake_badge_material()
    tex_nodes = [n for n in mat.node_tree.nodes if n.type == 'TEX_IMAGE']
    checks.append(('one_tex_image', len(tex_nodes) == 1))
    bsdf = [n for n in mat.node_tree.nodes if n.type == 'BSDF_PRINCIPLED'][0]
    links = set(l.from_node.name for l in mat.node_tree.links if l.to_node == bsdf)
    checks.append(('linked_bc_alpha', 'TrikeBadge_classic_rgba' in links))
    checks.append(('backface_culling', mat.use_backface_culling is False))
    math_nodes = [n for n in mat.node_tree.nodes if n.type == 'MATH' and n.operation == 'GREATER_THAN']
    checks.append(('alpha_math_node', len(math_nodes) == 1))
    mn = math_nodes[0] if math_nodes else None
    alpha_links = [l for l in mat.node_tree.links if l.to_node == bsdf and l.to_socket.name == 'Alpha']
    checks.append(('alpha_from_math', len(alpha_links) == 1 and alpha_links[0].from_node == mn))
    math_in = [l for l in mat.node_tree.links if mn and l.to_node == mn and l.to_socket.name == 'Value']
    checks.append(('math_from_tex_alpha', len(math_in) == 1 and math_in[0].from_node == tex_nodes[0] and math_in[0].from_socket.name == 'Alpha'))
    checks.append(('math_threshold', mn is not None and mn.inputs[1].default_value == 0.5))
    failed = [c for c, ok in checks if not ok]
    return {'passed': len(checks) - len(failed), 'failed': len(failed), 'assertions': failed}
