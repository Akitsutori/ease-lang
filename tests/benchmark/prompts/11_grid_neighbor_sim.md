# Coding Arena 11: 2D Grid Neighbor Simulation

Write a single Ease source file that simulates a 2D cellular grid (Conway's Game of Life with finite, non-wrapping boundaries) using a compact 2D numeric grid representation.

## Rules
- Cells are either alive (`1`) or dead (`0`).
- Out-of-bounds neighbors (outside the grid boundaries of width columns by height rows) count as dead (`0`).
- Each cell has up to 8 neighbors (horizontal, vertical, diagonal).
- Standard transition rules for the next generation:
  - A live cell (`1`) stays alive (`1`) if it has `2` or `3` live neighbors; otherwise it becomes dead (`0`).
  - A dead cell (`0`) becomes alive (`1`) if it has exactly `3` live neighbors; otherwise it stays dead (`0`).

## Requirements

Implement three top-level functions:

1. `parse_grid raw_text` -> returns a 2D numeric grid (`grid`) where `#` is `1` and `.` is `0`.
   - Lines are separated by `\n` or `\r\n`; ignore empty lines.
   - Grid dimensions are `width` (number of characters per row) and `height` (number of non-empty rows).

2. `step_grid g steps` -> returns the resulting `grid` after advancing `steps` generations (`steps >= 0`).
   - If `steps` is `0`, return `g` unchanged.

3. `live_count g` -> returns `number` (total count of cells equal to `1` in `g`).

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
