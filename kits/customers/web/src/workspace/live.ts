import { useEffect, useRef } from "react";
import { tenantPrefix } from "./nav";

// The workspace listens to the server on one event stream, for the topics
// its screens ask for (the live module).

export type LiveEvent = { topic: string; type: string; id: string; version?: number };

type Sub = { topics: string[]; since?: number; event: (e: LiveEvent) => void; resync: () => void };

const subs = new Set<Sub>();
let source: EventSource | null = null;
let listening: string[] = [];
let timer = 0;
let lastId: number | undefined;
let wanted: number | undefined; // a view is older than what was last heard

// A browser has six connections to an address, without HTTP/2, and a stream
// keeps one. So a page nobody sees lets go of its own, and hears what it
// missed when it is seen again: otherwise the seventh tab doesn't load.
let asleep = false;
const asleepAfter = 5_000;

function sleep() {
  asleep = true;
  window.clearTimeout(timer);
  source?.close();
  source = null;
}

function wake() {
  window.clearTimeout(sleeping);
  if (!asleep) return;
  asleep = false;
  later();
}

let sleeping = 0;
document.addEventListener("visibilitychange", () => {
  window.clearTimeout(sleeping);
  if (document.hidden) sleeping = window.setTimeout(sleep, asleepAfter);
  else wake();
});
window.addEventListener("pagehide", sleep); // the browser may keep the page for its back button
window.addEventListener("pageshow", wake);

function connect() {
  if (asleep) return;
  const topics = [...new Set([...subs].flatMap((s) => s.topics))].sort();
  if (source && source.readyState !== EventSource.CLOSED && topics.join() === listening.join() && wanted === undefined) return;
  source?.close();
  source = null;
  const added = topics.filter((t) => !listening.includes(t));
  listening = topics;
  const since = wanted ?? lastId;
  wanted = undefined;
  if (!topics.length) return;
  const es = new EventSource(`${tenantPrefix()}/live?topics=${encodeURIComponent(topics.join(","))}${since === undefined ? "" : `&since=${since}`}`);
  const heard = (e: Event) => {
    const id = Number((e as MessageEvent).lastEventId);
    if (id) lastId = Math.max(id, lastId ?? 0);
  };
  source = es;
  es.addEventListener("ready", (e) => {
    heard(e);
    // What changed between a screen's fetch and this moment was missed,
    // unless the screen said how far its data goes.
    for (const s of subs) if (s.since === undefined && s.topics.some((t) => added.includes(t))) s.resync();
    added.length = 0;
  });
  es.addEventListener("resync", () => subs.forEach((s) => s.resync()));
  es.onmessage = (e) => {
    heard(e);
    const event = JSON.parse(e.data) as LiveEvent;
    for (const s of subs) if (s.topics.includes(event.topic)) s.event(event);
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
  const wait = useRef(0);
  const latest = useRef(changed);
  latest.current = changed;
  const soon = (type: string, id: string) => {
    window.clearTimeout(wait.current);
    wait.current = window.setTimeout(() => latest.current(type, id), 150);
  };
  useEvents([topic], (e) => soon(e.type, e.id), () => soon("", ""));
  useEffect(() => () => window.clearTimeout(wait.current), [topic]);
}

// useEvents is useLive for a screen that applies each event by itself.
// onResync says that events may have been missed. since is the sequence the
// screen's data goes to, from its endpoint: the events after it are sent
// again, and nothing has to be fetched twice.
export function useEvents(topics: string[], onEvent: (e: LiveEvent) => void, onResync: () => void, since?: number) {
  const handlers = useRef({ onEvent, onResync });
  handlers.current = { onEvent, onResync };
  const key = topics.join();
  useEffect(() => {
    const sub: Sub = { topics: key ? key.split(",") : [], since, event: (e) => handlers.current.onEvent(e), resync: () => handlers.current.onResync() };
    subs.add(sub);
    if (since !== undefined && since < (lastId ?? Infinity)) wanted = Math.min(wanted ?? since, since);
    later();
    return () => {
      subs.delete(sub);
      later();
    };
  }, [key, since]);
}
