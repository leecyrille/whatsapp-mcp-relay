// Whether the Dashboards icon blinks: from when a new card arrives until the Dashboards screen is next in front
// of the user. The number on the icon is separate, and stays until each card is opened.
import { dash, unseenCards, type Transport } from "./dash.svelte";

function saved(): string[] {
  try {
    const ids = JSON.parse(localStorage.getItem("dash.looked") || "[]");
    return Array.isArray(ids) ? ids : [];
  } catch {
    return [];
  }
}

/** Unopened cards that were there last time the screen was looked at, kept on this PC so a restart doesn't
 *  start the blink again, and a card that came while the app was closed still does. */
let looked = $state.raw(new Set(saved()));

function setLooked(ids: string[]) {
  if (ids.length === looked.size && ids.every((id) => looked.has(id))) return;
  looked = new Set(ids);
  try {
    localStorage.setItem("dash.looked", JSON.stringify(ids));
  } catch {
    /* It still works until the app restarts. */
  }
}

/** True while a card has arrived that the user hasn't had on screen. */
export function dashNew(): boolean {
  return unseenCards().some((c) => !looked.has(c.id));
}

/** Call when the cards change, saying whether the Dashboards screen is in front of the user. */
export function noteLooking(looking: boolean) {
  // Before the first load there are no cards to go by, and forgetting them all would start the blink again.
  if (!dash.loaded) return;
  const there = looking ? unseenCards().map((c) => c.id) : [];
  // A card that has been opened or removed is forgotten, so it counts as new if an agent alerts about it again.
  const still = [...looked].filter((id) => dash.cards[id] && !dash.cards[id].seen_at);
  setLooked([...new Set([...still, ...there])]);
}

/** An agent alerting again about a card that was looked at but never opened makes it new again. */
export function watchAlerts(t: Transport): () => void {
  return t.subscribe((ev) => {
    if (ev?.type === "dash" && ev.op === "alert") setLooked([...looked].filter((id) => id !== ev.card.id));
  });
}
