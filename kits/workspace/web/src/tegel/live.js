// From tegel modules/live (local). Don't edit: `tegel sync` updates it. sha256:f2ee1ed1902e495978ef2ef2319deb473a454fc5c67377a6696ef16621e8d5b3
// Listens to tegel's modules/live for a whole page, on one stream: see live
// in live.d.ts. Needs sse.js from modules/sse beside it.

import { open } from "./sse.js";

const together = 50; // ms: a page's parts come and go at the same time

export function live(url, options = {}) {
  const { onRefused, ...streamOptions } = options;
  const parts = new Set();
  let stream = null;
  let listening = []; // the topics of the stream
  let timer = 0;
  let lastId; // how far the page has heard
  let wanted; // a part's data is older than that

  // One part that fails doesn't keep the others from hearing.
  const tell = (f) => {
    try {
      f();
    } catch (e) {
      console.error(e);
    }
  };

  const later = () => {
    clearTimeout(timer);
    timer = setTimeout(connect, together);
  };

  function stop() {
    stream?.close();
    stream = null;
    listening = [];
  }

  function connect() {
    const topics = [...new Set([...parts].flatMap((p) => p.topics))].sort();
    if (stream && wanted === undefined && topics.join() === listening.join()) {
      fetchNew(); // a new part, on topics that are listened to already
      return;
    }
    const since = wanted ?? lastId;
    wanted = undefined;
    stop();
    if (!topics.length) return;
    listening = topics;
    const query = new URLSearchParams({ topics: topics.join() });
    if (since !== undefined) query.set("since", since);
    stream = open(`${typeof url === "function" ? url() : url}?${query}`, {
      ...streamOptions,
      on: {
        ready(_, message) {
          heard(message);
          fetchNew();
        },
        resync({ topics }) {
          for (const p of [...parts]) if (!topics || p.topics.some((t) => topics.includes(t))) tell(() => p.onResync());
        },
        message(event, message) {
          heard(message);
          for (const p of [...parts]) if (p.topics.includes(event.topic)) tell(() => p.onEvent(event));
        },
      },
      onRefused(status) {
        stop(); // the next part that comes tries again
        for (const p of parts) p.fresh = p.since === undefined;
        onRefused?.(status);
      },
    });
  }

  const heard = ({ id }) => {
    if (id) lastId = Number(id);
  };

  // What changed between a part's fetch and the connection was missed,
  // unless the part said how far its data goes.
  function fetchNew() {
    for (const p of [...parts]) {
      if (!p.fresh) continue;
      p.fresh = false;
      tell(() => p.onResync());
    }
  }

  return {
    listen({ topics, since, onEvent, onResync }) {
      const part = { topics, since, onEvent, onResync, fresh: since === undefined };
      parts.add(part);
      if (since !== undefined && (lastId === undefined || since < lastId)) wanted = Math.min(wanted ?? since, since);
      later();
      return () => {
        if (parts.delete(part)) later();
      };
    },
    retry: later,
    close() {
      clearTimeout(timer);
      parts.clear();
      stop();
    },
  };
}
