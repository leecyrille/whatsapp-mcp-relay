<script lang="ts">
  import Icon from "../../lib/Icon.svelte";
  import { cardsFor, dash, loadDash, markSeen, openCount, setLayout, toggleHidden, type Board } from "../../lib/dash.svelte";
  import DashCard from "./DashCard.svelte";
  import DashSettings from "./DashSettings.svelte";

  let settings = $state<null | { tab: "boards" | "access" | "sounds" | "inboxes" | "connect"; board?: string }>(null);
  let lightbox = $state<{ src: string; caption: string } | null>(null);

  const boards = $derived(dash.boards.filter((b) => !dash.hidden.includes(b.id)));
  const counts = $derived({
    open: cardsFor(null, "open", "").length,
    snoozed: cardsFor(null, "snoozed", "").length,
    done: cardsFor(null, "done", "").length,
  });
  // Phones and narrow windows always get one list: columns don't fit.
  let narrow = $state(typeof matchMedia === "function" && matchMedia("(max-width: 720px)").matches);
  $effect(() => {
    if (typeof matchMedia !== "function") return;
    const mq = matchMedia("(max-width: 720px)");
    const on = () => (narrow = mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  });
  const layout = $derived(narrow ? "feed" : dash.layout);
  const feed = $derived(layout === "feed" ? cardsFor(null) : []);
  const empty = $derived(dash.loaded && dash.boards.length === 0);

  function columnCards(b: Board) {
    return cardsFor(b.id);
  }

  function seenAll(b: Board) {
    markSeen(cardsFor(b.id, "open", "").map((c) => c.id));
  }

  const FILTERS = [
    { id: "open", label: "Open" },
    { id: "snoozed", label: "Snoozed" },
    { id: "done", label: "Done" },
  ] as const;
</script>

<section class="dash">
  <div class="top">
    <h1>Dashboards</h1>
    <div class="seg" role="tablist" aria-label="Show">
      {#each FILTERS as f}
        <button role="tab" aria-selected={dash.filter === f.id} class:on={dash.filter === f.id} onclick={() => (dash.filter = f.id)}>
          {f.label}<span class="n">{counts[f.id]}</span>
        </button>
      {/each}
    </div>
    <label class="search">
      <Icon name="search" size={15} />
      <input placeholder="Search cards" bind:value={dash.query} spellcheck="false" />
    </label>
    <div class="grow"></div>
    <div class="seg small" aria-label="Layout" class:gone={narrow}>
      <button class:on={dash.layout === "columns"} onclick={() => setLayout("columns")} title="A column per dashboard">Columns</button>
      <button class:on={dash.layout === "feed"} onclick={() => setLayout("feed")} title="Everything in one list, colour-coded">One list</button>
    </div>
    <button class="btn small" title="A prompt that connects another Claude or ChatGPT account" onclick={() => (settings = { tab: "connect" })}>Connect an agent</button>
    <button class="icon-btn" title="Dashboards, sounds and who can see what" onclick={() => (settings = { tab: "boards" })}>
      <Icon name="settings" size={19} />
    </button>
  </div>

  {#if dash.hidden.length}
    <div class="hidden-bar">
      Hidden:
      {#each dash.boards.filter((b) => dash.hidden.includes(b.id)) as b}
        <button class="chip" style:--c={b.color} onclick={() => toggleHidden(b.id)} title="Show again">{b.icon ?? ""} {b.name} <Icon name="plus" size={12} /></button>
      {/each}
    </div>
  {/if}

  {#if dash.error && !dash.loaded}
    <div class="center">
      <div class="empty-card">
        <div class="big-icon">⚠️</div>
        <h2>Can't reach the dashboards</h2>
        <p class="muted">{dash.error}</p>
        <button class="btn primary" onclick={() => loadDash()}>Try again</button>
      </div>
    </div>
  {:else if !dash.loaded}
    <div class="center faint">Loading dashboards…</div>
  {:else if empty}
    <div class="center">
      <div class="empty-card">
        <div class="big-icon">📋</div>
        <h2>No dashboards yet</h2>
        <p class="muted">Your agents make them as they need them, or add one yourself.</p>
        <button class="btn primary" onclick={() => (settings = { tab: "boards" })}>Add a dashboard</button>
      </div>
    </div>
  {:else if layout === "columns"}
    <div class="columns">
      {#each boards as b (b.id)}
        {@const list = columnCards(b)}
        <div class="col" class:slim={list.length === 0 && !dash.query} style:--c={b.color} title={list.length === 0 ? `${b.name}: nothing ${dash.filter}` : undefined}>
          <div class="col-head">
            <span class="col-icon">{b.icon || "•"}</span>
            <div class="col-title">
              <span class="col-name">{b.name}</span>
              {#if b.muted}<span class="faint" title="No sound or phone alert">muted</span>{/if}
            </div>
            <span class="count" title="Open">{openCount(b.id)}</span>
            <button class="col-btn" title="Mark all as seen" onclick={() => seenAll(b)}><Icon name="checks" size={15} /></button>
            <button class="col-btn" title="Edit this dashboard" onclick={() => (settings = { tab: "boards", board: b.id })}><Icon name="settings" size={15} /></button>
            <button class="col-btn" title="Hide this column" onclick={() => toggleHidden(b.id)}><Icon name="close" size={15} /></button>
          </div>
          <div class="col-body">
            {#each list as card (card.id)}
              <DashCard {card} onimage={(src, caption) => (lightbox = { src, caption })} />
            {:else}
              <div class="col-empty">
                {#if dash.query}Nothing matches.{:else if dash.filter === "open"}<span class="calm">All clear</span>{:else}Nothing here.{/if}
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {:else}
    <div class="feed">
      {#each feed as card (card.id)}
        <DashCard {card} showBoard onimage={(src, caption) => (lightbox = { src, caption })} />
      {:else}
        <div class="col-empty">{dash.query ? "Nothing matches." : "All clear."}</div>
      {/each}
    </div>
  {/if}
</section>

{#if settings}
  <DashSettings tab={settings.tab} board={settings.board} onclose={() => (settings = null)} />
{/if}

{#if lightbox}
  <div class="lightbox" role="dialog" aria-label="Picture" tabindex="-1" onclick={() => (lightbox = null)} onkeydown={(e) => e.key === "Escape" && (lightbox = null)}>
    <img src={lightbox.src} alt={lightbox.caption} />
    {#if lightbox.caption}<div class="caption">{lightbox.caption}</div>{/if}
  </div>
{/if}

<style>
  .dash {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    background:
      radial-gradient(1200px 400px at 10% -10%, color-mix(in srgb, var(--accent) 7%, transparent), transparent),
      var(--bg);
  }
  .top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    padding: 14px 20px 10px;
  }
  h1 {
    font-size: 20px;
    margin: 0 6px 0 0;
    letter-spacing: -0.01em;
  }
  .grow {
    flex: 1;
  }
  .seg {
    display: inline-flex;
    background: var(--panel-2);
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 3px;
    gap: 2px;
  }
  .seg button {
    padding: 4px 11px;
    border-radius: 7px;
    font-weight: 600;
    font-size: 13px;
    color: var(--muted);
    display: inline-flex;
    gap: 6px;
    align-items: center;
  }
  .seg button.on {
    background: var(--panel);
    color: var(--text);
    box-shadow: 0 1px 3px rgb(0 0 0 / 0.12);
  }
  .seg.small button {
    font-size: 12px;
    padding: 3px 9px;
  }
  .n {
    font-size: 11px;
    background: var(--line);
    border-radius: 99px;
    padding: 0 6px;
    min-width: 18px;
    text-align: center;
  }
  .seg button.on .n {
    background: var(--accent);
    color: var(--accent-text);
  }
  .search {
    display: flex;
    align-items: center;
    gap: 6px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 0 10px;
    color: var(--faint);
    width: 240px;
  }
  .search input {
    border: 0;
    background: transparent;
    outline: none;
    padding: 6px 0;
    flex: 1;
    color: var(--text);
  }
  .hidden-bar {
    display: flex;
    gap: 6px;
    align-items: center;
    padding: 0 20px 8px;
    font-size: 12px;
    color: var(--faint);
  }
  .chip {
    display: inline-flex;
    gap: 4px;
    align-items: center;
    padding: 2px 9px;
    border-radius: 99px;
    background: color-mix(in srgb, var(--c) 14%, transparent);
    color: var(--text);
    font-size: 12px;
  }
  .columns {
    flex: 1;
    min-height: 0;
    display: flex;
    gap: 14px;
    padding: 4px 20px 18px;
    overflow-x: auto;
    align-items: stretch;
  }
  .col {
    flex: 0 0 344px;
    display: flex;
    flex-direction: column;
    min-height: 0;
    background: color-mix(in srgb, var(--c) 5%, var(--panel-2));
    border: 1px solid color-mix(in srgb, var(--c) 18%, var(--line));
    border-radius: 16px;
    overflow: hidden;
  }
  .col.slim {
    flex-basis: 58px;
  }
  .col.slim .col-head {
    flex-direction: column;
    padding: 11px 6px;
    gap: 10px;
  }
  .col.slim .col-name {
    writing-mode: vertical-rl;
    white-space: nowrap;
  }
  .col.slim .col-btn:not(:last-child),
  .col.slim .col-body,
  .col.slim .faint {
    display: none;
  }
  .gone {
    display: none !important;
  }
  .col-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 11px 10px 10px 14px;
    border-top: 4px solid var(--c);
    background: color-mix(in srgb, var(--c) 9%, var(--panel));
  }
  .col-icon {
    font-size: 18px;
    width: 30px;
    height: 30px;
    display: grid;
    place-items: center;
    border-radius: 9px;
    background: color-mix(in srgb, var(--c) 18%, transparent);
  }
  .col-title {
    flex: 1;
    min-width: 0;
    display: grid;
    line-height: 1.15;
  }
  .col-title .faint {
    font-size: 11px;
  }
  .col-name {
    font-weight: 700;
    font-size: 14.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    min-width: 24px;
    height: 22px;
    padding: 0 7px;
    border-radius: 99px;
    background: var(--c);
    color: #fff;
    font-weight: 700;
    font-size: 12px;
    display: grid;
    place-items: center;
  }
  .col-btn {
    width: 26px;
    height: 26px;
    border-radius: 7px;
    display: grid;
    place-items: center;
    color: var(--faint);
    opacity: 0;
    transition: opacity 0.15s;
  }
  .col:hover .col-btn {
    opacity: 1;
  }
  .col-btn:hover {
    background: var(--hover);
    color: var(--text);
  }
  .col-body {
    flex: 1;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .col-empty {
    text-align: center;
    color: var(--faint);
    padding: 26px 8px;
    font-size: 13px;
  }
  .calm {
    display: inline-block;
    padding: 6px 14px;
    border-radius: 99px;
    background: color-mix(in srgb, var(--c, var(--accent)) 12%, transparent);
    color: color-mix(in srgb, var(--c, var(--accent)) 75%, var(--text));
    font-weight: 600;
  }
  .feed {
    flex: 1;
    overflow-y: auto;
    padding: 4px 20px 24px;
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-width: 760px;
    width: 100%;
    margin: 0 auto;
  }
  .center {
    flex: 1;
    display: grid;
    place-items: center;
  }
  .empty-card {
    text-align: center;
    max-width: 360px;
  }
  .empty-card h2 {
    margin: 8px 0 4px;
  }
  .empty-card p {
    margin: 0 0 16px;
  }
  .big-icon {
    font-size: 40px;
  }
  .lightbox {
    position: fixed;
    inset: 0;
    background: rgb(0 0 0 / 0.82);
    display: grid;
    place-items: center;
    z-index: 80;
    padding: 30px;
    cursor: zoom-out;
  }
  .lightbox img {
    max-width: 100%;
    max-height: calc(100vh - 100px);
    border-radius: 10px;
    box-shadow: 0 20px 60px rgb(0 0 0 / 0.5);
  }
  .caption {
    color: #fff;
    margin-top: 12px;
  }
</style>
