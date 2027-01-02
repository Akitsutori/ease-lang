"""Smoke test for Blender 5.3.1 portable: verifies bpy, bmesh, numpy, Principled BSDF,
ORM metallic-roughness packing, normal map node, Y-up glTF 2.0 export, and clean normals.
Never calls read_factory_settings().
"""
from __future__ import annotations

import json
import math
import sys
from pathlib import Path

import bmesh
import bpy
import numpy as np


def gltf_to_blender_pos(x: float, y: float, z: float) -> tuple[float, float, float]:
    return (x, -z, y)


def blender_to_gltf_pos(x: float, y: float, z: float) -> tuple[float, float, float]:
    return (x, z, -y)


def clear_scene_safe() -> None:
    for obj in list(bpy.data.objects):
        bpy.data.objects.remove(obj, do_unlink=True)
    for mesh in list(bpy.data.meshes):
        bpy.data.meshes.remove(mesh, do_unlink=True)
    for mat in list(bpy.data.materials):
        bpy.data.materials.remove(mat, do_unlink=True)
    for img in list(bpy.data.images):
        bpy.data.images.remove(img, do_unlink=True)


def make_test_image(name: str, rgba: np.ndarray, colorspace: str) -> bpy.types.Image:
    h, w, _ = rgba.shape
    img = bpy.data.images.new(name=name, width=w, height=h, alpha=True, float_buffer=False)
    img.colorspace_settings.name = colorspace
    img.pixels.foreach_set(rgba.ravel().astype(np.float32))
    img.pack()
    return img


def make_pbr_mat(name: str, hex_rgb: tuple[float, float, float], rough: float, met: float) -> bpy.types.Material:
    mat = bpy.data.materials.new(name=name)
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    bsdf = nt.nodes.new("ShaderNodeBsdfPrincipled")
    nt.links.new(bsdf.outputs["BSDF"], out.inputs["Surface"])

    # 32x32 procedural test textures (Base, ORM, Normal)
    sz = 32
    yy, xx = np.mgrid[0:sz, 0:sz].astype(np.float32) / float(sz)
    wave = 0.5 + 0.5 * np.sin(2.0 * math.pi * xx * 4.0) * np.cos(2.0 * math.pi * yy * 4.0)

    base = np.ones((sz, sz, 4), dtype=np.float32)
    base[..., 0] = np.clip(hex_rgb[0] * (0.85 + 0.15 * wave), 0.0, 1.0)
    base[..., 1] = np.clip(hex_rgb[1] * (0.85 + 0.15 * wave), 0.0, 1.0)
    base[..., 2] = np.clip(hex_rgb[2] * (0.85 + 0.15 * wave), 0.0, 1.0)
    tex_base = nt.nodes.new("ShaderNodeTexImage")
    tex_base.image = make_test_image(f"{name}_base", base, "sRGB")
    nt.links.new(tex_base.outputs["Color"], bsdf.inputs["Base Color"])

    orm = np.ones((sz, sz, 4), dtype=np.float32)
    orm[..., 0] = 1.0
    orm[..., 1] = np.clip(rough + (wave - 0.5) * 0.1, 0.0, 1.0)
    orm[..., 2] = met
    tex_orm = nt.nodes.new("ShaderNodeTexImage")
    tex_orm.image = make_test_image(f"{name}_orm", orm, "Non-Color")
    sep = nt.nodes.new("ShaderNodeSeparateColor")
    nt.links.new(tex_orm.outputs["Color"], sep.inputs["Color"])
    nt.links.new(sep.outputs["Green"], bsdf.inputs["Roughness"])
    nt.links.new(sep.outputs["Blue"], bsdf.inputs["Metallic"])

    norm = np.ones((sz, sz, 4), dtype=np.float32)
    nx = 0.15 * np.cos(2.0 * math.pi * xx * 4.0)
    ny = -0.15 * np.sin(2.0 * math.pi * yy * 4.0)
    nz = np.sqrt(np.clip(1.0 - nx * nx - ny * ny, 0.0, 1.0))
    norm[..., 0] = nx * 0.5 + 0.5
    norm[..., 1] = ny * 0.5 + 0.5
    norm[..., 2] = nz * 0.5 + 0.5
    tex_norm = nt.nodes.new("ShaderNodeTexImage")
    tex_norm.image = make_test_image(f"{name}_norm", norm, "Non-Color")
    nmap = nt.nodes.new("ShaderNodeNormalMap")
    nt.links.new(tex_norm.outputs["Color"], nmap.inputs["Color"])
    nt.links.new(nmap.outputs["Normal"], bsdf.inputs["Normal"])
    return mat


def main() -> None:
    out_path = Path(sys.argv[-1])
    out_path.parent.mkdir(parents=True, exist_ok=True)

    # Round-trip axis check
    sample = (0.220, 0.115, -0.305)
    assert blender_to_gltf_pos(*gltf_to_blender_pos(*sample)) == sample

    clear_scene_safe()
    root = bpy.data.objects.new("smoke_root", None)
    bpy.context.scene.collection.objects.link(root)

    # Grounded cylinder wheel-like test part (radius 0.115 m, center y=0.115 -> minY=0.0 in glTF)
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=32, radius1=0.115, radius2=0.115, depth=0.046)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new("smoke_wheel_mesh")
    bm.to_mesh(mesh)
    bm.free()
    # Add planar UV layer so glTF exports UVs + normal map cleanly
    uv_layer = mesh.uv_layers.new(name="UVMap")
    for poly in mesh.polygons:
        for li in poly.loop_indices:
            v = mesh.vertices[mesh.loops[li].vertex_index].co
            uv_layer.data[li].uv = (v.x * 4.0 + 0.5, v.y * 4.0 + 0.5)

    obj = bpy.data.objects.new("smoke_wheel", mesh)
    obj.parent = root
    obj.rotation_euler = (0.0, math.pi / 2.0, 0.0)
    obj.location = gltf_to_blender_pos(0.0, 0.115, 0.0)
    obj.data.materials.append(make_pbr_mat("TrikeFrame_smoke", (0.678, 0.243, 0.125), 0.46, 0.13))
    bpy.context.scene.collection.objects.link(obj)

    bpy.ops.export_scene.gltf(
        filepath=str(out_path),
        export_format="GLB",
        export_yup=True,
        export_apply=True,
        export_texcoords=True,
        export_normals=True,
        export_materials="EXPORT",
    )

    info = {
        "blender_version": bpy.app.version_string,
        "python_version": sys.version,
        "numpy_version": np.__version__,
        "glb_path": str(out_path),
        "glb_bytes": out_path.stat().st_size,
        "objects": [o.name for o in bpy.data.objects],
        "axis_roundtrip_ok": True,
    }
    print("SMOKE_OK " + json.dumps(info))


if __name__ == "__main__":
    main()
