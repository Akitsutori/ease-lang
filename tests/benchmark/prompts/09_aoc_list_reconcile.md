# Coding Arena 09: Historian List Reconciliation

Write a single Ease source file that reconciles two integer columns parsed from messy multi-line text (Advent of Code style).

## Requirements

Implement three top-level functions:

1. `parse_columns raw_text` -> returns a map with keys `"left"` and `"right"`, each holding a list of numbers (`number`).
   - Input lines are separated by `\n` or `\r\n`, and may contain blank lines, leading/trailing spaces, and **multiple spaces** (or tabs) between the two integers on each line.
   - Example line: `"  3   4  "` yields `3` in `"left"` and `4` in `"right"`.
   - Ignore empty/whitespace-only lines.

2. `total_distance raw_text` -> returns `number`.
   - Parse the two columns, sort each column independently in ascending order, and sum `abs(left[i] - right[i])` across all pairs.
   - For `"3   4\n4   3\n2   5\n1   3\n3   9\n3   3"`, sorted left is `[1,2,3,3,3,4]` and sorted right is `[3,3,3,4,5,9]`, giving total distance `11`.

3. `similarity_score raw_text` -> returns `number`.
   - Parse the two columns, count how many times each number appears in `"right"`, and sum `x * count_in_right(x)` for every `x` in `"left"`.
   - For the example above, `3` appears 3 times (`3*3` x3 = 27), `4` appears 1 time (`4`), `2` appears 0 times, `1` appears 0 times -> total `31`.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
