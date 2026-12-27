import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { client } from "../client/client.gen";
import { tenantPrefix, type Post } from "./api";
import BlogAdmin from "./BlogAdmin.svelte";
import { router } from "./nav";

const body = { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Hello there" }] }] };
const post = (more: Partial<Post> = {}) =>
  ({ id: "p1", title: "Hello", summary: "", slug: "hello", tags: ["news", "go"], state: "draft", authorId: "anna", authorName: "Anna", updatedAt: "2026-03-05T10:00:00Z", url: "/blog/hello", body, ...more }) as Post;

let answers: Record<string, unknown>;
let sent: { method: string; path: string; body: any }[];
const last = (method: string) => sent.filter((request) => request.method === method).at(-1);
const title = () => screen.findByRole<HTMLInputElement>("textbox", { name: "Title" });

async function open(path = "") {
  history.replaceState(null, "", "/admin/blog");
  router.navigate(`/admin/blog${path}`, { replace: true });
  await waitFor(() => expect(router.path).toBe(`/admin/blog${path}`));
  return render(BlogAdmin);
}
beforeEach(() => {
  sent = [];
  answers = {
    "GET /me": { id: "anna", name: "Anna", role: "editor" },
    "GET /posts": [post(), post({ id: "p2", title: "Out", state: "published" })],
    "GET /posts/p1": post(),
  };
  const answer = async (input: RequestInfo | URL, init?: RequestInit) => {
    const request = input instanceof Request ? input : new Request(new URL(String(input), window.location.origin), init);
    const path = new URL(request.url).pathname.replace("/api/blog", "");
    const text = request.method === "GET" ? "" : await request.text();
    sent.push({ method: request.method, path, body: text && JSON.parse(text) });
    const found = answers[`${request.method} ${path}`];
    if (typeof found === "number") return Response.json({ detail: `No (${found}).` }, { status: found });
    return found === undefined ? Response.json({ detail: "not found" }, { status: 404 }) : Response.json(found);
  };
  client.setConfig({ fetch: answer });
  // Unlike a browser's, Node's Request wants the whole address.
  const Whole = Request;
  vi.stubGlobal("Request", class extends Whole {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      super(typeof input === "string" ? new URL(input, window.location.origin) : input, init);
    }
  });
  vi.stubGlobal("fetch", answer);
});
afterEach(() => vi.unstubAllGlobals());

test("the tenant is what is before /admin/blog", () => {
  expect(["/admin/blog", "/acme/admin/blog/p1", "/admin/blogs"].map(tenantPrefix)).toEqual(["", "/acme", ""]);
});

describe("signing in", () => {
  it("is with a password when the service has its own", async () => {
    Object.assign(answers, { "GET /me": 401, "GET /signin": { url: "" }, "POST /auth/login": {} });
    await open();
    await fireEvent.input(await screen.findByLabelText("Username"), { target: { value: "anna" } });
    await fireEvent.input(screen.getByLabelText("Password"), { target: { value: "secret-words" } });
    answers["GET /me"] = { id: "anna", name: "Anna", role: "writer" };
    await fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("heading", { name: "Posts" })).toBeTruthy();
    expect(last("POST")).toMatchObject({ path: "/auth/login", body: { username: "anna", password: "secret-words" } });
  });
  it("is at the provider when it has one, and comes back here", async () => {
    Object.assign(answers, { "GET /me": 401, "GET /signin": { url: "/auth/oidc" } });
    await open("/p1");
    expect((await screen.findByRole("link", { name: "Sign in" })).getAttribute("href")).toBe("/auth/oidc?return_to=%2Fadmin%2Fblog%2Fp1");
  });
  it("isn't asked for again when somebody may not write here", async () => {
    answers["GET /me"] = 403;
    await open();
    expect(await screen.findByText("No (403).")).toBeTruthy();
    expect(screen.queryByLabelText("Username")).toBeNull();
  });
});

test("the posts link to their pages and say their state", async () => {
  await open();
  const row = (await screen.findByRole("link", { name: "Out" })).closest("tr")!;
  expect(within(row).getByText("Published")).toBeTruthy();
  expect(within(row).getByRole("link").getAttribute("href")).toBe("/admin/blog/p2");
});

test("a new post is saved, and has its own address from then on", async () => {
  answers["POST /posts"] = post();
  await open("/new");
  await fireEvent.input(await title(), { target: { value: "Hello" } });
  await fireEvent.input(screen.getByRole("textbox", { name: /^Tags/ }), { target: { value: " news, go,, " } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(router.path).toBe("/admin/blog/p1"));
  expect(last("POST")!.body).toMatchObject({ title: "Hello", tags: ["news", "go"], body: { type: "doc" } });
});

test("without a title nothing is saved", async () => {
  await open("/new");
  await title();
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(last("POST")).toBeUndefined();
});

test("publishing saves what was changed first", async () => {
  Object.assign(answers, { "PUT /posts/p1": post({ title: "Hello again" }), "POST /posts/p1/publish": post({ title: "Hello again", state: "published" }) });
  await open("/p1");
  await fireEvent.input(await title(), { target: { value: "Hello again" } });
  await fireEvent.click(screen.getByRole("button", { name: "Publish now" }));
  expect(await screen.findByText("Published")).toBeTruthy();
  expect(sent.slice(-2).map((r) => `${r.method} ${r.path}`)).toEqual(["PUT /posts/p1", "POST /posts/p1/publish"]);
});

test("what couldn't be saved stays, with the reason", async () => {
  answers["PUT /posts/p1"] = 409;
  await open("/p1");
  const field = await title();
  await fireEvent.input(field, { target: { value: "Taken" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText("No (409).")).toBeTruthy();
  expect(field.value).toBe("Taken");
});

test("changes aren't left behind without asking", async () => {
  const ask = vi.spyOn(window, "confirm").mockReturnValue(false);
  await open("/p1");
  await title();
  router.navigate("/admin/blog/new");
  await waitFor(() => expect(router.path).toBe("/admin/blog/new"));
  expect(ask).not.toHaveBeenCalled();
  await fireEvent.input(await title(), { target: { value: "Changed" } });
  router.navigate("/admin/blog");
  await waitFor(() => expect(ask).toHaveBeenCalled());
  expect(router.path).toBe("/admin/blog/new");
});

test("a writer can't change what is published", async () => {
  Object.assign(answers, { "GET /me": { id: "anna", name: "Anna", role: "writer" }, "GET /posts/p1": post({ state: "published" }) });
  await open("/p1");
  expect((await title()).disabled).toBe(true);
  expect(screen.getByRole("textbox", { name: "Text" }).getAttribute("contenteditable")).toBe("false");
  expect(screen.queryByRole("button", { name: /Save|Delete|Publish/ })).toBeNull();
});
