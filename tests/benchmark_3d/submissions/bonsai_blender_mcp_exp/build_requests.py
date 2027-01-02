"""Build controlled chat-request JSON files for bonsai_blender_mcp_exp.

Matches bonsai_tricycle_exp prompt structure:
- Stage 1 (v1_solid) & Phase D: system = blender_playbook.md + target_brief.md
- Phase C (standalone materials/*.py): system = blender_playbook.md only (mirrors bonsai_tricycle_exp)

Usage:
    python build_requests.py --out requests/01_domain.json --include-brief --user-file ...
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent


def make_request(user_prompt: str, include_brief: bool = True, out_path: str = "", assistant_history: list[dict] | None = None) -> dict:
    playbook = (HERE / "blender_playbook.md").read_text(encoding="utf-8")
    if include_brief:
        brief = (HERE / "target_brief.md").read_text(encoding="utf-8")
        sys_text = f"{playbook}\n\n---\n\n{brief}\n"
    else:
        sys_text = f"{playbook}\n"
    messages = [{"role": "system", "content": sys_text}]
    if assistant_history:
        messages.extend(assistant_history)
    messages.append({"role": "user", "content": user_prompt})
    payload = {"messages": messages}
    if out_path:
        p = Path(out_path)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(json.dumps(payload, indent=2, ensure_ascii=False), encoding="utf-8")
    return payload


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--out", required=True)
    p.add_argument("--user", default="")
    p.add_argument("--user-file", default="")
    p.add_argument("--no-brief", action="store_true")
    args = p.parse_args()
    user_text = Path(args.user_file).read_text(encoding="utf-8") if args.user_file else args.user
    make_request(user_text, include_brief=not args.no_brief, out_path=args.out)
    print(f"WROTE {args.out}")


if __name__ == "__main__":
    main()
