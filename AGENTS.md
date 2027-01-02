# AGENTS.md — Engineering Principles

Universal engineering guidelines for contributors and autonomous agents.

## 0. Writing Instruction Documents
- Keep standing instruction documents strictly abstract, timeless, and portable.
- Do not embed specific file paths, symbol names, tool flags, or one-off task examples; keep concrete operational details in dedicated skills or reference docs instead.

## 1. Generalize for the Problem Class
- Solve the **entire class of problems**, not just the single instance in front of you.
- Put reusable validation, budgeting, geometry generation, and post-processing into shared libraries, standard modules, or CLI tools — never into one-off scripts or asset-specific hacks.
- Keep domain-specific code strictly for **domain data and composition**.

## 2. Measure First, Change Safely
- Profile and measure real artifacts before optimizing. Never guess where cost, memory, or latency live.
- Isolate one variable per step (e.g., triangle reduction, topology merging, and texture packing as separate verifiable stages).
- Before refactoring existing code, write **equivalence/characterization tests** locking in current behavior and confirm they pass on the unmodified code first.
- For invariants and new behavior, work **TDD-first** (red → green), keeping assertions flat and deterministic (no hidden assertions inside branches or loops).

## 3. Binary, Test & Documentation Truthfulness
- Always verify against freshly built binaries and real outputs — never against stale artifacts or assumed defaults.
- Never document unimplemented flags, APIs, or behaviors as working; explicitly distinguish implemented capabilities from planned ones.
- Keep reference documentation concise and within enforced size limits.
