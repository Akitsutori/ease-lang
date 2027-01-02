"""Reusable client wrapper around the official Blender Lab MCP server (v1.0.3).

Supports three clearly labeled execution modes:
- live:     MCP stdio -> `execute_blender_code` against an open Blender session with the official add-on running.
- cli:      MCP stdio -> `execute_blender_code_for_cli` (note: hangs on Windows in blender-mcp v1.0.3 stdio pipe).
- direct:   calls `blmcp.tools_helpers.blender_cli.run_blender_cli` directly (0.4-0.8s, avoids stdio deadlock).

Usage:
    python mcp_exec.py --mode direct --code "import bpy; result = {'ver': bpy.app.version_string}"
    python mcp_exec.py --mode direct --module domain --run-tests
    python mcp_exec.py --mode live --module main
"""
from __future__ import annotations

import argparse
import asyncio
import json
import os
import time
from pathlib import Path

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client

HERE = Path(__file__).resolve().parent
DEFAULT_BLENDER = os.environ.get("BLENDER_PATH", "blender")
DEFAULT_BLEND = HERE / "meta" / "empty.blend"


def build_snippet(args: argparse.Namespace) -> str:
    if args.code:
        if "result =" in args.code or "result=" in args.code:
            return args.code
        return args.code + "\nresult = {'ok': True}"
    exp_dir = str(HERE)
    lines = [
        "import importlib, json, sys, traceback",
        f"exp_dir = {exp_dir!r}",
        "if exp_dir not in sys.path: sys.path.insert(0, exp_dir)",
        "result = {}",
    ]
    if args.clean_scene:
        lines.extend([
            "import bpy",
            "for _o in list(bpy.data.objects): bpy.data.objects.remove(_o, do_unlink=True)",
            "for _m in list(bpy.data.meshes): bpy.data.meshes.remove(_m)",
            "for _mat in list(bpy.data.materials): bpy.data.materials.remove(_mat)",
            "for _img in list(bpy.data.images): bpy.data.images.remove(_img)",
        ])
    if args.module:
        mod = args.module
        lines.append(f"mod = importlib.import_module({mod!r})")
        lines.append("mod = importlib.reload(mod)")
        if args.run_tests:
            lines.append("result['tests'] = mod.run_tests()")
        if args.call:
            lines.append(f"result['call'] = repr(mod.{args.call})")
    elif args.script:
        code_text = Path(args.script).read_text(encoding="utf-8")
        lines.append(f"_ns = {{'__name__': '__main__', 'result': result}}")
        lines.append(f"exec(compile({code_text!r}, {args.script!r}, 'exec'), _ns)")
        lines.append("result = _ns.get('result', {'ok': True})")
    return "\n".join(lines)


async def run_mcp(mode: str, code: str, blender_path: str, blend_file: str) -> tuple[float, str, bool]:
    bin_path = os.path.join(os.path.expanduser("~"), ".blender-mcp", "Scripts", "blender-mcp.exe")
    env = os.environ.copy()
    env["BLENDER_PATH"] = blender_path
    params = StdioServerParameters(command=bin_path, args=["--transport", "stdio"], env=env)
    async with stdio_client(params) as (read, write):
        async with ClientSession(read, write) as session:
            await session.initialize()
            t0 = time.monotonic()
            if mode == "live":
                res = await session.call_tool("execute_blender_code", {"code": code})
            else:
                res = await session.call_tool(
                    "execute_blender_code_for_cli",
                    {"blend_file": blend_file, "code": code},
                )
            dt = time.monotonic() - t0
            text = "".join(getattr(c, "text", "") for c in res.content)
            return dt, text, bool(getattr(res, "isError", False))


def run_direct(code: str, blender_path: str, blend_file: str, timeout: float = 60.0) -> tuple[float, str, bool]:
    os.environ["BLENDER_PATH"] = blender_path
    from blmcp.tools_helpers.blender_cli import run_blender_cli

    t0 = time.monotonic()
    try:
        res = run_blender_cli(blend_file, code, timeout=timeout)
        return time.monotonic() - t0, json.dumps(res, ensure_ascii=False), False
    except Exception as exc:
        return time.monotonic() - t0, str(exc), True


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--mode", choices=("live", "cli", "direct"), default="direct")
    p.add_argument("--blender", default=os.environ.get("BLENDER_PATH", DEFAULT_BLENDER))
    p.add_argument("--blend-file", default=str(DEFAULT_BLEND))
    p.add_argument("--code", default="")
    p.add_argument("--module", default="")
    p.add_argument("--script", default="")
    p.add_argument("--call", default="")
    p.add_argument("--run-tests", action="store_true")
    p.add_argument("--clean-scene", action="store_true")
    p.add_argument("--timeout", type=float, default=60.0)
    args = p.parse_args()

    snippet = build_snippet(args)
    if args.mode == "direct":
        dt, text, is_err = run_direct(snippet, args.blender, args.blend_file, args.timeout)
    else:
        dt, text, is_err = asyncio.run(run_mcp(args.mode, snippet, args.blender, args.blend_file))
    print(f"MCP_EXEC mode={args.mode} tool_secs={dt:.3f} is_error={is_err}")
    print(text)
    if is_err:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
