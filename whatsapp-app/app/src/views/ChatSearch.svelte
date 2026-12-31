<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { api, errorText, type SearchHit } from "../lib/api";
  import { listTime, snippetParts } from "../lib/format";
  import { on } from "../lib/state.svelte";
  import Icon from "../lib/Icon.svelte";

  // Searches one chat. The search on the left stays as it is and covers every chat.
  let { jid, name, onjump, onclose }: { jid: string; name: string; onjump: (rowid: number) => void; onclose: () => void } = $props();

  // The most the app gives back. Another word narrows it down.
  const MOST = 500;

  let input = $state<HTMLInputElement>();
  let query = $state("");
  let hits = $state<SearchHit[]>([]);
  // What the results on screen are for, so "nothing matches" never shows for words still being looked up.
  let answered = $state("");
  let problem = $state("");
  let current = $state<number | null>(null);
  const at = $derived(hits.findIndex((h) => h.rowid === current));
  const total = $derived(`${hits.length}${hits.length === MOST ? "+" : ""}`);

  onMount(() => input?.focus());
  /** Ctrl+F with the box already open goes back to it, ready for new words. */
  export function focus() {
    input?.focus();
    input?.select();
  }

  let seq = 0;
  async function run() {
    const mine = ++seq;
    const words = query.trim();
    if (!words) {
      hits = [];
      answered = problem = "";
      current = null;
      return;
    }
    try {
      const found = await api.search(words, MOST, jid);
      if (mine !== seq) return;
      hits = found;
      problem = "";
    } catch (e) {
      if (mine !== seq) return;
      hits = [];
      problem = errorText(e);
    }
    answered = words;
  }

  // New, edited and deleted messages show in the results too. Changes can come in bursts, so they wait for a gap.
  let again: ReturnType<typeof setTimeout> | undefined;
  const off = on("chats-changed", (changed: string[]) => {
    if (!query.trim() || (changed.length && !changed.includes(jid))) return;
    clearTimeout(again);
    again = setTimeout(run, 300);
  });
  onDestroy(() => {
    off();
    clearTimeout(again);
    seq++;
  });

  function go(hit: SearchHit | undefined) {
    if (!hit) return;
    current = hit.rowid;
    onjump(hit.rowid);
    void tick().then(() => document.getElementById(`found${hit.rowid}`)?.scrollIntoView({ block: "nearest" }));
  }

  function onKey(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      onclose();
      return;
    }
    if (e.target !== input) return;
    const older = e.key === "ArrowDown" || (e.key === "Enter" && !e.shiftKey);
    const newer = e.key === "ArrowUp" || (e.key === "Enter" && e.shiftKey);
    if (!older && !newer) return;
    e.preventDefault();
    go(hits[older ? Math.min(at + 1, hits.length - 1) : Math.max(at - 1, 0)]);
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="chat-search" role="search" aria-label="Search this chat" onkeydown={onKey}>
  <div class="bar">
    <div class="field">
      <Icon name="search" size={16} />
      <input
        id="chat-search"
        type="search"
        placeholder="Search in {name || 'this chat'}"
        aria-label="Search in this chat"
        bind:this={input}
        bind:value={query}
        oninput={run}
        spellcheck="false"
        autocomplete="off"
      />
    </div>
    <span class="count" role="status">{#if answered && !problem && hits.length}{at < 0 ? `${total} found` : `${at + 1} of ${total}`}{/if}</span>
    <button class="icon-btn" title="Close (Esc)" aria-label="Close search in this chat" onclick={onclose}>
      <Icon name="close" size={18} />
    </button>
  </div>
  {#if problem}
    <p class="none" role="alert">{problem}</p>
  {:else if hits.length}
    <div class="found-list">
      {#each hits as hit (hit.rowid)}
        <button id="found{hit.rowid}" class="found" class:on={hit.rowid === current} aria-current={hit.rowid === current} onclick={() => go(hit)}>
          <span class="line">
            <b>{hit.sender_name || name}</b>
            <span class="when">{listTime(hit.ts)}</span>
          </span>
          <span class="words">{#each snippetParts(hit.snippet) as part}{#if part.hit}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}</span>
        </button>
      {/each}
    </div>
  {:else if answered && query.trim()}
    <p class="none">Nothing saved from this chat matches.</p>
  {/if}
</div>

<style>
  .chat-search {
    flex: none;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
  }
  .field {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 0 10px;
    background: var(--panel-2);
    border-radius: 9px;
    color: var(--muted);
    border: 1px solid transparent;
  }
  .field:focus-within {
    border-color: var(--accent);
  }
  .field input {
    flex: 1;
    min-width: 0;
    background: none;
    border: 0;
    outline: none;
    padding: 6px 0;
    color: var(--text);
    user-select: text;
  }
  .count {
    flex: none;
    font-size: 12.5px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  /* Short enough that the message it jumps to still shows underneath. */
  .found-list {
    max-height: min(32vh, 260px);
    overflow-y: auto;
    scrollbar-width: thin;
    border-top: 1px solid var(--line);
  }
  .found {
    display: block;
    width: 100%;
    text-align: left;
    padding: 6px 14px;
    font-size: 13px;
  }
  .found:hover {
    background: var(--hover);
  }
  .found.on {
    background: var(--active);
  }
  .line {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: 8px;
  }
  .line b {
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .when {
    flex: none;
    font-size: 12px;
    color: var(--muted);
  }
  .words {
    color: var(--muted);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  mark {
    background: var(--mark);
    color: inherit;
    border-radius: 2px;
  }
  .none {
    margin: 0;
    padding: 2px 14px 10px;
    font-size: 13px;
    color: var(--muted);
  }
</style>
