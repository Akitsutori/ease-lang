# Arena 08: 2D `grid`, SIMD Arithmetic & Coordinate Projections

Write a single self-contained Ease program (no `test` block needed; hidden tests will be appended).
Output ONLY valid Ease code with no markdown fences and no explanation.

## Requirements

1. Write `to make_scaled_grid w h init_val scale offset returns grid of number`:
   - Creates `g = grid width w height h of init_val` and returns `g * scale + offset` using SIMD grid arithmetic.
2. Write `to safe_cell g x y returns number`:
   - Returns `get g x y or 0` (1-based coordinates).
3. Write `to bump_center g delta returns grid of number`:
   - Updates cell `(2, 2)` of `g` to `(safe_cell g 2 2) + delta` using `update g 2 2 ...`.
4. Write `to weighted_grid g returns grid of number`:
   - Uses a single-line grid projection `for each in g -> it.value + it.x * 10 + it.y`.
5. Write `to count_above g threshold returns number`:
   - Filters `g` with `filter g where it.value > threshold` and returns `size ...`.

Use idiomatic Ease: explicit `returns <return_type>` contracts on all `to` functions, zero unused variables, flat guards (max nesting depth <= 2).
