// From tegel modules/sse (local). Don't edit: `tegel sync` updates it. sha256:e40f8b75ddeff2e0cc7c50d600fa55a50e4b759a2314d944644f49b2953ec38d
// Reads a server-sent event stream from tegel's modules/sse, and keeps it
// open: see open in sse.d.ts. No dependencies.

const hiddenAfter = 5_000; // a glance at another tab doesn't count
const longestWait = 60_000;
const silentWithoutHeader = 60_000; // until the server says how often it beats
const refusals = [401, 403, 404];

export function open(url, options = {}) {
  const { on = {}, onOpen, onReconnect, onLost, onRefused, onEnd, keepWhenHidden = false } = options;
  let connection = null; // the AbortController of the current one
  let timer = 0; // until the next connection
  let hiding = 0; // until a hidden tab lets go
  let retry = 2_000;
  let failures = 0;
  let lastId = "";
  let opened = false;
  let lost = false; // and the page has been told
  let asleep = false;
  let over = false;

  // What the page does with an event is not the stream's problem.
  const call = (f, ...args) => {
    try {
      f?.(...args);
    } catch (e) {
      console.error(e);
    }
  };

  async function connect() {
    clearTimeout(timer);
    const mine = (connection = new AbortController());
    const gone = () => mine !== connection;
    let watch = 0;
    let silence = silentWithoutHeader;
    const alive = () => {
      clearTimeout(watch);
      watch = setTimeout(() => {
        if (!gone()) again(true);
      }, silence);
    };
    let answered = false;
    alive();
    try {
      const headers = { Accept: "text/event-stream" };
      if (lastId) headers["Last-Event-ID"] = lastId;
      const response = await fetch(url, { headers, cache: "no-store", signal: mine.signal });
      if (gone()) return;
      if (refusals.includes(response.status)) {
        close();
        call(onRefused, response.status);
        return;
      }
      if (!response.ok || !response.headers.get("Content-Type")?.startsWith("text/event-stream")) {
        failures++;
        return again(true);
      }
      failures = 0;
      answered = true;
      lost = false;
      const beat = Number(response.headers.get("Sse-Heartbeat-Ms"));
      if (beat) silence = beat * 2.5;
      alive();
      const first = !opened;
      opened = true;
      call(first ? onOpen : onReconnect);

      const read = parser((message) => {
        if (gone()) return;
        if (message.id !== undefined) lastId = message.id;
        if (message.retry !== undefined) retry = message.retry;
        if (message.data === undefined) return;
        const event = message.event || "message";
        if (event === "end") {
          close();
          call(onEnd);
          return;
        }
        call(() => on[event]?.(JSON.parse(message.data), { event, id: lastId }));
      });
      const text = new TextDecoder();
      const body = response.body.getReader();
      while (!gone()) {
        const { done, value } = await body.read();
        if (gone()) return;
        if (done) return again();
        alive();
        read(text.decode(value, { stream: true }));
      }
    } catch {
      if (gone()) return;
      failures++;
      again(!answered); // a stream that broke may be back at the next try
    } finally {
      clearTimeout(watch);
    }
  }

  function drop() {
    clearTimeout(timer);
    const old = connection;
    connection = null;
    old?.abort();
  }

  // cutOff is for when the server can't be reached, not for a stream that
  // ended and may be back at once.
  //
  // Some randomness, so that all pages don't come back to a restarted
  // server at the same moment.
  function again(cutOff = false) {
    drop();
    if (cutOff && !lost) {
      lost = true;
      call(onLost);
      if (over) return;
    }
    const wait = retry * 2 ** Math.max(failures - 1, 0) * (1 + Math.random() / 4);
    timer = setTimeout(connect, Math.min(wait, longestWait));
  }

  // A browser has six connections to an address without HTTP/2, and a
  // stream keeps one: with enough tabs open, the next page wouldn't load.
  function sleep() {
    clearTimeout(hiding);
    asleep = true;
    drop();
  }

  function wake() {
    clearTimeout(hiding);
    if (!asleep) return;
    asleep = false;
    connect();
  }

  function visibility() {
    clearTimeout(hiding);
    if (!document.hidden) wake();
    else if (!keepWhenHidden && !asleep) hiding = setTimeout(sleep, hiddenAfter);
  }

  function close() {
    if (over) return;
    over = true;
    clearTimeout(hiding);
    drop();
    if (!page) return;
    document.removeEventListener("visibilitychange", visibility);
    window.removeEventListener("pagehide", sleep);
    window.removeEventListener("pageshow", wake);
  }

  const page = typeof document !== "undefined";
  if (page) {
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("pagehide", sleep); // the browser may keep the page for its back button
    window.addEventListener("pageshow", wake);
    visibility();
  }
  connect();
  return { close };
}

// parser returns a function that takes the stream's text as it comes, in
// any pieces, and calls emit for each message.
function parser(emit) {
  let rest = "";
  let message = {};
  return (text) => {
    const lines = (rest + text).split(/\r\n|\n|\r(?!$)/); // a last \r may be half of a \r\n
    rest = lines.pop();
    for (const line of lines) {
      if (line === "") {
        emit(message);
        message = {};
        continue;
      }
      const colon = line.indexOf(":");
      const field = colon < 0 ? line : line.slice(0, colon);
      const value = colon < 0 ? "" : line.slice(colon + 1).replace(/^ /, "");
      if (field === "data") message.data = message.data === undefined ? value : `${message.data}\n${value}`;
      else if (field === "event") message.event = value;
      else if (field === "id" && !value.includes("\0")) message.id = value;
      else if (field === "retry" && /^\d+$/.test(value)) message.retry = Number(value);
    }
  };
}
