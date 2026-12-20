# Coding Arena 13: Concurrent Worker Pipeline & Local HTTP Microservice

Write a single Ease source file that implements parallel item processing and a local HTTP microservice.

## Requirements

Implement two top-level functions:

1. `batch_echo items` -> returns a list of `text`.
   - Process all strings in `items` concurrently across parallel worker tasks (producing `"ok:<item>"` for each item) and return the collected results.
   - Note: each item in `items` must produce `"ok:<item>"` in the returned list (every input item represented).

2. `probe_routes payload extra_path` -> returns `text`.
   - Start a local HTTP server bound to an ephemeral port (`0`) with a background request handler that processes incoming HTTP requests:
     - `GET /ping` -> HTTP `200` plain text `"pong"`
     - `GET /status` -> HTTP `200` JSON `{"status":"healthy","mode":"bench"}`
     - `POST /echo` -> HTTP `200` plain text `"posted:<request_body>"`
     - Any other method/path -> HTTP `404` plain text `"missing"`
   - Query the live server over `http://127.0.0.1:<port>` for:
     1. `GET /ping` (body)
     2. `GET /status` (body)
     3. `POST /echo` with body `payload` (body)
     4. `GET <extra_path>` (body; any HTTP error status such as `404` yields an empty body `""`)
   - Cleanly shut down the server and background handler before returning so no background server leaks.
   - Return `"<ping_body>|<status_body>|<post_body>|<extra_body>"`.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
