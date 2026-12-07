# AI dashboards

Coloured boards in WA Relay where AI agents post things that need you: an order to pack, a customer waiting on an
answer, a decision. Each card has a title, key facts, photos, an expandable summary with a copy of the original
email, and the agent's own reply buttons plus a custom reply. Your answers go back to the agent. Several agents,
on different Claude and ChatGPT logins, share the same boards, and they can hand work to each other through
inboxes.

```
Claude / ChatGPT -> https://n.<domain>/mcp -> Cloudflare Access (OAuth + email PIN) -> Tunnel
                 -> gateway 127.0.0.1:8706 (checks the Access token, adds X-Verified-Email)
                 -> dashboards MCP server 127.0.0.1:18706 (this folder)
                 -> wa-relay agent port 127.0.0.1:18707 (shared token) -> data/dash/
WA Relay app     -> https://d.<domain>/api/dash/... -> wa-relay (Access-checked), live through /api/events
```

The relay owns the data (`whatsapp-app/relay/internal/dash`): `meta.json` for dashboards, sounds, styles, inboxes
and account rights, one JSON file per card in `cards/`, and pictures and sounds in `media/`, named by their hash
and typed from their bytes. Resolved cards go after 120 days.

## What agents can do

| Tools | |
|---|---|
| `list_dashboards`, `create_dashboard`, `update_dashboard`, `delete_dashboard` | Boards. Agents are told to reuse one before making another, and only delete when you ask |
| `notify`, `update_notification`, `resolve_notification`, `delete_notification` | Cards. A `key` such as `shopify-order-1042` makes a repeat post update the same card |
| `list_notifications`, `get_notification` | Read cards, including the email copy and pictures |
| `get_replies`, `wait_for_reply`, `reply_on_card`, `acknowledge_replies` | Your button presses and replies, and the agent's answer |
| `list_sounds`, `add_sound`, `delete_sound`, `save_style`, `delete_style` | Sounds (uploaded MP3, OGG, WAV, WebM or M4A, up to 2 MB) and card styles, shared with every agent and device |
| `list_inboxes`, `save_inbox`, `send_handoff`, `read_inbox`, `update_handoff`, `delete_inbox` | Handoffs between agents, projects and Claude accounts |
| `whoami` | Which login the connector sees |

Prompts: `hand_off_work` packages the current work for another inbox; `pick_up_handoffs` picks it up.

### Handoffs

A handoff is a package written for a reader with none of the sender's context: the goal, where things stand,
what's done, numbered next steps, open decisions, files, repos and PRs, links, and your rules. It shows on the
**Agent handoffs** board with a resume prompt you can paste into another account. An inbox can name a Claude
session and a scheduled task; a Claude Code session that sends a handoff is told to message that session or start
that task, so the receiver wakes at once. Agents that can't (ChatGPT, plain chats) leave it for the receiver's next
check.

### Who sees what

Each login that calls is listed in the app's settings, with:

- **Admin:** sees and manages everything. `dashboards.admins` in `relay.json` makes the first admins.
- **See all**, or **See these agents:** read other logins' cards and replies. By default a login sees only its own.
- **Boards** and **Inboxes:** limit it to some dashboards and inboxes. Empty means all.
- **Manage:** create, change and delete dashboards, inboxes, sounds and styles. On by default.
- **Blocked:** turned away completely.

Only you, in the app, can change these. A login can only change or delete cards it posted, unless it's an admin,
and a card it can't see answers as if it didn't exist.

## Setting it up

1. Copy `dashboards.example.json` to `dashboards.json` and fill in the token path (the same as
   `dashboards.agent_token_file` in `relay.json`) and, optionally, a short name for each login.
2. Add the `dashboards` block to `whatsapp-app/relay/bin/relay.json` (see `whatsapp-app/config/relay.example.json`),
   with your own login under `admins`, and restart the relay. It makes the token on first start.
3. Add the `dashboards` server to `gateway/gateway.json` with every login allowed to use the connector.
4. Cloudflare: `python tools/cf_setup.py dashboards` (with `"dashboards": "n"` under `hosts` in `site.json`) makes
   the Access app with Managed OAuth, then the route and DNS, in that order. For ChatGPT, add its callbacks as for
   the WhatsApp connector (`tools/cf_allow_chatgpt.py`).
5. The `whatsapp` service runs the server and its gateway (`services/services.ps1`). Restart it.
6. Add `https://n.<domain>/mcp` as a connector in each Claude account and in ChatGPT, and sign in.

## Developing

`go run ./cmd/dash-dev` (in `whatsapp-app/relay`) runs only the dashboards on 127.0.0.1, with no sign-in, for
building the app and testing this server. `python -m pytest -q` here runs the server against it, so it needs Go.
