import { live, type LiveEvent } from "../tegel/live.js";
import { tenantPrefix } from "./nav";

export type { LiveEvent };

// The workspace listens to the server on one event stream, for the topics
// its screens ask for (the live module). Somebody who was signed out may sign
// in again in another tab, so a refused stream is tried again: this page may
// have text that isn't saved yet.
const page = live(() => `${tenantPrefix()}/live`, { onRefused: () => window.setTimeout(page.retry, 10_000) });

/**
 * Calls changed when something is published on topic: with what the event
 * says, or with empty texts when anything may have changed. Several changes
 * at once give one call, with the last. Call it while a component starts.
 */
export function onLive(topic: string | (() => string), changed: (type: string, id: string) => void) {
  $effect(() => {
    let wait = 0;
    const soon = (type: string, id: string) => {
      window.clearTimeout(wait);
      wait = window.setTimeout(() => changed(type, id), 150);
    };
    const stop = page.listen({ topics: [typeof topic === "string" ? topic : topic()], onEvent: (e) => soon(e.type, e.id), onResync: () => soon("", "") });
    return () => {
      window.clearTimeout(wait);
      stop();
    };
  });
}

/**
 * onLive for a screen that applies each event by itself. onResync says that
 * events may have been missed. since is the sequence the screen's data goes
 * to, from its endpoint: the events after it are sent again, and nothing has
 * to be fetched twice.
 */
export function onEvents(topics: () => string[], onEvent: (e: LiveEvent) => void, onResync: () => void, since?: () => number | undefined) {
  $effect(() => page.listen({ topics: topics(), since: since?.(), onEvent, onResync }));
}
