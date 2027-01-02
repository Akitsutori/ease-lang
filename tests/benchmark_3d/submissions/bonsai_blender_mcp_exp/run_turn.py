"""Controlled turn runner for bonsai_blender_mcp_exp.

Matches tests/benchmark_3d/llmturn/main.go sampling and log schema exactly, while also
recording tool/MCP execution metadata into meta/<log>.json for compare_metrics.py.

Usage:
    python run_turn.py --req requests/01_domain.json --out domain.py --log logs/01_domain.json
    python run_turn.py --record-meta logs/01_domain.json --phase S1 --module domain --tool-secs 0.42 --passed true --error-class "" --note "8/8 passed"
"""
from __future__ import annotations

import argparse
import json
import re
import time
import urllib.error
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
FENCE_RE = re.compile(r"```(?:python|py)?\s*\n(.*?)```", re.DOTALL | re.IGNORECASE)


def extract_python_code(content: str) -> str:
    matches = FENCE_RE.findall(content)
    if matches:
        # Pick the longest fenced block when multiple blocks appear.
        return max(matches, key=len).strip() + "\n"
    cleaned = re.sub(r"^\s*```(?:python|py)?\s*\n?", "", content, flags=re.IGNORECASE)
    cleaned = re.sub(r"\n?```\s*$", "", cleaned)
    return cleaned.strip() + "\n"


def send_turn(args: argparse.Namespace) -> None:
    req_path = Path(args.req)
    tr = json.loads(req_path.read_text(encoding="utf-8"))
    payload = {
        "messages": tr["messages"],
        "temperature": args.temp,
        "max_tokens": args.max_tokens,
        "seed": args.seed,
    }
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        args.url.rstrip("/") + "/v1/chat/completions",
        data=data,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    start = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=args.timeout) as resp:
            raw = resp.read().decode("utf-8")
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")
        raise SystemExit(f"HTTP {exc.code}: {body}") from exc
    secs = time.monotonic() - start

    parsed = json.loads(raw)
    choice = parsed["choices"][0]
    msg = choice["message"]
    usage = parsed.get("usage", {})
    pt = int(usage.get("prompt_tokens", 0))
    ct = int(usage.get("completion_tokens", 0))
    tps = (ct / secs) if secs > 0 else 0.0
    content = msg.get("content", "") or ""
    reasoning = msg.get("reasoning_content", "") or ""
    finish = choice.get("finish_reason", "")

    if args.out:
        out_path = Path(args.out)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(extract_python_code(content), encoding="utf-8")

    if args.log:
        log_path = Path(args.log)
        log_path.parent.mkdir(parents=True, exist_ok=True)
        entry = {
            "turn": log_path.name,
            "url": args.url,
            "finish_reason": finish,
            "prompt_tokens": pt,
            "completion_tokens": ct,
            "seconds": round(secs, 4),
            "tokens_per_sec": round(tps, 2),
            "reasoning": reasoning,
            "content": content,
            "extracted_path": args.out or "",
        }
        log_path.write_text(json.dumps(entry, indent=2, ensure_ascii=False), encoding="utf-8")

    print(f"finish={finish} prompt_tok={pt} comp_tok={ct} secs={secs:.2f} tps={tps:.1f} out={args.out or ''}")


def record_meta(args: argparse.Namespace) -> None:
    log_path = Path(args.record_meta)
    meta_path = HERE / "meta" / log_path.name
    meta_path.parent.mkdir(parents=True, exist_ok=True)
    turn_num = int(log_path.name.split("_")[0])
    meta = {
        "turn": turn_num,
        "phase": args.phase,
        "module": args.module,
        "tool_seconds": round(args.tool_secs, 4),
        "passed": args.passed.lower() in ("1", "true", "yes", "pass"),
        "error_class": args.error_class,
        "note": args.note,
    }
    meta_path.write_text(json.dumps(meta, indent=2, ensure_ascii=False), encoding="utf-8")
    print(f"META_OK {meta_path}")


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--url", default="http://127.0.0.1:9931")
    p.add_argument("--req", default="")
    p.add_argument("--out", default="")
    p.add_argument("--log", default="")
    p.add_argument("--temp", type=float, default=0.2)
    p.add_argument("--max-tokens", type=int, default=6144)
    p.add_argument("--seed", type=int, default=42)
    p.add_argument("--timeout", type=int, default=300)
    p.add_argument("--record-meta", default="")
    p.add_argument("--phase", default="S1")
    p.add_argument("--module", default="")
    p.add_argument("--tool-secs", type=float, default=0.0)
    p.add_argument("--passed", default="false")
    p.add_argument("--error-class", default="")
    p.add_argument("--note", default="")
    args = p.parse_args()
    if args.record_meta:
        record_meta(args)
        return
    if not args.req:
        raise SystemExit("Provide --req or --record-meta")
    send_turn(args)


if __name__ == "__main__":
    main()
