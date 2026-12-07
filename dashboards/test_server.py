"""The dashboards MCP server against the real dashboard store (the relay's dash-dev build). Needs Go. All data made up."""
import asyncio
import base64
import json
import os
import shutil
import socket
import subprocess
import time
from pathlib import Path

import httpx
import pytest

import relay_client
import server

RELAY_DIR = Path(__file__).resolve().parent.parent / "whatsapp-app" / "relay"
PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==")


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


@pytest.fixture(scope="module")
def dash_dev(tmp_path_factory):
    if not shutil.which("go"):
        pytest.skip("Go isn't installed")
    tmp = tmp_path_factory.mktemp("dash")
    exe = tmp / ("dash-dev.exe" if os.name == "nt" else "dash-dev")
    subprocess.run(["go", "build", "-o", str(exe), "./cmd/dash-dev"], cwd=RELAY_DIR, check=True)
    port = free_port()
    token = tmp / "token"
    proc = subprocess.Popen([str(exe), "-dir", str(tmp / "data"), "-port", str(port), "-token-file", str(token)],
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(100):
        try:
            httpx.get(f"http://127.0.0.1:{port}/api/dash", timeout=0.5)
            break
        except httpx.HTTPError:
            time.sleep(0.05)
    yield {"url": f"http://127.0.0.1:{port}", "token": str(token), "port": port}
    proc.terminate()
    proc.wait()


@pytest.fixture
def as_agent(dash_dev, monkeypatch, tmp_path):
    cfg = tmp_path / "dashboards.json"
    cfg.write_text(json.dumps({"relay_url": dash_dev["url"], "agent_token_file": dash_dev["token"],
                               "agent_names": {"bot@example.com": "work"}}))
    monkeypatch.setattr(server, "CONFIG_PATH", cfg)
    headers = {"x-verified-email": "bot@example.com", "user-agent": "Claude-User"}
    monkeypatch.setattr(server, "get_http_headers", lambda include_all=False: headers)
    monkeypatch.setattr(relay_client, "_public", lambda host: True)
    return headers


def call(_tool, **kwargs):
    tool = asyncio.run(server.mcp.get_tool(_tool))
    return tool.fn(**kwargs)


def user(dash_dev, method, path, body=None):
    r = httpx.request(method, dash_dev["url"] + path, json=body, timeout=5)
    return r.json()


def test_without_a_verified_login_nothing_happens(dash_dev, monkeypatch, tmp_path):
    monkeypatch.setattr(server, "get_http_headers", lambda include_all=False: {})
    assert call("list_dashboards").startswith("Not done")


def test_the_relay_refuses_a_wrong_token(dash_dev):
    r = httpx.get(dash_dev["url"] + "/agent/boards", headers={"X-Dash-Token": "nope", "X-Verified-Email": "a@b.c"})
    assert r.status_code == 401


def test_a_card_round_trip(dash_dev, as_agent):
    assert "Claude (work)" in call("whoami")
    out = call("create_dashboard", name="Shop", icon="🕹️")
    assert "id shop" in out
    assert "already" in call("create_dashboard", name="shop")
    out = call("notify", dashboard="Shop", title="Pack order #1042",
               key_info=[server.KeyInfo(label="Order", value="#1042")],
               email=server.EmailIn(**{"from": "sam@example.com", "subject": "Where is my order?", "body": "Hi, any news?"}),
               images=[server.ImageIn(base64=base64.b64encode(PNG).decode(), caption="Label")],
               buttons=[server.ButtonIn(label="Packed", style="success", resolves=True), server.ButtonIn(label="Wait")],
               key="shopify-order-1042", sound="parcel", style="shipping")
    assert out.startswith("Posted: n_")
    nid = out.split()[1]
    full = call("get_notification", notification_id=nid, include_images=True)
    assert "any news" in full[0]
    assert len(full) == 2  # the picture came back as an image
    again = call("notify", dashboard="shop", title="Pack order #1042 (paid)", key="shopify-order-1042",
                 buttons=[server.ButtonIn(label="Packed", style="success", resolves=True), server.ButtonIn(label="Wait")])
    assert f"Updated existing card" in again and nid in again
    listing = call("list_dashboards")
    assert "Shop (id shop, " in listing and "1 open" in listing

    assert call("get_replies") == "No replies waiting."
    r = user(dash_dev, "POST", f"/api/dash/cards/{nid}/respond", {"button": "wait"})
    assert r["ok"]
    r = user(dash_dev, "POST", f"/api/dash/cards/{nid}/respond", {"text": "ship it Monday"})
    replies = call("get_replies")
    assert "pressed [Wait]" in replies and "ship it Monday" in replies
    assert "Replied on" in call("reply_on_card", notification_id=nid, text="Will ship Monday", resolve=True)
    assert call("get_replies") == "No replies waiting."
    assert "No cards found." == call("list_notifications", dashboard="shop")
    assert nid in call("list_notifications", status="resolved")


def test_wait_for_reply_returns_the_answer(dash_dev, as_agent):
    out = call("notify", dashboard="general", title="Refund Sam?", buttons=[server.ButtonIn(label="Yes")])
    nid = out.split()[1]

    async def both():
        async def press():
            await asyncio.sleep(0.3)
            await asyncio.to_thread(user, dash_dev, "POST", f"/api/dash/cards/{nid}/respond", {"button": "yes"})
        waiter = asyncio.to_thread(call, "wait_for_reply", notification_id=nid, timeout_seconds=5)
        result, _ = await asyncio.gather(waiter, press())
        return result

    assert "pressed [Yes]" in asyncio.run(both())


def test_sounds_and_styles(dash_dev, as_agent):
    mp3 = bytes([0xFF, 0xFB, 0x90, 0x64]) + bytes(500)
    out = call("add_sound", name="Ka-ching", base64_audio=base64.b64encode(mp3).decode())
    assert "id ka-ching" in out
    assert "ka-ching: Ka-ching (uploaded by bot@example.com" in call("list_sounds")
    assert "Updated" in call("update_dashboard", dashboard="general", sound="ka-ching")
    assert "default for General" in call("list_sounds")
    assert "Not done" in call("add_sound", name="Bad", base64_audio=base64.b64encode(b"<html>").decode())
    assert "id shop-order" in call("save_style", name="Shop order", accent="#ff8800", effect="glow")
    assert "Deleted" in call("delete_sound", sound="ka-ching")


def test_deleting_a_dashboard_needs_the_user(dash_dev, as_agent):
    call("create_dashboard", name="Scratch")
    assert call("delete_dashboard", dashboard="scratch").startswith("Not done")
    assert "Deleted dashboard" in call("delete_dashboard", dashboard="scratch", user_asked=True)


def test_handoffs(dash_dev, as_agent):
    assert "Created inbox PLT account B" in call("save_inbox", name="PLT account B", wake_task_id="trig_01abc")
    out = call("send_handoff", to_inbox="plt account b", from_inbox="PLT account A", title="Finish relay test plan",
               goal="A test plan the user can run", current_state="Half written", next_steps=["Write section 3", "Send to the user"],
               repos=["someone/example@plan #4"], rules=["Ask before sending email"])
    assert "Handed off as n_" in out and "fire_trigger with trigger id trig_01abc" in out
    hid = out.split()[3].rstrip(".")
    inbox = call("read_inbox", inbox="PLT account B")
    assert "Finish relay test plan" in inbox and "1. Write section 3" in inbox and "Ask before sending email" in inbox
    assert "Resume prompt" not in inbox
    assert "1 open" in call("list_inboxes")
    assert "accepted" in call("update_handoff", handoff_id=hid, status="accepted")
    assert "done" in call("update_handoff", handoff_id=hid, status="done", note="Sent")
    assert "Nothing" in call("read_inbox", inbox="PLT account B")


def test_fetching_pictures_refuses_private_addresses():
    with pytest.raises(relay_client.RelayError):
        relay_client.fetch_public("http://example.com/a.png", 100, resolver=lambda h: True)
    with pytest.raises(relay_client.RelayError):
        relay_client.fetch_public("https://intranet/a.png", 100, resolver=lambda h: False)
    assert relay_client._public("127.0.0.1") is False
    assert relay_client._public("10.0.0.1") is False

    def redirect_home(request):
        if request.url.host == "pics.example.com":
            return httpx.Response(302, headers={"location": "https://router.local/admin.png"})
        return httpx.Response(200, content=b"secret")
    with pytest.raises(relay_client.RelayError, match="public internet"):
        relay_client.fetch_public("https://pics.example.com/a.png", 100,
                                  resolver=lambda h: h == "pics.example.com", transport=httpx.MockTransport(redirect_home))
