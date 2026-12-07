# Coding Arena 12: File Formats, Bytes & System Environment

Write a single Ease source file that handles CSV/text/byte file I/O with fallback handling, reads environment/time/CLI-argument state via the `system` standard module, and exposes pure helper functions.

## Requirements

Implement seven top-level functions:

1. `summarize_csv csv_path min_amount` -> returns a map/dictionary of category totals (`text` -> `number`).
   - First load the file at `csv_path` as plain text (treating a missing file as empty text).
   - If the text content is empty, return an empty map.
   - Otherwise, load the CSV file at `csv_path` (with columns `item`, `category`, `amount`).
   - Keep only rows where `amount` (converted to a number) is `>= min_amount`.
   - Accumulate `amount` per `category` and return the resulting `category -> total` map.

2. `export_report_csv out_path totals` -> returns `number` (count of rows written).
   - `totals` is a map/dictionary of `category` (`text`) -> `total` (`number`).
   - Save the category/total entries as a CSV file at `out_path` and return the number of rows written.

3. `load_text_or_default path fallback_text` -> returns `text`.
   - Load the file at `path` as plain text; if loading fails, return `fallback_text`.

4. `inspect_bytes path` -> returns a record with fields:
   - `status` (`text`: `"ok"` if loaded, `"missing"` if loading failed)
   - `byte_count` (`number`: number of bytes, `0` if failed)
   - `first_byte` (`number`: first byte value `0..255`, or `-1` if empty/failed)

5. `system_snapshot env_key default_val` -> returns a record with fields:
   - `env_val` (`text`: value of `env_key` from the system environment, or `default_val` if unset/empty)
   - `arg_count` (`number`: number of command-line arguments, `>= 0`)
   - `ok_code` (`number`: the system success status code, `0`)

6. `run_command_capture prog args_list` -> returns `text`.
   - Launch the external program `prog` with the text argument list `args_list` and return `"<exit_code>:<trimmed_stdout>"`.

7. `cleanup_file path` (no return value / void)
   - Delete a file or directory idempotently without crashing if `path` does not exist.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
