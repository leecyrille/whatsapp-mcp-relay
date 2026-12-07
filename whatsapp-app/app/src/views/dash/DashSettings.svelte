<script lang="ts">
  import { bootstrapPrompt } from "../../lib/dash-bootstrap";
  import { untrack } from "svelte";
  import Icon from "../../lib/Icon.svelte";
  import { playSound } from "../../lib/sounds";
  import {
    createBoard,
    dash,
    deleteAccount,
    deleteBoard,
    deleteInbox,
    deleteSound,
    deleteStyle,
    mediaUrl,
    moveBoard,
    openCount,
    saveAccount,
    setMuteSounds,
    toggleHidden,
    updateBoard,
    type Account,
    type Board,
  } from "../../lib/dash.svelte";

  let { tab = "boards", board, onclose }: { tab?: "boards" | "access" | "sounds" | "inboxes" | "connect"; board?: string; onclose: () => void } = $props();

  let current = $state(untrack(() => tab));
  let agentName = $state("");
  let homeBoard = $state("");
  let copied = $state(false);
  const prompt = $derived(
    bootstrapPrompt({ connectorUrl: dash.connectorUrl, boards: dash.boards, inboxes: dash.inboxes, agentName: agentName.trim(), homeBoard }),
  );
  async function copyPrompt() {
    try {
      await navigator.clipboard.writeText(prompt);
    } catch {
      const t = document.querySelector<HTMLTextAreaElement>("textarea.prompt");
      t?.select();
      document.execCommand("copy");
    }
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }
  let problem = $state("");
  let editing = $state<string | null>(untrack(() => board ?? null));
  let draft = $state<Partial<Board>>({});
  let removing = $state<{ id: string; moveTo: string } | null>(null);
  let adding = $state(false);
  let newBoard = $state({ name: "", color: "#3b7ddd", icon: "" });
  let acct = $state<Account | null>(null);

  const PALETTE = ["#3b7ddd", "#2f9e6e", "#f76b15", "#8a6fd1", "#e5484d", "#0d9488", "#d6409f", "#e0a100", "#5b5bd6", "#71717a"];
  const ICONS = ["📦", "💬", "🕹️", "⚡", "🏔️", "⛷️", "🎯", "🎱", "💰", "🛠️", "📅", "🔔", "🤝", "🏭", "📈", "🧾"];

  $effect(() => {
    const b = dash.boards.find((x) => x.id === editing);
    if (b) draft = { name: b.name, color: b.color, icon: b.icon ?? "", sound: b.sound ?? "", style: b.style ?? "", muted: !!b.muted, description: b.description ?? "" };
  });

  async function run(fn: () => Promise<unknown>) {
    problem = "";
    try {
      await fn();
      return true;
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e);
      return false;
    }
  }

  async function saveBoard() {
    if (!editing) return;
    if (await run(() => updateBoard(editing!, draft))) editing = null;
  }

  async function addBoard(e: SubmitEvent) {
    e.preventDefault();
    if (await run(() => createBoard({ name: newBoard.name, color: newBoard.color, icon: newBoard.icon || undefined }))) {
      adding = false;
      newBoard = { name: "", color: PALETTE[(dash.boards.length + 1) % PALETTE.length], icon: "" };
    }
  }

  async function removeBoard() {
    if (!removing) return;
    if (await run(() => deleteBoard(removing!.id, removing!.moveTo))) {
      removing = null;
      editing = null;
    }
  }

  function editAccount(a: Account) {
    acct = { ...a, see_agents: [...(a.see_agents ?? [])], boards: [...(a.boards ?? [])], inboxes: [...(a.inboxes ?? [])] };
  }

  function toggleIn(list: string[] | undefined, value: string): string[] {
    const l = list ?? [];
    return l.includes(value) ? l.filter((x) => x !== value) : [...l, value];
  }

  async function saveAcct() {
    if (!acct) return;
    if (await run(() => saveAccount(acct!))) acct = null;
  }

  function preview(id: string) {
    const s = dash.sounds.find((x) => x.id === id);
    void playSound(s, mediaUrl, true);
  }

  function seen(iso?: string) {
    if (!iso || iso.startsWith("0001")) return "never";
    return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
  }

  function role(a: Account) {
    if (a.blocked) return "Blocked";
    if (a.admin) return "Admin: sees and manages everything";
    const sees = a.see_all ? "every agent's cards" : a.see_agents?.length ? `its own and ${a.see_agents.length} other agent${a.see_agents.length === 1 ? "" : "s"}' cards` : "only its own cards";
    const where = a.boards?.length ? ` on ${a.boards.length} dashboard${a.boards.length === 1 ? "" : "s"}` : "";
    return `Sees ${sees}${where}${a.manage_boards ? "; can manage dashboards" : ""}`;
  }
</script>

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet" role="dialog" aria-label="Dashboard settings" aria-modal="true" tabindex="-1" onkeydown={(e) => e.key === "Escape" && onclose()}>
  <div class="sheet-head">
    <h2>Dashboard settings</h2>
    <button class="icon-btn" onclick={onclose} aria-label="Close"><Icon name="close" size={18} /></button>
  </div>
  <div class="tabs" role="tablist">
    <button role="tab" class:on={current === "boards"} onclick={() => (current = "boards")}>Dashboards</button>
    <button role="tab" class:on={current === "access"} onclick={() => (current = "access")}>Who sees what</button>
    <button role="tab" class:on={current === "sounds"} onclick={() => (current = "sounds")}>Sounds & styles</button>
    <button role="tab" class:on={current === "inboxes"} onclick={() => (current = "inboxes")}>Handoff inboxes</button>
    <button role="tab" class:on={current === "connect"} onclick={() => (current = "connect")}>Connect an agent</button>
  </div>
  {#if problem}<p class="problem" role="alert">{problem}</p>{/if}

  <div class="sheet-body">
    {#if current === "boards"}
      <label class="toggle-row">
        <input type="checkbox" checked={!dash.muteSounds} onchange={(e) => setMuteSounds(!e.currentTarget.checked)} />
        Play sounds on this computer when a card arrives
      </label>
      <ul class="list">
        {#each dash.boards as b, i (b.id)}
          <li class="row" style:--c={b.color}>
            {#if editing === b.id}
              <div class="edit">
                <div class="grid2">
                  <label>Name <input class="input" bind:value={draft.name} maxlength="40" /></label>
                  <label>Description <input class="input" bind:value={draft.description} maxlength="200" placeholder="What goes here" /></label>
                </div>
                <div class="label">Colour</div>
                <div class="swatches">
                  {#each PALETTE as c}
                    <button class="swatch" class:on={draft.color === c} style:background={c} onclick={() => (draft.color = c)} aria-label={c}></button>
                  {/each}
                  <input type="color" bind:value={draft.color} title="Any colour" />
                </div>
                <div class="label">Icon</div>
                <div class="icons">
                  {#each ICONS as ic}
                    <button class="ic" class:on={draft.icon === ic} onclick={() => (draft.icon = ic)}>{ic}</button>
                  {/each}
                  <input class="input ic-input" bind:value={draft.icon} maxlength="4" placeholder="or type" />
                </div>
                <div class="grid2">
                  <label>
                    Sound
                    <span class="with-play">
                      <select class="input" bind:value={draft.sound}>
                        <option value="">By priority</option>
                        {#each dash.sounds as s}<option value={s.id}>{s.name}</option>{/each}
                      </select>
                      <button class="icon-btn" title="Play" onclick={() => preview(draft.sound || "chime")}><Icon name="play" size={14} /></button>
                    </span>
                  </label>
                  <label>
                    Card style
                    <select class="input" bind:value={draft.style}>
                      <option value="">Default</option>
                      {#each dash.styles as s}<option value={s.id}>{s.icon ?? ""} {s.name}</option>{/each}
                    </select>
                  </label>
                </div>
                <label class="toggle-row"><input type="checkbox" bind:checked={draft.muted} /> Muted: no sound, Windows notification or phone alert</label>
                <div class="btns">
                  <button class="btn danger" onclick={() => (removing = { id: b.id, moveTo: "" })}><Icon name="trash" size={14} /> Delete</button>
                  <span class="grow"></span>
                  <button class="btn" onclick={() => (editing = null)}>Cancel</button>
                  <button class="btn primary" onclick={saveBoard}>Save</button>
                </div>
                {#if removing?.id === b.id}
                  <div class="confirm">
                    <p>Delete <b>{b.name}</b>? It has {openCount(b.id)} open cards.</p>
                    <label>
                      Its cards
                      <select class="input" bind:value={removing.moveTo}>
                        <option value="">Delete them too</option>
                        {#each dash.boards.filter((x) => x.id !== b.id) as o}<option value={o.id}>Move to {o.name}</option>{/each}
                      </select>
                    </label>
                    <div class="btns">
                      <span class="grow"></span>
                      <button class="btn" onclick={() => (removing = null)}>Keep it</button>
                      <button class="btn primary danger-fill" onclick={removeBoard}>Delete dashboard</button>
                    </div>
                  </div>
                {/if}
              </div>
            {:else}
              <span class="dot-icon">{b.icon || "•"}</span>
              <div class="row-text">
                <b>{b.name}</b>
                <span class="faint">{openCount(b.id)} open{b.muted ? " · muted" : ""}{b.created_by ? ` · made by ${b.created_by}` : ""}</span>
              </div>
              <button class="icon-btn" title="Move up" disabled={i === 0} onclick={() => run(() => moveBoard(b.id, -1))}>↑</button>
              <button class="icon-btn" title="Move down" disabled={i === dash.boards.length - 1} onclick={() => run(() => moveBoard(b.id, 1))}>↓</button>
              <button class="btn" onclick={() => toggleHidden(b.id)}>{dash.hidden.includes(b.id) ? "Show" : "Hide"}</button>
              <button class="btn" onclick={() => (editing = b.id)}>Edit</button>
            {/if}
          </li>
        {/each}
      </ul>
      {#if adding}
        <form class="add" onsubmit={addBoard}>
          <input class="input" bind:value={newBoard.icon} maxlength="4" placeholder="📦" style="width:56px" />
          <input class="input" bind:value={newBoard.name} maxlength="40" placeholder="Dashboard name" />
          <input type="color" bind:value={newBoard.color} />
          <button class="btn primary" disabled={!newBoard.name.trim()}>Add</button>
          <button type="button" class="btn" onclick={() => (adding = false)}>Cancel</button>
        </form>
      {:else}
        <button class="btn add-btn" onclick={() => (adding = true)}><Icon name="plus" size={14} /> Add a dashboard</button>
      {/if}
    {:else if current === "access"}
      <p class="muted intro">
        Each login that uses the dashboards connector shows here after its first call. A new login sees only its own cards. You decide what else
        it can see and do; agents can't change this.
      </p>
      {#if acct}
        <div class="edit acct">
          <h3>{acct.email}</h3>
          <label>Show its cards as <input class="input" bind:value={acct.name} maxlength="60" placeholder="Such as Claude (work)" /></label>
          <label class="toggle-row"><input type="checkbox" bind:checked={acct.admin} /> <span><b>Admin</b>: sees and manages everything</span></label>
          {#if !acct.admin}
            <label class="toggle-row"><input type="checkbox" bind:checked={acct.see_all} /> <span><b>See every agent's cards</b> and your replies to them</span></label>
            {#if !acct.see_all}
              <div class="label">Also see cards from</div>
              <div class="checks">
                {#each dash.accounts.filter((a) => a.email !== acct!.email) as other}
                  <label class="check">
                    <input type="checkbox" checked={acct.see_agents?.includes(other.email)} onchange={() => (acct!.see_agents = toggleIn(acct!.see_agents, other.email))} />
                    {other.name || other.email}
                  </label>
                {:else}
                  <span class="faint">No other logins yet.</span>
                {/each}
              </div>
            {/if}
            <div class="label">Dashboards it can use <span class="faint">(none ticked means all)</span></div>
            <div class="checks">
              {#each dash.boards as b}
                <label class="check"><input type="checkbox" checked={acct.boards?.includes(b.id)} onchange={() => (acct!.boards = toggleIn(acct!.boards, b.id))} /> {b.icon ?? ""} {b.name}</label>
              {/each}
            </div>
            {#if dash.inboxes.length}
              <div class="label">Inboxes it can read <span class="faint">(none ticked means all)</span></div>
              <div class="checks">
                {#each dash.inboxes as ib}
                  <label class="check"><input type="checkbox" checked={acct.inboxes?.includes(ib.id)} onchange={() => (acct!.inboxes = toggleIn(acct!.inboxes, ib.id))} /> {ib.name}</label>
                {/each}
              </div>
            {/if}
            <label class="toggle-row"><input type="checkbox" bind:checked={acct.manage_boards} /> <span><b>Manage</b>: create, change and delete dashboards, inboxes, sounds and styles</span></label>
            <label class="toggle-row"><input type="checkbox" bind:checked={acct.blocked} /> <span><b>Block</b>: turn this login away completely</span></label>
          {/if}
          <div class="btns">
            <button class="btn danger" onclick={async () => { if (await run(() => deleteAccount(acct!.email))) acct = null; }}>Forget</button>
            <span class="grow"></span>
            <button class="btn" onclick={() => (acct = null)}>Cancel</button>
            <button class="btn primary" onclick={saveAcct}>Save</button>
          </div>
        </div>
      {:else}
        <ul class="list">
          {#each dash.accounts as a (a.email)}
            <li class="row">
              <span class="dot-icon">{a.admin ? "👑" : a.blocked ? "⛔" : "🤖"}</span>
              <div class="row-text">
                <b>{a.name || a.email}</b>
                <span class="faint">{a.name ? `${a.email} · ` : ""}{role(a)} · last used {seen(a.last_seen)}</span>
              </div>
              <button class="btn" onclick={() => editAccount(a)}>Change</button>
            </li>
          {:else}
            <li class="faint pad">No agent has used the dashboards yet.</li>
          {/each}
        </ul>
      {/if}
    {:else if current === "sounds"}
      <p class="muted intro">Agents can upload new sounds with the connector's add_sound tool. Every computer and phone picks them up.</p>
      <ul class="list">
        {#each dash.sounds as s (s.id)}
          <li class="row">
            <button class="icon-btn" title="Play" onclick={() => preview(s.id)}><Icon name="play" size={15} /></button>
            <div class="row-text">
              <b>{s.name}</b>
              <span class="faint">{s.built_in ? "Built in" : `Uploaded by ${s.created_by ?? "an agent"}`} · id {s.id}</span>
            </div>
            {#if !s.built_in}<button class="btn danger" onclick={() => run(() => deleteSound(s.id))}>Delete</button>{/if}
          </li>
        {/each}
      </ul>
      <h3 class="sub">Card styles</h3>
      <div class="styles">
        {#each dash.styles as st (st.id)}
          <div class="style-chip" style:--c={st.accent || "var(--accent)"} class:banner={st.banner}>
            <span>{st.icon ?? ""} {st.name}</span>
            {#if st.effect && st.effect !== "none"}<span class="faint">{st.effect}</span>{/if}
            {#if !st.built_in}<button class="x" title="Delete" onclick={() => run(() => deleteStyle(st.id))}>×</button>{/if}
          </div>
        {/each}
      </div>
    {:else if current === "inboxes"}
      <p class="muted intro">
        Agents hand work to each other through inboxes, one per project, agent or Claude account. Handoffs show on the Agent handoffs dashboard.
      </p>
      <ul class="list">
        {#each dash.inboxes as ib (ib.id)}
          <li class="row">
            <span class="dot-icon">📥</span>
            <div class="row-text">
              <b>{ib.name}</b>
              <span class="faint">
                {ib.description ?? ""}
                {ib.wake_session ? ` · wakes session ${ib.wake_session}` : ""}{ib.wake_task ? ` · starts task ${ib.wake_task}` : ""}{!ib.wake_session && !ib.wake_task ? " · picked up when it next checks" : ""}
              </span>
            </div>
            <button class="btn danger" onclick={() => run(() => deleteInbox(ib.id))}>Delete</button>
          </li>
        {:else}
          <li class="faint pad">No inboxes yet. Agents make them with save_inbox.</li>
        {/each}
      </ul>
    {:else if current === "connect"}
      <p class="lead">
        Paste this into a new chat or project in any Claude or ChatGPT account. It tells the agent how to add the
        connector, which dashboards and inboxes exist, how to write cards with real action options, how handoffs
        work, and what it may see.
      </p>
      <div class="connect-fields">
        <label>
          <span>Who is this agent? <i class="faint">optional</i></span>
          <input class="input" bind:value={agentName} placeholder="Work account B, Shop project…" />
        </label>
        <label>
          <span>Its usual dashboard <i class="faint">optional</i></span>
          <select class="input" bind:value={homeBoard}>
            <option value="">Let it choose</option>
            {#each dash.boards as b (b.id)}<option value={b.name}>{b.icon ?? ""} {b.name}</option>{/each}
          </select>
        </label>
      </div>
      {#if dash.connectorUrl}
        <p class="faint url">Connector: <code>{dash.connectorUrl}</code></p>
      {:else}
        <p class="problem">The relay doesn't know the connector's address yet (dashboards.connector_url in relay.json), so the prompt has a placeholder.</p>
      {/if}
      <textarea class="input prompt" readonly rows="14" value={prompt}></textarea>
      <div class="row-end">
        <button class="btn primary" onclick={copyPrompt}>{copied ? "Copied" : "Copy prompt"}</button>
      </div>
      <p class="faint">
        After it connects, its login shows under Who sees what. New logins see only their own cards until you allow more.
      </p>
    {/if}
  </div>
</div>

<style>
  .lead {
    margin: 4px 0 12px;
    line-height: 1.45;
  }
  .connect-fields {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
    margin-bottom: 8px;
  }
  .connect-fields label {
    display: grid;
    gap: 4px;
    font-size: 12.5px;
    font-weight: 600;
  }
  .url code {
    font-size: 12px;
  }
  .prompt {
    width: 100%;
    box-sizing: border-box;
    font: 12px/1.45 ui-monospace, "Cascadia Mono", Consolas, monospace;
    resize: vertical;
  }
  .row-end {
    display: flex;
    justify-content: flex-end;
    margin: 8px 0;
  }
  .scrim {
    position: fixed;
    inset: 0;
    background: rgb(0 0 0 / 0.35);
    z-index: 50;
  }
  .sheet {
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    width: min(620px, 100vw);
    background: var(--panel);
    z-index: 51;
    display: flex;
    flex-direction: column;
    box-shadow: var(--shadow);
    animation: slide 0.2s ease-out;
  }
  @keyframes slide {
    from {
      transform: translateX(30px);
      opacity: 0;
    }
  }
  .sheet-head {
    display: flex;
    align-items: center;
    padding: 16px 18px 8px;
  }
  .sheet-head h2 {
    margin: 0;
    flex: 1;
    font-size: 18px;
  }
  .tabs {
    display: flex;
    gap: 4px;
    padding: 0 14px;
    border-bottom: 1px solid var(--line);
  }
  .tabs button {
    padding: 9px 10px;
    font-weight: 600;
    color: var(--muted);
    border-bottom: 2px solid transparent;
  }
  .tabs button.on {
    color: var(--text);
    border-color: var(--accent);
  }
  .sheet-body {
    flex: 1;
    overflow-y: auto;
    padding: 14px 18px 30px;
  }
  .problem {
    color: var(--danger);
    margin: 10px 18px 0;
  }
  .intro {
    margin: 0 0 12px;
    font-size: 13px;
  }
  .list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: grid;
    gap: 8px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-left: 4px solid var(--c, var(--line));
    border-radius: 12px;
    flex-wrap: wrap;
  }
  .row-text {
    flex: 1;
    min-width: 0;
    display: grid;
  }
  .row-text .faint {
    font-size: 12px;
  }
  .dot-icon {
    font-size: 18px;
    width: 28px;
    text-align: center;
  }
  .pad {
    padding: 12px;
  }
  .edit {
    flex: 1 1 100%;
    display: grid;
    gap: 10px;
  }
  .edit label {
    display: grid;
    gap: 4px;
    font-weight: 600;
    font-size: 12.5px;
  }
  .acct {
    border: 1px solid var(--line);
    border-radius: 12px;
    padding: 14px;
  }
  .acct h3 {
    margin: 0;
  }
  .grid2 {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .label {
    font-weight: 600;
    font-size: 12.5px;
  }
  .swatches,
  .icons {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
  }
  .swatch {
    width: 26px;
    height: 26px;
    border-radius: 50%;
    border: 2px solid transparent;
  }
  .swatch.on {
    border-color: var(--text);
    box-shadow: 0 0 0 2px var(--panel) inset;
  }
  .ic {
    width: 32px;
    height: 32px;
    border-radius: 8px;
    font-size: 17px;
    border: 1px solid var(--line);
  }
  .ic.on {
    border-color: var(--accent);
    background: var(--active);
  }
  .ic-input {
    width: 80px;
  }
  .with-play {
    display: flex;
    gap: 4px;
  }
  .with-play select {
    flex: 1;
  }
  .toggle-row {
    display: flex !important;
    grid-template-columns: none;
    align-items: center;
    gap: 8px;
    font-weight: 400 !important;
    font-size: 13.5px !important;
    margin-bottom: 10px;
  }
  .edit .toggle-row {
    margin: 0;
  }
  .checks {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 14px;
  }
  .check {
    display: flex !important;
    align-items: center;
    gap: 6px !important;
    font-weight: 400 !important;
  }
  .btns {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .btns .btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .grow {
    flex: 1;
  }
  .confirm {
    background: color-mix(in srgb, var(--danger) 8%, transparent);
    border-radius: 10px;
    padding: 10px 12px;
    display: grid;
    gap: 8px;
  }
  .confirm p {
    margin: 0;
  }
  .danger-fill {
    background: var(--danger) !important;
    border-color: var(--danger) !important;
    color: #fff !important;
  }
  .add {
    display: flex;
    gap: 6px;
    margin-top: 10px;
    align-items: center;
  }
  .add .input:nth-child(2) {
    flex: 1;
  }
  .add-btn {
    margin-top: 10px;
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .sub {
    margin: 20px 0 8px;
    font-size: 14px;
  }
  .styles {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .style-chip {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    padding: 5px 11px;
    border-radius: 9px;
    border: 1px solid var(--line);
    border-left: 4px solid var(--c);
    font-size: 13px;
  }
  .style-chip.banner {
    background: color-mix(in srgb, var(--c) 14%, transparent);
  }
  .x {
    color: var(--faint);
    font-size: 15px;
    padding: 0 2px;
  }
</style>
