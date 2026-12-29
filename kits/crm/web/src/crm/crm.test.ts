import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { client } from "../client/client.gen";
import { isoDay, openPages, workspace, type Member } from "../workspace";
import type { Customer } from "../customers";
import type { Deal, Entry, FollowUp } from "./api";
import { forgetSetup } from "./api";
import DealBody from "./DealBody.svelte";
import DealDialog from "./DealDialog.svelte";
import Deals from "./Deals.svelte";
import EmailDialog from "./EmailDialog.svelte";
import FollowUps from "./FollowUps.svelte";
import History from "./History.svelte";
import Reports from "./Reports.svelte";
import Stages from "./Stages.svelte";
import Webhooks from "./Webhooks.svelte";
import Write from "./Write.svelte";

const deal: Deal = {
  id: "d1", name: "New windows", customer: "c1", customerName: "Nordan AB", stage: "s1", status: "open", reason: "", owner: "olle", value: 1250000, currency: "SEK",
  closes: "", created: "2026-03-05T10:00:00Z", updated: "2026-03-05T10:00:00Z", more: 0, version: 4,
};
const stages = [{ id: "s1", name: "Offer", probability: 40 }, { id: "s2", name: "Deciding", probability: 80 }];
const followUp = (id: string, days: number): FollowUp => ({ id, what: `Call ${id}`, due: isoDay(days), person: "olle", customer: "c1", customerName: "Nordan AB", deal: "", dealName: "" });
const entry: Entry = { id: "e1", kind: "note", author: "olle", at: "2026-03-05T10:00:00Z", text: "Likes blue.", customer: "c1", customerName: "Nordan AB", contact: "", deal: "d1", dealName: "New windows", data: {}, files: [], mail: "" };
const member: Member = { id: "olle", name: "Olle Berg", role: "owner" };
let answers: Record<string, unknown>;
let sent: { method: string; path: string; body: any }[];

const at = (address: string, component: any) => {
  history.replaceState(null, "", `/app/${address}`);
  openPages([{ path: address.split("?")[0], load: async () => ({ default: component }) }]);
  return render(component);
};
const last = (method: string) => sent.filter((r) => r.method === method).at(-1);

beforeEach(() => {
  sent = [];
  forgetSetup();
  answers = {
    "GET /api/crm/setup": { currency: "SEK", mail: true, reasons: ["price", "other"], stages },
    "GET /api/crm/board": { deals: [deal], stages, won: 2, lost: 1 },
    "GET /api/crm/followups": [],
    "GET /api/crm/entries": { entries: [entry], next: "" },
    "GET /api/workspace/members": [member],
  };
  client.setConfig({
    baseUrl: window.location.origin,
    fetch: async (input) => {
      const request = input as Request;
      const { pathname, search } = new URL(request.url);
      const body = request.method === "GET" ? "" : await request.text();
      sent.push({ method: request.method, path: pathname + search, body: body && JSON.parse(body) });
      const answer = answers[`${request.method} ${pathname}`];
      return answer === undefined ? Response.json({ detail: "No." }, { status: 404 }) : Response.json(answer);
    },
  });
  workspace.me = { id: "olle", name: "Olle Berg", email: "", language: "en", chosenLanguage: "", companyLanguage: "", languages: ["en", "sv"], theme: "", assists: false, automates: false, permissions: ["crm.view", "crm.edit", "workspace.admin"], company: { id: "a", name: "A", base: "" }, companies: [] };
});

test("the board uses all of the window, and the list doesn't", async () => {
  const board = at("deals", Deals);
  await screen.findByRole("link", { name: /New windows/ });
  expect(document.querySelector("[data-full-width]")).toBeTruthy();
  board.unmount();
  at("deals?list=1", Deals);
  await screen.findByRole("heading", { name: "Deals" });
  expect(document.querySelector("[data-full-width]")).toBeNull();
});

test("the board keeps its filter in the links to its deals", async () => {
  at("deals?mine=1", Deals);
  const card = await screen.findByRole("link", { name: /New windows/ });
  expect(card.getAttribute("href")).toBe("/app/deals?mine=1&deal=d1");
  expect(card.textContent).toContain("Nothing planned");
  expect(sent.find((r) => r.path.startsWith("/api/crm/board"))!.path).toContain("owner=olle");
});

test("a deal dropped in another stage is there at once, and back when the server says no", async () => {
  at("deals", Deals);
  await fireEvent.dragStart(await screen.findByRole("link", { name: /New windows/ }));
  await fireEvent.drop(screen.getByRole("list", { name: /^Deciding/ }));
  expect(within(screen.getByRole("list", { name: /^Deciding/ })).getByRole("link")).toBeTruthy();
  await waitFor(() => expect(within(screen.getByRole("list", { name: /^Offer/ })).getByRole("link")).toBeTruthy());
  expect(last("POST")!.body).toEqual({ status: "open", stage: "s2" });
});

test("a deal dropped on Lost asks why", async () => {
  answers["POST /api/crm/deals/d1/move"] = {};
  at("deals", Deals);
  await fireEvent.dragStart(await screen.findByRole("link", { name: /New windows/ }));
  await fireEvent.drop(screen.getByText("Lost"));
  await fireEvent.click(await screen.findByRole("radio", { name: "The price", hidden: true }));
  await fireEvent.click(screen.getByRole("button", { name: "Mark as lost" }));
  await waitFor(() => expect(last("POST")?.body).toEqual({ status: "lost", reason: "price" }));
});

test("a deal is changed from the version that was read, with its value in öre", async () => {
  answers["PUT /api/crm/deals/d1"] = {};
  const onclose = vi.fn();
  render(DealDialog, { deal, onclose });
  const value = await screen.findByLabelText<HTMLInputElement>("Value without VAT");
  await fireEvent.input(value, { target: { value: "lots" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText("Write the value as a number, such as 12 500.")).toBeTruthy();
  await fireEvent.input(value, { target: { value: "13 000,50" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onclose).toHaveBeenCalled());
  expect(last("PUT")!.body).toMatchObject({ name: "New windows", value: 1300050, currency: "SEK", version: 4 });
});

test("a lost deal says why, and can be opened in the stage it had", async () => {
  answers["POST /api/crm/deals/d1/move"] = {};
  const changed = vi.fn(async () => {});
  render(DealBody, { deal: { ...deal, status: "lost", reason: "price", closed: "2026-04-01T08:00:00Z", stage: "s2" }, changed, ondeleted: () => {} });
  expect(await screen.findByText(/Lost 1 April 2026: The price/)).toBeTruthy();
  await fireEvent.click(await screen.findByRole("button", { name: "Open again" }));
  await waitFor(() => expect(changed).toHaveBeenCalled());
  expect(last("POST")!.body).toEqual({ status: "open", stage: "s2" });
});

test("follow-ups are grouped by when they are due, and ticked off", async () => {
  answers["GET /api/crm/followups"] = [followUp("a", -3), followUp("b", 0), followUp("c", 9)];
  at("followups", FollowUps);
  expect(await screen.findByText("3 to do")).toBeTruthy();
  expect(within(screen.getByRole("list", { name: "Late" })).getByText("Call a")).toBeTruthy();
  expect(within(screen.getByRole("list", { name: "Today" })).getByText("Call b")).toBeTruthy();
  await fireEvent.click(screen.getByRole("checkbox", { name: "Done: Call b" }));
  await waitFor(() => expect(sent.some((r) => r.path.includes("/followups/b") && r.body?.done === true)).toBe(true));
});

test("the timeline says who did what, with a menu for what the reader may change", async () => {
  answers["GET /api/crm/entries"] = { entries: [entry, { ...entry, id: "e2", kind: "change", text: "", data: { what: "stage", deal: "New windows", from: "Offer", to: "Deciding" } }], next: "" };
  render(History, { customer: "c1" });
  await waitFor(() => expect(screen.getAllByText("Olle Berg")).toHaveLength(2));
  const [note, change] = within(screen.getByRole("list", { name: "Timeline" })).getAllByRole("listitem");
  expect(note.textContent).toContain("Olle Berg wrote");
  expect(within(note).getByRole("button", { name: "More" })).toBeTruthy();
  expect(change.textContent).toContain("Olle Berg moved New windows from Offer to Deciding");
  expect(within(change).queryByRole("button")).toBeNull();
});

test("a longer timeline is fetched in larger pages, then from where it ended", async () => {
  answers["GET /api/crm/entries"] = { entries: [entry], next: "cursor" };
  render(History, { customer: "c1" });
  for (const limit of ["limit=60", "limit=100"]) {
    await fireEvent.click(await screen.findByRole("button", { name: "Show more" }));
    await waitFor(() => expect(last("GET")!.path).toContain(limit));
    await waitFor(() => expect(screen.getByRole("button", { name: "Show more" }).getAttribute("aria-busy")).not.toBe("true"));
  }
  answers["GET /api/crm/entries"] = { entries: [{ ...entry, id: "e9", text: "The first note." }], next: "" };
  await fireEvent.click(screen.getByRole("button", { name: "Show more" }));
  expect(await screen.findByText("The first note.")).toBeTruthy();
  expect(last("GET")!.path).toContain("after=cursor");
  expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
});

test("a call is written with Ctrl+Enter, and the form is empty after", async () => {
  answers["POST /api/crm/entries"] = {};
  const onsaved = vi.fn(async () => {});
  render(Write, { customer: "c1", deal: "d1", onsaved });
  await fireEvent.click(screen.getByRole("radio", { name: "Call" }));
  const text = screen.getByLabelText<HTMLTextAreaElement>("What was said?");
  await fireEvent.input(text, { target: { value: "Yes." } });
  await fireEvent.keyDown(text, { key: "Enter", ctrlKey: true });
  await waitFor(() => expect(onsaved).toHaveBeenCalled());
  expect(last("POST")!.body).toMatchObject({ customer: "c1", deal: "d1", kind: "call", text: "Yes." });
  expect(text.value).toBe("");
});

test("a template greets the contact person by first name", async () => {
  answers["GET /api/crm/templates"] = [{ id: "t1", name: "Hello", texts: { en: { subject: "To {customer}", text: "Hello {contact},\n{me}" } } }];
  answers["POST /api/crm/emails"] = {};
  const customer = { id: "c1", kind: "company", name: "Nordan AB", email: "info@example.com", language: "", contacts: [{ id: "p1", name: "Eva Ek", email: "eva@example.com", phone: "", title: "" }] } as unknown as Customer;
  render(EmailDialog, { customer, onclose: () => {} });
  const template = await screen.findByLabelText<HTMLSelectElement>("Template");
  await fireEvent.change(template, { target: { selectedIndex: 1 } });
  expect(screen.getByLabelText<HTMLInputElement>("Subject").value).toBe("To Nordan AB");
  expect(screen.getByLabelText<HTMLTextAreaElement>("Text").value).toBe("Hello Eva,\nOlle Berg");
  await fireEvent.change(screen.getByLabelText("To"), { target: { selectedIndex: 1 } });
  await fireEvent.change(template, { target: { selectedIndex: 0 } });
  await fireEvent.change(template, { target: { selectedIndex: 1 } });
  expect(screen.getByLabelText<HTMLTextAreaElement>("Text").value).toBe("Hello,\nOlle Berg");
});

test("stages are saved in their order, and a new one without an id", async () => {
  answers["PUT /api/crm/stages"] = {};
  render(Stages);
  await fireEvent.click(await screen.findByRole("button", { name: "Add a stage" }));
  await fireEvent.input(screen.getAllByLabelText("Name")[2], { target: { value: "Signing" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(last("PUT")?.body).toEqual([...stages, { id: "", name: "Signing", probability: 50 }]));
});

test("a new webhook shows its secret once", async () => {
  answers["GET /api/crm/webhooks"] = [];
  answers["POST /api/crm/webhooks"] = { secret: "example-secret" };
  render(Webhooks);
  await fireEvent.click(await screen.findByRole("button", { name: "Add a webhook" }));
  await fireEvent.input(screen.getByLabelText("Address"), { target: { value: "https://example.com/hook" } });
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByDisplayValue("example-secret")).toBeTruthy();
  expect(last("POST")!.body).toEqual({ url: "https://example.com/hook", events: ["deal.*"] });
});

test("reports say what a stage is worth", async () => {
  answers["GET /api/crm/report"] = { currency: "SEK", currencies: ["SEK"], stages: [{ ...stages[0], sum: { count: 3, value: 100000 } }], months: [], forecast: [], reasons: [] };
  at("reports", Reports);
  expect(await screen.findByText(/3 deals · 40% probable · SEK\s400 expected/)).toBeTruthy();
});
