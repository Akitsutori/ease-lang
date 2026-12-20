# Coding Arena 18: System Processes, Clocks & Runbooks

Write a single Ease source file that launches external programs through the `system` standard module (arguments, working directory, stdin, environment overrides, timeout and output cap), reads time/argument/environment state, cleans up scratch files, and ends with a runbook `step` block.

Assume the Go toolchain (`go` and `gofmt`) is on `PATH` when your file is tested.

## Requirements

Implement five top-level functions:

1. `run_capture prog arg_list` -> returns `text`.
   - Launch the external program `prog` with the text argument list `arg_list` (no stdin, no extra environment, current directory).
   - Return `"<exit_code>|<stdout>|<stderr>"`, where `<stdout>` and `<stderr>` are the captured output streams with surrounding whitespace trimmed.
   - A non-zero exit code is a normal result, not an error (e.g. `go` with an unknown subcommand returns code `2`, empty stdout, and an error message on stderr).

2. `pipe_through prog arg_list input_text` -> returns `text`.
   - Launch `prog` with `arg_list`, feeding `input_text` to the program's standard input.
   - Return the program's stdout with surrounding whitespace trimmed (e.g. piping unformatted Go source through `gofmt` with no arguments returns the formatted source).

3. `run_in_dir prog arg_list work_dir extra_env` -> returns `text`.
   - `extra_env` is a map of `text` (value) by `text` (variable name); it may be empty.
   - Launch `prog` with `arg_list` inside the working directory `work_dir` (`""` means the current directory), with every entry of `extra_env` set as an environment variable for the child (on top of the inherited environment).
   - Return the child's stdout with surrounding whitespace trimmed.

4. `format_scratch scratch_path source` -> returns `text`.
   - Save `source` as plain text to the file `scratch_path`.
   - Run `gofmt` with the single argument `scratch_path` and capture its stdout.
   - Delete the file at `scratch_path` with the `system` module before returning (the file must no longer exist afterwards).
   - Return the captured stdout with surrounding whitespace trimmed.

5. `stamp_run prog arg_list limit_sec cap_mb` -> returns a record with fields:
   - `started_at` (`text`): the current UTC time from the `system` module, read just before launching the program.
   - `elapsed_ms` (`number`): milliseconds the launch took, measured with the `system` module's monotonic clock (clock after the run minus clock before it).
   - `status` (`text`): `"ok"` if the exit code equals the `system` module's success code constant, otherwise `"failed"`.
   - `captured_bytes` (`number`): the `size` of the captured stdout text.
   - `arg_count` (`number`): the number of command-line arguments the Ease program itself received.
   - `ci_mode` (`text`): the value of the `CI` variable in the Ease program's own environment, or `"local"` if it is not set.
   - Launch `prog` with `arg_list`, a timeout of `limit_sec` seconds and an output cap of `cap_mb` megabytes per stream (with a tiny cap such as `0.0005`, only about `cap_mb * 1024 * 1024` bytes of stdout are kept).

## Runbook Step

After the functions, add exactly one runbook block titled `"Toolchain smoke check"` that:
- calls `run_capture` with program `go` and the single argument `version`,
- exits the program with the message `"go toolchain unavailable"` (using the `system` module) if the result does not contain `"go version"`,
- then asserts with a flat `expect` that the result's first two characters are `"0|"`.

Running the file with `ease run` must execute this step and exit `0` on a machine with Go installed.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level outside the required `step` block.
