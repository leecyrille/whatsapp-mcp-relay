// Talks to the relay with fetch, signed in by the browser's Access cookie. For development, ?relay=<address>
// points it at another relay, such as dash-dev on 127.0.0.1.
import type { Transport } from "../lib/dash.svelte";

export function webTransport(base = new URLSearchParams(location.search).get("relay") ?? ""): Transport {
  base = base.replace(/\/$/, "");
  const call = async <T>(method: string, path: string, body?: unknown): Promise<T> => {
    const r = await fetch(`${base}/api/dash${path}`, {
      method,
      credentials: "include",
      headers: { "X-WA-Client": "web", ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (r.status === 401 || r.status === 403) {
      if (!(await r.clone().json().catch(() => null))?.error?.includes("login")) throw new Error("Signed out. Reload to sign in again.");
    }
    const data = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(data.error || `Error ${r.status}`);
    return data as T;
  };
  return {
    call,
    mediaUrl: (id) => `${base}/api/dash/media/${id}`,
    open: (url) => window.open(url, "_blank", "noopener"),
    subscribe: (fn) => {
      let es: EventSource | null = null;
      let stopped = false;
      let wait = 1000;
      const connect = () => {
        if (stopped) return;
        es = new EventSource(`${base}/api/events`, { withCredentials: true });
        es.onopen = () => {
          wait = 1000;
          fn({ type: "status", connected: true });
        };
        es.onmessage = (m) => {
          try {
            fn(JSON.parse(m.data));
          } catch {
            /* not ours */
          }
        };
        es.onerror = () => {
          es?.close();
          setTimeout(connect, (wait = Math.min(wait * 2, 30000)));
        };
      };
      connect();
      return () => {
        stopped = true;
        es?.close();
      };
    },
    onResume: (fn) => {
      const h = () => document.visibilityState === "visible" && fn();
      document.addEventListener("visibilitychange", h);
      return () => document.removeEventListener("visibilitychange", h);
    },
  };
}
