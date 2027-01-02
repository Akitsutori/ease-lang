import math
import bpy
import bmesh
from mathutils import Vector, Matrix
import domain


def _make_cyl(r, length, mat, name, pos, rot=None):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=24,
                          radius1=r, radius2=r, depth=length)
    # No bevel: offset 0.002 > edge length for these radii -> degenerate faces.
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    # UVs (unit square) so glTF export has valid texCoords.
    uv_layer = bm.loops.layers.uv.verify()
    for f in bm.faces:
        for lp in f.loops:
            lp[uv_layer].uv = (0.0, 0.0)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.location = Vector(pos)
    if rot is not None:
        obj.rotation_euler = Matrix.Rotation(rot[0], 4, rot[1]).to_euler()
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _make_box(w, h, d, mat, name, pos, rot=None):
    bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1.0)
    # glTF (w, h, d) -> Blender (w, d, h); cube spans [-0.5, +0.5] (extent 1.0).
    for v in bm.verts:
        v.co.x *= w
        v.co.y *= d
        v.co.z *= h
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    uv_layer = bm.loops.layers.uv.verify()
    for f in bm.faces:
        for lp in f.loops:
            lp[uv_layer].uv = (0.0, 0.0)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    obj.location = Vector(pos)
    if rot is not None:
        obj.rotation_euler = Matrix.Rotation(rot[0], 4, rot[1]).to_euler()
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _empty(name, pos):
    obj = bpy.data.objects.new(name, None)
    obj.location = Vector(pos)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _align_z_to(axis):
    """Rotation matrix mapping local +Z onto the given axis (unit)."""
    axis = axis.normalized()
    z = Vector((0.0, 0.0, 1.0))
    dot = z.dot(axis)
    if dot > 0.99999:
        return Matrix.Identity(4)
    if dot < -0.99999:
        return Matrix.Rotation(math.pi, 4, Vector((1.0, 0.0, 0.0)))
    rot_axis = z.cross(axis)
    angle = math.acos(max(-1.0, min(1.0, dot)))
    return Matrix.Rotation(angle, 4, rot_axis)


def _crank_and_pedal(side, sign, mats):
    # glTF coords (Y-up) -> Blender (Z-up)
    arm_a = domain.gltf_to_blender_pos(sign * 0.068, 0.165, 0.304)
    if sign < 0:
        arm_b = domain.gltf_to_blender_pos(-0.110, 0.119, 0.229)
        ped_c = domain.gltf_to_blender_pos(-0.156, 0.119, 0.229)
        p_front = domain.gltf_to_blender_pos(-0.161, 0.119, 0.248)
        p_rear = domain.gltf_to_blender_pos(-0.161, 0.119, 0.211)
        p_cap_out = domain.gltf_to_blender_pos(-0.194, 0.119, 0.229)
        p_cap_in = domain.gltf_to_blender_pos(-0.127, 0.119, 0.229)
    else:
        arm_b = domain.gltf_to_blender_pos(0.110, 0.211, 0.379)
        ped_c = domain.gltf_to_blender_pos(0.156, 0.211, 0.379)
        p_front = domain.gltf_to_blender_pos(0.161, 0.211, 0.398)
        p_rear = domain.gltf_to_blender_pos(0.161, 0.211, 0.361)
        p_cap_out = domain.gltf_to_blender_pos(0.194, 0.211, 0.379)
        p_cap_in = domain.gltf_to_blender_pos(0.127, 0.211, 0.379)

    crank = _empty(f"crank_{side}", (0.0, 0.0, 0.0))

    # crank arm: bar tube from arm_a to arm_b, dia 0.012
    a = Vector(arm_a)
    b = Vector(arm_b)
    length = (b - a).length
    mid = (a + b) / 2.0
    axis = (b - a).normalized()
    arm = _make_cyl(0.006, length, mats.TrikeChrome_classic, f"crank_arm_{side}", mid)
    arm.rotation_euler = _align_z_to(axis).to_euler()
    arm.parent = crank

    pedal = _empty(f"pedal_{side}", (0.0, 0.0, 0.0))
    spindle = _make_cyl(0.005, 0.094, mats.TrikeChrome_classic, f"pedal_spindle_{side}", ped_c, rot=(math.radians(90.0), 'Y'))
    p_front_obj = _make_box(0.072, 0.022, 0.012, mats.TrikePedal_classic, f"pedal_front_{side}", p_front)
    p_rear_obj = _make_box(0.072, 0.022, 0.012, mats.TrikePedal_classic, f"pedal_rear_{side}", p_rear)
    p_cap_out_obj = _make_box(0.010, 0.022, 0.052, mats.TrikePedal_classic, f"pedal_cap_out_{side}", p_cap_out)
    p_cap_in_obj = _make_box(0.010, 0.022, 0.052, mats.TrikePedal_classic, f"pedal_cap_in_{side}", p_cap_in)
    for child in (spindle, p_front_obj, p_rear_obj, p_cap_out_obj, p_cap_in_obj):
        child.parent = pedal
    pedal.parent = crank
    return crank


def build_drivetrain_assembly(mats):
    root = _empty("drivetrain_assembly", (0.0, 0.0, 0.0))

    # front_drive_axle: cyl along X at glTF (0,0.165,0.304) -> Blender (0,-0.304,0.165)
    ax_pos = domain.gltf_to_blender_pos(0.0, 0.165, 0.304)
    axle = _make_cyl(0.007, 0.137, mats.TrikeChrome_classic, "front_drive_axle", ax_pos, rot=(math.radians(90.0), 'Y'))
    axle.parent = root

    crank_left = _crank_and_pedal("left", -1.0, mats)
    crank_left.parent = root
    crank_right = _crank_and_pedal("right", 1.0, mats)
    crank_right.parent = root

    return root


def run_tests():
    results = {"passed": 0, "failed": 0, "assertions": []}

    def check(cond, msg):
        if cond:
            results["passed"] += 1
            results["assertions"].append(f"PASS: {msg}")
        else:
            results["failed"] += 1
            results["assertions"].append(f"FAIL: {msg}")

    # Clean up any previous drivetrain
    for obj in list(bpy.data.objects):
        if obj.name.startswith("drivetrain_assembly") or "crank" in obj.name or "pedal" in obj.name or "front_drive_axle" in obj.name:
            bpy.data.objects.remove(obj, do_unlink=True)
    for m in list(bpy.data.meshes):
        if m.users == 0:
            bpy.data.meshes.remove(m)

    root = build_drivetrain_assembly(domain.TrikeMats())
    bpy.context.view_layer.update()

    by_name = {c.name: c for c in root.children}
    check(set(by_name.keys()) == {"front_drive_axle", "crank_left", "crank_right"},
          "root has 3 direct children")

    for side in ("left", "right"):
        crank = by_name[f"crank_{side}"]
        check(len(crank.children) == 2, f"crank_{side} has 2 children")
        pedal = {c.name: c for c in crank.children}.get(f"pedal_{side}")
        check(pedal is not None, f"crank_{side} has pedal_{side}")
        if pedal:
            check(len(pedal.children) == 5, f"pedal_{side} has 5 children")

    # Pedal spindle world positions (Blender Z-up): left=(-0.156,-0.229,0.119), right=(0.156,-0.379,0.211)
    pl = {c.name: c for c in by_name["crank_left"].children}.get("pedal_left")
    pr = {c.name: c for c in by_name["crank_right"].children}.get("pedal_right")
    if pl and pr:
        pl_sp = {c.name: c for c in pl.children}.get("pedal_spindle_left")
        pr_sp = {c.name: c for c in pr.children}.get("pedal_spindle_right")
        check(pl_sp.matrix_world.translation.x < -0.1,
              f"left pedal spindle x < -0.1 (got {pl_sp.matrix_world.translation.x:.3f})")
        check(pr_sp.matrix_world.translation.x > 0.1,
              f"right pedal spindle x > +0.1 (got {pr_sp.matrix_world.translation.x:.3f})")
        check(pr_sp.matrix_world.translation.z > pl_sp.matrix_world.translation.z,
              f"right pedal higher than left in Blender (z: {pr_sp.matrix_world.translation.z:.3f} > {pl_sp.matrix_world.translation.z:.3f})")

    # UV presence on every mesh
    for obj in root.children:
        for child in (obj, *obj.children):
            for grand in (child, *child.children):
                if grand.data and grand.data.type == 'MESH':
                    check(len(grand.data.uv_layers) >= 1,
                          f"{grand.name} has >= 1 uv layer")

    # front_drive_axle world spans
    axle = by_name.get("front_drive_axle")
    if axle:
        bb = axle.bound_box
        x_span = max(v[0] for v in bb) - min(v[0] for v in bb)
        z_span = max(v[2] for v in bb) - min(v[2] for v in bb)
        check(x_span >= 0.130, f"front_drive_axle world X span >= 0.130 (got {x_span:.3f})")
        check(z_span <= 0.020, f"front_drive_axle world Z span <= 0.020 (got {z_span:.3f})")

    # pedal_front_left world X span
    pl = {c.name: c for c in by_name["crank_left"].children}.get("pedal_left")
    if pl:
        pf = {c.name: c for c in pl.children}.get("pedal_front_left")
        if pf:
            bb = pf.bound_box
            x_span = max(v[0] for v in bb) - min(v[0] for v in bb)
            check(x_span >= 0.068, f"pedal_front_left world X span >= 0.068 (got {x_span:.3f})")

    return results
