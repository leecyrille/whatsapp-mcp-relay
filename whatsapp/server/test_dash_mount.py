import asyncio
from pathlib import Path

from fastmcp import FastMCP

import dash_mount


def _names(mcp):
    return {t.name for t in asyncio.run(mcp.list_tools())}


def test_dashboard_tools_join_the_whatsapp_connector():
    mcp = FastMCP("t")
    text = dash_mount.attach(mcp)
    assert {"notify", "list_dashboards", "read_inbox", "whoami"} <= _names(mcp)
    assert "AI DASHBOARDS" in text


def test_missing_dashboards_folder_leaves_whatsapp_alone(tmp_path: Path):
    mcp = FastMCP("t")
    assert dash_mount.attach(mcp, tmp_path) == ""
    assert _names(mcp) == set()


def test_broken_dashboards_server_leaves_whatsapp_alone(tmp_path: Path):
    (tmp_path / "server.py").write_text("raise RuntimeError('boom')\n")
    mcp = FastMCP("t")
    assert dash_mount.attach(mcp, tmp_path) == ""
