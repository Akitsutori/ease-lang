"""parts/saddle.py — saddle_assembly (glTF Y-up brief -> Blender Z-up)."""
import math
import bpy
import bmesh
from mathutils import Vector, Matrix

import domain


def _new_obj(name, mesh, mat, parent=None):
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    if parent is not None:
        obj.parent = parent
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _set_uvs(bm):
    uv_layer = bm.loops.layers.uv.verify()
    xs = [v.co.x for v in bm.verts]
    ys = [v.co.y for v in bm.verts]
    zs = [v.co.z for v in bm.verts]
    x0, x1 = min(xs), max(xs)
    y0, y1 = min(ys), max(ys)
    z0, z1 = min(zs), max(zs)
    for f in bm.faces:
        for lp in f.loops:
            v = lp.vert.co
            u = (v.x - x0) / (x1 - x0) if x1 > x0 else 0.5
            vv = (v.z - z0) / (z1 - z0) if z1 > z0 else 0.5
            lp[uv_layer].uv = (u, vv)


def _cylinder(name, dia, length, mat, parent=None, pos=None, rot_x=None):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=24,
                          radius1=dia / 2.0, radius2=dia / 2.0, depth=length)
    _set_uvs(bm)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = _new_obj(name, mesh, mat, parent)
    if pos is not None:
        obj.location = Vector(pos)
    if rot_x is not None:
        obj.rotation_euler = Matrix.Rotation(rot_x, 4, 'X').to_euler()
    return obj


def _box(name, w, h, d, mat, parent=None, pos=None, bevel=0.0):
    bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1.0)
    for v in bm.verts:
        v.co.x *= w
        v.co.y *= d
        v.co.z *= h
    if bevel > 0.0:
        bmesh.ops.bevel(bm, geom=list(bm.edges), offset=bevel,
                        segments=2, affect='EDGES')
    _set_uvs(bm)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = _new_obj(name, mesh, mat, parent)
    if pos is not None:
        obj.location = Vector(pos)
    return obj


def _teardrop_pan(name, mat, parent=None, pos=None):
    """Rounded teardrop saddle body: 0.208 x 0.046 x 0.240 (glTF dims)."""
    bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1.0)
    for v in bm.verts:
        v.co.x *= 0.208
        v.co.y *= 0.240
        v.co.z *= 0.046
    # teardrop: taper the nose (glTF +Z -> Blender -Y)
    for v in bm.verts:
        if v.co.y < 0.0:
            t = -v.co.y / 0.240
            v.co.x *= (1.0 - 0.45 * t)
            v.co.z *= (1.0 - 0.45 * t)
    bmesh.ops.bevel(bm, geom=list(bm.edges), offset=0.012,
                    segments=2, affect='EDGES')
    _set_uvs(bm)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = _new_obj(name, mesh, mat, parent)
    if pos is not None:
        obj.location = Vector(pos)
    return obj


def build_saddle_assembly(mats):
    root = bpy.data.objects.new("saddle_assembly", None)
    bpy.context.scene.collection.objects.link(root)

    # glTF Y-up -> Blender Z-up positions
    pan_pos = domain.gltf_to_blender_pos(0.0, 0.425, -0.115)
    bolster_pos = domain.gltf_to_blender_pos(0.0, 0.444, -0.193)
    flange_pos = domain.gltf_to_blender_pos(0.0, 0.400, -0.115)
    socket_pos = domain.gltf_to_blender_pos(0.0, 0.393, -0.112)

    saddle_pan = _teardrop_pan("saddle_pan", mats.TrikeSaddle_classic, root, pan_pos)
    saddle_bolster = _box("saddle_bolster", 0.140, 0.014, 0.036,
                          mats.TrikeSaddle_classic, root, bolster_pos, bevel=0.004)

    saddle_mount = bpy.data.objects.new("saddle_mount", None)
    saddle_mount.parent = root
    bpy.context.scene.collection.objects.link(saddle_mount)

    saddle_flange = _box("saddle_flange", 0.062, 0.006, 0.072,
                         mats.TrikeFrame_classic, saddle_mount, flange_pos)
    saddle_socket = _cylinder("saddle_socket", 0.036, 0.032,
                              mats.TrikeFrame_classic, saddle_mount, socket_pos,
                              rot_x=math.radians(-36.6))
    return root


def run_tests():
    passed, failed, assertions = 0, 0, []

    def check(name, cond):
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append(f"PASS: {name}")
        else:
            failed += 1
            assertions.append(f"FAIL: {name}")

    root = build_saddle_assembly(domain.build_materials())
    try:
        by_name = {c.name: c for c in root.children}
        check("3 direct children",
              len(root.children) == 3 and
              set(by_name) == {"saddle_pan", "saddle_bolster", "saddle_mount"})

        mount = by_name.get("saddle_mount")
        if mount is not None:
            m_by_name = {c.name: c for c in mount.children}
            check("saddle_mount 2 children",
                  len(mount.children) == 2 and
                  set(m_by_name) == {"saddle_flange", "saddle_socket"})

        bpy.context.view_layer.update()

        def gltf_bbox(obj):
            bb = [obj.matrix_world @ Vector(v) for v in obj.bound_box]
            xs = [v[0] for v in bb]
            ys = [v[1] for v in bb]
            zs = [v[2] for v in bb]
            return (max(xs) - min(xs), max(zs) - min(zs), max(ys) - min(ys))

        pan = by_name.get("saddle_pan")
        if pan is not None:
            bb = [pan.matrix_world @ Vector(v) for v in pan.bound_box]
            min_z = min(v[2] for v in bb)
            max_z = max(v[2] for v in bb)
            min_y = min(v[1] for v in bb)
            max_y = max(v[1] for v in bb)
            mean_x = sum(v[0] for v in bb) / 8.0
            check("saddle_pan Z bounds ~[0.402, 0.448]",
                  abs(min_z - 0.402) < 0.008 and abs(max_z - 0.448) < 0.008)
            check("saddle_pan Y bounds ~[-0.005, 0.235]",
                  abs(min_y - (-0.005)) < 0.008 and abs(max_y - 0.235) < 0.008)
            check("saddle_pan X symmetry", abs(mean_x) < 0.002)

        bolster = by_name.get("saddle_bolster")
        if bolster is not None:
            check("saddle_bolster glTF dims (0.140, 0.014, 0.036)",
                  all(abs(g - e) < 0.005 for g, e in
                      zip(gltf_bbox(bolster), (0.140, 0.014, 0.036))))
            check("saddle_bolster world X span >= 0.130",
                  (max(v[0] for v in bolster.bound_box) -
                   min(v[0] for v in bolster.bound_box)) >= 0.130)

        flange = by_name.get("saddle_flange")
        if flange is not None:
            check("saddle_flange glTF dims (0.062, 0.006, 0.072)",
                  all(abs(g - e) < 0.005 for g, e in
                      zip(gltf_bbox(flange), (0.062, 0.006, 0.072))))
            check("saddle_flange world Z height <= 0.010",
                  (max(v[2] for v in flange.bound_box) -
                   min(v[2] for v in flange.bound_box)) <= 0.010)

        for name in ("saddle_pan", "saddle_bolster", "saddle_flange", "saddle_socket"):
            obj = by_name.get(name) or (mount.children if mount else [])
            if isinstance(obj, list):
                obj = next((c for c in obj if c.name == name), None)
            if obj is not None and obj.type == 'MESH':
                check(f"{name} has UV layer", len(obj.data.uv_layers) >= 1)
                if obj.data.uv_layers:
                    uvs = [lp[0].uv for f in obj.data.polygons for lp in f.loops]
                    check(f"{name} UVs in [0,1]",
                          all(0.0 <= u <= 1.0 and 0.0 <= v <= 1.0 for u, v in uvs))
    finally:
        for o in list(bpy.data.objects):
            bpy.data.objects.remove(o, do_unlink=True)
        for m in list(bpy.data.meshes):
            if m.users == 0:
                bpy.data.meshes.remove(m)

    return {"passed": passed, "failed": failed, "assertions": assertions}
