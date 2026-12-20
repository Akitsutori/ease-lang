# Arena 07: Constrained Domain Types, Required Fields, `set`/`bag` & `map`

Write a single self-contained Ease program (no `test` block needed; hidden tests will be appended).
Output ONLY valid Ease code with no markdown fences and no explanation.

## Requirements

1. Define `def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"`.
2. Define a text pattern type `def BoxId = "BX-{Digit: 4}"`.
3. Define a constrained number type `def Cents = number >= 0`.
4. Define a constrained number type `def Freq = number >= 1`.
5. Define a record `def FeeEntry` with required fields:
   - `box = BoxId`
   - `fee = Cents`
   - `freq = Freq`
6. Define a record `def BoxFreq` with required fields:
   - `box = BoxId`
   - `freq = Freq`
7. Write `to parse_valid_boxes lines returns sequence of BoxId`:
   - Filters `lines` (a `sequence of text`) to keep only valid `BoxId` strings, returning a `sequence of BoxId` in original order.
8. Write `to top_boxes boxes limit returns sequence of BoxFreq`:
   - Counts occurrences of each `BoxId` in `boxes` using `bag` and `set` (with `count`), builds `BoxFreq` records, sorts by `-it.freq, it.box`, and returns the first `limit` items (`slice ... 1 limit`, or empty `sequence of BoxFreq` if `limit <= 0` or `boxes` is empty).
9. Write `to lookup_fee fees box_id fallback_cents returns Cents`:
   - Given `fees` (a `map of Cents by BoxId`), looks up `box_id` with `get fees box_id or fallback_cents`.

Use idiomatic Ease: explicit `returns <return_type>` contracts on all `to` functions, all `def` declarations at top-level before `to`, zero unused variables, flat guards (max nesting depth <= 2).
