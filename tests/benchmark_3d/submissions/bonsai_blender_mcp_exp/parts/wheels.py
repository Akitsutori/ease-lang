"""parts/wheels.py — front + rear wheel assemblies (glTF Y-up → Blender Z-up)."""
import math
import bpy
import bmesh
from mathutils import Vector, Matrix, Euler

from domain import gltf_to_blender_pos


def _torus(major: float, minor: float, major_seg: int, minor_seg: int) -> bpy.types.Mesh:
    bm = bmesh.new()
    verts = []
    for i in range(major_seg + 1):
        a = 2.0 * math.pi * i / major_seg
        row = []
        for j in range(minor_seg + 1):
            b = 2.0 * math.pi * j / minor_seg
            r = major + minor * math.cos(b)
            row.append(bm.verts.new(Vector((r * math.cos(a), r * math.sin(a), minor * math.sin(b)))))
        verts.append(row)
    uv_layer = bm.loops.layers.uv.verify()
    for i in range(major_seg):
        for j in range(minor_seg):
            f = bm.faces.new((verts[i][j], verts[i + 1][j], verts[i + 1][j + 1], verts[i][j + 1]))
            for lp, uv in zip(f.loops, ((i / major_seg, j / minor_seg),
                                        ((i + 1) / major_seg, j / minor_seg),
                                        ((i + 1) / major_seg, (j + 1) / minor_seg),
                                        (i / major_seg, (j + 1) / minor_seg))):
                lp[uv_layer].uv = uv
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new("tmp_torus")
    bm.to_mesh(mesh)
    bm.free()
    return mesh


def _cyl(radius: float, length: float, seg: int, sides: int) -> bpy.types.Mesh:
    bm = bmesh.new()
    verts = []
    for i in range(sides + 1):
        a = 2.0 * math.pi * i / sides
        row = [bm.verts.new(Vector((radius * math.cos(a), radius * math.sin(a), -length / 2.0))),
               bm.verts.new(Vector((radius * math.cos(a), radius * math.sin(a), length / 2.0)))]
        verts.append(row)
    uv_layer = bm.loops.layers.uv.verify()
    for i in range(sides):
        f = bm.faces.new((verts[i][0], verts[i + 1][0], verts[i + 1][1], verts[i][1]))
        for lp, uv in zip(f.loops, ((i / sides, 0.0),
                                    ((i + 1) / sides, 0.0),
                                    ((i + 1) / sides, 1.0),
                                    (i / sides, 1.0))):
            lp[uv_layer].uv = uv
    for i in range(sides):
        a0 = 2.0 * math.pi * i / sides
        a1 = 2.0 * math.pi * (i + 1) / sides
        f = bm.faces.new((bm.verts.new(Vector((radius * math.cos(a0), radius * math.sin(a0), -length / 2.0))),
                          bm.verts.new(Vector((radius * math.cos(a1), radius * math.sin(a1), -length / 2.0))),
                          bm.verts.new(Vector((0.0, 0.0, -length / 2.0)))))
        for lp, uv in zip(f.loops, ((math.cos(a0) / 2.0 + 0.5, math.sin(a0) / 2.0 + 0.5),
                                    (math.cos(a1) / 2.0 + 0.5, math.sin(a1) / 2.0 + 0.5),
                                    (0.5, 0.5))):
            lp[uv_layer].uv = uv
    for i in range(sides):
        a0 = 2.0 * math.pi * i / sides
        a1 = 2.0 * math.pi * (i + 1) / sides
        f = bm.faces.new((bm.verts.new(Vector((radius * math.cos(a0), radius * math.sin(a0), length / 2.0))),
                          bm.verts.new(Vector((radius * math.cos(a1), radius * math.sin(a1), length / 2.0))),
                          bm.verts.new(Vector((0.0, 0.0, length / 2.0)))))
        for lp, uv in zip(f.loops, ((math.cos(a0) / 2.0 + 0.5, math.sin(a0) / 2.0 + 0.5),
                                    (math.cos(a1) / 2.0 + 0.5, math.sin(a1) / 2.0 + 0.5),
                                    (0.5, 0.5))):
            lp[uv_layer].uv = uv
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new("tmp_cyl")
    bm.to_mesh(mesh)
    bm.free()
    return mesh


def _make_obj(name: str, mesh: bpy.types.Mesh, mat, pos, rot) -> bpy.types.Object:
    obj = bpy.data.objects.new(name, mesh)
    obj.location = Vector(pos)
    obj.rotation_euler = Euler((rot[0], rot[1], rot[2]), 'XYZ')
    obj.data.materials.append(mat)
    return obj


def _link(parent: bpy.types.Object, child: bpy.types.Object) -> None:
    bpy.context.scene.collection.objects.link(child)
    child.parent = parent


def build_front_wheel(mats) -> bpy.types.Object:
    root = bpy.data.objects.new("front_wheel", None)
    bpy.context.scene.collection.objects.link(root)
    root.location = Vector(gltf_to_blender_pos(0.0, 0.165, 0.304))

    tire = _make_obj("front_wheel_tire", _torus(0.14, 0.0245, 48, 12), mats.TrikeTire_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, tire)
    rim = _make_obj("front_wheel_rim", _torus(0.1225, 0.014, 48, 12), mats.TrikeRim_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, rim)
    hub = _make_obj("front_wheel_hub", _cyl(0.0225, 0.056, 16, 16), mats.TrikeZinc_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, hub)
    for i in range(12):
        ang = math.radians(30.0 * i)
        x = 0.006 if i % 2 == 0 else -0.006
        y = 0.067 * math.cos(ang)
        z = 0.067 * math.sin(ang)
        rot = (ang - math.pi / 2.0, 0.0, 0.0)
        spoke = _make_obj(f"front_wheel_spoke_{i + 1}", _cyl(0.003, 0.105, 8, 8), mats.TrikeChrome_classic, (x, y, z), rot)
        _link(root, spoke)
    return root


def build_rear_wheel(mats, side: str) -> bpy.types.Object:
    side_sign = -1.0 if side == "left" else 1.0
    root = bpy.data.objects.new(f"rear_wheel_{side}", None)
    bpy.context.scene.collection.objects.link(root)
    root.location = Vector(gltf_to_blender_pos(side_sign * 0.220, 0.115, -0.305))

    tire = _make_obj(f"rear_wheel_{side}_tire", _torus(0.092, 0.023, 48, 12), mats.TrikeTire_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, tire)
    rim = _make_obj(f"rear_wheel_{side}_rim", _torus(0.0735, 0.0135, 48, 12), mats.TrikeRim_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, rim)
    hub = _make_obj(f"rear_wheel_{side}_hub", _cyl(0.0215, 0.024, 16, 16), mats.TrikeChrome_classic, (-side_sign * 0.008, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, hub)
    disc = _make_obj(f"rear_wheel_{side}_disc", _cyl(0.075, 0.033, 16, 16), mats.TrikeRim_classic, (0.0, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, disc)
    washer = _make_obj(f"rear_washer_{side}", _cyl(0.0185, 0.003, 16, 16), mats.TrikeBrass_classic, (side_sign * 0.015, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, washer)
    bolt = _make_obj(f"rear_bolt_head_{side}", _cyl(0.011, 0.007, 8, 6), mats.matte_alu, (side_sign * 0.021, 0.0, 0.0), (0.0, math.radians(90.0), 0.0))
    _link(root, bolt)
    return root


def _children_by_name(root: bpy.types.Object) -> dict:
    return {c.name: c for c in root.children}


def _world_min_z(obj: bpy.types.Object) -> float:
    bpy.context.view_layer.update()
    mw = obj.matrix_world
    return min((mw @ Vector(v.co)).z for v in obj.data.vertices)


def _world_x_range(obj: bpy.types.Object) -> tuple:
    bpy.context.view_layer.update()
    mw = obj.matrix_world
    xs = [(mw @ Vector(v.co)).x for v in obj.data.vertices]
    return min(xs), max(xs)


def _subtree_objects(root: bpy.types.Object) -> list:
    objs = [root]
    for c in root.children:
        objs.extend(_subtree_objects(c))
    return objs


def _torus_cross_section_spread(obj: bpy.types.Object) -> float:
    bpy.context.view_layer.update()
    mw = obj.matrix_world
    zs = [(mw @ Vector(v.co)).z for v in obj.data.vertices]
    return max(zs) - min(zs)


def _spoke_radial_range(obj: bpy.types.Object, center: Vector) -> tuple:
    bpy.context.view_layer.update()
    mw = obj.matrix_world
    rs = []
    for v in obj.data.vertices:
        wp = mw @ Vector(v.co)
        rs.append(math.hypot(wp.y - center.y, wp.z - center.z))
    return min(rs), max(rs)


def run_tests() -> dict:
    passed = 0
    failed = 0
    assertions = []

    def check(name: str, cond: bool) -> None:
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append(f"PASS: {name}")
        else:
            failed += 1
            assertions.append(f"FAIL: {name}")

    from domain import TrikeMats
    mats = TrikeMats()
    fw = build_front_wheel(mats)
    rw_l = build_rear_wheel(mats, "left")
    rw_r = build_rear_wheel(mats, "right")

    check("front_wheel has 15 children", len(fw.children) == 15)
    check("rear_wheel_left has 6 children", len(rw_l.children) == 6)
    check("rear_wheel_right has 6 children", len(rw_r.children) == 6)

    fw_by = _children_by_name(fw)
    rw_l_by = _children_by_name(rw_l)
    rw_r_by = _children_by_name(rw_r)

    min_gltf_y = _world_min_z(fw_by["front_wheel_tire"])
    check(f"front tire minY ≈ 0.0 (got {min_gltf_y:.4f})", abs(min_gltf_y) <= 0.003)

    min_gltf_y_l = _world_min_z(rw_l_by["rear_wheel_left_tire"])
    check(f"rear tire left minY ≈ 0.0 (got {min_gltf_y_l:.4f})", abs(min_gltf_y_l) <= 0.003)

    min_gltf_y_r = _world_min_z(rw_r_by["rear_wheel_right_tire"])
    check(f"rear tire right minY ≈ 0.0 (got {min_gltf_y_r:.4f})", abs(min_gltf_y_r) <= 0.003)

    bolt_l = rw_l_by["rear_bolt_head_left"]
    bolt_l_min_x, bolt_l_max_x = _world_x_range(bolt_l)
    check(f"left bolt glTF x < -0.235 (min {bolt_l_min_x:.4f}, max {bolt_l_max_x:.4f})", bolt_l_min_x < -0.235)

    bolt_r = rw_r_by["rear_bolt_head_right"]
    bolt_r_min_x, bolt_r_max_x = _world_x_range(bolt_r)
    check(f"right bolt glTF x > +0.235 (min {bolt_r_min_x:.4f}, max {bolt_r_max_x:.4f})", bolt_r_max_x > 0.235)

    # Torus cross-section roundness: spread of z across all vertices should be ~2*minor
    tire_spread = _torus_cross_section_spread(fw_by["front_wheel_tire"])
    check(f"front tire cross-section spread <= 0.15 (got {tire_spread:.4f})", tire_spread <= 0.15)

    rim_spread = _torus_cross_section_spread(fw_by["front_wheel_rim"])
    check(f"front rim cross-section spread <= 0.15 (got {rim_spread:.4f})", rim_spread <= 0.15)

    # UV layer exists on every mesh
    for root in (fw, rw_l, rw_r):
        for c in root.children:
            if c.type == 'MESH' and c.data is not None:
                check(f"UV layer on {c.name}", len(c.data.uv_layers) >= 1)

    # All 12 spokes span r_min <= 0.030 to r_max >= 0.108
    spoke_center = Vector((0.0, 0.0, 0.0))
    for i in range(12):
        spoke = fw_by[f"front_wheel_spoke_{i + 1}"]
        r_min, r_max = _spoke_radial_range(spoke, spoke_center)
        check(f"spoke {i + 1} r_min <= 0.030 (got {r_min:.4f})", r_min <= 0.030)
        check(f"spoke {i + 1} r_max >= 0.108 (got {r_max:.4f})", r_max >= 0.108)

    all_objs = []
    for root in (fw, rw_l, rw_r):
        all_objs.extend(_subtree_objects(root))
    temp_meshes = {obj.data for obj in all_objs if obj.type == 'MESH' and obj.data is not None}
    for obj in all_objs:
        bpy.data.objects.remove(obj, do_unlink=True)
    for m in temp_meshes:
        bpy.data.meshes.remove(m)

    return {"passed": passed, "failed": failed, "assertions": assertions}
