# Coding Arena 10: Log Ledger & Account Rollup

Write a single Ease source file that parses an append-only transaction log, aggregates account balances, and produces a filtered summary.

## Input Format
Each line in `log_text` (separated by `\n` or `\r\n`) has one of these space-separated forms (with possible extra whitespace):
- `DEPOSIT <account> <amount>` — adds `amount` to `<account>`'s balance.
- `WITHDRAW <account> <amount>` — subtracts `amount` from `<account>`'s balance.
- `TRANSFER <from_account> <to_account> <amount>` — subtracts `amount` from `<from_account>` and adds `amount` to `<to_account>`.
- Blank lines or lines starting with `#` are ignored.
- An account starts at balance `0` the first time it is seen.
- Any unknown command or non-numeric amount should be safely ignored (not crash).

## Requirements

Implement three top-level functions:

1. `compute_balances log_text` -> returns a dictionary/map from account name (`text`) to final balance (`number`).
   - All accounts that appeared in valid transactions must be present with their net balance.

2. `top_accounts balances min_balance` -> returns a list of account records, each with fields `account` (`text`) and `balance` (`number`), containing only accounts with `balance >= min_balance`, sorted by `balance` descending (and if tied, `account` ascending — or deterministic order when balances are distinct).

3. `rollup_summary log_text min_balance` -> returns a summary record with fields:
   - `total_balance` (`number`): sum of all account balances in `balances`.
   - `account_count` (`number`): total number of distinct accounts.
   - `flagged` (`list` of `text`): account names from `top_accounts balances min_balance` in that sorted order.

## Constraints
- Write a single self-contained Ease program (no test block needed; hidden tests will be appended).
- Output ONLY valid Ease code with no markdown fences and no explanation.
- Include explicit return type contracts on all value-returning functions, and execute no side effects at top level.
