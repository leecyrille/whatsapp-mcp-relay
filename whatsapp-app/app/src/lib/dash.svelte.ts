// The AI dashboards: boards of cards that agents post through the dashboards connector, kept on the home PC.
// Everything here talks through a Transport, so the same screens run in the desktop app (through Tauri) and in
// the phone app (through fetch).
import { playSound } from "./sounds";

export interface Board {
  id: string;
  name: string;
  description?: string;
  color: string;
  icon?: string;
  sound?: string;
  style?: string;
  order: number;
  muted?: boolean;
  created_by?: string;
}
export interface Field {
  label: string;
  value: string;
  link?: string;
}
export interface Button {
  id: string;
  label: string;
  /** Makes it an action option: shown under the label, such as the draft the agent will send. */
  detail?: string;
  style?: "" | "primary" | "success" | "danger" | "neutral";
  reply?: string;
  confirm?: boolean;
  resolve?: boolean;
}
export interface Email {
  from?: string;
  to?: string;
  cc?: string;
  subject?: string;
  date?: string;
  body?: string;
  html?: string;
  link?: string;
  has_body?: boolean;
  has_html?: boolean;
}
export interface Entry {
  id: string;
  from: "user" | "agent";
  by: string;
  name?: string;
  button?: string;
  label?: string;
  text?: string;
  at: string;
  handled_by?: string;
  handled_at?: string;
}
export interface DashCard {
  id: string;
  dashboard: string;
  key?: string;
  title: string;
  subtitle?: string;
  fields?: Field[];
  tags?: string[];
  summary?: string;
  sections?: { title: string; body: string }[];
  email?: Email;
  images?: { media: string; caption?: string }[];
  link?: string;
  link_label?: string;
  buttons?: Button[];
  allow_custom: boolean;
  priority: "low" | "normal" | "high" | "urgent";
  sound?: string;
  style?: string;
  icon?: string;
  silent?: boolean;
  status: "open" | "done" | "dismissed" | "snoozed";
  snooze_until?: string;
  agent: string;
  agent_name?: string;
  thread?: Entry[];
  created_at: string;
  updated_at: string;
  seen_at?: string;
  resolved_at?: string;
  inbox?: string;
  from?: string;
}
export interface Sound {
  id: string;
  name: string;
  built_in?: boolean;
  media?: string;
  created_by?: string;
}
export interface Style {
  id: string;
  name: string;
  built_in?: boolean;
  accent?: string;
  background?: string;
  icon?: string;
  effect?: "" | "none" | "pulse" | "glow" | "shake";
  banner?: boolean;
}
export interface Inbox {
  id: string;
  name: string;
  description?: string;
  wake_session?: string;
  wake_task?: string;
  wake_note?: string;
}
export interface Account {
  email: string;
  name?: string;
  admin?: boolean;
  see_all?: boolean;
  see_agents?: string[];
  boards?: string[];
  inboxes?: string[];
  manage_boards?: boolean;
  blocked?: boolean;
  first_seen?: string;
  last_seen?: string;
}

export interface Transport {
  call<T = any>(method: string, path: string, body?: unknown): Promise<T>;
  /** An address the page can load a stored picture or sound from. */
  mediaUrl(id: string): string;
  /** Live changes from the home PC. Returns a function that stops listening. */
  subscribe(fn: (ev: any) => void): () => void;
  /** Opens a web or mail link outside the app. */
  open(url: string): void;
  /** Called after the window comes back, to catch anything missed. Optional. */
  onResume?(fn: () => void): () => void;
  /** The phone app sounds its own notifications, so the page stays quiet. */
  nativeAlerts?: boolean;
  /** The phone app opens a card from a notification through this. Optional. */
  onFocus?(fn: (id: string) => void): () => void;
}

/** One parcel, or a paid order that hasn't shipped, with the home PC's verdict on it today. */
export interface Shipment {
  id: string;
  order: string;
  order_link?: string;
  name?: string;
  place?: string;
  service?: string;
  carrier?: string;
  number?: string;
  link?: string;
  start: string;
  delivered?: string;
  estimate?: string;
  last_scan?: string;
  last_scan_at?: string;
  state: "look" | "unshipped" | "moving" | "delivered" | "sorted";
  why: string;
  day: number;
  limit: number;
  sorted_at?: string;
}
export type ShipLimits = Record<"canada" | "us" | "air" | "surface" | "courier" | "unshipped" | "no_scan" | "quiet", number>;
export interface ShipmentsDoc {
  enabled: boolean;
  synced_at?: string;
  error?: string;
  limits: ShipLimits;
  shipments: Shipment[];
}

export type Filter = "open" | "snoozed" | "done";

export const dash = $state({
  loaded: false,
  error: "",
  boards: [] as Board[],
  sounds: [] as Sound[],
  styles: [] as Style[],
  inboxes: [] as Inbox[],
  accounts: [] as Account[],
  /** The MCP connector's address, from the relay, for the connect-an-agent prompt. */
  connectorUrl: "",
  cards: {} as Record<string, DashCard>,
  filter: "open" as Filter,
  query: "",
  layout: (localStorage.getItem("dash.layout") as "columns" | "feed") || "columns",
  hidden: JSON.parse(localStorage.getItem("dash.hidden") || "[]") as string[],
  muteSounds: localStorage.getItem("dash.muteSounds") === "1",
  /** A card to scroll to and open, such as one a notification was clicked for. */
  focus: null as string | null,
  /** Cards that arrived while this window was open, for a brief highlight. */
  fresh: {} as Record<string, number>,
});

export const ships = $state({ doc: null as ShipmentsDoc | null, error: "" });

let transport: Transport | null = null;
let stops: (() => void)[] = [];

export function dashTransport(): Transport {
  if (!transport) throw new Error("dashboards not started");
  return transport;
}

export function openLink(url: string) {
  if (/^(https?:|mailto:)/i.test(url)) transport?.open(url);
}

/** For {@html} blocks: sends clicks on their links to openLink instead of navigating the window. */
export function linkClicks(e: MouseEvent) {
  const a = (e.target as HTMLElement).closest?.("a[href]") as HTMLAnchorElement | null;
  if (!a) return;
  e.preventDefault();
  openLink(a.getAttribute("href") ?? "");
}

export function mediaUrl(id: string): string {
  return transport ? transport.mediaUrl(id) : "";
}

function setBoards(b: any) {
  dash.boards = [...(b.dashboards ?? [])].sort((x: Board, y: Board) => x.order - y.order);
  dash.sounds = b.sounds ?? [];
  dash.styles = b.styles ?? [];
  dash.inboxes = b.inboxes ?? [];
  if (b.accounts) dash.accounts = b.accounts;
  if (b.connector_url) dash.connectorUrl = b.connector_url;
}

export async function loadDash() {
  if (!transport) return;
  try {
    const r = await transport.call<{ boards: any; cards: DashCard[] }>("GET", "");
    setBoards(r.boards);
    const next: Record<string, DashCard> = {};
    for (const c of r.cards) next[c.id] = c;
    dash.cards = next;
    dash.error = "";
    dash.loaded = true;
  } catch (e) {
    dash.error = e instanceof Error ? e.message : String(e);
  }
}

export async function loadShips() {
  if (!transport) return;
  try {
    ships.doc = await transport.call<ShipmentsDoc>("GET", "/shipments");
    ships.error = "";
  } catch (e) {
    // A relay from before this tab has no such address, so the tab just stays hidden.
    ships.error = e instanceof Error ? e.message : String(e);
  }
}

export function shipsLooking(): number {
  return ships.doc?.shipments.filter((s) => s.state === "look").length ?? 0;
}

export async function refreshShips() {
  ships.doc = await t().call<ShipmentsDoc>("POST", "/shipments/refresh", {});
}

export async function sortShip(id: string, sorted: boolean) {
  ships.doc = await t().call<ShipmentsDoc>("POST", `/shipments/${encodeURIComponent(id)}/sorted`, { sorted });
}

export async function saveShipLimits(limits: ShipLimits) {
  ships.doc = await t().call<ShipmentsDoc>("PUT", "/shipments/limits", limits);
}

export function startDash(t: Transport) {
  if (transport === t) return;
  stopDash();
  transport = t;
  const load = () => {
    void loadDash();
    void loadShips();
  };
  load();
  stops.push(t.subscribe(onEvent));
  if (t.onResume) stops.push(t.onResume(load));
  if (t.onFocus) stops.push(t.onFocus((id) => (dash.focus = id)));
}

export function stopDash() {
  stops.forEach((s) => s());
  stops = [];
  transport = null;
}

function onEvent(ev: any) {
  if (!ev || ev.type !== "dash") {
    // A reconnect: catch up on anything missed while the stream was down.
    if (ev?.type === "status" && ev.connected) {
      void loadDash();
      void loadShips();
    }
    return;
  }
  switch (ev.op) {
    case "boards":
      setBoards(ev);
      break;
    case "card":
      dash.cards[ev.card.id] = { ...dash.cards[ev.card.id], ...ev.card };
      break;
    case "shipments":
      void loadShips();
      break;
    case "removed":
      delete dash.cards[ev.id];
      break;
    case "alert": {
      const card: DashCard = ev.card;
      dash.cards[card.id] = { ...dash.cards[card.id], ...card };
      dash.fresh[card.id] = Date.now();
      setTimeout(() => delete dash.fresh[card.id], 12000);
      if (!dash.muteSounds && !transport?.nativeAlerts) void playSound(soundFor(card, ev.board), mediaUrl);
      break;
    }
  }
}

export function boardOf(card: DashCard): Board | undefined {
  return dash.boards.find((b) => b.id === card.dashboard);
}

export function styleOf(card: DashCard): Style | undefined {
  const id = card.style || boardOf(card)?.style;
  return id ? dash.styles.find((s) => s.id === id) : undefined;
}

/** The card's own sound, else its board's, else one that fits its priority. */
export function soundFor(card: DashCard, board?: Board): Sound | undefined {
  const b = board ?? boardOf(card);
  const id = card.sound || b?.sound || ({ urgent: "alert", high: "chime", normal: "chime", low: "soft" } as const)[card.priority];
  return dash.sounds.find((s) => s.id === id);
}

export function isOpen(c: DashCard, now = Date.now()) {
  if (c.status === "open") return true;
  return c.status === "snoozed" && !!c.snooze_until && Date.parse(c.snooze_until) <= now;
}

export function pendingReplies(c: DashCard) {
  return (c.thread ?? []).filter((e) => e.from === "user" && !e.handled_at).length;
}

const rank = { urgent: 0, high: 1, normal: 2, low: 3 } as const;

export function matches(c: DashCard, q: string) {
  if (!q) return true;
  const hay = [c.title, c.subtitle, c.summary, c.agent_name, c.agent, ...(c.tags ?? []), ...(c.fields ?? []).flatMap((f) => [f.label, f.value]), c.email?.from, c.email?.subject]
    .filter(Boolean)
    .join("\n")
    .toLowerCase();
  return hay.includes(q.toLowerCase());
}

/** Cards for one board (or all) under the current filter: open cards by urgency then newest, others newest. */
export function cardsFor(boardId: string | null, filter: Filter = dash.filter, q = dash.query): DashCard[] {
  const now = Date.now();
  const list = Object.values(dash.cards).filter((c) => {
    if (boardId && c.dashboard !== boardId) return false;
    if (!boardId && dash.hidden.includes(c.dashboard)) return false;
    const open = isOpen(c, now);
    if (filter === "open" && !open) return false;
    if (filter === "snoozed" && (c.status !== "snoozed" || open)) return false;
    if (filter === "done" && c.status !== "done" && c.status !== "dismissed") return false;
    return matches(c, q);
  });
  list.sort((a, b) =>
    filter === "open"
      ? rank[a.priority] - rank[b.priority] || pendingReplies(a) - pendingReplies(b) || b.updated_at.localeCompare(a.updated_at)
      : b.updated_at.localeCompare(a.updated_at),
  );
  return list;
}

export function unseenCount(): number {
  const now = Date.now();
  return Object.values(dash.cards).filter((c) => isOpen(c, now) && !c.seen_at && !dash.hidden.includes(c.dashboard)).length;
}

export function openCount(boardId: string): number {
  const now = Date.now();
  return Object.values(dash.cards).filter((c) => c.dashboard === boardId && isOpen(c, now)).length;
}

// ---- actions ----

const t = () => dashTransport();

export async function fullCard(id: string): Promise<DashCard> {
  return t().call<DashCard>("GET", `/cards/${encodeURIComponent(id)}`);
}

export async function respond(id: string, button: string, text = "") {
  const r = await t().call<{ card: DashCard }>("POST", `/cards/${encodeURIComponent(id)}/respond`, { button, text });
  dash.cards[id] = { ...dash.cards[id], ...r.card };
}

export async function setStatus(id: string, status: DashCard["status"], until?: Date, note = "") {
  const r = await t().call<{ card: DashCard }>("POST", `/cards/${encodeURIComponent(id)}/status`, {
    status,
    until: until ? until.toISOString() : null,
    note,
  });
  dash.cards[id] = { ...dash.cards[id], ...r.card };
}

export async function deleteCard(id: string) {
  await t().call("DELETE", `/cards/${encodeURIComponent(id)}`);
  delete dash.cards[id];
}

let seenQueue = new Set<string>();
let seenTimer: ReturnType<typeof setTimeout> | undefined;
/** Marks cards as looked at, a few at a time. */
export function markSeen(ids: string[]) {
  const fresh = ids.filter((id) => dash.cards[id] && !dash.cards[id].seen_at);
  if (!fresh.length) return;
  const now = new Date().toISOString();
  for (const id of fresh) {
    dash.cards[id].seen_at = now;
    seenQueue.add(id);
  }
  clearTimeout(seenTimer);
  seenTimer = setTimeout(() => {
    const batch = [...seenQueue];
    seenQueue = new Set();
    void t().call("POST", "/seen", { ids: batch }).catch(() => {});
  }, 600);
}

export async function createBoard(spec: Partial<Board>) {
  const r = await t().call<{ dashboard: Board }>("POST", "/boards", spec);
  return r.dashboard;
}

export async function updateBoard(id: string, spec: Partial<Board>) {
  const r = await t().call<{ dashboard: Board }>("PATCH", `/boards/${encodeURIComponent(id)}`, spec);
  return r.dashboard;
}

export async function deleteBoard(id: string, moveTo = "") {
  const q = moveTo ? `?move_to=${encodeURIComponent(moveTo)}` : "";
  return t().call<{ cards_affected: number }>("DELETE", `/boards/${encodeURIComponent(id)}${q}`);
}

export async function moveBoard(id: string, dir: -1 | 1) {
  const list = [...dash.boards];
  const i = list.findIndex((b) => b.id === id);
  const j = i + dir;
  if (i < 0 || j < 0 || j >= list.length) return;
  [list[i], list[j]] = [list[j], list[i]];
  dash.boards = list;
  await Promise.all(list.map((b, n) => (b.order === n ? null : updateBoard(b.id, { order: n }))));
}

export async function saveAccount(a: Account) {
  const r = await t().call<{ account: Account }>("PUT", "/accounts", a);
  return r.account;
}

export async function deleteAccount(email: string) {
  await t().call("DELETE", `/accounts/${encodeURIComponent(email)}`);
}

export async function deleteSound(id: string) {
  await t().call("DELETE", `/sounds/${encodeURIComponent(id)}`);
}

export async function saveStyle(s: Partial<Style>) {
  return t().call("POST", "/styles", s);
}

export async function deleteStyle(id: string) {
  await t().call("DELETE", `/styles/${encodeURIComponent(id)}`);
}

export async function saveInbox(spec: { name: string; description?: string; wake_session?: string; wake_task?: string; wake_note?: string }) {
  return t().call("POST", "/inboxes", spec);
}

export async function deleteInbox(id: string) {
  await t().call("DELETE", `/inboxes/${encodeURIComponent(id)}`);
}

export function setLayout(l: "columns" | "feed") {
  dash.layout = l;
  localStorage.setItem("dash.layout", l);
}

export function toggleHidden(id: string) {
  dash.hidden = dash.hidden.includes(id) ? dash.hidden.filter((x) => x !== id) : [...dash.hidden, id];
  localStorage.setItem("dash.hidden", JSON.stringify(dash.hidden));
}

export function setMuteSounds(on: boolean) {
  dash.muteSounds = on;
  localStorage.setItem("dash.muteSounds", on ? "1" : "0");
}

export function ago(iso?: string): string {
  if (!iso) return "";
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  if (s < 7 * 86400) return `${Math.round(s / 86400)} d ago`;
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}
