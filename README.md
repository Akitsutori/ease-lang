<p align="center">
  <img src="assets/logo.svg" alt="Ease Logo" width="96" />
</p>

# Ease

In many traditional programming languages, both humans and LLMs fall into predictable traps: syntactic noise (brackets, semicolons, operator precedence), hidden state mutation, silent type coercions, and vague boolean flags that carry no **domain meaning**.

**Ease** tries to systematically remove these failure modes by design and facilitate structured, transparent reasoning: 

---
## Eliminating "Primitive Obsession" and Raw Booleans
In EASE, raw boolean conditions (`1 > 0`) cannot even be stored in variables or printed. The runtime explicitly rejects them with a TypeError, advising you to define a domain union instead. 
E.g. `def state = "free" | "occupied"` or `def ticket = "vip" | "standard" | "none"`. For both humans and LLMs, this forces state to be self-documenting and exhaustive. You don't pass mysterious `true/false` flags around, but pass explicit domain concepts instead. 

## Separation of Data and Logic (Nouns vs. Verbs)
Data blueprints `def` are strictly logic-free, and records are immutable (updated via `with` copies). Functions (`to ... end`) are pure verbs with space-separated, arity-bound calls. 
No parentheses, no commas, no brackets. By stripping away syntactic punctuation, the code reads like a direct chain of logical reasoning, reducing token noise for LLMs and cognitive load for humans.

## Strict Boundaries. Form vs. Meaning
EASE separates _structural parsing_ from _domain validation_. External data (like JSON or CSV) must first be parsed into raw structure (`as json`) and then strictly validated against a `def` blueprint (`as api_user`), failing immediately if a required field is missing or a union variant is invalid. No silent defaults or hidden coercions. 
Once inside the system, business rules are expressed as clean, linear
`if <cond> -> <result>` guards.

## Verification as a First-Class Citizen
`test ... end` blocks with `expect ... is ...` and `expect ... is error` live right alongside the code. For an LLM generating code or a human refactoring it, the specification and the implementation occupy the exact same mental and textual space.

## Deterministic, Safe Concurrency
Instead of shared-memory locks and race conditions, EASE models concurrency through explicit, typed message-passing (`inbox of <type>`, `put`, `take`, `spawn`) and isolated data-parallel workers (`swarm for each in`) that forbid mutating outer state.

## One Canonical Way of Doing Things
Ambiguity is the enemy of both human comprehension and LLM code generation. Whenever a language offers three ways to write a loop, two ways toProject a list, or optional punctuation, models mix them up and humans waste energy on style debates. Ease enforces **one canonical syntax per concept**: single-line projections (`for each in xs -> expr`), explicit multi-line statement blocks (`... end`), and distinct verbs for distinct intents (`insert` vs. `update`, `size` vs. `count`). Good habits are made easy; bad habits are made syntactically impossible.

## Making Invalid States Unrepresentable
Ease has no `null`, no `undefined`, no uninitialized fields, and no raw booleans. Domain states are modeled as closed unions (`def status = "pending" | "paid" | "refunded"`) and immutable `def` records with guaranteed defaults. If a state makes no sense in your domain, the typechecker prevents you from expressing it in the first place—catching logic bugs at check-time rather than debugging crashes in production.


# How EASE differs from Existing "LLM-native" paradigms



| Paradigm | Representative Projects | Core Assumption | Trade-off |
| :--- | :--- | :--- | :--- |
| **Prompt and Pipeline Orchestration** | BAML, LMQL, SGLang, Jac, Guidance, DSPy | LLMs are runtime primitives; code is written to steer, constrain, and validate LLM outputs. | Focuses on calling models, not improving how general software logic is authored or reasoned about. |
| **Machine and Token-Optimized** | NERD, B-IR, TBIR, Loom | Humans will stop writing code; syntax should maximize token density and single-byte opcodes. | Sacrifices human readability and auditability; turns code into an opaque assembly language for agents. |
| **Shared Cognitive Medium (Ease)** | EASE | **Humans and LLMs collaborate best when they share one unambiguous, noise-free mental model.** | Rejects both legacy C-style clutter and cryptic token compression in favor of explicit domain semantics. |

EASE does not assume your app is an LLM wrapper. You can build real systems: HTTP/TCP servers, WebAssembly games, discrete event simulations, and image processing pipelines, with zero AI runtime dependencies.

Token-compressed languages assume humans will only ever read high-level specs while agents maintain unreadable bytecode-like syntax. EASE bets on the opposite: **code is the specification**. When you strip away parentheses, brackets, commas and raw booleans, the resulting code is both _lower-token/lower-entropy for LLMs to generate_ and _effortless for humans to read, audit and reason about_.

LLMs "hallucinate" and humans make bugs when a language permits ambiguous state. Ease eliminates those degrees of freedom at the language level, by trying to **make invalid states unrepresentable**.

## Taste of EASE
```ruby
def ticket = "vip" | "standard" | "none"

def visitor
    name = "Guest"
    age  = 0
    pass = ticket
end

to check_entry person returns text
    if person.age < 18        -> "Denied: underage"
    if person.pass is "none"  -> "Denied: no ticket"
    if person.pass is "vip"   -> "Welcome to the lounge, {person.name}"
    -> "Welcome to the main hall, {person.name}"
end

test "Entry rules cover all guards and fallthrough"
    bob   = visitor with name = "Bob", age = 16, pass = "vip"
    guest = visitor with name = "Lin", age = 22, pass = "none"
    ada   = visitor with name = "Ada", age = 28, pass = "vip"
    sam   = visitor with name = "Sam", age = 25, pass = "standard"

    expect check_entry bob   is "Denied: underage"
    expect check_entry guest is "Denied: no ticket"
    expect check_entry ada   is "Welcome to the lounge, Ada"
    expect check_entry sam   is "Welcome to the main hall, Sam"
end

# Interactive boundary: untrusted text input safely narrowed into domain types
user_name = ask "Name?"
user_age  = ask "Age?" as number or -1
user_pass = ask "Ticket (vip/standard/none)?" as ticket or "none"

person = visitor with name = user_name, age = user_age, pass = user_pass
say check_entry person

```

## Designed for In-Context Learning (`llms.txt`)

Because Ease has a compact, regular grammar with low syntactic entropy, the **entire language specification fits inside a single file: [`llms.txt`](llms.txt)**.

You do not need frontier-scale models, fine-tuning, or multi-turn repair loops to generate valid Ease code. Drop `llms.txt` into the context of a local open-weights model like **Gemma 4 31B**, and it can produce working, idiomatic Ease programs in a single pass—with built-in `test` blocks ready to verify its own output.

## Compiling Your Own Ease Programs

Download the `ease` standalone binary for Windows or Linux from the [Releases](https://github.com/Akitsutori/ease-lang/releases) page and compile any `.ease` file into a standalone native executable (`--target exe` default, `wasm-exe`, or `bundle`) or a WebAssembly bundle (`--target wasm`).

```bash
# Compile to a standalone executable (default; uses ease.exe on Windows)
ease build sample.ease -o sample

# Compile to a browser-ready WebAssembly bundle (index.html, ease_host.js, app.wasm)
ease build sample.ease --target wasm -o dist
```

You will also find a **VS Code Extension** (`ease-lang-<version>.vsix`) on the releases page providing `ease lsp` (diagnostics, hover, go-to-definition, outline, autocomplete), integrated debugging (`ease dap`), run/test actions, and syntax highlighting — see [`editors/vscode/README.md`](editors/vscode/README.md).

## You may be also interested in

- [`llms.txt`](llms.txt) — Complete single-page Ease language specification (ideal for humans & AI coding agents)
- [`examples/`](examples/) — Runnable programs, including 
    - [`07_http_server.ease`](examples/07_http_server.ease), 
    - [`08_haunted_hotel.ease`](examples/08_haunted_hotel.ease), 
    - [`10_game_server.ease`](examples/10_game_server.ease), 
    - [`11_chords_and_melodies.ease`](examples/11_chords_and_melodies.ease), 
    - [`12_pacman.ease`](examples/12_pacman.ease), 
    - [`13_tetris.ease`](examples/13_tetris.ease), 
    - [`14_game_of_life.ease`](examples/14_game_of_life.ease), 
    - [`15_image_filters.ease`](examples/15_image_filters.ease)
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — Repository layout, build prerequisites, full CLI & test commands, and language design invariants

