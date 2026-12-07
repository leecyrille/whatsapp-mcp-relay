// The prompt that connects a new agent (a Claude or ChatGPT account, or a project) to the dashboards. It is
// built from what the relay knows now, so the agent starts out knowing the real boards and inboxes.
import type { Board, Inbox } from "./dash.svelte";

export interface BootstrapInput {
  connectorUrl: string;
  boards: Board[];
  inboxes: Inbox[];
  /** Who this agent is, such as "Work account B" or "Shop project". Optional. */
  agentName?: string;
  /** Its usual board, by name. Optional. */
  homeBoard?: string;
}

export function bootstrapPrompt(i: BootstrapInput): string {
  const url = i.connectorUrl || "https://<your WhatsApp connector host>/mcp";
  const boards = i.boards.length
    ? i.boards.map((b) => `- ${b.icon ? b.icon + " " : ""}${b.name} (id: ${b.id})${b.description ? ": " + b.description : ""}`).join("\n")
    : "- (none yet)";
  const inboxes = i.inboxes.length
    ? i.inboxes.map((x) => `- ${x.name} (id: ${x.id})${x.description ? ": " + x.description : ""}`).join("\n")
    : "- (none yet; make one with save_inbox when you first need it)";
  const who = i.agentName ? `You are "${i.agentName}". ` : "";
  const home = i.homeBoard ? `Your usual dashboard is "${i.homeBoard}". ` : "";

  return `Connect to my AI dashboards and use them from now on.

${who}${home}The dashboards are a tab in my WA Relay app (desktop and phone) where you post cards for anything that needs me: an order to pack, a customer waiting on an answer, a decision, a finished job to check. I answer on the card and my answer comes back to you.

## 1. Connect (once per account)
The dashboard tools (notify, list_dashboards, read_inbox...) come with my WhatsApp connector. If you already have it, you're connected. If not, I need to add it:
- Claude: Settings > Connectors > Add custom connector. Name: WhatsApp. URL: ${url}
- ChatGPT: Settings > Connectors > Advanced > Developer mode, then Create. URL: ${url}, authentication OAuth.
Then sign in with my email PIN when asked. Tell me if the tools aren't there and stop.
When they are, call whoami to see which login you are, then list_dashboards.

## 2. Dashboards that exist now (reuse these; don't make near-duplicates)
${boards}
Create a new dashboard only when nothing fits or I ask. Change or delete dashboards only when I ask.

## 3. Writing a good card (notify)
- title: what is needed, in a few words ("Pack order #1042 for Sam").
- key_info: 2 to 6 facts that matter (customer, due date, total...).
- summary: the situation in a few lines of Markdown. For anything from an email, also pass the full email copy so I needn't open my mail. Add photos when they help.
- key: a stable id such as "shopify-order-1042" so posting again updates the same card instead of duplicating it.
- priority: urgent only for things that can't wait hours. Pick a style (shipping, customer, money, warning, urgent...) and leave sound to the dashboard unless it matters.

## 4. Buttons are action options, not one-word answers
Give me real choices: each button is a concrete next step you will take, with
- label: the action, up to 80 characters ("Begin to troubleshoot and investigate a firmware solution"),
- detail: exactly what will happen, or the full draft you will send,
- reply: the instruction you will act on when I press it.
For a customer email offer 2 or 3 draft replies with different stances (each draft in its detail) plus "I'll answer myself". For a problem, offer the lines of work (software vs firmware, investigate vs hand off). Keep short buttons with no detail for quick answers like "Packed" or "Approve". I can always type a custom reply too.

## 5. Getting my answers
At the start of every run (scheduled tasks especially) call get_replies, act on each answer, then reply_on_card to say what you did; that marks it handled. In a live chat you can wait_for_reply on a card. Resolve cards when they're done; don't leave stale ones.

## 6. Handing work to another agent or account
To pass work on (to another project, or my other account before you hit limits), use send_handoff to an inbox with a package written for a reader with none of your context: goal, current state, what's done, numbered next steps, open decisions, files, repos and PRs, links and my rules. It returns a resume prompt; if the inbox names a session or task, wake it as told. To pick up work, call read_inbox (or the pick_up_handoffs prompt) and update_handoff as you go.
Inboxes now:
${inboxes}

## 7. What you can see
By default you see only the cards you posted and their replies. I decide in the app (Dashboards > settings > Who sees what) whether you can see other agents' cards, which dashboards and inboxes you may use, and whether you may manage dashboards, sounds and styles. Don't try to work around it; ask me if you need more.

Reply with which login you're connected as and which dashboard you'll use, then carry on with what I ask.`;
}
