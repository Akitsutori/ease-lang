# Coding Arena 17: Legacy Log Import — `text` Module, Bytes & JSON Manifests

Write a single Ease source file that imports legacy log files of unknown encoding. Files are read as raw bytes, their encoding is detected with the `text` standard module, they are decoded (strictly, or with a replacement marker for damaged files), error codes are extracted with a text pattern, and an import is driven by a JSON manifest whose result is saved as UTF-8 text.

## Types

1. A text pattern type `ErrorCode`: the letter `E` followed by exactly three decimal digits (e.g. `E101`).
2. A record `ImportManifest` with fields `source` (`text`, path of the log file to import) and `legacy` (`text`, name of the 8-bit encoding to use when detection fails, e.g. `"windows-1252"` or `"koi8-r"`).
3. A record `ImportReport` with fields:
   - `manifest` (`ImportManifest`): the parsed manifest record.
   - `encoding` (the `text` module's encoding-kind union, `"utf-8" | "utf-16le" | "utf-16be" | "unknown"`): the encoding detected for the source file.
   - `code_count` (`number`): how many error codes the decoded log contains.
   - `first_code` (`text`): the first error code found, or `"none"` if there is none.

## Requirements

Implement five top-level functions. Every file is loaded **as bytes** (a `sequence of number`, values `0..255`); a missing file is treated as an empty byte sequence and must never crash.

1. `sniff_encoding path` -> returns the `text` module's encoding-kind union.
   - Load the file at `path` as bytes and return the encoding detected by the `text` module.
   - Expected results: UTF-16LE BOM (`FF FE`) -> `"utf-16le"`, UTF-16BE BOM (`FE FF`) -> `"utf-16be"`, valid UTF-8 (with or without BOM) -> `"utf-8"`, anything else (e.g. Windows-1252 bytes) -> `"unknown"`. A missing (empty) file detects as `"utf-8"`.

2. `decode_log path legacy` -> returns `text`.
   - Load the file at `path` as bytes and detect its encoding.
   - If the detected encoding is `"unknown"`, strictly decode the bytes using the encoding named by `legacy`.
   - Otherwise strictly decode the bytes using the detected encoding (a matching BOM is removed by the decoder, so `FF FE 41 00` decodes to `"A"`).
   - A missing file returns `""`.

3. `salvage_log path marker` -> returns `text`.
   - Load the file at `path` as bytes and decode it as `"utf-8"`, replacing every invalid byte sequence with `marker` instead of failing (e.g. bytes `"E303"`, `255`, `"ok"` with marker `"?"` -> `"E303?ok"`).
   - A missing file returns `""`.

4. `find_error_codes log_text` -> returns a `sequence of text`.
   - Return every span of `log_text` that matches `ErrorCode`, left to right, in order of appearance, using the `text` module's pattern extraction. Characters after the three digits are ignored, so `"E101,E2024 xE30 E999!"` yields `"E101"`, `"E202"`, `"E999"`. No match yields an empty sequence.

5. `import_log manifest_path out_path` -> returns `ImportReport`.
   - Load the file at `manifest_path` as text, parse it as JSON, and convert the result into an `ImportManifest` record (the manifest is a JSON object with exactly the keys `source` and `legacy`).
   - Decode the manifest's `source` file with `decode_log` (using the manifest's `legacy` encoding) and save the decoded text **as text** (UTF-8) to `out_path`.
   - Return an `ImportReport` with the parsed manifest, the encoding detected for the source file, the number of error codes in the decoded text, and the first error code (or `"none"`).

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
