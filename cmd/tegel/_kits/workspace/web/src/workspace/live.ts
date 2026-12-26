import { useEffect, useRef } from "react";
import { live, type LiveEvent } from "../tegel/live.js";
import { tenantPrefix } from "./nav";

export type { LiveEvent };

// The workspace listens to the server on one event stream, for the topics
// its screens ask for (the live module). Somebody who was signed out may sign
// in again in another tab, so a refused stream is tried again: this page may
// have text that isn't saved yet.
const page = live(() => `${tenantPrefix()}/live`, { onRefused: () => window.setTimeout(page.retry, 10_000) });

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
    return page.listen({
      topics: key ? key.split(",") : [],
      since,
      onEvent: (e) => handlers.current.onEvent(e),
      onResync: () => handlers.current.onResync(),
    });
  }, [key, since]);
}
