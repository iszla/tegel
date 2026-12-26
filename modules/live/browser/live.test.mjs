import assert from "node:assert/strict";
import { afterEach, beforeEach, test } from "node:test";
import { live } from "./live.js";

const server = process.env.LIVE_TEST_SERVER;
const post = async (path) => (await fetch(server + path, { method: "POST" })).text();
const publish = (topic, id) => post(`/publish?topic=${topic}&id=${id}`).then(Number);
const ephemeral = (topic, id) => post(`/publish?topic=${topic}&id=${id}&ephemeral=1`);
const streams = async () => Number(await (await fetch(`${server}/streams`)).text());

const until = async (what, met) => {
  for (let i = 0; i < 200; i++) {
    if (met()) return;
    await new Promise((r) => setTimeout(r, 10));
  }
  assert.fail(`never: ${what}`);
};
const quiet = () => new Promise((r) => setTimeout(r, 300));

// listener collects what a part of a page hears.
function listener(connection, topics, since) {
  const l = { events: [], resyncs: 0 };
  l.stop = connection.listen({ topics, since, onEvent: (e) => l.events.push(e.id), onResync: () => l.resyncs++ });
  return l;
}

let page;
beforeEach(async () => {
  await post("/user?name=anna");
  page = live(`${server}/live`);
});
afterEach(() => page.close());

test("one stream for the whole page, each part hears its own topics", async () => {
  const before = await streams();
  const a = listener(page, ["board:1"]);
  const b = listener(page, ["board:2", "board:1"]);
  await until("connected", () => a.resyncs && b.resyncs);
  assert.equal(await streams(), before + 1);
  await publish("board:2", "two");
  await publish("board:1", "one");
  await until("events", () => b.events.length === 2);
  assert.deepEqual([a.events, b.events], [["one"], ["two", "one"]]);
});

test("a part that comes later joins, and the others miss nothing", async () => {
  const a = listener(page, ["board:1"]);
  await until("connected", () => a.resyncs);
  const b = listener(page, ["board:2"]);
  await publish("board:1", "meanwhile");
  await until("b connected", () => b.resyncs);
  await until("a's event", () => a.events.length === 1);
  assert.equal(a.resyncs, 1, "a has nothing to fetch again");
});

test("since: hears what was published after the data was fetched", async () => {
  const seq = await publish("board:3", "in the data");
  await publish("board:3", "just after");
  const a = listener(page, ["board:3"], seq);
  await until("the event", () => a.events.length === 1);
  assert.deepEqual([a.events, a.resyncs], [["just after"], 0]);
  // Also when the page has already heard later events.
  const b = listener(page, ["board:3"], seq);
  await until("the event again", () => b.events.length === 1);
  assert.equal(b.resyncs, 0);
});

test("since from another world: fetch everything again", async () => {
  const a = listener(page, ["board:1"], 1_000_000);
  await until("resync", () => a.resyncs === 1);
});

test("ephemeral events, and who fetches again after connecting", async () => {
  const seq = await publish("board:1", "x");
  const board = listener(page, ["board:1"], seq);
  const job = listener(page, ["progress:7"], seq);
  await until("job told to fetch", () => job.resyncs === 1);
  await ephemeral("progress:7", "job");
  await until("progress", () => job.events.length === 1);
  await quiet();
  assert.deepEqual([board.events, board.resyncs, job.resyncs], [[], 0, 1]);
});

test("nobody listens: no connection", async () => {
  const a = listener(page, ["board:1"]);
  await until("connected", () => a.resyncs);
  a.stop();
  await quiet();
  const before = await streams();
  await publish("board:1", "unheard");
  await quiet();
  assert.deepEqual([a.events, await streams()], [[], before]);
  const b = listener(page, ["board:1"]);
  await until("connected again", () => b.resyncs);
});

test("a refusal is told once, and tried again when the page asks for more", async () => {
  page.close();
  const refused = [];
  page = live(() => `${server}/live`, { onRefused: (status) => refused.push(status) });
  await post("/user?name=");
  const a = listener(page, ["board:1"]);
  await until("refused", () => refused.length);
  await quiet();
  assert.deepEqual(refused, [401]);
  await post("/user?name=anna");
  const b = listener(page, ["board:1"]);
  await until("connected", () => a.resyncs && b.resyncs);
});

test("retry: tries again after a refusal, without a new part", async () => {
  page.close();
  let refused = 0;
  page = live(`${server}/live`, { onRefused: () => refused++ });
  await post("/user?name=");
  const a = listener(page, ["board:1"]);
  await until("refused", () => refused === 1);
  page.retry();
  await until("refused again", () => refused === 2);
  await post("/user?name=anna");
  page.retry();
  await until("connected", () => a.resyncs);
  const before = await streams();
  page.retry(); // all is well: nothing to do
  await quiet();
  assert.deepEqual([await streams(), a.resyncs], [before, 1]);
});

test("the same topics again don't open a new stream", async () => {
  const a = listener(page, ["board:1"]);
  await until("connected", () => a.resyncs);
  const before = await streams();
  const b = listener(page, ["board:1"]);
  await until("b told to fetch", () => b.resyncs);
  assert.equal(await streams(), before);
});

test("a part that throws doesn't keep the others from hearing", async (t) => {
  const errors = t.mock.method(console, "error", () => {});
  const fail = () => { throw new Error("oops"); };
  page.listen({ topics: ["board:1"], onEvent: fail, onResync: fail });
  const a = listener(page, ["board:1"]);
  await until("connected", () => a.resyncs);
  await publish("board:1", "x");
  await until("the event", () => a.events.length === 1);
  assert.equal(errors.mock.callCount(), 2);
});

test("tells that the server can't be reached", async () => {
  let lost = 0;
  const away = live("http://127.0.0.1:1/live", { onLost: () => lost++ });
  try {
    listener(away, ["board:1"]);
    await until("lost", () => lost === 1);
  } finally {
    away.close();
  }
});
