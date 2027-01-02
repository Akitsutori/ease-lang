"""main.py — build & export kids_tricycle_classic_game.glb (Stufe 1 v1_solid)."""
import os
from pathlib import Path

import bpy
from mathutils import Vector

from domain import build_materials
from parts.wheels import build_front_wheel, build_rear_wheel
from parts.frame import build_frame_assembly
from parts.fork_handlebar import build_fork_handlebar_assembly
from parts.saddle import build_saddle_assembly
from parts.drivetrain import build_drivetrain_assembly

ASSEMBLIES = [
    ('frame_assembly', lambda mats: build_frame_assembly(mats)),
    ('fork_handlebar_assembly', lambda mats: build_fork_handlebar_assembly(mats)),
    ('saddle_assembly', lambda mats: build_saddle_assembly(mats)),
    ('drivetrain_assembly', lambda mats: build_drivetrain_assembly(mats)),
    ('front_wheel', lambda mats: build_front_wheel(mats)),
    ('rear_wheel_left', lambda mats: build_rear_wheel(mats, 'left')),
    ('rear_wheel_right', lambda mats: build_rear_wheel(mats, 'right')),
]


def clear_scene_safe():
    for obj in list(bpy.data.objects):
        bpy.data.objects.remove(obj, do_unlink=True)
    for coll in list(bpy.data.collections):
        bpy.data.collections.remove(coll)
    for mesh in list(bpy.data.meshes):
        bpy.data.meshes.remove(mesh)
    for mat in list(bpy.data.materials):
        bpy.data.materials.remove(mat)
    for img in list(bpy.data.images):
        bpy.data.images.remove(img)


def build_scene(tex_sz=64):
    clear_scene_safe()
    mats = build_materials(tex_sz=tex_sz)
    root = bpy.data.objects.new('kids_tricycle_classic', None)
    bpy.context.scene.collection.objects.link(root)
    for name, builder in ASSEMBLIES:
        child = builder(mats)
        if child.name != name:
            child.name = name
        child.parent = root
    bpy.context.view_layer.update()
    return root


def export_glb(out_path, tex_sz=64):
    build_scene(tex_sz)
    bpy.context.view_layer.update()
    out_path = Path(out_path)
    if out_path.parent and not out_path.parent.exists():
        out_path.parent.mkdir(parents=True, exist_ok=True)
    bpy.ops.export_scene.gltf(
        filepath=str(out_path),
        export_format='GLB',
        export_yup=True,
        export_apply=True,
        export_texcoords=True,
        export_normals=True,
        export_materials='EXPORT',
    )
    return os.path.getsize(out_path)


def _world_min_z():
    bpy.context.view_layer.update()
    min_z = float('inf')
    for obj in bpy.data.objects:
        if obj.type != 'MESH' or not obj.data:
            continue
        for v in obj.data.vertices:
            z = (obj.matrix_world @ Vector(v.co)).z
            if z < min_z:
                min_z = z
    return min_z


def run_tests():
    passed, failed, assertions = 0, 0, []

    def check(name, cond, detail=''):
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append(f'PASS: {name}')
        else:
            failed += 1
            assertions.append(f'FAIL: {name} {detail}')

    out_path = Path(__file__).resolve().parent / 'bonsai_blender_game_v1_solid.glb'
    size = export_glb(out_path, tex_sz=64)

    root = bpy.data.objects.get('kids_tricycle_classic')
    check('root exists', root is not None)
    if root is not None:
        check('root has 7 direct children', len(root.children) == 7,
              f'(got {len(root.children)})')
    total = len(bpy.data.objects)
    check('total objects == 108', total == 108, f'(got {total})')

    check('exported file exists', out_path.exists())
    check('size > 10000 bytes', size > 10000, f'(got {size})')
    if out_path.exists():
        with open(out_path, 'rb') as f:
            check('glTF magic bytes', f.read(4) == b'glTF')

    min_z = _world_min_z()
    check('ground minY ~ 0.0 (±0.005)', abs(min_z) <= 0.005, f'(got {min_z:.6f})')

    return {'passed': passed, 'failed': failed, 'assertions': assertions}
