<script lang="ts">
  import Icon from "../../lib/Icon.svelte";
  import { markdown } from "../../lib/markdown";
  import {
    ago,
    boardOf,
    dash,
    deleteCard,
    fullCard,
    isOpen,
    linkClicks,
    markSeen,
    mediaUrl,
    openLink,
    pendingReplies,
    respond,
    setStatus,
    styleOf,
    type Button,
    type DashCard,
  } from "../../lib/dash.svelte";

  let { card, showBoard = false, onimage }: { card: DashCard; showBoard?: boolean; onimage?: (src: string, caption: string) => void } = $props();

  let expanded = $state(false);
  let full = $state<DashCard | null>(null);
  let loadingFull = $state(false);
  let replying = $state(false);
  let reply = $state("");
  let busy = $state("");
  let problem = $state("");
  let confirmFor = $state<Button | null>(null);
  let snoozeOpen = $state(false);
  let moreOpen = $state(false);
  let emailHtml = $state(false);
  let el: HTMLElement | undefined = $state();

  const board = $derived(boardOf(card));
  const style = $derived(styleOf(card));
  const accent = $derived(style?.accent || board?.color || "#3b7ddd");
  const icon = $derived(card.icon || style?.icon || "");
  const open = $derived(isOpen(card));
  const unseen = $derived(open && !card.seen_at);
  const waiting = $derived(pendingReplies(card));
  const fresh = $derived(!!dash.fresh[card.id]);
  const effect = $derived(unseen ? style?.effect || (card.priority === "urgent" ? "pulse" : "") : "");
  const detail = $derived(full ?? card);
  const hasMore = $derived(!!(card.summary || card.sections?.length || card.email || card.thread?.length || card.from));
  const lastAnswer = $derived([...(card.thread ?? [])].reverse().find((e) => e.from === "user"));

  $effect(() => {
    if (dash.focus === card.id && el) {
      el.scrollIntoView({ behavior: "smooth", block: "center" });
      void toggle(true);
      dash.focus = null;
    }
  });

  async function toggle(force?: boolean) {
    expanded = force ?? !expanded;
    if (expanded) {
      markSeen([card.id]);
      if (!full || full.updated_at !== card.updated_at) {
        loadingFull = true;
        try {
          full = await fullCard(card.id);
        } catch (e) {
          problem = e instanceof Error ? e.message : String(e);
        }
        loadingFull = false;
      }
    }
  }

  async function act(label: string, fn: () => Promise<unknown>) {
    busy = label;
    problem = "";
    try {
      await fn();
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e);
    }
    busy = "";
  }

  const options = $derived((card.buttons ?? []).filter((b) => b.detail));
  const quick = $derived((card.buttons ?? []).filter((b) => !b.detail));
  let unfolded = $state<string[]>([]);
  function unfold(id: string) {
    unfolded = unfolded.includes(id) ? unfolded.filter((x) => x !== id) : [...unfolded, id];
  }

  function press(b: Button) {
    if (b.confirm && confirmFor?.id !== b.id) {
      confirmFor = b;
      return;
    }
    confirmFor = null;
    markSeen([card.id]);
    void act(b.id, () => respond(card.id, b.id));
  }

  async function sendReply(e: SubmitEvent) {
    e.preventDefault();
    const text = reply.trim();
    if (!text) return;
    await act("reply", () => respond(card.id, "", text));
    if (!problem) {
      reply = "";
      replying = false;
    }
  }

  function snooze(hours: number | "tomorrow") {
    snoozeOpen = false;
    let until: Date;
    if (hours === "tomorrow") {
      until = new Date();
      until.setDate(until.getDate() + 1);
      until.setHours(8, 0, 0, 0);
    } else until = new Date(Date.now() + hours * 3600_000);
    void act("snooze", () => setStatus(card.id, "snoozed", until));
  }

  function when(iso?: string) {
    return iso ? new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" }) : "";
  }

  // The original email's own HTML, shown with scripts, forms and remote loads all off.
  const emailDoc = $derived(
    detail.email?.html
      ? `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><base target="_blank"><style>body{font:14px system-ui,sans-serif;margin:12px;color:#15191e;background:#fff;word-wrap:break-word}img{max-width:100%;height:auto}</style>${detail.email.html}`
      : "",
  );
</script>

<article
  bind:this={el}
  class="card fx-{effect}"
  class:unseen
  class:fresh
  class:closed={!open}
  class:urgent={card.priority === "urgent"}
  class:high={card.priority === "high"}
  class:banner={style?.banner}
  style:--accent-card={accent}
  style:--tint={style?.background || "transparent"}
  aria-label={card.title}
>
  {#if style?.banner}
    <div class="band">
      {#if icon}<span class="band-icon">{icon}</span>{/if}
      <span>{style.name}</span>
      {#if (card.priority === "urgent" || card.priority === "high") && card.priority !== style.id}<span class="prio-tag">{card.priority}</span>{/if}
    </div>
  {/if}
  <div class="body">
    <header>
      {#if icon && !style?.banner}<span class="emoji" aria-hidden="true">{icon}</span>{/if}
      <div class="head-text">
        <button class="title" onclick={() => toggle()} aria-expanded={expanded}>
          {#if unseen}<span class="new-dot" title="New"></span>{/if}
          {card.title}
        </button>
        {#if card.subtitle}<div class="subtitle">{card.subtitle}</div>{/if}
      </div>
      {#if (card.priority === "urgent" || card.priority === "high") && !style?.banner}
        <span class="prio prio-{card.priority}">{card.priority}</span>
      {/if}
    </header>

    <div class="meta">
      {#if showBoard && board}
        <span class="board-chip" style:--c={board.color}>{board.icon ?? ""} {board.name}</span>
      {/if}
      <span class="agent" title={card.agent}>{card.from ? `${card.from} → ${card.inbox}` : card.agent_name || card.agent}</span>
      <span class="dot-sep">·</span>
      <time title={when(card.created_at)}>{ago(card.created_at)}</time>
      {#if card.status === "snoozed" && card.snooze_until}
        <span class="state"><Icon name="clock" size={12} /> until {when(card.snooze_until)}</span>
      {:else if !open}
        <span class="state done"><Icon name="check" size={12} /> {card.status}</span>
      {/if}
    </div>

    {#if card.fields?.length}
      <dl class="facts">
        {#each card.fields as f}
          <div class="fact">
            <dt>{f.label}</dt>
            <dd class="selectable">
              {#if f.link}<a href={f.link} onclick={(e) => { e.preventDefault(); openLink(f.link!); }}>{f.value}</a>{:else}{f.value}{/if}
            </dd>
          </div>
        {/each}
      </dl>
    {/if}

    {#if card.images?.length}
      <div class="pics" class:single={card.images.length === 1}>
        {#each card.images.slice(0, 4) as im, i}
          <button class="pic" onclick={() => onimage?.(mediaUrl(im.media), im.caption ?? "")} title={im.caption || "Open picture"}>
            <img src={mediaUrl(im.media)} alt={im.caption || ""} loading="lazy" />
            {#if i === 3 && card.images.length > 4}<span class="more-pics">+{card.images.length - 4}</span>{/if}
          </button>
        {/each}
      </div>
    {/if}

    {#if card.tags?.length}
      <div class="tags">{#each card.tags as tag}<span class="tag">{tag}</span>{/each}</div>
    {/if}

    {#if lastAnswer && !expanded}
      <div class="answered" class:handled={!!lastAnswer.handled_at}>
        <Icon name="reply" size={13} />
        <span>You: {lastAnswer.label ? `[${lastAnswer.label}]` : ""} {lastAnswer.text && lastAnswer.text !== lastAnswer.label ? lastAnswer.text : ""}</span>
        <span class="faint">{lastAnswer.handled_at ? "handled" : "waiting for the agent"}</span>
      </div>
    {/if}

    {#if expanded}
      <div class="detail selectable" onclick={linkClicks} role="presentation">
        {#if loadingFull && !full}<p class="faint">Loading…</p>{/if}
        {#if detail.summary}
          <section class="md">{@html markdown(detail.summary)}</section>
        {/if}
        {#each detail.sections ?? [] as s}
          <section>
            <h4>{s.title}</h4>
            <div class="md">{@html markdown(s.body)}</div>
          </section>
        {/each}
        {#if detail.email}
          <section class="email">
            <div class="email-head">
              <div class="email-subject">{detail.email.subject || "(no subject)"}</div>
              {#if detail.email.from}<div><span class="faint">From</span> {detail.email.from}</div>{/if}
              {#if detail.email.to}<div><span class="faint">To</span> {detail.email.to}</div>{/if}
              {#if detail.email.cc}<div><span class="faint">Cc</span> {detail.email.cc}</div>{/if}
              {#if detail.email.date}<div><span class="faint">Date</span> {detail.email.date}</div>{/if}
              <div class="email-tools">
                {#if detail.email.html}
                  <button class="mini" onclick={() => (emailHtml = !emailHtml)}>{emailHtml ? "Plain text" : "Original formatting"}</button>
                {/if}
                {#if detail.email.link}
                  <button class="mini" onclick={() => openLink(detail.email!.link!)}><Icon name="open" size={12} /> Open in mail</button>
                {/if}
              </div>
            </div>
            {#if emailHtml && emailDoc}
              <iframe class="email-frame" title="Original email" sandbox="" srcdoc={emailDoc}></iframe>
            {:else if detail.email.body}
              <pre class="email-body">{detail.email.body}</pre>
            {:else if !full}
              <p class="faint">Loading the email…</p>
            {/if}
          </section>
        {/if}
        {#if detail.thread?.length}
          <section class="thread">
            <h4>Conversation</h4>
            {#each detail.thread as e}
              <div class="msg" class:me={e.from === "user"}>
                <div class="bubble">
                  {#if e.label}<span class="pressed">{e.label}</span>{/if}
                  {#if e.text && e.text !== e.label}<span>{e.text}</span>{/if}
                </div>
                <div class="msg-meta faint">
                  {e.from === "user" ? "You" : e.name || e.by} · {ago(e.at)}
                  {#if e.from === "user"}· {e.handled_at ? "handled" : "not picked up yet"}{/if}
                </div>
              </div>
            {/each}
          </section>
        {/if}
      </div>
    {/if}

    {#if problem}<p class="problem" role="alert">{problem}</p>{/if}

    {#if open && options.length}
      <div class="options" role="group" aria-label="What should happen">
        {#each options as b, i (b.id)}
          {@const long = (b.detail ?? "").length > 180 || (b.detail ?? "").split("\n").length > 3}
          <div class="option opt-{b.style || 'neutral'}" class:confirming={confirmFor?.id === b.id}>
            <button class="opt-main" disabled={!!busy} onclick={() => press(b)} title={b.reply || b.label}>
              <span class="opt-num">{busy === b.id ? "…" : i + 1}</span>
              <span class="opt-text">
                <span class="opt-label">{confirmFor?.id === b.id ? "Press again to confirm: " : ""}{b.label}</span>
                <span class="opt-detail" class:folded={long && !unfolded.includes(b.id)}>{b.detail}</span>
              </span>
              <span class="opt-go" aria-hidden="true">›</span>
            </button>
            {#if long}
              <button class="opt-more" onclick={() => unfold(b.id)}>{unfolded.includes(b.id) ? "Show less" : "Show all"}</button>
            {/if}
          </div>
        {/each}
      </div>
    {/if}

    {#if open && (quick.length || card.allow_custom)}
      <div class="actions">
        {#each quick as b}
          <button
            class="act act-{b.style || 'neutral'}"
            class:confirming={confirmFor?.id === b.id}
            disabled={!!busy}
            onclick={() => press(b)}
          >
            {#if busy === b.id}…{:else if confirmFor?.id === b.id}Sure? {b.label}{:else}{b.label}{/if}
          </button>
        {/each}
        {#if card.allow_custom && !replying}
          <button class="act act-ghost" onclick={() => (replying = true)}><Icon name="reply" size={14} /> Reply</button>
        {/if}
      </div>
      {#if replying}
        <form class="reply" onsubmit={sendReply}>
          <!-- svelte-ignore a11y_autofocus -->
          <textarea
            class="input"
            bind:value={reply}
            rows="2"
            placeholder="Tell the agent what to do…"
            autofocus
            onkeydown={(e) => {
              if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) (e.currentTarget.form as HTMLFormElement).requestSubmit();
              if (e.key === "Escape") replying = false;
            }}
          ></textarea>
          <div class="reply-row">
            <span class="faint">Ctrl+Enter sends</span>
            <button type="button" class="btn" onclick={() => (replying = false)}>Cancel</button>
            <button type="submit" class="btn primary" disabled={!reply.trim() || busy === "reply"}><Icon name="send" size={14} /> Send</button>
          </div>
        </form>
      {/if}
    {/if}

    <footer>
      {#if hasMore}
        <button class="foot" onclick={() => toggle()}>{expanded ? "Less" : card.email ? "Summary & email" : "Details"}</button>
      {/if}
      {#if waiting}<span class="waiting">{waiting} repl{waiting === 1 ? "y" : "ies"} with the agent</span>{/if}
      <span class="grow"></span>
      {#if card.link}
        <button class="ico" title={card.link_label || "Open link"} onclick={() => openLink(card.link!)}><Icon name="open" size={16} /></button>
      {/if}
      {#if open}
        <div class="pop-wrap">
          <button class="ico" title="Snooze" onclick={() => (snoozeOpen = !snoozeOpen)}><Icon name="clock" size={16} /></button>
          {#if snoozeOpen}
            <div class="pop" role="menu">
              <button onclick={() => snooze(1)}>1 hour</button>
              <button onclick={() => snooze(3)}>3 hours</button>
              <button onclick={() => snooze("tomorrow")}>Tomorrow 8 AM</button>
              <button onclick={() => snooze(24 * 7)}>Next week</button>
            </div>
          {/if}
        </div>
        <button class="ico done-btn" title="Done" disabled={!!busy} onclick={() => act("done", () => setStatus(card.id, "done"))}><Icon name="check" size={17} /></button>
      {:else}
        <button class="ico" title="Reopen" onclick={() => act("open", () => setStatus(card.id, "open"))}><Icon name="history" size={16} /></button>
      {/if}
      <div class="pop-wrap">
        <button class="ico" title="More" onclick={() => (moreOpen = !moreOpen)}>⋯</button>
        {#if moreOpen}
          <div class="pop" role="menu">
            {#if open}<button onclick={() => { moreOpen = false; void act("dismiss", () => setStatus(card.id, "dismissed")); }}>Dismiss</button>{/if}
            {#if card.key}<div class="pop-note faint">Key: {card.key}</div>{/if}
            <button class="danger" onclick={() => { moreOpen = false; void act("delete", () => deleteCard(card.id)); }}>Delete</button>
          </div>
        {/if}
      </div>
    </footer>
  </div>
</article>

<style>
  .card {
    position: relative;
    background: linear-gradient(var(--tint), var(--tint)), var(--panel);
    border: 1px solid var(--line);
    border-radius: 14px;
    box-shadow: 0 1px 2px rgb(0 0 0 / 0.06);
    overflow: visible;
    transition:
      box-shadow 0.18s,
      transform 0.18s,
      opacity 0.2s;
  }
  .card::before {
    content: "";
    position: absolute;
    left: 0;
    top: 10px;
    bottom: 10px;
    width: 4px;
    border-radius: 0 4px 4px 0;
    background: var(--accent-card);
  }
  .card.banner::before {
    display: none;
  }
  .card:hover {
    box-shadow: 0 6px 22px rgb(0 0 0 / 0.1);
  }
  .card.closed {
    opacity: 0.72;
  }
  .card.unseen {
    border-color: color-mix(in srgb, var(--accent-card) 45%, var(--line));
  }
  .card.fresh {
    animation: arrive 0.6s cubic-bezier(0.2, 0.9, 0.3, 1.25);
  }
  .card.urgent.unseen {
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent-card) 35%, transparent);
  }
  .fx-pulse {
    animation: pulse 2.2s ease-in-out infinite;
  }
  .fx-glow {
    box-shadow: 0 0 18px color-mix(in srgb, var(--accent-card) 38%, transparent);
  }
  .fx-shake.fresh {
    animation: shake 0.5s 2;
  }
  @keyframes arrive {
    from {
      transform: translateY(-10px) scale(0.97);
      opacity: 0;
    }
  }
  @keyframes pulse {
    0%,
    100% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--accent-card) 0%, transparent);
    }
    50% {
      box-shadow: 0 0 0 5px color-mix(in srgb, var(--accent-card) 28%, transparent);
    }
  }
  @keyframes shake {
    25% {
      transform: translateX(-3px);
    }
    75% {
      transform: translateX(3px);
    }
  }
  .band {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 7px 14px;
    background: var(--accent-card);
    color: #fff;
    font-weight: 700;
    font-size: 12px;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    border-radius: 13px 13px 0 0;
  }
  .band-icon {
    font-size: 15px;
  }
  .prio-tag {
    margin-left: auto;
    background: rgb(255 255 255 / 0.22);
    padding: 1px 7px;
    border-radius: 99px;
  }
  .body {
    padding: 12px 14px 8px 16px;
  }
  header {
    display: flex;
    gap: 9px;
    align-items: flex-start;
  }
  .emoji {
    font-size: 20px;
    line-height: 1.2;
  }
  .head-text {
    flex: 1;
    min-width: 0;
  }
  .title {
    font-weight: 650;
    font-size: 15px;
    line-height: 1.3;
    text-align: left;
    color: var(--text);
    padding: 0;
    display: block;
  }
  .title:hover {
    color: var(--accent-card);
  }
  .new-dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--accent-card);
    margin: 0 6px 2px 0;
    vertical-align: middle;
  }
  .subtitle {
    color: var(--muted);
    font-size: 13px;
    margin-top: 2px;
  }
  .prio {
    font-size: 10.5px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    padding: 2px 7px;
    border-radius: 99px;
    flex: none;
  }
  .prio-urgent {
    background: #e5484d;
    color: #fff;
  }
  .prio-high {
    background: color-mix(in srgb, #f76b15 18%, transparent);
    color: #d9590e;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    margin: 6px 0 2px;
    font-size: 12px;
    color: var(--faint);
  }
  .board-chip {
    background: color-mix(in srgb, var(--c) 16%, transparent);
    color: color-mix(in srgb, var(--c) 80%, var(--text));
    padding: 1px 8px;
    border-radius: 99px;
    font-weight: 600;
  }
  .agent {
    color: var(--muted);
    font-weight: 550;
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    margin-left: auto;
    background: var(--panel-2);
    padding: 1px 7px;
    border-radius: 99px;
  }
  .state.done {
    color: var(--accent);
  }
  .facts {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(118px, 1fr));
    gap: 6px;
    margin: 10px 0 2px;
  }
  .fact {
    background: var(--panel-2);
    border-radius: 9px;
    padding: 6px 9px;
    min-width: 0;
  }
  .fact dt {
    font-size: 10.5px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--faint);
    font-weight: 650;
  }
  .fact dd {
    margin: 1px 0 0;
    font-weight: 600;
    font-size: 13.5px;
    overflow-wrap: anywhere;
  }
  .fact a {
    color: var(--accent-card);
  }
  .options {
    display: grid;
    gap: 7px;
    margin-top: 12px;
  }
  .option {
    --o: var(--accent-card);
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--panel);
    overflow: hidden;
    transition:
      border-color 0.15s,
      box-shadow 0.15s;
  }
  .option.opt-primary {
    --o: #3b7ddd;
  }
  .option.opt-success {
    --o: #2f9e6e;
  }
  .option.opt-danger {
    --o: #e5484d;
  }
  .option:hover,
  .option.confirming {
    border-color: color-mix(in srgb, var(--o) 55%, var(--line));
    box-shadow: 0 2px 10px color-mix(in srgb, var(--o) 14%, transparent);
  }
  .option.confirming {
    background: color-mix(in srgb, var(--o) 7%, var(--panel));
  }
  .opt-main {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    width: 100%;
    padding: 10px 12px;
    text-align: left;
    background: none;
    border: 0;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }
  .opt-main:disabled {
    cursor: progress;
    opacity: 0.7;
  }
  .opt-num {
    flex: 0 0 22px;
    height: 22px;
    border-radius: 7px;
    display: grid;
    place-items: center;
    font-size: 12px;
    font-weight: 700;
    color: var(--o);
    background: color-mix(in srgb, var(--o) 13%, transparent);
    margin-top: 1px;
  }
  .opt-text {
    flex: 1;
    min-width: 0;
    display: grid;
    gap: 3px;
  }
  .opt-label {
    font-weight: 650;
    font-size: 13.5px;
    line-height: 1.3;
  }
  .opt-detail {
    font-size: 12.5px;
    line-height: 1.45;
    color: var(--muted, #6b7280);
    white-space: pre-line;
    overflow-wrap: anywhere;
  }
  .opt-detail.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .opt-go {
    flex: 0 0 auto;
    font-size: 20px;
    line-height: 1;
    color: color-mix(in srgb, var(--o) 70%, var(--line));
    align-self: center;
  }
  .opt-more {
    display: block;
    margin: -4px 0 6px 44px;
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    font-size: 12px;
    font-weight: 600;
    color: var(--o);
    cursor: pointer;
  }
  .pics {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 132px));
    gap: 6px;
    margin-top: 10px;
  }
  .pics.single {
    grid-template-columns: minmax(0, 420px);
  }
  .pic {
    position: relative;
    padding: 0;
    border-radius: 9px;
    overflow: hidden;
    aspect-ratio: 1;
    background: var(--panel-2);
  }
  .pics.single .pic {
    aspect-ratio: 16 / 9;
  }
  .pic img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
    transition: transform 0.25s;
  }
  .pic:hover img {
    transform: scale(1.04);
  }
  .more-pics {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 0.5);
    color: #fff;
    font-weight: 700;
    font-size: 16px;
  }
  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    margin-top: 9px;
  }
  .tag {
    font-size: 11.5px;
    padding: 1px 8px;
    border-radius: 99px;
    border: 1px solid var(--line);
    color: var(--muted);
  }
  .answered {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-top: 10px;
    font-size: 12.5px;
    background: color-mix(in srgb, var(--accent-card) 10%, transparent);
    border-radius: 8px;
    padding: 5px 9px;
  }
  .answered .faint {
    margin-left: auto;
    white-space: nowrap;
  }
  .detail {
    margin-top: 12px;
    border-top: 1px solid var(--line);
    padding-top: 10px;
    display: grid;
    gap: 12px;
  }
  .detail h4 {
    margin: 0 0 4px;
    font-size: 11.5px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--faint);
  }
  .md :global(p) {
    margin: 0 0 7px;
  }
  .md :global(ul),
  .md :global(ol) {
    margin: 0 0 7px;
    padding-left: 20px;
  }
  .md :global(a) {
    color: var(--accent-card);
  }
  .md :global(code) {
    background: var(--panel-2);
    padding: 0 4px;
    border-radius: 4px;
    font-size: 12.5px;
  }
  .md :global(pre) {
    background: var(--panel-2);
    padding: 8px;
    border-radius: 8px;
    overflow: auto;
  }
  .md :global(blockquote) {
    margin: 0 0 7px;
    padding-left: 10px;
    border-left: 3px solid var(--line);
    color: var(--muted);
  }
  .md :global(h3),
  .md :global(h4),
  .md :global(h5) {
    margin: 6px 0 4px;
    font-size: 13.5px;
  }
  .email {
    border: 1px solid var(--line);
    border-radius: 10px;
    overflow: hidden;
  }
  .email-head {
    background: var(--panel-2);
    padding: 8px 11px;
    font-size: 12.5px;
    display: grid;
    gap: 1px;
  }
  .email-subject {
    font-weight: 650;
    font-size: 13.5px;
    margin-bottom: 3px;
  }
  .email-tools {
    display: flex;
    gap: 6px;
    margin-top: 5px;
  }
  .mini {
    font-size: 12px;
    padding: 2px 8px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--panel);
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .email-body {
    margin: 0;
    padding: 10px 12px;
    font: 13px/1.5 inherit;
    font-family: inherit;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 420px;
    overflow: auto;
  }
  .email-frame {
    width: 100%;
    height: 420px;
    border: 0;
    background: #fff;
  }
  .thread {
    display: grid;
    gap: 6px;
  }
  .msg {
    max-width: 88%;
  }
  .msg.me {
    justify-self: end;
    text-align: right;
  }
  .bubble {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    flex-wrap: wrap;
    background: var(--panel-2);
    padding: 6px 10px;
    border-radius: 12px;
    text-align: left;
  }
  .msg.me .bubble {
    background: color-mix(in srgb, var(--accent-card) 16%, var(--panel));
  }
  .pressed {
    font-weight: 650;
    font-size: 12px;
    border: 1px solid color-mix(in srgb, var(--accent-card) 40%, transparent);
    border-radius: 6px;
    padding: 0 6px;
  }
  .msg-meta {
    font-size: 11px;
    margin-top: 2px;
  }
  .problem {
    color: var(--danger);
    font-size: 12.5px;
    margin: 8px 0 0;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 12px;
  }
  .act {
    padding: 6px 13px;
    border-radius: 9px;
    font-weight: 600;
    font-size: 13px;
    border: 1px solid var(--line);
    background: var(--panel-2);
    transition:
      filter 0.15s,
      transform 0.1s;
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .act:active {
    transform: scale(0.97);
  }
  .act:hover {
    filter: brightness(0.96);
  }
  .act-primary {
    background: var(--accent-card);
    border-color: var(--accent-card);
    color: #fff;
  }
  .act-success {
    background: #2f9e6e;
    border-color: #2f9e6e;
    color: #fff;
  }
  .act-danger {
    background: transparent;
    border-color: color-mix(in srgb, #e5484d 50%, transparent);
    color: #e5484d;
  }
  .act-ghost {
    background: transparent;
    color: var(--muted);
  }
  .act.confirming {
    outline: 2px solid #e0a100;
  }
  .reply {
    margin-top: 8px;
  }
  .reply textarea {
    width: 100%;
    resize: vertical;
    min-height: 54px;
  }
  .reply-row {
    display: flex;
    gap: 6px;
    align-items: center;
    justify-content: flex-end;
    margin-top: 6px;
  }
  .reply-row .faint {
    margin-right: auto;
    font-size: 11.5px;
  }
  .reply-row .btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  footer {
    display: flex;
    align-items: center;
    gap: 2px;
    margin-top: 8px;
    min-height: 30px;
  }
  .grow {
    flex: 1;
  }
  .foot {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--accent-card);
    padding: 4px 0;
  }
  .waiting {
    font-size: 11.5px;
    color: #d9590e;
    margin-left: 8px;
  }
  .ico {
    width: 30px;
    height: 30px;
    border-radius: 8px;
    display: inline-grid;
    place-items: center;
    color: var(--muted);
    font-size: 16px;
  }
  .ico:hover {
    background: var(--hover);
    color: var(--text);
  }
  .done-btn:hover {
    color: #2f9e6e;
    background: color-mix(in srgb, #2f9e6e 14%, transparent);
  }
  .pop-wrap {
    position: relative;
  }
  .pop {
    position: absolute;
    right: 0;
    bottom: 34px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 10px;
    box-shadow: var(--shadow);
    padding: 4px;
    min-width: 150px;
    z-index: 10;
    display: grid;
  }
  .pop button {
    text-align: left;
    padding: 6px 10px;
    border-radius: 6px;
  }
  .pop button:hover {
    background: var(--hover);
  }
  .pop .danger {
    color: var(--danger);
  }
  .pop-note {
    padding: 4px 10px;
    font-size: 11.5px;
    overflow-wrap: anywhere;
  }
</style>
