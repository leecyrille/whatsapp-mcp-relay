"""Adds the AI dashboards tools to this WhatsApp connector, so one connector (and one sign-in) gives agents both.

The tools come from the dashboards folder's server.py (a sibling of the whatsapp folder) unchanged; they read the
caller's verified email from the same X-Verified-Email header the gateway already sets here. If that folder is
missing or fails to load, WhatsApp keeps working and the dashboards tools are simply absent.
"""
from __future__ import annotations

import importlib.util
import sys
from pathlib import Path

DASH_DIR = Path(__file__).resolve().parents[2] / "dashboards"


def attach(mcp, dash_dir: Path = DASH_DIR) -> str:
    """Mount the dashboards tools on mcp; return their instructions ("" if they couldn't be loaded)."""
    src = dash_dir / "server.py"
    if not src.is_file():
        return ""
    try:
        spec = importlib.util.spec_from_file_location("dashboards_server", src)
        module = importlib.util.module_from_spec(spec)
        sys.modules["dashboards_server"] = module
        spec.loader.exec_module(module)
        mcp.mount(module.mcp)
    except Exception as exc:  # a broken dashboards install must not take WhatsApp down
        print(f"dashboards tools not loaded: {exc}", file=sys.stderr)
        return ""
    return "AI DASHBOARDS (tools in this same connector):\n" + module.INSTRUCTIONS
