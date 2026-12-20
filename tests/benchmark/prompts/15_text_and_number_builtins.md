# Coding Arena 15: Text & Number Built-ins (Product Code Scoring)

Write a single Ease source file that normalises product codes, scores product ratings, and renders a catalog card, using Ease's built-in text and number functions.

## Records

Declare these two records with exactly these fields, in exactly this order (the hidden tests construct them and inspect their field order):

1. `Product`: `code` (`text`), `name` (`text`), `ratings` (`sequence` of `number`).
2. `ScoreCard`: `code` (`text`), `family` (`text`), `tier` (`text`), `total` (`number`), `mean` (`number`), `rounded` (`number`), `floored` (`number`), `gap` (`number`), `stars` (`number`).

## Requirements

Implement six top-level functions (helper functions are allowed):

1. `normalize_code raw` -> returns `text`.
   - Remove leading and trailing whitespace, convert to uppercase, then replace every space with `-`.
   - Example: `"  ab pro 7  "` -> `"AB-PRO-7"`.

2. `code_slug code` -> returns `text`.
   - Convert to lowercase, split on `-`, drop empty parts, and join the remaining parts with `_`.
   - Example: `"XY--9"` -> `"xy_9"`.

3. `score_product p target` -> returns a `ScoreCard` for the `Product` `p` and a `number` `target`:
   - `code`: `normalize_code` of `p.code`.
   - `family`: the first two characters of that normalised code.
   - `tier`: `"premium"` if the normalised code contains `"PRO"` anywhere, otherwise `"standard"`.
   - `total`: the sum of `p.ratings`; `mean`: their average (not rounded).
   - `rounded`: `mean` rounded to the nearest whole number; `floored`: `mean` rounded down.
   - `gap`: the absolute difference between `mean` and `target` (never negative).
   - `stars`: `rounded` clamped into the range `1`..`5` (below 1 becomes 1, above 5 becomes 5).

4. `label_slots code low high` -> returns a `sequence` of `text`.
   - The first element is `"BEGIN <code>"`, followed by one label `"<code>#<n>"` for every whole number `n` from `low` to `high` inclusive, in ascending order.
   - Example: `label_slots "AB-1" 3 5` -> `"BEGIN AB-1"`, `"AB-1#3"`, `"AB-1#4"`, `"AB-1#5"`.

5. `render_card p target` -> returns `text` with exactly three lines separated by a single newline character (no trailing newline). Let `card` be `score_product p target`:
   - Line 1: `CARD {<card.code>} len=<number of characters in card.code>` — the curly braces are literal characters in the output.
   - Line 2: `p.name` wrapped in literal double quotes, then a tab character, then `card.total`, then a tab character, then `card.stars`.
   - Line 3: the Windows-style path `C:\catalog\<slug>.txt` with literal backslashes, where `<slug>` is `code_slug card.code`. Write the `C:\catalog\` prefix as a raw (single-quoted) string literal.
   - Example: a `Product` with code `"  ab pro 7 "`, name `"Desk Lamp"`, ratings `4, 3, 4, 4` and target `5` renders as these three lines (tabs shown as `<TAB>`):
     ```
     CARD {AB-PRO-7} len=8
     "Desk Lamp"<TAB>15<TAB>4
     C:\catalog\ab_pro_7.txt
     ```

6. `describe_shape rec` -> returns `text` of the form `"<type name>:<field1>,<field2>,..."`, using the runtime type name of the record `rec` and its field names in declaration order, joined with `,`. It must work for any record, not only `Product` and `ScoreCard`.
   - Example: for a `Product`, `"Product:code,name,ratings"`.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
