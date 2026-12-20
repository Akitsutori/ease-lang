# Arena 04: Concurrency & Flow (`swarm over`, `inbox`, `spawn`, `take`, `-> stop`, `-> end`)

Write a single self-contained Ease program (no `test` block needed; hidden tests will be appended).
Output ONLY valid Ease code with no markdown fences and no explanation.

## Requirements

1. Define a record `def job`:
   - `id = 0`
   - `value = 0`
2. Write `to double_all nums returns sequence of number`:
   - Use `swarm over nums -> it * 2` to double every number in parallel.
3. Write a void procedure `to worker jobs out`:
   - Inside a `loop`, receive each `job` with `j = take jobs` (the loop ends when `jobs` is closed and empty).
   - For each received `j`:
     - If `j.value < 0`: call `close out`, then exit the procedure immediately with `-> end`.
     - If `j.value is 0`: exit the loop early with `-> stop`.
     - Otherwise: `put out (j with value = j.value * 10)`.
   - After the loop, call `close out`.
4. Write `to run_pipeline items returns sequence of job`:
   - Create `jobs = inbox of job` and `out = inbox of job`.
   - `spawn worker jobs out`.
   - Loop over `items` (`loop over items`) and `put jobs it`, then `close jobs`.
   - Collect all items from `out` into `res = sequence of job` with a `loop` around `r = take out` (`res = append res r`), and return `-> res`.

Use idiomatic Ease, explicit `returns <return_type>` on value-returning functions, and flat guards (max nesting depth <= 2).
