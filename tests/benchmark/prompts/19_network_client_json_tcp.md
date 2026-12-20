# Coding Arena 19: Network Client, JSON Replies & TCP Line Server

Write a single Ease source file that runs a local JSON HTTP API, talks to it through a configured `network` client (custom headers, timeout, full request/response records), and runs a raw TCP line server. Use the `network` standard module (`import network`). Everything runs on `127.0.0.1` with port `0` (ephemeral); no external hosts.

## Requirements

Implement four top-level functions:

1. `start_api requests` -> returns `number` (the bound port).
   - `requests` is an inbox of `network.http_request` created and later closed by the caller.
   - Start an HTTP server on port `0` that delivers requests into `requests`, and start a background handler that takes requests from it and answers:
     - `GET /whoami` -> status `200`, a JSON object (map of text by text) `{"agent": <value of the request header x-agent>, "path": <request path>}`. If the request has no `x-agent` header, `agent` is `"anon"`. Header names arrive lowercase.
     - `POST /items` -> parse the request body as JSON object with text fields `item` and `note`; reply status `201` with a JSON object `{"item": <item>, "note": "stored:<note>"}`.
     - `/slow` (any method) -> never reply (leave the request unanswered).
     - Anything else -> status `404`, plain text `"nope:<request path>"`.
   - JSON replies must be sent with the network module's JSON reply (response `content-type` contains `application/json`); the 404 reply is plain text (`text/plain`).
   - Return the bound port (`> 0`).

2. `make_client port agent` -> returns `network.network`.
   - A client record with `url` = `"http://127.0.0.1:<port>"`, `timeout` = `1` (second), and `headers` containing exactly one entry: `"x-agent"` -> `agent`.

3. `probe_api client` -> returns a record with fields:
   - `who` (`text`): GET `/whoami` with the network module's simple fetch, parse the body as JSON, take its `agent` field.
   - `created_status` (`number`): send a full `network.http_request` with method `POST`, path `/items`, body = the JSON encoding of the object `{"item": "lamp", "note": "fragile"}` via the module's general request call; the response status.
   - `content_type` (`text`): the `content-type` header of that same response (`""` if absent).
   - `item_name` (`text`): the `item` field of that response body parsed as JSON.
   - `sent_note` (`text`): POST the same object (as a map) to `/items` with the module's simple send call, parse the returned body as JSON, take its `note` field.
   - `missing_status` (`number`) and `missing_body` (`text`): status and body of a general GET request to `/nope`.
   - `slow_failed` (`text`): `"yes"` if a general GET request to `/slow` comes back with a non-empty `error` field (it must fail because of the client's 1-second timeout), otherwise `"no"`.
   - All requests go through `client` so its `x-agent` header and timeout apply. The whole call must finish in well under 3 seconds.

4. `tcp_roundtrip word tag` -> returns `text`.
   - Create an inbox of `network.tcp_client`, start a TCP server on port `0` delivering accepted connections into it, and run a background acceptor that serves every connection concurrently.
   - Per connection: read text lines from the client until an empty line. The first line has the form `GET /<word> HTTP/1.1`; later lines are headers `Name: value` (match the header name case-insensitively). Then send back over TCP the text `HTTP/1.0 200 OK\r\nContent-Type: text/plain\r\nConnection: close\r\n\r\n` followed by the body `tcp:<WORD in upper case>:<value of the x-tag header, or "" if absent>`, and close that client connection.
   - Exercise the server from the same function: make a general HTTP GET request to `http://127.0.0.1:<tcp_port>/<word>` with the header `X-Tag` = `tag` and a timeout of 2 seconds.
   - Close the TCP client inbox (shutting the server down) and return the response body.
   - Example: `tcp_roundtrip "hello" "t1"` returns `"tcp:HELLO:t1"`.

Shut down everything you start (close every inbox you create) so the program and the test run end on their own.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
