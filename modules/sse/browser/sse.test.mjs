import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, test } from "node:test";
import { open } from "./sse.js";

const server = process.env.SSE_TEST_SERVER;

describe("against a Go server", { skip: !server && "run through go test" }, () => {
  test("gets events, and stops when the stream has ended", async () => {
    const got = [];
    await new Promise((resolve) => {
      open(`${server}/finished`, { on: { usage: (data) => got.push(data) }, onEnd: resolve });
    });
    assert.deepEqual(got, [{ text: "två\nrader" }]);
  });

  test("connects again after a close, from the last id", async () => {
    const got = [];
    let reconnects = 0;
    await new Promise((resolve) => {
      open(`${server}/resumes`, { on: { log: (data, m) => got.push([data, m.id]) }, onReconnect: () => reconnects++, onEnd: resolve });
    });
    assert.deepEqual(got, [[1, "1"], [2, "2"], [3, "3"]]);
    assert.equal(reconnects, 3);
  });

  test("tells that the reader was signed out", async () => {
    const status = await new Promise((resolve) => open(`${server}/signed-out`, { onRefused: resolve }));
    assert.equal(status, 401);
  });
});

// The rest runs on a fake clock, page and network.
describe("on its own", () => {
  let calls, opened, stream;

  // connection is a request the test answers by hand.
  function connection(url, init) {
    const { promise, resolve, reject } = Promise.withResolvers();
    const c = { url, init, headers: init.headers, aborted: false };
    let body;
    init.signal.addEventListener("abort", () => {
      c.aborted = true;
      reject(init.signal.reason);
      try { body?.error(init.signal.reason); } catch { /* closed already */ }
    });
    c.accept = async (headers = {}) => {
      const readable = new ReadableStream({ start: (ctrl) => { body = ctrl; } });
      resolve(new Response(readable, { headers: { "Content-Type": "text/event-stream", "Sse-Heartbeat-Ms": "1000", ...headers } }));
      await settle();
    };
    c.refuse = async (status) => { resolve(new Response("", { status })); await settle(); };
    c.fail = async () => { reject(new TypeError("network")); await settle(); };
    c.write = async (text) => { body.enqueue(typeof text === "string" ? new TextEncoder().encode(text) : text); await settle(); };
    c.close = async () => { body.close(); await settle(); };
    calls.push(c);
    return promise;
  }

  const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };
  const after = async (t, ms) => { t.mock.timers.tick(ms); await settle(); };

  const page = (hidden) => {
    document.hidden = hidden;
    document.dispatchEvent(new Event("visibilitychange"));
  };

  const start = async (t, options = {}) => {
    t.mock.timers.enable({ apis: ["setTimeout"] });
    t.mock.method(Math, "random", () => 0);
    t.mock.method(globalThis, "fetch", connection);
    opened = [];
    stream = open("/s", {
      onOpen: () => opened.push("open"),
      onReconnect: () => opened.push("reconnect"),
      ...options,
    });
    await settle();
  };

  beforeEach(() => {
    calls = [];
    globalThis.document = Object.assign(new EventTarget(), { hidden: false });
    globalThis.window = new EventTarget();
  });
  afterEach(() => {
    stream.close();
    delete globalThis.document;
    delete globalThis.window;
  });

  test("reads messages however they are cut up", async (t) => {
    const got = [];
    await start(t, { on: { message: (d) => got.push(d), a: (d, m) => got.push([d, m]) } });
    await calls[0].accept();
    const bytes = new TextEncoder().encode(': hi\r\n\r\nid: 4\r\nevent: a\r\ndata: "å"\r\n\r\ndata: [1,\ndata: 2]\n\nevent: none\n\nevent: unknown\ndata: 1\n\n');
    for (const b of bytes) await calls[0].write(Uint8Array.of(b));
    assert.deepEqual(got, [["å", { event: "a", id: "4" }], [1, 2]]);
  });

  test("waits longer each time it can't connect, up to a minute", async (t) => {
    await start(t);
    for (const wait of [2, 4, 8, 16, 32, 60, 60]) {
      const n = calls.length;
      await (n % 2 ? calls.at(-1).refuse(503) : calls.at(-1).fail());
      await after(t, wait * 1000 - 1);
      assert.equal(calls.length, n, `too early at ${wait} s`);
      await after(t, 1);
      assert.equal(calls.length, n + 1, `not again after ${wait} s`);
    }
    assert.deepEqual(opened, []);
    await calls.at(-1).accept();
    assert.deepEqual(opened, ["open"]);
    await calls.at(-1).close(); // it worked, so the waits start over
    const n = calls.length;
    await after(t, 2000);
    assert.equal(calls.length, n + 1);
    await calls.at(-1).accept();
    assert.deepEqual(opened, ["open", "reconnect"]);
  });

  test("uses the server's retry", async (t) => {
    await start(t);
    await calls[0].accept();
    await calls[0].write("retry: 500\n\n");
    await calls[0].close();
    await after(t, 500);
    assert.equal(calls.length, 2);
  });

  for (const status of [401, 403, 404]) {
    test(`stops after ${status}`, async (t) => {
      const refused = [];
      await start(t, { onRefused: (s) => refused.push(s) });
      await calls[0].refuse(status);
      await after(t, 600_000);
      page(true);
      await after(t, 600_000);
      page(false);
      await settle();
      assert.deepEqual(refused, [status]);
      assert.equal(calls.length, 1);
    });
  }

  test("an answer that isn't a stream is a failure", async (t) => {
    await start(t);
    await calls[0].accept({ "Content-Type": "text/html" });
    assert.deepEqual(opened, []);
    await after(t, 2000);
    assert.equal(calls.length, 2);
  });

  test("notices a stream that went silent", async (t) => {
    await start(t);
    await calls[0].accept(); // a heartbeat each second
    for (let i = 0; i < 5; i++) {
      await after(t, 1000);
      await calls[0].write(":\n\n");
    }
    assert.equal(calls[0].aborted, false);
    await after(t, 2500);
    assert.equal(calls[0].aborted, true);
    await after(t, 2000);
    assert.equal(calls.length, 2);
  });

  test("notices a server that never answers", async (t) => {
    await start(t);
    await after(t, 60_000);
    assert.equal(calls[0].aborted, true);
    await after(t, 2000);
    assert.equal(calls.length, 2);
  });

  test("lets go in a hidden tab, and connects when it is seen", async (t) => {
    await start(t);
    await calls[0].accept({ "Sse-Heartbeat-Ms": "60000" });
    await calls[0].write("id: 9\ndata: 1\n\n");
    page(true);
    await after(t, 4000);
    page(false); // only a glance at another tab
    await after(t, 1000);
    assert.equal(calls[0].aborted, false);
    page(true);
    await after(t, 5000);
    assert.equal(calls[0].aborted, true);
    await after(t, 600_000);
    assert.equal(calls.length, 1);
    page(false);
    await settle();
    assert.equal(calls.length, 2);
    assert.equal(calls[1].headers["Last-Event-ID"], "9");
    await calls[1].accept();
    assert.deepEqual(opened, ["open", "reconnect"]);
  });

  test("a tab opened in the background lets go too", async (t) => {
    document.hidden = true;
    await start(t);
    await after(t, 5000);
    assert.equal(calls[0].aborted, true);
  });

  test("keepWhenHidden", async (t) => {
    await start(t, { keepWhenHidden: true });
    await calls[0].accept({ "Sse-Heartbeat-Ms": "60000" });
    page(true);
    await after(t, 10_000);
    assert.equal(calls[0].aborted, false);
  });

  test("lets go when the page is left, and is back with the back button", async (t) => {
    await start(t, { keepWhenHidden: true });
    await calls[0].accept();
    window.dispatchEvent(new Event("pagehide"));
    assert.equal(calls[0].aborted, true);
    window.dispatchEvent(new Event("pageshow"));
    await settle();
    assert.equal(calls.length, 2);
  });

  describe("onLost", () => {
    const lost = () => opened.filter((x) => x === "lost").length;
    const onLost = () => opened.push("lost");

    test("once for an interruption, when it can't connect again", async (t) => {
      await start(t, { onLost });
      await calls[0].accept();
      await calls[0].close();
      assert.equal(lost(), 0); // it may be back at the next try
      await after(t, 2000);
      await calls[1].refuse(502);
      assert.deepEqual(opened, ["open", "lost"]);
      await after(t, 2000);
      await calls[2].fail();
      assert.equal(lost(), 1);
      await after(t, 4000);
      await calls[3].accept();
      assert.deepEqual(opened, ["open", "lost", "reconnect"]);
      await calls[3].close();
      await after(t, 2000);
      await calls[4].fail();
      assert.equal(lost(), 2); // another interruption
    });

    test("not when the stream ends as planned", async (t) => {
      await start(t, { onLost });
      for (let i = 0; i < 3; i++) {
        await calls[i].accept();
        await calls[i].close();
        await after(t, 2000);
      }
      assert.equal(calls.length, 4);
      assert.equal(lost(), 0);
    });

    test("when it goes silent", async (t) => {
      await start(t, { onLost });
      await calls[0].accept();
      await after(t, 2499);
      assert.equal(lost(), 0);
      await after(t, 1);
      assert.equal(lost(), 1);
    });

    test("when it never connected", async (t) => {
      await start(t, { onLost });
      await calls[0].fail();
      await after(t, 2000);
      await calls[1].accept();
      assert.deepEqual(opened, ["lost", "open"]);
    });

    test("not for a refusal, a hidden tab or close", async (t) => {
      await start(t, { onLost });
      await calls[0].accept({ "Sse-Heartbeat-Ms": "60000" });
      page(true);
      await after(t, 600_000);
      page(false);
      await settle();
      await calls[1].refuse(401);
      await after(t, 600_000);
      assert.deepEqual(opened, ["open"]);
    });

    test("a page that closes there is not connected again", async (t) => {
      await start(t, { onLost: () => stream.close() });
      await calls[0].fail();
      await after(t, 600_000);
      assert.equal(calls.length, 1);
    });
  });

  test("nothing happens after close, not even the rest of what has come", async (t) => {
    const got = [];
    await start(t, { on: { message: (d) => { got.push(d); stream.close(); } } });
    await calls[0].accept();
    await calls[0].write("data: 1\n\ndata: 2\n\n");
    assert.deepEqual(got, [1]);
    assert.equal(calls[0].aborted, true);
    page(true);
    page(false);
    await after(t, 600_000);
    assert.equal(calls.length, 1);
  });

  test("a handler that throws doesn't end the stream", async (t) => {
    const got = [];
    const errors = t.mock.method(console, "error", () => {});
    await start(t, { on: { message: (d) => { if (d === 1) throw new Error("oops"); got.push(d); } } });
    await calls[0].accept();
    await calls[0].write("data: 1\n\ndata: not json\n\ndata: 2\n\n");
    assert.deepEqual(got, [2]);
    assert.equal(errors.mock.callCount(), 2);
  });
});
