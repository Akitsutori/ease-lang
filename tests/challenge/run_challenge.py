#!/usr/bin/env python3
"""Standalone EASE llms.txt Challenge harness using local llama.cpp server."""

from __future__ import annotations

import argparse
import ast as py_ast
import hashlib
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path
from typing import Any


SCRIPT_DIR = Path(__file__).resolve().parent
REPO_ROOT = SCRIPT_DIR.parent.parent
DEFAULT_LLMS = REPO_ROOT / "llms.txt"
DEFAULT_PUZZLE = SCRIPT_DIR / "puzzles" / "dusty_shed_d1.txt"
DEFAULT_EASE_BIN = REPO_ROOT / "ease.exe"
DEFAULT_LLAMA_BIN = Path(r"D:\DOWNLOADS\LLAMA\llama-server.exe")
DEFAULT_HF_HOME = Path(r"D:\DOWNLOADS\LLAMA\hf_cache")


def slugify(text: str) -> str:
    return re.sub(r"[^a-zA-Z0-9._-]+", "_", text).strip("_")


def http_json(url: str, body: dict[str, Any] | None = None, timeout: int = 180) -> dict[str, Any]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"} if body is not None else {}
    req = urllib.request.Request(url, data=data, headers=headers)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def count_tokens(base_url: str, text: str) -> int:
    if not text:
        return 0
    res = http_json(f"{base_url}/tokenize", {"content": text}, timeout=30)
    return len(res.get("tokens", []))


def wait_for_health(proc: subprocess.Popen[str], base_url: str, timeout_s: int = 180) -> None:
    deadline = time.time() + timeout_s
    while time.time() < deadline:
        if proc.poll() is not None:
            raise RuntimeError(f"llama-server exited early with code {proc.returncode}")
        try:
            with urllib.request.urlopen(f"{base_url}/health", timeout=2) as resp:
                if resp.status == 200:
                    return
        except Exception:
            time.sleep(1.0)
    raise TimeoutError(f"llama-server did not become healthy within {timeout_s}s")


def stop_server(proc: subprocess.Popen[str]) -> None:
    if proc.poll() is not None:
        return
    proc.terminate()
    try:
        proc.wait(timeout=8)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait(timeout=5)


def extract_code_block(content: str, lang: str, allow_raw: bool = False) -> tuple[str | None, str]:
    lang_match = re.search(rf"```{re.escape(lang)}\s*\r?\n(.*?)```", content, re.IGNORECASE | re.DOTALL)
    if lang_match:
        return lang_match.group(1).strip() + "\n", f"fenced_{lang}"
    if lang == "python":
        py_match = re.search(r"```py\s*\r?\n(.*?)```", content, re.IGNORECASE | re.DOTALL)
        if py_match:
            return py_match.group(1).strip() + "\n", "fenced_python"
    any_match = re.search(r"```[a-zA-Z0-9_-]*\s*\r?\n(.*?)```", content, re.DOTALL)
    if any_match:
        return any_match.group(1).strip() + "\n", "fenced_generic"
    if allow_raw:
        raw = content.strip()
        if raw.endswith("```"):
            raw = raw[:-3].rstrip()
        if raw:
            return raw + "\n", "gbnf_raw"
    return None, "missing"


def classify_error(error_obj: dict[str, Any] | None, raw_stderr: str) -> list[str]:
    text = ""
    if error_obj:
        text = f"{error_obj.get('stage', '')} {error_obj.get('message', '')} {error_obj.get('hint', '')}"
    text = f"{text} {raw_stderr}".lower()

    categories: list[str] = []
    rules = [
        ("bare_type_alias", r"cannot have bare type|bare type"),
        ("bag_misuse", r"\bbag\b|it\.count"),
        ("slice_syntax", r"\bfirst\b.*\d|\bslice\b"),
        ("def_vs_to", r"\bdef\b.*(header|function|returns)|unexpected .* after def"),
        ("else_if", r"else if"),
        ("reserved_name", r"reserved"),
        ("missing_return", r"return|fallback|exhaust|->"),
        ("loop_syntax", r"\bfor\b|\bloop\b|\btake\b|each in"),
        ("map_ops", r"\bmap\b|insert|upsert|update"),
        ("unused_var", r"unused|dead"),
        ("type_error", r"typeerror|type mismatch|cannot assign|unknown type"),
    ]
    for name, pattern in rules:
        if re.search(pattern, text):
            categories.append(name)
    if not categories and text.strip():
        categories.append("syntax_other")
    return categories


def run_ease_cmd(ease_bin: Path, args: list[str], timeout_s: int = 15) -> tuple[int, str, str]:
    proc = subprocess.run(
        [str(ease_bin), *args],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout_s,
    )
    return proc.returncode, proc.stdout, proc.stderr


def compute_max_nesting(nodes: Any, depth: int = 0) -> int:
    if not isinstance(nodes, list):
        return depth
    max_d = depth
    for node in nodes:
        if not isinstance(node, dict):
            continue
        for key in ("Body", "Then", "Else", "Cases", "Default"):
            child = node.get(key)
            if isinstance(child, list):
                max_d = max(max_d, compute_max_nesting(child, depth + 1))
                for sub in child:
                    if isinstance(sub, dict) and isinstance(sub.get("Body"), list):
                        max_d = max(max_d, compute_max_nesting(sub["Body"], depth + 2))
    return max_d


def compute_sloc(code: str) -> int:
    count = 0
    for line in code.splitlines():
        stripped = line.strip()
        if stripped and not stripped.startswith("#"):
            count += 1
    return count


def compute_idiom_signals(code: str) -> dict[str, bool]:
    return {
        "uses_bag_or_set": bool(re.search(r"\b(bag|set)\b", code)),
        "uses_count": bool(re.search(r"\bcount\b", code)),
        "uses_sort_by": bool(re.search(r"\bsort\b.*\bby\b", code)),
        "uses_one_line_projection": bool(re.search(r"for\s+each\s+in\s+[^\r\n]+->", code)),
        "uses_def_record": bool(re.search(r"(?m)^def\s+[A-Z]\w*\s*$", code)),
        "uses_test_block": bool(re.search(r"(?m)^test\s+\"", code)),
        "no_forbidden_bool_ops": not bool(re.search(r"==|!=|\b(true|false|bool)\b", code)),
    }


def evaluate_code(ease_bin: Path, code_path: Path, code: str, expected: str) -> dict[str, Any]:
    result: dict[str, Any] = {
        "sloc": compute_sloc(code),
        "idiom_signals": compute_idiom_signals(code),
        "check_ok": False,
        "check_error": None,
        "error_categories": [],
        "ast_metrics": None,
        "run_ok": False,
        "expected_match": False,
        "run_stdout": "",
        "run_stderr": "",
    }

    rc, out, err = run_ease_cmd(ease_bin, ["check", str(code_path), "--json"])
    parsed_check: dict[str, Any] | None = None
    try:
        parsed_check = json.loads(out) if out.strip() else None
    except json.JSONDecodeError:
        parsed_check = None

    if rc == 0 and parsed_check and parsed_check.get("ok") is True:
        result["check_ok"] = True
    else:
        err_obj = parsed_check.get("error") if isinstance(parsed_check, dict) else None
        result["check_error"] = err_obj or {"raw_stdout": out.strip(), "raw_stderr": err.strip()}
        result["error_categories"] = classify_error(err_obj, err)
        return result

    ast_rc, ast_out, _ = run_ease_cmd(ease_bin, ["ast", str(code_path), "--json"])
    if ast_rc == 0 and ast_out.strip():
        try:
            ast_data = json.loads(ast_out)
            funcs = ast_data.get("Functions") or []
            defs = ast_data.get("Defs") or []
            unions = ast_data.get("Unions") or []
            checks = ast_data.get("Checks") or []
            body = ast_data.get("Body") or []
            max_nest = compute_max_nesting(body, 0)
            for fn in funcs:
                max_nest = max(max_nest, compute_max_nesting(fn.get("Body") or [], 1))
            result["ast_metrics"] = {
                "num_defs": len(defs),
                "num_unions": len(unions),
                "num_functions": len(funcs),
                "num_tests": len(checks),
                "num_top_stmts": len(body),
                "max_nesting": max_nest,
            }
        except json.JSONDecodeError:
            pass

    run_rc, run_out, run_err = run_ease_cmd(ease_bin, ["run", str(code_path), "--json", "--ci"])
    result["run_ok"] = run_rc == 0
    result["run_stdout"] = run_out
    result["run_stderr"] = run_err
    result["expected_match"] = bool(expected and expected in run_out)
    return result


def compute_python_max_nesting(node: py_ast.AST, depth: int = 0) -> int:
    nest_types = (py_ast.If, py_ast.For, py_ast.AsyncFor, py_ast.While, py_ast.With, py_ast.AsyncWith, py_ast.Try, py_ast.FunctionDef, py_ast.AsyncFunctionDef, py_ast.ClassDef)
    if hasattr(py_ast, "Match"):
        nest_types = (*nest_types, py_ast.Match)
    max_d = depth
    for child in py_ast.iter_child_nodes(node):
        next_depth = depth + 1 if isinstance(child, nest_types) else depth
        max_d = max(max_d, compute_python_max_nesting(child, next_depth))
    return max_d


def evaluate_python_code(code_path: Path, code: str, expected: str) -> dict[str, Any]:
    result: dict[str, Any] = {
        "sloc": compute_sloc(code),
        "idiom_signals": {
            "uses_counter": "Counter" in code,
            "uses_most_common": "most_common" in code,
            "uses_math_prod": bool(re.search(r"\bprod\s*\(", code)),
            "uses_comprehension": False,
        },
        "check_ok": False,
        "check_error": None,
        "error_categories": [],
        "ast_metrics": None,
        "run_ok": False,
        "expected_match": False,
        "run_stdout": "",
        "run_stderr": "",
    }
    try:
        tree = py_ast.parse(code, filename=str(code_path))
    except SyntaxError as exc:
        result["check_error"] = {"stage": "SyntaxError", "line": exc.lineno, "col": exc.offset, "message": exc.msg}
        result["error_categories"] = ["syntax_other"]
        return result

    result["check_ok"] = True
    nodes = list(py_ast.walk(tree))
    result["idiom_signals"]["uses_comprehension"] = any(
        isinstance(n, (py_ast.ListComp, py_ast.DictComp, py_ast.SetComp)) for n in nodes
    )
    result["ast_metrics"] = {
        "num_defs": sum(1 for n in nodes if isinstance(n, py_ast.ClassDef)),
        "num_unions": 0,
        "num_functions": sum(1 for n in nodes if isinstance(n, (py_ast.FunctionDef, py_ast.AsyncFunctionDef))),
        "num_tests": 0,
        "num_top_stmts": len(tree.body),
        "max_nesting": compute_python_max_nesting(tree, 0),
    }

    try:
        proc = subprocess.run(
            [sys.executable, str(code_path)],
            cwd=str(REPO_ROOT),
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=15,
        )
        result["run_ok"] = proc.returncode == 0
        result["run_stdout"] = proc.stdout
        result["run_stderr"] = proc.stderr
        result["expected_match"] = bool(expected and expected in proc.stdout)
    except Exception as exc:
        result["run_ok"] = False
        result["run_stderr"] = str(exc)
    return result


def run_python_trial(
    base_url: str,
    model: str,
    budget: int,
    trial: int,
    seed: int,
    puzzle_txt: str,
    temperature: float,
    max_tokens: int,
    budget_message: str,
) -> dict[str, Any]:
    prompt = (
        f"{puzzle_txt.strip()}\n\n"
        "Write a complete, standalone, idiomatic Python solution for this Dusty Shed puzzle "
        "that runs on the example list in the puzzle text and outputs the result. "
        "Output the Python code inside a single ```python ... ``` code block."
    )
    t2_max_tokens = max_tokens + (budget if budget > 0 else 0)
    t2_start = time.time()
    t2_res = http_json(
        f"{base_url}/v1/chat/completions",
        {
            "model": model,
            "messages": [{"role": "user", "content": prompt}],
            "temperature": temperature,
            "seed": seed,
            "max_tokens": t2_max_tokens,
        },
        timeout=300,
    )
    t2_dt = time.time() - t2_start
    t2_choice = t2_res["choices"][0]
    t2_msg = t2_choice["message"]
    t2_content = t2_msg.get("content") or ""
    t2_reasoning = t2_msg.get("reasoning_content") or ""
    t2_reasoning_tokens = count_tokens(base_url, t2_reasoning)
    t2_content_tokens = count_tokens(base_url, t2_content)
    msg_tokens = count_tokens(base_url, budget_message) if budget_message else 0
    budget_ok = True if budget < 0 else (t2_reasoning_tokens <= budget + msg_tokens + 2)

    return {
        "model": model,
        "budget": budget,
        "trial": trial,
        "seed": seed,
        "turn1": {
            "elapsed_s": 0.0,
            "finish_reason": "skipped",
            "reasoning_tokens": 0,
            "content": "",
            "reasoning_content": "",
            "usage": None,
        },
        "turn2": {
            "elapsed_s": round(t2_dt, 2),
            "finish_reason": t2_choice.get("finish_reason"),
            "reasoning_tokens": t2_reasoning_tokens,
            "content_tokens": t2_content_tokens,
            "budget_ok": budget_ok,
            "content": t2_content,
            "reasoning_content": t2_reasoning,
            "usage": t2_res.get("usage"),
        },
    }


def run_single_trial(
    base_url: str,
    model: str,
    budget: int,
    trial: int,
    seed: int,
    llms_txt: str,
    puzzle_txt: str,
    temperature: float,
    max_tokens: int,
    budget_message: str,
    grammar_text: str = "",
) -> dict[str, Any]:
    turn1_prompt = f"{llms_txt}\n\nLearn this programming language."
    turn1_max_tokens = max(512, (budget if budget > 0 else 512) + 256)
    t1_start = time.time()
    t1_res = http_json(
        f"{base_url}/v1/chat/completions",
        {
            "model": model,
            "messages": [{"role": "user", "content": turn1_prompt}],
            "temperature": temperature,
            "seed": seed,
            "max_tokens": turn1_max_tokens,
        },
        timeout=180,
    )
    t1_dt = time.time() - t1_start
    t1_choice = t1_res["choices"][0]
    t1_msg = t1_choice["message"]
    t1_content = t1_msg.get("content") or ""
    t1_reasoning = t1_msg.get("reasoning_content") or ""
    t1_reasoning_tokens = count_tokens(base_url, t1_reasoning)

    turn2_prompt = (
        f"{puzzle_txt.strip()}\n\n"
        "Write a complete, standalone, idiomatic EASE solution for this Dusty Shed puzzle "
        "that runs on the example list in the puzzle text and outputs the result. "
        "Output the EASE code inside a single ```ease ... ``` code block."
    )
    messages = [
        {"role": "user", "content": turn1_prompt},
        {"role": "assistant", "content": t1_content},
        {"role": "user", "content": turn2_prompt},
    ]

    if grammar_text:
        pass1_max_tokens = (budget if budget > 0 else 512) + 128
        t2a_start = time.time()
        t2a_res = http_json(
            f"{base_url}/v1/chat/completions",
            {
                "model": model,
                "messages": messages,
                "temperature": temperature,
                "seed": seed,
                "max_tokens": pass1_max_tokens,
            },
            timeout=300,
        )
        t2a_dt = time.time() - t2a_start
        t2a_msg = t2a_res["choices"][0]["message"]
        t2a_reasoning = t2a_msg.get("reasoning_content") or ""
        t2a_content = t2a_msg.get("content") or ""
        plan_notes = (t2a_reasoning.strip() or t2a_content.strip())[:4000]

        pass2_prompt = (
            f"{puzzle_txt.strip()}\n\n"
            "Write a complete, standalone, idiomatic EASE solution for this Dusty Shed puzzle "
            "that runs on the example list in the puzzle text and outputs the result."
        )
        if plan_notes:
            pass2_prompt += f"\n\n## Planning Notes\n{plan_notes}"
        pass2_prompt += "\n\nNow output ONLY the final valid Ease program conforming to the grammar. Stop immediately after the final 'end'."
        pass2_messages = [
            messages[0],
            messages[1],
            {"role": "user", "content": pass2_prompt},
        ]

        t2b_start = time.time()
        t2_res = http_json(
            f"{base_url}/v1/chat/completions",
            {
                "model": model,
                "messages": pass2_messages,
                "temperature": temperature,
                "seed": seed,
                "max_tokens": max_tokens,
                "grammar": grammar_text,
                "stop": ["```"],
                "chat_template_kwargs": {"enable_thinking": False},
            },
            timeout=300,
        )
        t2_dt = t2a_dt + (time.time() - t2b_start)
        t2_choice = t2_res["choices"][0]
        t2_msg = t2_choice["message"]
        t2_content = t2_msg.get("content") or ""
        t2_reasoning = t2a_reasoning
    else:
        t2_max_tokens = max_tokens + (budget if budget > 0 else 0)
        t2_start = time.time()
        t2_res = http_json(
            f"{base_url}/v1/chat/completions",
            {
                "model": model,
                "messages": messages,
                "temperature": temperature,
                "seed": seed,
                "max_tokens": t2_max_tokens,
            },
            timeout=300,
        )
        t2_dt = time.time() - t2_start
        t2_choice = t2_res["choices"][0]
        t2_msg = t2_choice["message"]
        t2_content = t2_msg.get("content") or ""
        t2_reasoning = t2_msg.get("reasoning_content") or ""

    t2_reasoning_tokens = count_tokens(base_url, t2_reasoning)
    t2_content_tokens = count_tokens(base_url, t2_content)
    msg_tokens = count_tokens(base_url, budget_message) if budget_message else 0
    budget_ok = (
        True
        if budget < 0
        else (
            t1_reasoning_tokens <= budget + msg_tokens + 2
            and t2_reasoning_tokens <= budget + msg_tokens + 2
        )
    )

    return {
        "model": model,
        "budget": budget,
        "trial": trial,
        "seed": seed,
        "turn1": {
            "elapsed_s": round(t1_dt, 2),
            "finish_reason": t1_choice.get("finish_reason"),
            "reasoning_tokens": t1_reasoning_tokens,
            "content": t1_content,
            "reasoning_content": t1_reasoning,
            "usage": t1_res.get("usage"),
        },
        "turn2": {
            "elapsed_s": round(t2_dt, 2),
            "finish_reason": t2_choice.get("finish_reason"),
            "reasoning_tokens": t2_reasoning_tokens,
            "content_tokens": t2_content_tokens,
            "budget_ok": budget_ok,
            "content": t2_content,
            "reasoning_content": t2_reasoning,
            "usage": t2_res.get("usage"),
        },
    }


def render_report(meta: dict[str, Any], records: list[dict[str, Any]]) -> str:
    lines: list[str] = []
    lines.append(f"# {meta['lang'].upper()} `llms.txt` Challenge Report\n")
    lines.append(f"- **Tag:** `{meta['tag']}`")
    lines.append(f"- **Language:** `{meta['lang']}`")
    lines.append(f"- **Timestamp:** `{meta['timestamp']}`")
    if meta["lang"] == "ease":
        lines.append(f"- **llms.txt:** `{meta['llms_path']}` ({meta['llms_chars']} chars, under 16k: `{meta['llms_under_16k']}`, sha256: `{meta['llms_sha256'][:12]}`)")
    lines.append(f"- **Puzzle:** `{meta['puzzle_path']}` (expected sample output: `{meta['expected']}`)")
    lines.append(f"- **Server Config:** `-c {meta['ctx_size']}`, `-ctk/-ctv {meta['kv_quant']}`, `temperature={meta['temperature']}`, `max_tokens={meta['max_tokens']}`, `offline={meta['offline']}`\n")

    lines.append("## 1. Übersicht (Single-Shot, ohne Compiler-Feedback)\n")
    lines.append("| Modell | Budget | Trial | Think Tokens (T1 / T2) | Budget OK | Code | Check@1 | Run@1 | Expected | SLOC | Defs/Funcs | Finish | Dauer (T2) |")
    lines.append("|---|---:|---:|---:|:---:|:---:|:---:|:---:|:---:|---:|---:|---|---:|")
    for r in records:
        if r.get("server_error"):
            lines.append(
                f"| `{r['model']}` | {r['budget']} | - "
                f"| - / - | - | server_error | FAIL | FAIL | MISS | - | - | error | - |"
            )
            continue
        t1 = r["turn1"]
        t2 = r["turn2"]
        ev = r.get("eval") or {}
        ast = ev.get("ast_metrics") or {}
        defs_funcs = f"{ast.get('num_defs', '-')}/{ast.get('num_functions', '-')}" if ast else "-"
        lines.append(
            f"| `{r['model']}` | {r['budget']} | {r['trial']} "
            f"| {t1['reasoning_tokens']} / {t2['reasoning_tokens']} "
            f"| {'YES' if t2['budget_ok'] else 'NO'} "
            f"| {r['extraction_kind']} "
            f"| {'PASS' if ev.get('check_ok') else 'FAIL'} "
            f"| {'PASS' if ev.get('run_ok') else 'FAIL'} "
            f"| {'MATCH' if ev.get('expected_match') else 'MISS'} "
            f"| {ev.get('sloc', '-')} "
            f"| {defs_funcs} "
            f"| {t2.get('finish_reason')} "
            f"| {t2['elapsed_s']}s |"
        )
    lines.append("")

    error_counts: dict[str, int] = {}
    error_details: list[str] = []
    for r in records:
        if r.get("server_error"):
            lines.append(f"| `{r['slug']}` | SERVER_FAIL | {r['server_error']} | - | nesting=- | - |")
            continue
        ev = r.get("eval") or {}
        for cat in ev.get("error_categories") or []:
            error_counts[cat] = error_counts.get(cat, 0) + 1
        if not ev.get("check_ok"):
            err = ev.get("check_error")
            error_details.append(f"- `{r['slug']}`: `{json.dumps(err, ensure_ascii=False)}`")

    lines.append("## 2. Compiler-Fehler-Taxonomie\n")
    if error_counts:
        for cat, cnt in sorted(error_counts.items(), key=lambda kv: (-kv[1], kv[0])):
            lines.append(f"- **{cat}**: {cnt}")
        lines.append("\n### Einzelfehler\n")
        lines.extend(error_details)
    else:
        lines.append("Keine Compiler-Fehler in diesem Lauf.")
    lines.append("")

    lines.append("## 3. Bewertung nach den 5 Kategorien\n")
    lines.append("| Run | Korrektheit (Auto) | Vollständigkeit | Idiomatik-Signale | Kognitive Einfachheit (Max-Nesting) | Kompaktheit (SLOC) |")
    lines.append("|---|---|---|---|---|---|")
    for r in records:
        if r.get("server_error"):
            lines.append(f"| `{r['slug']}` | SERVER_FAIL | {r['server_error']} | - | nesting=- | - |")
            continue
        ev = r.get("eval") or {}
        ast = ev.get("ast_metrics") or {}
        sigs = ev.get("idiom_signals") or {}
        true_sigs = [k.replace("uses_", "") for k, v in sigs.items() if v]
        corr = "PASS (186276)" if ev.get("expected_match") else ("CHECK_OK" if ev.get("check_ok") else "FAIL")
        comp = "Complete" if (r["extraction_kind"] != "missing" and r["turn2"].get("finish_reason") == "stop") else f"Incomplete ({r['turn2'].get('finish_reason')})"
        lines.append(
            f"| `{r['slug']}` | {corr} | {comp} | {', '.join(true_sigs) or '-'} | nesting={ast.get('max_nesting', '-')} | {ev.get('sloc', '-')} |"
        )
    lines.append("")
    return "\n".join(lines)


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Run EASE llms.txt Challenge against local llama.cpp")
    parser.add_argument("--tag", default="iter0", help="Iteration tag used in result folder name (e.g. iter0_baseline, iter1_llms_fix)")
    parser.add_argument("--lang", choices=["ease", "python"], default="ease", help="Target language (ease with llms.txt, or python control baseline)")
    parser.add_argument("--models", default="unsloth/gemma-4-12b-it-GGUF:Q5_K_M", help="Comma-separated HF model specs")
    parser.add_argument("--budgets", default="256,512", help="Comma-separated thinking token budgets")
    parser.add_argument("--trials", type=int, default=2, help="Number of trials per (model, budget)")
    parser.add_argument("--ctx-size", type=int, default=10240, help="llama-server -c context size")
    parser.add_argument("--max-tokens", type=int, default=2048, help="Max completion tokens for Turn 2")
    parser.add_argument("--temperature", type=float, default=0.2, help="Sampling temperature")
    parser.add_argument("--seed-base", type=int, default=42, help="Base seed incremented per trial")
    parser.add_argument("--puzzle", type=Path, default=DEFAULT_PUZZLE, help="Path to puzzle prompt file")
    parser.add_argument("--expected", default="186276", help="Expected output substring for sample run")
    parser.add_argument("--llms", type=Path, default=DEFAULT_LLMS, help="Path to llms.txt")
    parser.add_argument("--ease-bin", type=Path, default=DEFAULT_EASE_BIN, help="Path to ease.exe")
    parser.add_argument("--llama-bin", type=Path, default=DEFAULT_LLAMA_BIN, help="Path to llama-server.exe")
    parser.add_argument("--hf-home", type=Path, default=DEFAULT_HF_HOME, help="HF_HOME model cache directory")
    parser.add_argument("--port", type=int, default=9931, help="Loopback server port")
    parser.add_argument("--kv-quant", default="q8_0", help="KV cache quantization type (-ctk/-ctv)")
    parser.add_argument("--budget-message", default="", help="Optional message injected when reasoning budget is exhausted")
    parser.add_argument("--startup-timeout", type=int, default=None, help="Seconds to wait for llama-server /health (default: 1800 with --allow-download, else 180)")
    parser.add_argument("--allow-download", action="store_true", help="Allow llama-server to download missing models")
    parser.add_argument("--grammar", type=Path, default=None, help="Optional GBNF grammar file for EASE Turn 2 (enables Two-Pass Reasoning -> GBNF)")
    parser.add_argument("--out-dir", type=Path, default=None, help="Output directory for run artifacts")
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    offline = not args.allow_download

    required_paths = [("puzzle", args.puzzle), ("llama-server.exe", args.llama_bin)]
    if args.lang == "ease":
        required_paths.extend([("llms.txt", args.llms), ("ease.exe", args.ease_bin)])
    for label, path in required_paths:
        if not path.exists():
            print(f"ERROR: Missing {label} at {path}", file=sys.stderr)
            return 1

    grammar_path: Path | None = None
    grammar_text = ""
    grammar_sha = ""
    if args.grammar is not None:
        if args.lang != "ease":
            print("ERROR: --grammar is only supported with --lang ease", file=sys.stderr)
            return 1
        grammar_path = args.grammar
        if not grammar_path.is_absolute() and not grammar_path.exists():
            candidate = REPO_ROOT / grammar_path
            if candidate.exists():
                grammar_path = candidate
        if not grammar_path.exists():
            print(f"ERROR: Missing grammar file at {args.grammar}", file=sys.stderr)
            return 1
        grammar_text = grammar_path.read_text(encoding="utf-8")
        grammar_sha = hashlib.sha256(grammar_text.encode("utf-8")).hexdigest()

    llms_txt = ""
    llms_sha = ""
    llms_chars = 0
    if args.lang == "ease":
        llms_txt = args.llms.read_text(encoding="utf-8")
        llms_sha = hashlib.sha256(llms_txt.encode("utf-8")).hexdigest()
        llms_chars = len(llms_txt)
        if llms_chars >= 16000:
            print(f"WARNING: llms.txt has {llms_chars} chars (>= 16000 limit!)", file=sys.stderr)

    puzzle_txt = args.puzzle.read_text(encoding="utf-8")
    timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
    tag_slug = slugify(args.tag) or "iter0"
    out_dir = args.out_dir or (SCRIPT_DIR / "results" / f"{tag_slug}_{timestamp}")
    out_dir.mkdir(parents=True, exist_ok=True)
    if args.lang == "ease":
        (out_dir / "llms_snapshot.txt").write_text(llms_txt, encoding="utf-8")
    if grammar_text:
        (out_dir / "grammar_snapshot.gbnf").write_text(grammar_text, encoding="utf-8")

    models = [m.strip() for m in args.models.split(",") if m.strip()]
    budgets = [int(b.strip()) for b in args.budgets.split(",") if b.strip()]
    base_url = f"http://127.0.0.1:{args.port}"

    meta = {
        "tag": args.tag,
        "lang": args.lang,
        "timestamp": timestamp,
        "llms_path": str(args.llms),
        "llms_chars": llms_chars,
        "llms_under_16k": llms_chars < 16000,
        "llms_sha256": llms_sha,
        "grammar_path": str(grammar_path) if grammar_path else None,
        "grammar_sha256": grammar_sha,
        "puzzle_path": str(args.puzzle),
        "expected": args.expected,
        "ctx_size": args.ctx_size,
        "kv_quant": args.kv_quant,
        "temperature": args.temperature,
        "max_tokens": args.max_tokens,
        "offline": offline,
        "models": models,
        "budgets": budgets,
        "trials": args.trials,
    }

    records: list[dict[str, Any]] = []
    env = os.environ.copy()
    env["HF_HOME"] = str(args.hf_home)
    startup_timeout = args.startup_timeout if args.startup_timeout is not None else (1800 if args.allow_download else 180)

    for model in models:
        for budget in budgets:
            server_log_path = out_dir / f"{slugify(model)}_b{budget}_server.log"
            cmd = [
                str(args.llama_bin),
                "-hf", model,
                "--port", str(args.port),
                "-c", str(args.ctx_size),
                "-ctk", args.kv_quant,
                "-ctv", args.kv_quant,
                "--reasoning", "on",
                "--reasoning-format", "deepseek",
                "--reasoning-budget", str(budget),
            ]
            if args.budget_message:
                cmd.extend(["--reasoning-budget-message", args.budget_message])
            if offline:
                cmd.append("--offline")

            print(f"[server] Starting {model} (budget={budget}, ctx={args.ctx_size}, offline={offline}, timeout={startup_timeout}s)...")
            with server_log_path.open("w", encoding="utf-8", errors="replace") as log_f:
                proc = subprocess.Popen(cmd, env=env, stdout=log_f, stderr=subprocess.STDOUT, text=True)
                try:
                    wait_for_health(proc, base_url, timeout_s=startup_timeout)
                    for trial in range(1, args.trials + 1):
                        seed = args.seed_base + trial - 1
                        slug = f"{slugify(model)}_b{budget}_t{trial}"
                        print(f"[trial] {slug} (seed={seed})...")
                        if args.lang == "python":
                            rec = run_python_trial(
                                base_url=base_url,
                                model=model,
                                budget=budget,
                                trial=trial,
                                seed=seed,
                                puzzle_txt=puzzle_txt,
                                temperature=args.temperature,
                                max_tokens=args.max_tokens,
                                budget_message=args.budget_message,
                            )
                        else:
                            rec = run_single_trial(
                                base_url=base_url,
                                model=model,
                                budget=budget,
                                trial=trial,
                                seed=seed,
                                llms_txt=llms_txt,
                                puzzle_txt=puzzle_txt,
                                temperature=args.temperature,
                                max_tokens=args.max_tokens,
                                budget_message=args.budget_message,
                                grammar_text=grammar_text,
                            )
                        rec["slug"] = slug
                        code, ext_kind = extract_code_block(rec["turn2"]["content"], args.lang, allow_raw=bool(grammar_text))
                        rec["extraction_kind"] = ext_kind

                        if code is not None:
                            ext = "py" if args.lang == "python" else "ease"
                            code_path = out_dir / f"{slug}.{ext}"
                            code_path.write_text(code, encoding="utf-8")
                            rec["code_path"] = str(code_path)
                            if args.lang == "python":
                                rec["eval"] = evaluate_python_code(code_path, code, args.expected)
                            else:
                                rec["eval"] = evaluate_code(args.ease_bin, code_path, code, args.expected)
                        else:
                            rec["code_path"] = None
                            rec["eval"] = {"check_ok": False, "run_ok": False, "expected_match": False, "error_categories": ["no_code_block"]}

                        (out_dir / f"{slug}.json").write_text(json.dumps(rec, indent=2, ensure_ascii=False), encoding="utf-8")
                        ev = rec["eval"]
                        print(
                            f"        think={rec['turn2']['reasoning_tokens']}/{budget} "
                            f"budget_ok={rec['turn2']['budget_ok']} "
                            f"check={'PASS' if ev['check_ok'] else 'FAIL'} "
                            f"run={'PASS' if ev['run_ok'] else 'FAIL'} "
                            f"expected={'MATCH' if ev['expected_match'] else 'MISS'}"
                        )
                        records.append(rec)
                except Exception as exc:
                    stop_server(proc)
                    log_f.flush()
                    tail = ""
                    try:
                        tail = "\n".join(server_log_path.read_text(encoding="utf-8", errors="replace").splitlines()[-20:])
                    except Exception:
                        pass
                    print(f"[error] {model} (budget={budget}) failed: {exc}\n{tail}", file=sys.stderr)
                    records.append({
                        "model": model,
                        "budget": budget,
                        "slug": f"{slugify(model)}_b{budget}",
                        "server_error": str(exc),
                        "eval": {"check_ok": False, "run_ok": False, "expected_match": False, "error_categories": ["server_error"], "check_error": {"message": str(exc), "log_tail": tail[-400:]}},
                    })
                finally:
                    stop_server(proc)

    (out_dir / "summary.json").write_text(json.dumps({"meta": meta, "records": records}, indent=2, ensure_ascii=False), encoding="utf-8")
    report_md = render_report(meta, records)
    report_path = out_dir / "report.md"
    report_path.write_text(report_md, encoding="utf-8")
    print(f"\nReport written to: {report_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
