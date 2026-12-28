<script lang="ts">
  import { onMount } from "svelte";
  import { dash, ships, shipsLooking, startDash } from "../lib/dash.svelte";
  import Icon from "../lib/Icon.svelte";
  import Dashboards from "../views/dash/Dashboards.svelte";
  import Shipments from "../views/dash/Shipments.svelte";
  import { webTransport } from "./transport";
  import { androidTransport, isAndroid } from "./android";

  onMount(() => startDash(isAndroid() ? androidTransport() : webTransport()));

  let view = $state<"dashboards" | "shipments">("dashboards");
  const look = $derived(shipsLooking());
  // A tapped notification opens its card, which is on the dashboards.
  $effect(() => {
    if (dash.focus) view = "dashboards";
  });
</script>

<main class="web">
  <div class="page">
    {#if view === "shipments"}<Shipments />{:else}<Dashboards />{/if}
  </div>
  {#if ships.doc?.enabled}
    <nav aria-label="Sections">
      <button class:on={view === "dashboards"} aria-current={view === "dashboards" ? "page" : undefined} onclick={() => (view = "dashboards")}><Icon name="board" size={20} />Dashboards</button>
      <button class:on={view === "shipments"} aria-current={view === "shipments" ? "page" : undefined} onclick={() => (view = "shipments")}>
        <Icon name="truck" size={20} />Shipments{#if look}<span class="n">{look}</span>{/if}
      </button>
    </nav>
  {/if}
</main>

<style>
  .web {
    height: 100%;
    display: flex;
    flex-direction: column;
  }
  .page {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  nav {
    display: flex;
    flex: none;
    background: var(--rail);
    border-top: 1px solid var(--line);
    padding-bottom: env(safe-area-inset-bottom, 0);
  }
  nav button {
    flex: 1;
    min-height: 52px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    font-weight: 600;
    color: var(--muted);
  }
  nav button.on {
    color: var(--accent);
    background: var(--active);
  }
  .n {
    background: #f76b15;
    color: #fff;
    border-radius: 99px;
    min-width: 20px;
    padding: 0 6px;
    font-size: 12px;
  }
</style>
