import math
import bpy
import bmesh
import mathutils
import domain


def _assign_box_uv(bm):
    uv_layer = bm.loops.layers.uv.verify()
    for face in bm.faces:
        for loop in face.loops:
            loop[uv_layer].uv = (0.0, 0.0)


def _assign_cyl_uv(bm, segments=24):
    uv_layer = bm.loops.layers.uv.verify()
    for face in bm.faces:
        for loop in face.loops:
            loop[uv_layer].uv = (0.0, 0.0)


def _assign_torus_uv(bm, major_segments=32, minor_segments=12):
    uv_layer = bm.loops.layers.uv.verify()
    for face in bm.faces:
        for loop in face.loops:
            loop[uv_layer].uv = (0.0, 0.0)


def _cyl(name, pos, rot, dia, length, mat, parent):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=24,
                          radius1=dia / 2.0, radius2=dia / 2.0, depth=length)
    _assign_cyl_uv(bm)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.location = domain.gltf_to_blender_pos(*pos)
    obj.rotation_euler = mathutils.Euler(
        (math.radians(rot[0]), math.radians(rot[1]), math.radians(rot[2])), 'XYZ')
    obj.parent = parent
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _torus(name, pos, rot, major, minor, mat, parent):
    bm = bmesh.new()
    major_segments = 32
    minor_segments = 12
    verts = []
    for i in range(major_segments):
        a = i * 2.0 * math.pi / major_segments
        for j in range(minor_segments):
            b = j * 2.0 * math.pi / minor_segments
            r = major + minor * math.cos(b)
            verts.append(bm.verts.new(mathutils.Vector(
                (r * math.cos(a), r * math.sin(a), minor * math.sin(b)))))
    bm.verts.ensure_lookup_table()
    for i in range(major_segments):
        for j in range(minor_segments):
            i2 = (i + 1) % major_segments
            j2 = (j + 1) % minor_segments
            bm.faces.new((verts[i * minor_segments + j],
                          verts[i * minor_segments + j2],
                          verts[i2 * minor_segments + j2],
                          verts[i2 * minor_segments + j]))
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    _assign_torus_uv(bm, major_segments, minor_segments)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.location = domain.gltf_to_blender_pos(*pos)
    obj.rotation_euler = mathutils.Euler(
        (math.radians(rot[0]), math.radians(rot[1]), math.radians(rot[2])), 'XYZ')
    obj.parent = parent
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _box(name, pos, rot, size, mat, parent):
    bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1.0)
    for v in bm.verts:
        v.co.x *= size[0]
        v.co.y *= size[2]
        v.co.z *= size[1]
    _assign_box_uv(bm)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.location = domain.gltf_to_blender_pos(*pos)
    obj.rotation_euler = mathutils.Euler(
        (math.radians(rot[0]), math.radians(rot[1]), math.radians(rot[2])), 'XYZ')
    obj.parent = parent
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _spine_curve():
    p0 = (0.0, 0.128, -0.300)
    p1 = (0.0, 0.352, -0.081)
    p2 = (0.0, 0.450, 0.238)
    pts = []
    for i in range(13):
        t = i / 12.0
        x = p0[0]
        y = (1 - t) ** 2 * p0[1] + 2 * (1 - t) * t * p1[1] + t ** 2 * p2[1]
        z = (1 - t) ** 2 * p0[2] + 2 * (1 - t) * t * p1[2] + t ** 2 * p2[2]
        pts.append((x, y, z))
    return pts


def _spine_tube(name, mat, parent):
    pts = [mathutils.Vector(domain.gltf_to_blender_pos(x, y, z)) for (x, y, z) in _spine_curve()]
    n = len(pts)
    radii = [0.0155] * n
    bm = bmesh.new()
    verts = []
    for i in range(n):
        p_prev = pts[max(0, i - 1)]
        p_next = pts[min(n - 1, i + 1)]
        t = (p_next - p_prev).normalized()
        u = mathutils.Vector((1.0, 0.0, 0.0))
        if abs(t.dot(u)) > 0.9:
            u = mathutils.Vector((0.0, 1.0, 0.0))
        u = u - t * (u.dot(t))
        u.normalize()
        v = t.cross(u)
        for a in range(12):
            ang = a * 2.0 * math.pi / 12.0
            off = radii[i] * (u * math.cos(ang) + v * math.sin(ang))
            verts.append(bm.verts.new(pts[i] + off))
    bm.verts.ensure_lookup_table()
    for i in range(n - 1):
        for a in range(12):
            a2 = (a + 1) % 12
            bm.faces.new((verts[i * 12 + a], verts[i * 12 + a2],
                          verts[(i + 1) * 12 + a2], verts[(i + 1) * 12 + a]))
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    _assign_box_uv(bm)
    mesh = bpy.data.meshes.new(name + "_mesh")
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.parent = parent
    bpy.context.scene.collection.objects.link(obj)
    return obj


def build_frame_assembly(mats):
    parent = bpy.data.objects.new("frame_assembly", None)
    bpy.context.scene.collection.objects.link(parent)

    _spine_tube("frame_spine", mats.TrikeFrame_classic, parent)
    _cyl("head_tube", (0.0, 0.436, 0.255), (-10.3, 0.0, 0.0), 0.036, 0.128,
          mats.TrikeFrame_classic, parent)
    _cyl("headset_top", (0.0, 0.505, 0.242), (-10.3, 0.0, 0.0), 0.046, 0.014,
          mats.TrikeBrass_classic, parent)
    _cyl("headset_locknut", (0.0, 0.519, 0.240), (-10.3, 0.0, 0.0), 0.041, 0.014,
          mats.TrikeBrass_classic, parent)
    _cyl("headset_bottom", (0.0, 0.364, 0.268), (-10.3, 0.0, 0.0), 0.044, 0.016,
          mats.TrikeBrass_classic, parent)
    _cyl("rear_axle_tube", (0.0, 0.115, -0.305), (0.0, 90.0, 0.0), 0.022, 0.470,
          mats.TrikeFrame_classic, parent)
    _cyl("seat_stub", (0.0, 0.371, -0.096), (-36.6, 0.0, 0.0), 0.025, 0.079,
          mats.TrikeFrame_classic, parent)
    _torus("weld_head_spine", (0.0, 0.448, 0.237), (90.0, 0.0, 0.0), 0.014, 0.0045,
           mats.TrikeFrame_classic, parent)
    _torus("weld_seat_arch", (0.0, 0.352, -0.081), (-36.6, 0.0, 0.0), 0.018, 0.0035,
           mats.TrikeFrame_classic, parent)
    _torus("weld_rear_axle", (0.0, 0.128, -0.300), (0.0, 0.0, 0.0), 0.0205, 0.0045,
           mats.TrikeFrame_classic, parent)
    _cyl("head_badge_mount", (0.0, 0.436, 0.276), (79.7, 0.0, 0.0), 0.052, 0.005,
          mats.TrikeBrass_classic, parent)
    _cyl("head_badge", (0.0, 0.436, 0.281), (79.7, 0.0, 0.0), 0.050, 0.002,
          mats.TrikeBadge_classic, parent)
    _box("step_deck", (0.0, 0.117, -0.305), (0.0, 0.0, 0.0), (0.350, 0.022, 0.095),
         mats.TrikeCrown_classic, parent)
    _box("step_pad_left", (-0.098, 0.130, -0.305), (0.0, 0.0, 0.0),
         (0.115, 0.006, 0.072), mats.TrikeStepPad_classic, parent)
    _box("step_pad_right", (0.098, 0.130, -0.305), (0.0, 0.0, 0.0),
         (0.115, 0.006, 0.072), mats.TrikeStepPad_classic, parent)
    return parent


def run_tests():
    passed, failed, assertions = 0, 0, []

    def check(cond, msg):
        nonlocal passed, failed
        if cond:
            passed += 1
            assertions.append("PASS: " + msg)
        else:
            failed += 1
            assertions.append("FAIL: " + msg)

    mats = domain.build_materials()
    parent = build_frame_assembly(mats)
    bpy.context.view_layer.update()

    by_name = {c.name: c for c in parent.children}
    check(len(parent.children) == 15, "15 children")
    expected = ["frame_spine", "head_tube", "headset_top", "headset_locknut",
                "headset_bottom", "rear_axle_tube", "seat_stub", "weld_head_spine",
                "weld_seat_arch", "weld_rear_axle", "head_badge_mount", "head_badge",
                "step_deck", "step_pad_left", "step_pad_right"]
    for n in expected:
        check(n in by_name, "child present: " + n)

    sl = by_name.get("step_pad_left")
    sr = by_name.get("step_pad_right")
    check(sl is not None and sl.location.x < 0, "step_pad_left glTF x < 0")
    check(sr is not None and sr.location.x > 0, "step_pad_right glTF x > 0")

    ht = by_name.get("head_tube")
    check(ht is not None and ht.name == "head_tube", "head_tube name")
    check(ht is not None and abs(ht.location.z - 0.436) < 0.01, "head_tube height ~0.436")

    hb = by_name.get("head_badge")
    check(hb is not None and abs(hb.rotation_euler.x - math.radians(79.7)) < 0.01,
          "head_badge forward-facing rot X ~79.7deg")

    fs = by_name.get("frame_spine")
    if fs is not None:
        zs = [(fs.matrix_world @ v.co).z for v in fs.data.vertices]
        check(min(zs) >= 0.10, "frame_spine world Z min >= 0.10")
        check(max(zs) <= 0.48, "frame_spine world Z max <= 0.48")

    ra = by_name.get("rear_axle_tube")
    if ra is not None:
        xs = [(ra.matrix_world @ v.co).x for v in ra.data.vertices]
        check(max(xs) - min(xs) >= 0.45, "rear_axle_tube world X span >= 0.45")

    sd = by_name.get("step_deck")
    if sd is not None:
        xs = [(sd.matrix_world @ v.co).x for v in sd.data.vertices]
        zs = [(sd.matrix_world @ v.co).z for v in sd.data.vertices]
        check(max(xs) - min(xs) >= 0.34, "step_deck world X span >= 0.34")
        check(max(zs) - min(zs) <= 0.03, "step_deck world Z span <= 0.03")

    for c in list(parent.children):
        bpy.data.objects.remove(c, do_unlink=True)
    bpy.data.objects.remove(parent, do_unlink=True)
    for m in list(bpy.data.meshes):
        if m.users == 0:
            bpy.data.meshes.remove(m)

    return {"passed": passed, "failed": failed, "assertions": assertions}
