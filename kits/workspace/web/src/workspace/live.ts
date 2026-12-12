import { useEffect, useRef } from "react";
import { tenantPrefix } from "./nav";

// The workspace listens to the server on one event stream, for the topics
// its screens ask for (the live module).

type Sub = { topic: string; changed: (type: string, id: string) => void };

const subs = new Set<Sub>();
let source: EventSource | null = null;
let listening: string[] = [];
let timer = 0;
let lastId = "";

function connect() {
  const topics = [...new Set([...subs].map((s) => s.topic))].sort();
  if (source && source.readyState !== EventSource.CLOSED && topics.join() === listening.join()) return;
  source?.close();
  source = null;
  const added = topics.filter((t) => !listening.includes(t));
  listening = topics;
  if (!topics.length) return;
  const es = new EventSource(`${tenantPrefix()}/live?topics=${encodeURIComponent(topics.join(","))}${lastId ? `&since=${lastId}` : ""}`);
  source = es;
  es.addEventListener("ready", (e) => {
    lastId = (e as MessageEvent).lastEventId || lastId;
    // What changed between a screen's fetch and this moment was missed.
    for (const s of subs) if (added.includes(s.topic)) s.changed("", "");
    added.length = 0;
  });
  es.addEventListener("resync", () => subs.forEach((s) => s.changed("", "")));
  es.onmessage = (e) => {
    lastId = e.lastEventId || lastId;
    const { topic, type, id } = JSON.parse(e.data) as { topic: string; type: string; id: string };
    for (const s of subs) if (s.topic === topic) s.changed(type, id);
  };
  es.onerror = () => {
    // The browser tries again by itself, except after an answer such as 401.
    if (es.readyState === EventSource.CLOSED) timer = window.setTimeout(connect, 10_000);
  };
}

function later() {
  window.clearTimeout(timer);
  timer = window.setTimeout(connect, 50); // once for a whole page of changes
}

// useLive calls changed when something is published on topic: with what the
// event says, or with empty texts when anything may have changed. Several
// changes at once give one call, with the last.
export function useLive(topic: string, changed: (type: string, id: string) => void) {
  const latest = useRef(changed);
  latest.current = changed;
  useEffect(() => {
    let wait = 0;
    const sub: Sub = {
      topic,
      changed: (type, id) => {
        window.clearTimeout(wait);
        wait = window.setTimeout(() => latest.current(type, id), 150);
      },
    };
    subs.add(sub);
    later();
    return () => {
      window.clearTimeout(wait);
      subs.delete(sub);
      later();
    };
  }, [topic]);
}
