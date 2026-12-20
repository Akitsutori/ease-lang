# Coding Arena 20: Screen Events, Frame State, Scenes, Synth Noise & Randomness

Write a single Ease source file with pure, deterministic game-input logic over `screen` events and frame state, a scene builder, a random round dealer, and a noise alarm. No window needs to be opened.

## Types

Import the standard modules `screen`, `synth`, and `random`, and define:

- `RunState` — closed union `"running" | "stopped"`.
- `ButtonState` — closed union `"up" | "down"`.
- `GameState` — a record with exactly these fields (the hidden tests build it with `with` and set every field):
  `px`, `py`, `cursor_x`, `cursor_y`, `clicks`, `held`, `zoom` (all `number`), `last_key` (`text`), `button` (`ButtonState`), `run` (`RunState`).
- `Round` — a record with fields `order` (`sequence of text`), `leader` (`text`), `dice` (`number`).

## Event Rules

A single `screen.Event` changes a `GameState` according to its `kind` (all other fields stay unchanged):

| `kind` | effect |
|---|---|
| `"close"` | `run` becomes `"stopped"` |
| `"key"` | `last_key` becomes the event's `key`; key `"left"` moves `px` by `-10`, `"right"` by `+10`, `"up"` moves `py` by `-10`, `"down"` by `+10`; any other key does not move |
| `"key_down"` | `held` increases by 1; `last_key` becomes the event's `key` |
| `"key_up"` | `held` decreases by 1, never below `0` |
| `"click"` | `clicks` increases by 1; `cursor_x`/`cursor_y` become the event's `x`/`y` |
| `"mouse_down"` | `button` becomes `"down"`; cursor moves to the event's `x`/`y` |
| `"mouse_up"` | `button` becomes `"up"`; cursor moves to the event's `x`/`y` |
| `"move"` | cursor moves to the event's `x`/`y` |
| `"wheel"` | `zoom` changes by the event's `y`, clamped to `1..10` |

Once `run` is `"stopped"`, every later event is ignored.

## Requirements

Implement six top-level functions:

1. `apply_events state events` -> returns `GameState`.
   - `events` is a `sequence of screen.Event`. Apply them in order using the Event Rules.

2. `drain_inbox state events` -> returns `GameState`.
   - `events` is an `inbox of screen.Event` that is still **open** (it is never closed while this function runs).
   - Take every event currently queued, non-blocking, and apply each with the Event Rules. When the inbox is empty, stop and return the state. The inbox must be empty afterwards. Must never block or wait.

3. `apply_frame state frame` -> returns `GameState`.
   - `frame` is a `screen.FrameState`. Return `state` with: `cursor_x`/`cursor_y` set to the frame's `mouse_x`/`mouse_y`; `held` set to the number of entries in the frame's `keys`; `zoom` changed by the frame's `wheel_y`, clamped to `1..10`; `button` set to `"down"` if the frame's `mouse_down` is greater than `0`, else `"up"`; `run` set to `"stopped"` if the frame's `status` is `"closed"`, otherwise unchanged.

4. `build_scene state` -> returns `screen.Scene` with background `"#101820"` and exactly one item in each of these lists:
   - `boxes`: the player — at `px`/`py`, `width` and `height` `20`, color `"#00FF00"`, style `"solid"`.
   - `circles`: the cursor — at `cursor_x`/`cursor_y`, `size` equal to `4 * zoom`, color `"#FFFFFF"`, style `"outline"`.
   - `lines`: the aim line — `start` at the player (`px`, `py`), `finish` at the cursor, `width` `1`, color `"#FFFF00"`.
   - `triangles`: `start` at the player, `middle` at (`px + 10`, `py - 10`), `finish` at the cursor, color `"#FF0000"`, style `"outline"`.
   - `labels`: one label at `x = 4`, `y = 4` with content `"clicks:<clicks>"` (e.g. `"clicks:3"`), `size` `16`, color `"#FFFFFF"`.

5. `deal_round names sides` -> returns `Round`.
   - `order`: a random shuffle of `names` (same elements, same count).
   - `leader`: one randomly picked element of `names`.
   - `dice`: a random roll from `1` to `sides` inclusive.
   - Each call must be independently random (no fixed seed, no constant answers).

6. `sound_alarm tempo` -> returns `synth.melody`.
   - Build a melody with at least one note, `bpm` equal to `tempo`, waveform `"noise"`, volume `40`, repeating forever. Start playing it, then stop all playback, and return the melody.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
