# Coding Arena 21: Inbox Patterns, Worker Pools & Loop Control Flow

Write a single Ease source file that classifies text lines with pattern matching, maps work in parallel with `swarm`, runs a pool of background workers that share one job inbox and fan their results into one result inbox, relays a stream of union-typed signals, and drains an inbox without blocking.

## Required declarations

Declare these exactly (the hidden tests construct them):

- `Level`: closed text union of `"info"`, `"warn"`, `"error"`.
- `Job` record: `id` (number, default `0`), `line` (text, default `""`).
- `Outcome` record: `id` (number, default `0`), `label` (text, default `""`).
- `Tick` record: `n` (number, default `0`).
- `Halt` record: `code` (number, default `0`).
- `Signal`: union of the records `Tick` and `Halt`.

## Line classification (helper used by several functions)

Classify one text line into a label, trying these rules in order (first match wins):

1. The line is exactly the literal text `{"ping"}` (curly braces and double quotes included) -> `"raw"`.
2. The whole line is a number -> `"num:<double the number>"` (e.g. `"21"` -> `"num:42"`).
3. The line is `#` followed by exactly 3 characters (the code) and then anything (possibly nothing) -> `"code:<the 3 characters>"` (e.g. `"#40412"` -> `"code:404"`).
4. The line is a `Level` value, then `": "`, then any rest that is ignored -> `"level:<level>"` (e.g. `"warn: disk low"` -> `"level:warn"`; `"debug: x"` is not a `Level`).
5. Anything else -> `"other"`.

Use a single `match` with these arms.

## Requirements

Implement these six top-level functions:

1. `label_all lines` -> returns `sequence of text`.
   - Classify every line of the text sequence `lines` (same order), computed in parallel with `swarm over`.

2. `boost_grid g` -> returns `grid of number`.
   - For a `grid of number` `g`, return a grid of the same size where each cell becomes `value * 10 + x` (`x` is the cell's 1-based column), computed in parallel with `swarm over` the grid.

3. `count_inversions xs` -> returns `number`.
   - Count pairs of positions `i < j` in the number sequence `xs` where the element at `j` is smaller than the element at `i`.
   - Use two nested `loop over xs`; save the outer position before the inner loop.

4. `run_pool lines worker_count` -> returns `sequence of Outcome`.
   - Create one job inbox (`inbox of Job`) and one result inbox (`inbox of Outcome`).
   - `spawn` exactly `worker_count` workers that all read from the same job inbox. Each worker takes jobs until the job inbox is closed and empty, and for each job puts `Outcome` with the job's `id` and the classification label of its `line` into the result inbox.
   - Send one `Job` per line with `id` = the line's 1-based position, then close the job inbox.
   - The result inbox must be closed only after every worker has finished (e.g. a coordinator that counts worker completions through a third inbox), never earlier.
   - Collect all results by taking from the result inbox in a `loop` until it is closed and empty. The returned order may be arbitrary (the tests sort by `id`). With no lines, return an empty sequence.

5. `relay_signals signals` -> returns `sequence of number`.
   - `signals` is a `sequence of Signal`. Put them all into an `inbox of Signal`, close it, and have one spawned relay worker forward numbers into an `inbox of number` that you collect in order:
     - `Tick` with `n` not `0`: forward `n * 2`.
     - `Tick` with `n` = `0`: stop relaying (leave the loop with `-> stop`); the remaining signals are ignored.
     - `Halt`: forward its `code`, close the output inbox and end the worker immediately with `-> end` (nothing else is sent).
     - After the relay loop has ended normally (input closed and empty, or stopped by a zero `Tick`), forward `100` and close the output inbox.
   - Distinguish the variants with `if <signal> is <Variant>` narrowing.
   - Examples: `Tick 3, Tick 4` -> `6, 8, 100`; `Tick 1, Tick 0, Tick 5` -> `2, 100`; `Tick 2, Halt 7, Tick 9` -> `4, 7`.

6. `drain_ready ch` -> returns `sequence of number`.
   - `ch` is an `inbox of number` that may still be open and contains only non-negative numbers. Return every value that is available right now, in order, without ever blocking: use a non-blocking `take ... or <fallback>` with a negative fallback and stop at the first fallback.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
