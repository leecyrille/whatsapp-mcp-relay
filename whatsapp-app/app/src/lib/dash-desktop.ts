// The dashboards in the desktop app: calls go through the app's signed-in connection to the home PC, and
// pictures and sounds through its local media address, which keeps a copy.
import { invoke } from "@tauri-apps/api/core";
import { api } from "./api";
import type { Transport } from "./dash.svelte";
import { on } from "./state.svelte";

export const desktopTransport: Transport = {
  call: <T>(method: string, path: string, body?: unknown) => invoke<T>("dash_api", { method, path, body: body ?? null }),
  mediaUrl: (id) => `http://wamedia.localhost/dash/${id}`,
  subscribe: (fn) => on("dash-event", fn),
  open: (url) => {
    api.openLink(url).catch(() => {});
  },
  onResume: (fn) => {
    // Catches up on anything that arrived while the connection was down or the window was away.
    let last = Date.now();
    const handler = () => {
      if (Date.now() - last > 30_000) fn();
      last = Date.now();
    };
    window.addEventListener("focus", handler);
    return () => window.removeEventListener("focus", handler);
  },
};
