"""Compare logged token cost, time, and error rate between bonsai_tricycle_exp (Ease)
and bonsai_blender_mcp_exp (Blender Lab MCP).

Usage:
    python compare_metrics.py
"""
from __future__ import annotations

import glob
import json
import os
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
BASELINE = HERE.parent / "bonsai_tricycle_exp"
NUM_RE = re.compile(r"^(\d+)")


def parse_turn_num(name: str) -> int:
    m = NUM_RE.match(name)
    return int(m.group(1)) if m else 0


def load_ease_logs() -> list[dict]:
    out = []
    for path in sorted(glob.glob(str(BASELINE / "logs" / "*.json"))):
        name = os.path.basename(path)
        num = parse_turn_num(name)
        if num == 0:
            continue
        data = json.load(open(path, encoding="utf-8"))
        phase = "S1" if num <= 24 else ("PC" if num <= 33 else "PD")
        # In bonsai_tricycle_exp, only the final turn of each module passed (except PD audit T36).
        passed_turns = {5, 8, 9, 15, 17, 20, 24, 26, 28, 30, 33, 35, 40, 41, 44}
        out.append({
            "turn": num,
            "file": name,
            "phase": phase,
            "prompt_tokens": data.get("prompt_tokens", 0),
            "completion_tokens": data.get("completion_tokens", 0),
            "llm_seconds": data.get("seconds", 0.0),
            "tool_seconds": 0.0,
            "finish_reason": data.get("finish_reason", ""),
            "passed": num in passed_turns,
            "error_class": "" if num in passed_turns else ("CUTOFF" if data.get("finish_reason") == "length" else "FAIL"),
        })
    return out


def load_blender_logs() -> list[dict]:
    out = []
    for path in sorted(glob.glob(str(HERE / "logs" / "*.json"))):
        name = os.path.basename(path)
        data = json.load(open(path, encoding="utf-8"))
        meta_path = HERE / "meta" / name
        meta = json.load(open(meta_path, encoding="utf-8")) if meta_path.exists() else {}
        out.append({
            "turn": meta.get("turn", int(name.split("_")[0])),
            "file": name,
            "phase": meta.get("phase", "S1"),
            "prompt_tokens": data.get("prompt_tokens", 0),
            "completion_tokens": data.get("completion_tokens", 0),
            "llm_seconds": data.get("seconds", 0.0),
            "tool_seconds": meta.get("tool_seconds", 0.0),
            "finish_reason": data.get("finish_reason", ""),
            "passed": bool(meta.get("passed", False)),
            "error_class": meta.get("error_class", ""),
        })
    return out


def summarize(rows: list[dict], phase_filter: str | None = None) -> dict:
    sub = [r for r in rows if phase_filter is None or r["phase"] == phase_filter]
    n = len(sub)
    if n == 0:
        return {"turns": 0}
    pt = sum(r["prompt_tokens"] for r in sub)
    ct = sum(r["completion_tokens"] for r in sub)
    llm_s = sum(r["llm_seconds"] for r in sub)
    tool_s = sum(r["tool_seconds"] for r in sub)
    failed = sum(1 for r in sub if not r["passed"])
    retry_tok = sum(r["prompt_tokens"] + r["completion_tokens"] for r in sub if not r["passed"])
    cutoffs = sum(1 for r in sub if r["finish_reason"] == "length")
    return {
        "turns": n,
        "prompt_tokens": pt,
        "completion_tokens": ct,
        "total_tokens": pt + ct,
        "retry_tokens": retry_tok,
        "llm_seconds": llm_s,
        "tool_seconds": tool_s,
        "total_seconds": llm_s + tool_s,
        "avg_tps": (ct / llm_s) if llm_s > 0 else 0.0,
        "failed_turns": failed,
        "turn_error_rate_pct": (100.0 * failed / n),
        "cutoffs": cutoffs,
    }


def fmt_delta(base: float, cand: float) -> str:
    if base == 0:
        return "n/a"
    return f"{(cand - base) / base * 100.0:+.1f}%"


def print_block(title: str, e: dict, b: dict) -> None:
    print(f"\n=== {title} ===")
    if b["turns"] == 0:
        print(
            f"Ease: turns={e['turns']} prompt={e['prompt_tokens']:,} comp={e['completion_tokens']:,} "
            f"total={e['total_tokens']:,} retry_tok={e['retry_tokens']:,} llm_s={e['llm_seconds']:.1f} "
            f"err={e['failed_turns']}/{e['turns']} ({e['turn_error_rate_pct']:.1f}%) cutoffs={e['cutoffs']}"
        )
        print("Blender MCP: no turns logged yet.")
        return
    keys = [
        ("turns", "Turns"),
        ("prompt_tokens", "Prompt tokens"),
        ("completion_tokens", "Completion tokens"),
        ("total_tokens", "Total tokens"),
        ("retry_tokens", "Failed-turn tokens"),
        ("llm_seconds", "LLM seconds"),
        ("tool_seconds", "Tool/MCP seconds"),
        ("total_seconds", "Total seconds"),
        ("turn_error_rate_pct", "Turn error rate (%)"),
        ("cutoffs", "Cutoffs"),
    ]
    for k, label in keys:
        ev, bv = e[k], b[k]
        print(f"{label:22s} Ease={ev:10.1f}  Blender={bv:10.1f}  Delta={fmt_delta(ev, bv)}")


def main() -> None:
    ease_rows = load_ease_logs()
    blender_rows = load_blender_logs()
    for title, pf in [
        ("Stage 1 (v1_solid)", "S1"),
        ("Phase C (Materials)", "PC"),
        ("Phase D (Laws & Audit)", "PD"),
        ("Total (All Phases)", None),
    ]:
        print_block(title, summarize(ease_rows, pf), summarize(blender_rows, pf))


if __name__ == "__main__":
    main()
