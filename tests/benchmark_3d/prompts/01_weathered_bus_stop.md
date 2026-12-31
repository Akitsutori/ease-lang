# Task 01: Weathered Bus Stop Shelter (`bus_shelter.glb`)

Build a photorealistic, game-ready 3D bus stop shelter resting cleanly on `y = 0` and export it as `bus_shelter.glb` via `screen:exportGlb` (plus a headless `test` block using `testing:memfs`).

## Specifications
- **Dimensions:** ~`3.2 m` wide (`X`), `2.6 m` tall (`Y`), `1.2 m` deep (`Z`), open at the front (`+Z`).
- **Frame:** Weathered teal painted steel square-tube posts (4 rear, 2 front, 2 side mid-posts), horizontal lower/mid/top rails, bench support beam with 3 legs, and semicircular gable infill panels at the roof ends.
- **Roof:** Arched **corrugated galvanized steel** roof with visible sinusoidal ribs along the arch, bare shiny zinc mixed with dark grime and rust streaks.
- **Glass:** 3 rear bays + 2 bays per side (split into upper and lower panes) of semi-transparent weathered glass with vertical rain/dirt streaks.
- **Bench:** 6 molded red plastic seats mounted along the rear beam (`seat_1`..`seat_6`) with **tapered trapezoidal backrests** — **seat #5 is missing its backrest** (leaving its empty dark mounting bracket visible), and **seat #4's backrest is slightly tilted** (`~5°`).
- **PBR Maps:** High-contrast procedural albedo, `roughness_map`, `metalness_map`, and `normal_map` (`256×256` or `512×512` in `main`, `32×32` in `test`). Sharp paint chipping with dark rims on steel and seats; vertical rain streaks on glass and backrests.
