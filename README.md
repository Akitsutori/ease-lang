<p align="center">
  <img src="assets/logo.svg" alt="Ease Logo" width="96" />
</p>

# Ease

In many traditional programming languages, both humans and LLMs fall into predictable traps: syntactic noise (brackets, semicolons, operator precedence), hidden state mutation, silent type coercions, and vague boolean flags that carry no **domain meaning**.

**Ease** tries to systematically remove these failure modes by design and facilitate structured, transparent reasoning: 

---
## Eliminating "Primitive Obsession" and Raw Booleans
In Ease, raw boolean conditions (`1 > 0`) cannot even be stored in variables or printed. The runtime explicitly rejects them with a TypeError, advising you to define a domain union instead. 
E.g. `def State = "free" | "occupied"` or `def Ticket = "vip" | "standard" | "none"`. For both humans and LLMs, this forces state to be self-documenting and exhaustive. You don't pass mysterious `true/false` flags around, but pass explicit domain concepts instead. 

## Separation of Data and Logic (Nouns vs. Verbs)
Data blueprints `def` are strictly logic-free, and records are immutable (updated via `with` copies). Functions (`to ... end`) are pure verbs with space-separated, arity-bound calls. 
No parentheses, no commas, no brackets. By stripping away syntactic punctuation, the code reads like a direct chain of logical reasoning, reducing token noise for LLMs and cognitive load for humans.

## Strict Boundaries. Form vs. Meaning
Ease separates _structural parsing_ from _domain validation_. External data (like JSON or CSV) must first be parsed into raw structure (`as json`) and then strictly validated against a `def` blueprint (`as ApiUser`), failing immediately if a required field is missing or a union variant is invalid. No silent defaults or hidden coercions. 
Once inside the system, business rules are expressed as clean, linear
`if <cond> -> <result>` guards.

## Verification as a First-Class Citizen
`test ... end` blocks with `expect ... is ...` live right alongside the code. For an LLM generating code or a human refactoring it, the specification and the implementation occupy the exact same mental and textual space. Adding leading `given <name> is <Type>` bindings reuses your existing `def` domains directly for automatic boundary testing, reachable-AST threshold harvesting, and counterexample shrinking — without a separate generator DSL.

## Deterministic, Safe Concurrency
Instead of shared-memory locks and race conditions, Ease models concurrency through explicit, typed message-passing (`inbox of <type>`, `put`, `take`, `spawn`) and isolated data-parallel workers (`swarm over`) that forbid mutating outer state.

## One Canonical Way of Doing Things
Ambiguity harms both humans and LLMs. Whenever a language offers three ways to write a loop, two ways to project a list, or optional punctuation, models mix them up and humans waste energy on style debates. Ease enforces **one canonical syntax per concept**: single-line projections (`loop over xs -> expr` without `end`), explicit multi-line statement blocks (`... end`), separate verbs for separate intents (`insert` vs. `update`, `size` vs. `count`), and extracting multi-line element logic into named `to` functions. *Good habits are made easy; bad habits are made syntactically hard.*

## Making Invalid States Unrepresentable
Ease has no `null`, no `undefined`, no uninitialized fields, and no raw booleans. Instead of stuffing every possible lifecycle state into one flat record full of `null`s and dummy defaults, Ease models valid states directly in the type system using **closed unions**, **numeric bounds**, **composable text patterns**, and **required fields**:

**1. The `null` trap in traditional languages:**
In most languages, an invoice starts as one flat object with nullable fields:
```js
// ❌ Forces every lifecycle phase into one flat shape:
invoice = {
  id: 1042,
  total_cents: 4900,
  status: "unpaid",
  paid_via: null,        // only valid when status === "paid"
  failure_reason: null   // only valid when status === "declined"
}
```
The hidden danger: nothing stops `{ status: "paid", paid_via: null, failure_reason: "expired_card" }` or `total_cents: -50` from existing in memory. Compiler guarantees are replaced by the silent promise that every caller will remember to check for `null` everywhere.

**2. The Ease domain model (no `0`-dummy, no `"0000"`, no `null`):**
```nim
def Currency       = "EUR" | "USD"
def Digit          = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def CardLast4      = "{Digit: 4}"         # exact 4 digits ("0042" ok, "0O42" -> TypeError)
def Cents          = number >= 0          # negative amounts impossible
def InvoiceId      = number >= 1
def WalletProvider = "apple_pay" | "paypal"
def FailureReason  = "expired_card" | "insufficient_funds" | "cancelled"

def Money
    cents    = Cents       # required field — no 0-dummy!
    currency = Currency    # defaults to "EUR"
end

def Card
    last4 = CardLast4      # required field — no "0000"-dummy!
end

def Wallet
    provider = WalletProvider
end

def PaymentMethod = Card | Wallet

def Settled
    method = PaymentMethod # required because Card has required last4
end

def Declined
    reason = FailureReason
end

def InvoiceState = "unpaid" | Settled | Declined

def Invoice
    id     = InvoiceId
    total  = Money
    status = InvoiceState
end
```

**3. Safe state transitions and compiler-enforced narrowing:**
```nim
to describe_method m returns text
    if m is Card   -> "card ****-{m.last4}"
    if m is Wallet -> "wallet {m.provider}"
end

to describe_status s returns text
    if s is "unpaid" -> "unpaid"
    if s is Settled  -> "paid via {describe_method s.method}"
    if s is Declined -> "declined: {s.reason}"
end

to invoice_summary inv returns text
    -> "Invoice #{inv.id} ({inv.total.cents} {inv.total.currency}): {describe_status inv.status}"
end

to start
    unpaid_inv = Invoice with id = 1042, total = (Money with cents = 4900, currency = "EUR"), status = "unpaid"
    paid_inv   = unpaid_inv with status = (Settled with method = (Card with last4 = "0042"))

    say invoice_summary unpaid_inv
    say invoice_summary paid_inv
end
start
```
- Accessing `s.method` outside `if s is Settled` is a compile-time `TypeError` — there is no `null` to forget.
- Passing `"0O42"` (letter `O`) to `Card.last4` or `-50` to `Money.cents` is a compile-time `TypeError` (and a runtime error for dynamic inputs).
- Adding `"refunded"` to `InvoiceState` later immediately flags every non-exhaustive `if s is ...` handler at compile time.

**4. Literal union & structural pattern types (`def` + `match`):**
```nim
def Decade   = "0" | "1" | "2" | "3"
def Year     = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def FullYear = "20{Decade: 1}{Year: 1}"   # only 2000–2039 ("2019" ok, "8080" -> rejected)

to extract_year line returns text
    res = match line
        "[{y as FullYear}] {...}" -> y
        else -> ""
    end
    -> res
end
```
`extract_year "[2019] Deployed v1"` returns `"2019"`, while `extract_year "[8080] Listening"` returns `""` — arbitrary 4-digit numbers like port `8080` or `"1999"` never leak through as valid years.


# How Ease Differs from Existing "LLM-Native" Paradigms



| Paradigm | Representative Projects | Core Assumption | Trade-off |
| :--- | :--- | :--- | :--- |
| **Prompt and Pipeline Orchestration** | BAML, LMQL, SGLang, Jac, Guidance, DSPy | LLMs are runtime primitives; code is written to steer, constrain, and validate LLM outputs. | Focuses on calling models, not improving how general software logic is authored or reasoned about. |
| **Machine and Token-Optimized** | NERD, B-IR, TBIR, Loom | Humans will stop writing code; syntax should maximize token density and single-byte opcodes. | Sacrifices human readability and auditability; turns code into an opaque assembly language for agents. |
| **Shared Cognitive Medium (Ease)** | Ease | **Humans and LLMs collaborate best when they share one unambiguous, noise-free mental model.** | Rejects both legacy C-style clutter and cryptic token compression in favor of explicit domain semantics. |

Ease does not assume your app is an LLM wrapper. You can build real systems: HTTP/TCP servers, WebAssembly games, discrete event simulations, and image processing pipelines, with zero AI runtime dependencies.

Token-compressed languages assume humans will only ever read high-level specs while agents maintain unreadable bytecode-like syntax. Ease bets on the opposite: **code is the specification**. When you strip away parentheses, brackets, commas and raw booleans, the resulting code is both _lower-token/lower-entropy for LLMs to generate_ and _effortless for humans to read, audit and reason about_.

LLMs hallucinate and humans introduce subtle bugs when a language permits ambiguous state. Ease eliminates those degrees of freedom at the language level through deterministic domain types, explicit state transitions, and compiler-enforced boundaries.

## Taste of Ease
```nim
def Ticket   = "vip" | "standard" | "none"
def Age      = number >= 0 and <= 130
def AgeInput = Age | "invalid"

def Visitor
    name = "Guest"
    age  = Age
    pass = Ticket
end

to check_entry person returns text
    if person.age < 18       -> "Denied: underage"
    if person.pass is "none" -> "Denied: no ticket"
    if person.pass is "vip"  -> "Welcome to the lounge, {person.name}"
    -> "Welcome to the main hall, {person.name}"
end

test "Entry rules and domain constraints"
    bob = Visitor with name = "Bob", age = 16, pass = "vip"
    lin = Visitor with name = "Lin", age = 22, pass = "none"
    ada = Visitor with name = "Ada", age = 28, pass = "vip"
    sam = Visitor with name = "Sam", age = 25, pass = "standard"

    expect check_entry bob is "Denied: underage"
    expect check_entry lin is "Denied: no ticket"
    expect check_entry ada is "Welcome to the lounge, Ada"
    expect check_entry sam is "Welcome to the main hall, Sam"
    expect not (-5 is Age)
    expect (-5 as Age or 0) is 0
end

test "Entry invariants across all Visitor domains"
    given person is Visitor
    expect person.age >= 18 or (check_entry person is "Denied: underage")
    expect person.age < 18 or (person.pass is not "none") or (check_entry person is "Denied: no ticket")
end

# Interactive boundary: untrusted text narrowed into domain types (no magic -1!)
to start
    user_name = ask "Name?"
    raw_age   = ask "Age?" as AgeInput or "invalid"
    user_pass = ask "Ticket (vip/standard/none)?" as Ticket or "none"

    if raw_age is "invalid"
        say "Denied: please enter a valid age (0-130)"
    else
        person = Visitor with name = user_name, age = raw_age, pass = user_pass
        say check_entry person
    end
end
start
```

With `given person is Visitor`, `ease test` automatically exercises `Ticket` variants, `Age` bounds (`0`, `130`), the internal `18` threshold harvested from `check_entry`'s AST (`17`, `18`, `19`), and seeded random samples — shrinking any failing input down to a minimal counterexample.

## Designed for In-Context Learning (`llms.txt`)

Because Ease has a compact, regular grammar with low syntactic entropy, the **entire language specification fits inside a single file: [`llms.txt`](llms.txt)**.

You do not need frontier-scale models, fine-tuning, or multi-turn repair loops to generate valid Ease code. Drop `llms.txt` into the context of a local open-weights model like **Gemma 4 31B**, and it can produce working, idiomatic Ease programs in a single pass—with built-in `test` blocks ready to verify its own output.

## Compiling Your Own Ease Programs

Download the `ease` binary for Windows or Linux from the [Releases](https://github.com/Akitsutori/ease-lang/releases) page, run any `.ease` file directly, or build a standalone executable / browser bundle (`--target web`).

```bash
# Run directly (console or window on Windows & Linux)
ease sample.ease

# Build a standalone executable (uses wazero + WASM internally, falling back to full runtime when needed)
ease build sample.ease -o sample

# Build a browser-ready bundle (index.html, ease_host.js, app.wasm)
ease build sample.ease --target web -o dist

# Render a headless 2x2 studio preview PNG (Front, Right, Back, 3/4 Iso) for 3D assets
ease preview asset.ease -out preview.png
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

