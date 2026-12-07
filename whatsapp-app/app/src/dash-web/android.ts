// Inside the phone app. The page has no login of its own: every call goes through the app (window.WARelay),
// which adds the sign-in and talks to the relay. Pictures and sounds load from the app's own address, and live
// changes arrive from the app's background connection.
import type { Transport } from "../lib/dash.svelte";

interface Bridge {
  call(id: string, method: string, path: string, body: string): void;
  open(url: string): void;
}

declare global {
  interface Window {
    WARelay?: Bridge;
    __waReply?: (id: string, status: number, text: string) => void;
    __waEvent?: (json: string) => void;
    __waResume?: () => void;
    __waFocus?: (id: string) => void;
  }
}

export function isAndroid(): boolean {
  return typeof window.WARelay !== "undefined";
}

export function androidTransport(): Transport {
  const bridge = window.WARelay!;
  const waiting = new Map<string, { ok: (v: any) => void; fail: (e: Error) => void }>();
  let seq = 0;
  window.__waReply = (id, status, text) => {
    const w = waiting.get(id);
    if (!w) return;
    waiting.delete(id);
    let data: any = {};
    try {
      data = text ? JSON.parse(text) : {};
    } catch {
      /* not JSON */
    }
    if (status === 401 || status === 403) w.fail(new Error("Signed out. Open the menu and sign in again."));
    else if (status === 0) w.fail(new Error("Can't reach the home PC."));
    else if (status >= 400) w.fail(new Error(data.error || `Error ${status}`));
    else w.ok(data);
  };
  const listeners = { event: new Set<(ev: any) => void>(), resume: new Set<() => void>(), focus: new Set<(id: string) => void>() };
  window.__waEvent = (json) => {
    try {
      const ev = JSON.parse(json);
      listeners.event.forEach((fn) => fn(ev));
    } catch {
      /* not ours */
    }
  };
  window.__waResume = () => listeners.resume.forEach((fn) => fn());
  window.__waFocus = (id) => listeners.focus.forEach((fn) => fn(id));
  const add = <T>(set: Set<T>, fn: T) => {
    set.add(fn);
    return () => void set.delete(fn);
  };
  return {
    call: <T>(method: string, path: string, body?: unknown) =>
      new Promise<T>((ok, fail) => {
        const id = String(++seq);
        waiting.set(id, { ok, fail });
        bridge.call(id, method, `/api/dash${path}`, body === undefined ? "" : JSON.stringify(body));
      }),
    mediaUrl: (id) => `/media/${encodeURIComponent(id)}`,
    open: (url) => bridge.open(url),
    subscribe: (fn) => add(listeners.event, fn),
    onResume: (fn) => add(listeners.resume, fn),
    onFocus: (fn) => add(listeners.focus, fn),
    nativeAlerts: true,
  };
}
