# Coding Arena 14: Local Modules, Screen Scenes, Synth & Randomness

Write a single Ease source file that integrates a local sibling module (`./palette.ease`) with 2D scene rendering, audio synthesis, and randomness.

## Local Module Available at `./palette.ease`

Assume `./palette.ease` exists alongside your file at compile/test time and provides:
- `theme` — a record with fields `bg` (`text`), `accent` (`text`), `note_c4` (`text`), `note_e4` (`text`), and `note_g4` (`text`)
- `make_label_text tag score` -> returns `text` formatted as `"<tag>:<score>"`

## Requirements

Implement four top-level functions:

1. `roll_and_pick sides items` -> returns a record with fields:
   - `rolled` (`number`): result of rolling a `sides`-sided die (`1..sides`, inclusive).
   - `chosen` (`text`): one randomly picked element from `items` (a non-empty list of `text`).
   - `shuffled` (`list` of `text`): a shuffled copy of `items` containing the same number of elements.
   - `badge` (`text`): the string produced by calling `make_label_text` from `./palette.ease` with `chosen` and `rolled`.

2. `draw_preview_scene win title_text` -> clears the window and draws a 2D scene (`screen:clear` + `screen:draw`).
   - Set its background to `theme.bg` from `./palette.ease`.
   - Include at least one box, one circle, one line, and one triangle (colored with `theme.accent` or other valid hex colors), plus at least one text label whose content is `title_text`.

3. `render_preview_frame title_text` -> returns `text`.
   - Open a `320` x `200` window at `60` FPS with title `title_text`.
   - Call `draw_preview_scene cfg title_text` and `screen:show cfg` for one frame without blocking in an infinite loop.
   - Return `"open"` if the window opened, or `"closed"` if headless/unavailable.

4. `play_chime tempo` -> returns `number`.
   - Play a short melody using `theme.note_c4`, `theme.note_e4`, and `theme.note_g4` at the given `tempo`, stop playback afterwards, and return the number of notes in the melody (`3`).

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
