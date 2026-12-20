# Coding Arena 16: Set, Bag & Map Algebra (Warehouse Reconciliation)

Write a single Ease source file that reconciles stock between two warehouse docks ("north" and "south") using Ease's unordered containers: `set` for distinct SKUs, `bag` for counted units, and `map` for SKU -> quantity levels. A SKU is a `text` such as `"bolt"`; quantities are `number`s.

## Requirements

Define three records:
- `PoolReport` with fields `listing` (`sequence of text`), `focus_units` (`number`), `total_units` (`number`).
- `CatalogReport` with fields `skus` (`set of text`), `shared` (`sequence of text`), `sku_count` (`number`).
- `LevelSummary` with fields `total` (`number`), `skus` (`sequence of text`), `lines` (`text`), `status` (`text`).

Implement six top-level functions:

1. `starter_levels` (no parameters) -> returns `map of number by text`.
   - Return the opening stock written as a map literal: `"bolt"` -> `40`, `"nut"` -> `25`, `"washer"` -> `25`.

2. `pool_docks north_scans south_scans returned damaged focus` -> returns `PoolReport`.
   - `north_scans`, `south_scans`, `returned`, `damaged` are `sequence of text`; every element is one physical unit of that SKU. `focus` is a SKU (`text`).
   - Convert each dock's scans to a bag and combine both bags into one pooled bag (unit counts add up).
   - Add one unit to the pool for every element of `returned`.
   - Remove one unit from the pool for every element of `damaged`. A damaged entry whose SKU has no units left in the pool is ignored (it must not crash).
   - `listing`: every unit left in the pool as a `sequence of text`, sorted ascending (duplicates kept).
   - `focus_units`: how many units of `focus` are in the pool (`0` if none).
   - `total_units`: total number of units in the pool.

3. `catalog_skus north_scans south_scans featured retired` -> returns `CatalogReport`.
   - All four parameters are `sequence of text`.
   - `skus`: the `set` of distinct SKUs seen at either dock (set union), then with every SKU in `featured` added, then with every SKU in `retired` removed. Retired SKUs that are not in the set are ignored (must not crash).
   - `shared`: the SKUs that appear in BOTH `north_scans` and `south_scans`, distinct, sorted ascending, computed from the scans only (featured/retired do not affect it).
   - `sku_count`: number of SKUs in `skus`.

4. `apply_deltas levels deltas new_lines` -> returns `map of number by text`.
   - All three parameters are `map of number by text` (SKU -> quantity).
   - For every SKU in `deltas`: if the SKU is already in `levels`, its quantity becomes old quantity + delta (update the existing entry); otherwise add it as a new entry whose quantity is the delta.
   - Then remove every SKU whose quantity is `<= 0`.
   - Finally combine the result with `new_lines` (brand-new product lines). The SKUs of `new_lines` are guaranteed not to occur in the adjusted levels.
   - Return the resulting map.

5. `rank_skus levels limit` -> returns `sequence of text`.
   - Order the entries of `levels` by quantity descending, ties broken by SKU ascending, keep the first `limit` entries (all of them if `limit` exceeds the number of entries), and return each as `"<sku>=<quantity>"`, e.g. `"nut=30"`.

6. `summarize_levels levels threshold` -> returns `LevelSummary`.
   - `levels` is a `map of number by text`; `threshold` is a `number`.
   - `total`: the sum of all quantities in `levels` (`0` for an empty map).
   - `skus`: all SKUs of `levels`, sorted ascending.
   - `lines`: every entry formatted as `"<sku>:<quantity>"`, sorted ascending as text and joined with `","` (empty text for an empty map), e.g. `"axle:25,hinge:7,nut:30"`.
   - `status`, checked in this order:
     - `"empty"` if `levels` has no entries,
     - `"reorder"` if any SKU's quantity is below `threshold`,
     - `"balanced"` if no SKU's quantity is above `threshold * 3`,
     - `"overstocked"` otherwise.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
