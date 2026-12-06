import { useEffect, useRef } from "react";
import { tenantPrefix } from "./nav";

// One event stream per tab (ADR-0015). Views subscribe to topics; when the
// set of topics changes, the stream reconnects from the newest view's
// sequence, so nothing between loading a view and listening is lost.

export type LiveEvent = { topic: string; type: string; id: string; version?: number };

type Sub = { topics: string[]; onEvent: (e: LiveEvent) => void; onResync: () => void };

const subs = new Map<number, Sub>();
let nextId = 1;
let source: EventSource | null = null;
let current = "";
let lastId: string | undefined;
let pendingSince: number | undefined;
let timer: number | undefined;

function reconnect() {
  window.clearTimeout(timer);
  timer = window.setTimeout(() => {
    const topics = [...new Set([...subs.values()].flatMap((s) => s.topics))].sort().join(",");
    if (topics === current && source && source.readyState !== EventSource.CLOSED && pendingSince === undefined) return;
    source?.close();
    source = null;
    current = topics;
    if (!topics) return;
    const since = pendingSince ?? (lastId ? Number(lastId) : undefined);
    pendingSince = undefined;
    const es = new EventSource(`${tenantPrefix()}/live?topics=${encodeURIComponent(topics)}${since !== undefined ? `&since=${since}` : ""}`);
    es.addEventListener("ready", (e) => {
      lastId = (e as MessageEvent).lastEventId || lastId;
    });
    es.onmessage = (e) => {
      lastId = e.lastEventId || lastId;
      const ev = JSON.parse(e.data) as LiveEvent;
      for (const s of subs.values()) if (s.topics.includes(ev.topic)) s.onEvent(ev);
    };
    es.addEventListener("resync", () => subs.forEach((s) => s.onResync()));
    source = es;
  }, 30);
}

// useLive listens to topics while mounted. since is the sequence the view's
// data is current to (from its endpoint), if it has one.
export function useLive(topics: string[], onEvent: (e: LiveEvent) => void, onResync: () => void, since?: number) {
  const handlers = useRef({ onEvent, onResync });
  handlers.current = { onEvent, onResync };
  const key = topics.join(",");
  useEffect(() => {
    const id = nextId++;
    subs.set(id, { topics: key ? key.split(",") : [], onEvent: (e) => handlers.current.onEvent(e), onResync: () => handlers.current.onResync() });
    if (since !== undefined) pendingSince = pendingSince === undefined ? since : Math.min(pendingSince, since);
    reconnect();
    return () => {
      subs.delete(id);
      reconnect();
    };
  }, [key, since]);
}
