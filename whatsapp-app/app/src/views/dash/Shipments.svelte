<script lang="ts">
  import Icon from "../../lib/Icon.svelte";
  import { ago, loadShips, openLink, refreshShips, saveShipLimits, ships, sortShip, type ShipLimits, type Shipment } from "../../lib/dash.svelte";

  let query = $state("");
  let busy = $state("");
  let problem = $state("");
  let showDone = $state(false);
  let limits = $state<ShipLimits | null>(null);

  const LIMITS: [keyof ShipLimits, string][] = [
    ["canada", "Canada"],
    ["us", "United States"],
    ["air", "International air"],
    ["surface", "Surface mail"],
    ["courier", "UPS and other couriers"],
    ["unshipped", "Paid but not shipped"],
    ["no_scan", "No first scan"],
    ["quiet", "No new scan"],
  ];

  const doc = $derived(ships.doc);
  const found = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return (doc?.shipments ?? []).filter((s) => !q || [s.order, s.name, s.place, s.number, s.service].join("\n").toLowerCase().includes(q));
  });
  const groups = $derived([
    { id: "look", title: "Needs a look", list: found.filter((s) => s.state === "look"), none: "Nothing late, stuck or missing." },
    { id: "unshipped", title: "Waiting to ship", list: found.filter((s) => s.state === "unshipped"), none: "" },
    { id: "moving", title: "On the way", list: found.filter((s) => s.state === "moving"), none: "Nothing in transit." },
  ]);
  const done = $derived(found.filter((s) => s.state === "delivered" || s.state === "sorted"));
  // Data this old may hide a late parcel.
  const old = $derived(!!doc?.synced_at && Date.now() - Date.parse(doc.synced_at) > 3 * 3600_000);

  const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" }) : "");

  async function run(what: string, fn: () => Promise<void>) {
    if (busy) return;
    busy = what;
    problem = "";
    try {
      await fn();
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e);
    }
    busy = "";
  }

  async function saveLimits(e: SubmitEvent) {
    e.preventDefault();
    const next = $state.snapshot(limits);
    if (!next) return;
    await run("limits", () => saveShipLimits(next));
    if (!problem) limits = null;
  }
</script>

{#snippet row(s: Shipment)}
  <li class:look={s.state === "look"}>
    <div class="who">
      <div><b>{s.order}</b> {s.name ?? ""}</div>
      <div class="muted">{s.place ?? ""}</div>
      <div class="muted">{s.service ?? ""}</div>
    </div>
    <div class="how">
      <div class="why">
        {s.state === "delivered" ? `Delivered ${day(s.delivered)}` : s.state === "sorted" ? `Sorted ${day(s.sorted_at)}. ${s.why}` : s.why}{s.state === "moving" && s.estimate ? `, due ${day(s.estimate)}` : ""}
      </div>
      {#if s.state !== "delivered" && s.state !== "sorted"}
        <div class="bar" role="img" aria-label={`Day ${s.day} of ${s.limit}`}><i style:width="{Math.min(100, Math.max(2, (s.day / s.limit) * 100))}%"></i></div>
        <div class="muted">Day {s.day} of {s.limit}{s.last_scan ? `. ${s.last_scan}, ${day(s.last_scan_at)}` : ""}</div>
      {/if}
      <div class="links">
        {#if s.number}
          {#if s.link}<button class="link" onclick={() => openLink(s.link!)}>{s.carrier} {s.number}</button>{:else}<span class="selectable">{s.carrier} {s.number}</span>{/if}
        {/if}
        {#if s.order_link}<button class="link" onclick={() => openLink(s.order_link!)}>Open order</button>{/if}
      </div>
    </div>
    {#if s.state !== "delivered"}
      <button class="btn" disabled={!!busy} onclick={() => run(s.id, () => sortShip(s.id, s.state !== "sorted"))}>{s.state === "sorted" ? "Undo" : "Mark sorted"}</button>
    {/if}
  </li>
{/snippet}

<section class="ships">
  <div class="top">
    <h1>Shipments</h1>
    <label class="search">
      <Icon name="search" size={15} />
      <input placeholder="Order, name or tracking number" aria-label="Find a shipment" bind:value={query} spellcheck="false" />
    </label>
    <div class="grow"></div>
    <span class="muted read" class:warn={old}>{doc?.synced_at ? `Shopify read ${ago(doc.synced_at)}` : ""}</span>
    <button class="btn" disabled={!!busy} onclick={() => run("refresh", refreshShips)}>{busy === "refresh" ? "Checking…" : "Refresh"}</button>
    <button class="icon-btn" title="When a parcel counts as late" aria-label="When a parcel counts as late" onclick={() => (limits = doc ? { ...doc.limits } : null)}><Icon name="settings" size={19} /></button>
  </div>

  {#if problem || doc?.error}
    <p class="note" role="alert">{problem || `Shopify couldn't be read: ${doc?.error}.${doc?.synced_at ? ` This list is from ${ago(doc.synced_at)}.` : ""}`}</p>
  {/if}

  <div class="body">
    {#if !doc}
      <p class="muted">{ships.error || "Loading shipments…"}</p>
      {#if ships.error}<button class="btn" onclick={() => loadShips()}>Try again</button>{/if}
    {:else if !doc.synced_at}
      <p class="muted">Nothing has been read from Shopify yet.</p>
    {:else}
      {#each groups as g (g.id)}
        {#if g.list.length || (g.none && !query)}
          <h2>{g.title} <span class="faint">{g.list.length}</span></h2>
          {#if g.list.length}<ul>{#each g.list as s (s.id)}{@render row(s)}{/each}</ul>{:else}<p class="muted">{g.none}</p>{/if}
        {/if}
      {/each}
      {#if query && !found.length}<p class="muted">Nothing matches.</p>{/if}
      {#if done.length}
        <button class="more" aria-expanded={showDone || !!query} onclick={() => (showDone = !showDone)}>Delivered and sorted, last 180 days <span class="faint">{done.length}</span></button>
        {#if showDone || query}<ul>{#each done as s (s.id)}{@render row(s)}{/each}</ul>{/if}
      {/if}
    {/if}
  </div>
</section>

{#if limits}
  <div class="modal-back">
    <form class="modal" onsubmit={saveLimits} aria-label="When a parcel counts as late">
      <h2>When a parcel counts as late</h2>
      <div class="body limits">
        {#each LIMITS as [key, label]}
          <label><span>{label}</span><input class="input" type="number" min="1" max="180" required bind:value={limits[key]} /> days</label>
        {/each}
        {#if problem}<p class="note" role="alert">{problem}</p>{/if}
      </div>
      <div class="actions">
        <button type="button" class="btn" onclick={() => (limits = null)}>Cancel</button>
        <button type="submit" class="btn primary" disabled={!!busy}>Save</button>
      </div>
    </form>
  </div>
{/if}

<style>
  .ships {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg);
  }
  .top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px 12px;
    padding: 14px 20px 10px;
  }
  h1 {
    font-size: 20px;
    margin: 0 6px 0 0;
  }
  .grow {
    flex: 1;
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
    width: 270px;
    max-width: 100%;
  }
  .search input {
    border: 0;
    background: transparent;
    outline: none;
    padding: 6px 0;
    flex: 1;
    min-width: 0;
    color: var(--text);
  }
  .search:focus-within {
    border-color: var(--accent);
  }
  .warn {
    color: var(--danger);
    font-weight: 600;
  }
  .note {
    margin: 0 20px 8px;
    padding: 8px 12px;
    border-radius: 8px;
    background: var(--warn-bg);
    color: var(--warn-text);
  }
  .ships > .body {
    flex: 1;
    overflow-y: auto;
    padding: 0 20px 24px;
  }
  .ships h2 {
    font-size: 15px;
    margin: 18px 0 8px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 12px;
  }
  li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto;
    gap: 6px 24px;
    align-items: center;
    padding: 12px 16px;
  }
  li + li {
    border-top: 1px solid var(--line);
  }
  .why {
    font-weight: 600;
  }
  .look .why {
    color: color-mix(in srgb, #f76b15 70%, var(--text));
  }
  .bar {
    height: 6px;
    border-radius: 3px;
    background: var(--line);
    margin: 6px 0 4px;
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .look .bar i {
    background: #f76b15;
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 16px;
  }
  .link {
    padding: 4px 0;
    color: var(--accent);
    text-decoration: underline;
    text-underline-offset: 2px;
    text-align: left;
    overflow-wrap: anywhere;
  }
  .more {
    margin: 22px 0 8px;
    padding: 6px 0;
    font-weight: 600;
    font-size: 15px;
  }
  .limits label {
    display: grid;
    grid-template-columns: 1fr 90px auto;
    gap: 10px;
    align-items: center;
    padding: 4px 0;
  }
  @media (max-width: 720px) {
    li {
      grid-template-columns: minmax(0, 1fr);
    }
    li > .btn {
      justify-self: start;
      min-height: 40px;
    }
    .search {
      order: 9;
      width: 100%;
    }
    .grow {
      display: none;
    }
    .read {
      flex: 1;
      min-width: 0;
      text-align: right;
    }
  }
</style>
