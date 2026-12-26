import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { client } from "../client/client.gen";
import { openPages, workspace, type Member } from "../workspace";
import CustomerDialog from "./CustomerDialog.svelte";
import CustomerFacts from "./CustomerFacts.svelte";
import Import from "./Import.svelte";
import List from "./List.svelte";
import type { Customer } from "./api";

const customer: Customer = {
  id: "c1", kind: "company", name: "Nordan AB", number: "", vatNumber: "", email: "info@example.com", phone: "08-123 45", website: "", address: "Storgatan 1", postcode: "111 22", city: "Umeå", country: "SE", language: "", owner: "olle",
  tags: ["big"], values: { f1: "40" }, contacts: [], archived: false, created: "2026-03-05T10:00:00Z", updated: "2026-03-05T10:00:00Z", version: 3,
};
const member: Member = { id: "olle", name: "Olle Berg", role: "owner" };
let answers: Record<string, unknown>;
let sent: { method: string; path: string; body: any }[];

beforeEach(() => {
  sent = [];
  answers = { "GET /api/customers": { customers: [customer], total: 120 }, "GET /api/customers/tags": ["big"], "GET /api/customers/fields": [{ id: "f1", name: "Staff", kind: "number", choices: [] }], "GET /api/workspace/members": [member], "GET /api/customers/like": [] };
  client.setConfig({
    baseUrl: window.location.origin,
    fetch: async (input) => {
      const request = input as Request;
      const { pathname, search } = new URL(request.url);
      sent.push({ method: request.method, path: pathname + search, body: request.method === "GET" ? undefined : await request.json() });
      const answer = answers[`${request.method} ${pathname}`];
      return answer === undefined ? Response.json({ detail: "No." }, { status: 404 }) : Response.json(answer);
    },
  });
  workspace.me = { id: "olle", name: "Olle Berg", email: "", language: "en", chosenLanguage: "", companyLanguage: "", languages: ["en", "sv"], theme: "", assists: false, automates: false, permissions: ["customers.view", "customers.edit"], company: { id: "a", name: "A", base: "" }, companies: [] };
  history.replaceState(null, "", "/app/customers");
  openPages([{ path: "customers", load: async () => ({ default: List }) }]);
});

test("the list keeps its filter in the address, and starts it from the first page", async () => {
  history.replaceState(null, "", "/app/customers?from=50");
  openPages([{ path: "customers", load: async () => ({ default: List }) }]);
  render(List);
  expect((await screen.findByRole("link", { name: "Nordan AB" })).getAttribute("href")).toBe("/app/customers/c1");
  expect(screen.getByText("120 customers")).toBeTruthy();
  await fireEvent.click(screen.getByRole("radio", { name: "Persons" }));
  await waitFor(() => expect(window.location.search).toBe("?kind=person"));
  await waitFor(() => expect(sent.at(-1)!.path).toContain("kind=person"));
});

test("a customer is changed from the version that was read, without what isn't on the form", async () => {
  answers["PUT /api/customers/c1"] = {};
  const onclose = vi.fn();
  render(CustomerDialog, { customer: { ...customer, number: "556000-0000" }, onclose });
  await fireEvent.input(await screen.findByLabelText("Name"), { target: { value: "Nordan Bygg AB" } });
  await fireEvent.click(screen.getByRole("radio", { name: "Person" }));
  await fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onclose).toHaveBeenCalled());
  expect(sent.find((r) => r.method === "PUT")!.body).toMatchObject({ name: "Nordan Bygg AB", kind: "person", number: "", version: 3, values: { f1: "40" }, tags: ["big"] });
});

test("tells of a customer that looks the same", async () => {
  answers["GET /api/customers/like"] = [{ id: "c1", name: "Nordan AB", city: "", archived: true }];
  render(CustomerDialog, { onclose: () => {} });
  await fireEvent.input(await screen.findByLabelText("Name"), { target: { value: "Nordan" } });
  expect((await screen.findByRole("link", { name: "Nordan AB" })).parentElement!.textContent).toContain("(archived)");
});

test("facts leave out what isn't known", async () => {
  render(CustomerFacts, { customer });
  expect(await screen.findByText("Staff")).toBeTruthy();
  expect(screen.getByRole("link", { name: "08-123 45" }).getAttribute("href")).toBe("tel:0812345");
  expect(screen.queryByText("Website")).toBeNull();
});

test("a file is tried before it is imported", async () => {
  answers["POST /api/customers/import/columns"] = { rows: 2, places: ["name", "email"], columns: [{ name: "Namn", example: "Nya AB", to: "name" }, { name: "Kontakt", example: "", to: "" }] };
  answers["POST /api/customers/import"] = { added: 1, duplicates: 0, problems: 1, rows: [{ row: 3, name: "", problem: "No name.", same: "" }] };
  const { container } = render(Import);
  const file = new File(["Namn;Kontakt\nNya AB;x\n;y"], "k.csv", { type: "text/csv" });
  await fireEvent.change(container.querySelector("input[type=file]")!, { target: { files: [file] } });
  const second = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Where Kontakt goes" });
  // A place takes one column.
  await fireEvent.change(second, { target: { selectedIndex: 1 } });
  expect(screen.getByRole<HTMLSelectElement>("combobox", { name: "Where Namn goes" }).selectedIndex).toBe(0);
  await fireEvent.click(screen.getByRole("button", { name: "Next" }));
  expect(await screen.findByText("No name.")).toBeTruthy();
  expect(sent.at(-1)!.body).toMatchObject({ to: ["", "name"], try: true });
  await fireEvent.click(screen.getByRole("button", { name: "Import 1 customer" }));
  expect(await screen.findByText("1 customer was added.")).toBeTruthy();
  expect(sent.at(-1)!.body).toMatchObject({ try: false });
});
