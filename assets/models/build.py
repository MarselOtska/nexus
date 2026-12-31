"""blender -b --factory-startup -P assets/models/build.py"""

import math
import os

import bpy as b
from mathutils import Vector

b.ops.wm.read_factory_settings(use_empty=True)
colors = [
    "192330",
    "344453",
    "8799ac",
    "cedce4",
    "f39232",
    "192026",
    "40658b",
    "f7c052",
    "996945",
    "78bada",
    "101923",
]
materials = []
for i, h in enumerate(colors):
    m = b.data.materials.new("finish-" + str(i))
    m.diffuse_color = tuple((int(h[j : j + 2], 16) / 255) ** 2.2 for j in (0, 2, 4)) + (
        1,
    )
    m.metallic = 0.35 if i in (1, 2, 3) else 0.08
    m.roughness = 0.42
    m.use_nodes = True
    shader = m.node_tree.nodes.get("Principled BSDF")
    shader.inputs["Base Color"].default_value = m.diffuse_color
    shader.inputs["Metallic"].default_value = m.metallic
    shader.inputs["Roughness"].default_value = m.roughness
    materials.append(m)
parts = []


def finish(o, c, bev):
    m.use_nodes = True
    shader = m.node_tree.nodes.get("Principled BSDF")
    shader.inputs["Base Color"].default_value = m.diffuse_color
    shader.inputs["Metallic"].default_value = m.metallic
    shader.inputs["Roughness"].default_value = m.roughness
    o.data.materials.append(materials[c])
    if bev:
        mod = o.modifiers.new("edge", "BEVEL")
        mod.width = bev
        mod.segments = 2
    parts.append(o)
    return o


def box(x, y, z, w, d, h, c=2, bev=0.035):
    b.ops.mesh.primitive_cube_add(size=1, location=(x, y, z))
    o = b.context.object
    for v in o.data.vertices:
        v.co.x *= w
        v.co.y *= d
        v.co.z *= h
    return finish(o, c, min(bev, min(w, d, h) / 4))


def pipe(a, d, r, c=2):
    a, d = Vector(a), Vector(d)
    b.ops.mesh.primitive_cylinder_add(
        vertices=24, radius=r, depth=(d - a).length, location=(a + d) / 2
    )
    o = b.context.object
    o.rotation_euler = (d - a).to_track_quat("Z", "Y").to_euler()
    return finish(o, c, 0.018)


def join(name):
    b.ops.object.select_all(action="DESELECT")
    for o in parts:
        o.select_set(True)
    b.context.view_layer.objects.active = parts[0]
    b.ops.object.convert(target="MESH")
    b.ops.object.join()
    obj = b.context.object
    obj.name = name
    b.ops.object.origin_set(type="ORIGIN_CURSOR")
    parts.clear()
    return obj


box(0, 0, -0.45, 40, 24, 0.75, 0, 0.2)
box(0, 0, -0.06, 39.8, 23.8, 0.12, 1)
for x in range(-18, 20, 2):
    box(x, 0, 0.003, 0.022, 23.8, 0.006, 0, 0)
for y in range(-10, 12, 2):
    box(0, y, 0.003, 39.8, 0.022, 0.006, 0, 0)
for y in (-10, 7, -0.5):
    box(0, y, 0.015, 37, 0.075, 0.02, 7)
    for x in range(-18, 19, 2):
        box(x, y + 0.24, 0.015, 1, 0.05, 0.02, 3)
for x in (-18, -9, 0, 9, 18):
    box(x, 10, 2.4, 0.34, 0.34, 4.8, 2)
    box(x, 10, 0.5, 0.5, 0.5, 1, 7)
    box(x, 9.3, 4.6, 0.24, 1.8, 0.2, 2)
    box(x, 8.5, 4.55, 3, 0.32, 0.14, 3)
for z in (2.9, 3.35, 3.8):
    pipe((-18, 9.85, z), (18, 9.85, z), 0.14, 6 if z == 2.9 else 2)
    for x in (-16, -7, 7, 16):
        pipe((x, 9.85, z), (x + 0.16, 9.85, z), 0.2, 1)
box(0, 10, 4.55, 36, 0.25, 0.32, 1)
for x in (-16, -14, -12, 12, 14, 16):
    for y in (-8, -6):
        box(x, y, 0.76, 1.78, 1.78, 1.5, 8)
        for dx in (-0.6, 0.6):
            box(x + dx, y, 0.76, 0.09, 1.81, 1.53, 5)
        box(x, y - 0.91, 1, 0.55, 0.02, 0.28, 3)
for x in (-17, 17):
    box(x, 3, 1.55, 2, 2, 3.1, 3)
    box(x, 1.98, 2, 1.5, 0.1, 1, 0)
    box(x, 1.91, 2.1, 1.1, 0.04, 0.5, 9)
    for i in range(6):
        box(x, 1.96, 0.4 + i * 0.12, 1.25, 0.04, 0.05, 1)
join("structure")
for sign in [-1, 1]:
    x = sign * 7
    for y in (-3.7, -1.3):
        box(x, y, 1, 13.4, 0.22, 0.48, 2)
        box(x, y, 1.27, 13.4, 0.1, 0.08, 7)
        for dx in (-6, -2, 2, 6):
            box(x + dx, y, 0.5, 0.2, 0.2, 1, 1)
    box(x, -2.5, 1, 13.3, 2.2, 0.35, 5)
    for i in range(34):
        box(x - 6.4 + i * 0.39, -2.5, 1.18, 0.05, 2.15, 0.025, 1)
    join("conveyor-00" + str(1 if sign < 0 else 2))
for i in [1, 2]:
    pipe((0, 0, 0), (0, 0, 0.44), 1.48, 1)
    pipe((0, 0, 0.44), (0, 0, 0.95), 1.17, 4)
    pipe((0, 0, 0.95), (0, 0, 1.8), 0.82, 5)
    for a, d, r in [
        ((0, 0, 1.65), (-0.78, 0, 4.45), 0.64),
        ((-0.78, 0, 4.45), (0.7, -2.6, 3.95), 0.46),
        ((0.7, -2.6, 3.95), (0.7, -2.6, 3.18), 0.32),
    ]:
        pipe(a, d, r, 4)
        x, y, z = a
        pipe((x - r, y, z), (x + r, y, z), r * 1.12, 4)
        pipe((x - r - 0.05, y, z), (x + r + 0.05, y, z), r * 0.78, 0)
        pipe((x - r - 0.08, y, z), (x + r + 0.08, y, z), r * 0.45, 2)
    for dx in (0.35, 1.05):
        box(dx, -2.6, 2.91, 0.1, 0.3, 0.64, 2)
    pipe((0, 0.48, 1.3), (-0.8, 0.48, 4.65), 0.09, 0)
    pipe((-0.8, 0.48, 4.65), (0.7, -2.45, 4.28), 0.09, 0)
    join("arm-00" + str(i)).location = ((-7 if i == 1 else 7), 1, 0)
for i, x in enumerate((-5, 0, 5)):
    box(x, -7, 0.23, 3.9, 2.6, 0.46, 0)
    pipe((x - 1.6, -7, 1.35), (x + 1.45, -7, 1.35), 1, 6)
    for j in range(13):
        a = x - 1.45 + j * 0.19
        pipe((a, -7, 1.35), (a + 0.07, -7, 1.35), 1.09, 6)
    pipe((x + 1, -7, 1.35), (x + 1.55, -7, 1.35), 0.97, 2)
    pipe((x + 1.55, -7, 1.35), (x + 2, -7, 1.35), 0.35, 5)
    box(x, -7, 2.43, 1, 1, 0.45, 1)
    join("motor-00" + str(i + 1))
for x in (-13, -10.5):
    pipe((x, 5, 0.15), (x, 5, 4.3), 1.1, 3)
    for z in (0.3, 3.9):
        pipe((x, 5, z), (x, 5, z + 0.18), 1.15, 6)
    pipe((x, 5, 4.3), (x, 5, 4.75), 0.18, 2)
    pipe((x, 5, 4.75), (x, 9.8, 4.75), 0.16, 2)
join("compressor-001")
box(0, -2.5, 1, 3.5, 3, 2, 3)
for x in (-1.6, 1.6):
    for y in (-3.85, -1.15):
        box(x, y, 2.95, 0.2, 0.2, 2.2, 7)
box(0, -2.5, 4.15, 3.7, 3.3, 0.55, 3)
box(0, -3.95, 3, 2.8, 0.08, 1.65, 6)
box(0.7, -4.05, 3, 0.95, 0.1, 0.65, 0)
box(0.7, -4.12, 3, 0.8, 0.04, 0.49, 9)
join("packaging-001")
box(11.5, 5, 1.65, 6.6, 3.5, 3.3, 3)
for x in (10, 13):
    pipe((x, 5, 3.3), (x, 5, 3.5), 1.35, 0)
    for i in range(6):
        box(x, 5, 3.55, 2.45, 0.14, 0.08, 2).rotation_euler.z = i * math.pi / 6
for j in range(11):
    box(11.5, 3.2, 0.45 + j * 0.22, 6, 0.1, 0.1, 1)
join("cooling-001")
b.ops.export_scene.gltf(
    filepath=os.path.abspath("apps/dashboard/public/factory.glb"),
    export_format="GLB",
    export_yup=True,
)
