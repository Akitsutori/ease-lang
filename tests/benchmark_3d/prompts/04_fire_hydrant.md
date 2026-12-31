# Task 04: Cast-Iron Fire Hydrant (`fire_hydrant.glb`)

Build a game-ready 3D cast-iron fire hydrant resting cleanly on `y = 0` and export it as `fire_hydrant.glb` via `screen:exportGlb` (plus a headless `test` block using `testing:memfs`).

## Specifications
- **Dimensions:** ~`0.85 m` tall (`Y`), `0.38 m` base flange diameter.
- **Geometry:** Bolted circular base flange (with 6–8 bolt heads around the rim), turned main barrel and domed bonnet (`screen:lathe`), top pentagon operating nut, two side hose nozzles + one larger front pumper nozzle with faceted/chained caps.
- **PBR Maps:** Chipped red industrial enamel revealing dark cast iron and rust underneath (`256×256`+ `albedo`, `roughness_map`, `metalness_map`, `normal_map` with crisp paint-edge relief).
