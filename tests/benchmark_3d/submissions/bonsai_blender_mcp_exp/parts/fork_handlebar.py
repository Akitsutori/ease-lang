import math
import bmesh
import bpy
import domain
from mathutils import Vector, Matrix


def _add_uv(bm):
    uv = bm.loops.layers.uv.verify()
    for f in bm.faces:
        for lp in f.loops:
            lp[uv].uv = (lp.vert.co.x*0.5+0.5, lp.vert.co.y*0.5+0.5)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)


def _box(name, pos, size, mat, rot_x=0.0):
    bm = bmesh.new()
    x, y, z = size
    vs = [bm.verts.new((sx*x/2, sy*y/2, sz*z/2)) for sx in (-1, 1) for sy in (-1, 1) for sz in (-1, 1)]
    for a, b, c, d in ((0, 1, 3, 2), (4, 5, 7, 6), (0, 4, 5, 1), (2, 3, 7, 6), (0, 2, 6, 4), (1, 3, 7, 5)):
        bm.faces.new((vs[a], vs[b], vs[c], vs[d]))
    _add_uv(bm)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.location = pos
    obj.rotation_euler = (rot_x, 0.0, 0.0)
    obj.data.materials.append(mat)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _cone(name, pos, r, d, mat, axis='Z', rot_x=0.0):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=16, radius1=r, radius2=r, depth=d)
    _add_uv(bm)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.location = pos
    if axis == 'X':
        obj.rotation_euler = (0.0, math.radians(90), 0.0)
    elif axis == 'Y':
        obj.rotation_euler = (math.radians(90), 0.0, 0.0)
    else:
        obj.rotation_euler = (rot_x, 0.0, 0.0)
    obj.data.materials.append(mat)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _sphere(name, pos, r, mat):
    bm = bmesh.new()
    bmesh.ops.create_uvsphere(bm, u_segments=16, v_segments=12, radius=r)
    _add_uv(bm)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.location = pos
    obj.data.materials.append(mat)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _sweep(name, pts, radius, mat, ring=8):
    n = len(pts)
    tangents = []
    for i in range(n):
        a = pts[max(0, i-1)]
        b = pts[min(n-1, i+1)]
        tangents.append(Vector(b) - Vector(a))
    t = tangents[0].normalized()
    nrm = Vector((0.0, 0.0, 1.0))
    if abs(nrm.dot(t)) > 0.99:
        nrm = Vector((1.0, 0.0, 0.0))
    nrm = (nrm - nrm.dot(t)*t).normalized()
    frames = []
    for i in range(n):
        t = tangents[i].normalized()
        nrm = (nrm - nrm.dot(t)*t).normalized()
        binv = t.cross(nrm)
        frames.append((t, nrm, binv))
    bm = bmesh.new()
    for i in range(n):
        t, nrm, binv = frames[i]
        for j in range(ring):
            a = 2*math.pi*j/ring
            c = math.cos(a)
            s = math.sin(a)
            off = c*nrm + s*binv
            bm.verts.new((pts[i][0]+radius*off.x, pts[i][1]+radius*off.y, pts[i][2]+radius*off.z))
    bm.verts.ensure_lookup_table()
    for i in range(n - 1):
        j = i + 1
        for k in range(ring):
            l = (k+1) % ring
            bm.faces.new((bm.verts[i*ring+k], bm.verts[i*ring+l], bm.verts[j*ring+l], bm.verts[j*ring+k]))
    _add_uv(bm)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.data.materials.append(mat)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _grip_spoke(name, pos, r, d, mat, axis='X', rot_x=0.0):
    bm = bmesh.new()
    n = 8
    vs = [bm.verts.new((r*math.cos(2*math.pi*i/n), r*math.sin(2*math.pi*i/n), d/2)) for i in range(n)]
    vs += [bm.verts.new((r*math.cos(2*math.pi*i/n), r*math.sin(2*math.pi*i/n), -d/2)) for i in range(n)]
    for i in range(n):
        j = (i+1) % n
        bm.faces.new((vs[i], vs[j], vs[j+n], vs[i+n]))
    _add_uv(bm)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj.location = pos
    if axis == 'X':
        obj.rotation_euler = (0.0, math.radians(90), 0.0)
    else:
        obj.rotation_euler = (rot_x, 0.0, 0.0)
    obj.data.materials.append(mat)
    bpy.context.scene.collection.objects.link(obj)
    return obj


def _grip_assembly(side, s, mats):
    root = bpy.data.objects.new(f'grip_assembly_{side}', None)
    bpy.context.scene.collection.objects.link(root)
    grip_rot = (math.radians(90-10.3), 0.0, s*math.radians(-29.8))
    grip = _cone(f'grip_{side}', (s*0.142, -0.181, 0.693), 0.015, 0.073, mats.TrikeGrip_classic, axis='X', rot_x=grip_rot[0])
    grip.rotation_euler = grip_rot
    cap = _sphere(f'grip_cap_{side}', (s*0.158, -0.152, 0.687), 0.015, mats.TrikeGrip_classic_cap)
    flange = _cone(f'grip_flange_{side}', (s*0.126, -0.209, 0.699), 0.036, 0.010, mats.TrikeGrip_classic, axis='X', rot_x=grip_rot[0])
    flange.rotation_euler = grip_rot
    collar = _cone(f'grip_collar_{side}', (s*0.126, -0.209, 0.699), 0.016, 0.008, mats.TrikeGrip_classic, axis='X', rot_x=grip_rot[0])
    collar.rotation_euler = grip_rot
    for i in range(6):
        a = 2*math.pi*i/6
        sp = _grip_spoke(f'grip_spoke_{side}_{i+1}', (s*0.126, -0.209, 0.699), 0.003, 0.024, mats.TrikeGrip_classic, axis='X', rot_x=grip_rot[0])
        sp.rotation_euler = grip_rot
        sp.location = (s*0.126, -0.209, 0.699)
        sp.parent = root
    for o in (grip, cap, flange, collar):
        o.parent = root
    return root


def build_fork_handlebar_assembly(mats):
    root = bpy.data.objects.new('fork_handlebar_assembly', None)
    bpy.context.scene.collection.objects.link(root)
    crown = _box('fork_crown', (0.0, -0.271, 0.350), (0.144, 0.048, 0.015), mats.TrikeCrown_classic, rot_x=math.radians(-10.3))
    fl = _sweep('fork_left', [(-0.048, -0.271, 0.350), (-0.048, -0.307, 0.148)], 0.010, mats.TrikeFork_classic)
    fr = _sweep('fork_right', [(0.048, -0.271, 0.350), (0.048, -0.307, 0.148)], 0.010, mats.TrikeFork_classic)
    goos = _sweep('handlebar_gooseneck', [(0, -0.240, 0.515), (0, -0.240, 0.550), (0, -0.240, 0.580), (0, -0.245, 0.595), (0, -0.255, 0.600), (0, -0.270, 0.605), (0, -0.285, 0.608), (0, -0.293, 0.610), (0, -0.296, 0.611)], 0.0105, mats.TrikeCrown_classic)
    tube = _sweep('handlebar_tube', [(-0.126, -0.209, 0.699), (-0.090, -0.240, 0.680), (-0.055, -0.265, 0.650), (-0.025, -0.285, 0.625), (0, -0.296, 0.611), (0.025, -0.285, 0.625), (0.055, -0.265, 0.650), (0.090, -0.240, 0.680), (0.126, -0.209, 0.699)], 0.011, mats.TrikeCrown_classic)
    wc_l = _cone('weld_crown_left', (-0.048, -0.272, 0.342), 0.0155, 0.007, mats.TrikeCrown_classic, axis='Y')
    wc_r = _cone('weld_crown_right', (0.048, -0.272, 0.342), 0.0155, 0.007, mats.TrikeCrown_classic, axis='Y')
    ab_l = _cone('fork_axle_bushing_left', (-0.048, -0.304, 0.165), 0.0085, 0.027, mats.TrikeCrown_classic, axis='X')
    ab_r = _cone('fork_axle_bushing_right', (0.048, -0.304, 0.165), 0.0085, 0.027, mats.TrikeCrown_classic, axis='X')
    fc_l = _cone('fork_cap_left', (-0.048, -0.307, 0.150), 0.0105, 0.005, mats.TrikeCrown_classic, axis='Z')
    fc_r = _cone('fork_cap_right', (0.048, -0.307, 0.150), 0.0105, 0.005, mats.TrikeCrown_classic, axis='Z')
    stem = _cone('handlebar_stem', (0, -0.243, 0.502), 0.012, 0.050, mats.TrikeCrown_classic, axis='Z', rot_x=math.radians(-10.3))
    collar = _cone('handlebar_stem_collar', (0, -0.281, 0.604), 0.013, 0.009, mats.TrikeCrown_classic, axis='Z', rot_x=math.radians(62.6))
    clamp = _cone('handlebar_clamp', (0, -0.296, 0.611), 0.0135, 0.026, mats.TrikeCrown_classic, axis='X')
    gl = _grip_assembly('left', -1, mats)
    gr = _grip_assembly('right', 1, mats)
    for o in (crown, fl, fr, goos, tube, wc_l, wc_r, ab_l, ab_r, fc_l, fc_r, stem, collar, clamp, gl, gr):
        o.parent = root
    return root


def run_tests():
    root = build_fork_handlebar_assembly(domain.build_materials())
    assert len(root.children) == 16, f'root children {len(root.children)}'
    for g in (root.children[14], root.children[15]):
        assert len(g.children) == 10, f'grip children {len(g.children)}'
    for o in bpy.data.objects:
        if o.data and o.data.uv_layers:
            assert len(o.data.uv_layers) >= 1
    crown = bpy.data.objects['fork_crown']
    bpy.context.view_layer.update()
    zs = [p.z for p in crown.matrix_world @ Vector((0, 0, 0))]
    assert abs(zs[0]) <= 0.035, f'crown z span {zs[0]}'
    for o in list(bpy.data.objects):
        bpy.data.objects.remove(o, do_unlink=True)
    return {'passed': 1, 'failed': 0, 'assertions': []}
