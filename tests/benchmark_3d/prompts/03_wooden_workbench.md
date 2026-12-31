# Task 03: Carpenter's Wooden Workbench (`workbench.glb`)

Build a game-ready 3D carpenter's wooden workbench resting cleanly on `y = 0` and export it as `workbench.glb` via `screen:exportGlb` (plus a headless `test` block using `testing:memfs`).

## Specifications
- **Dimensions:** ~`1.8 m` wide (`X`), `0.88 m` tall (`Y`), `0.75 m` deep (`Z`).
- **Structure:** 4 sturdy chamfered legs (`screen:bevel`), lower stretchers and slatted storage shelf, thick multi-plank benchtop with recessed tool well, front wooden vise jaw with turned handle/screw (`screen:lathe`), and L-shaped steel corner brackets with bolt heads.
- **PBR Maps:** Procedural wood grain with wear/scratches (`albedo`, `roughness_map`, `normal_map`) and brushed/oxidized steel hardware (`metalness_map`).
