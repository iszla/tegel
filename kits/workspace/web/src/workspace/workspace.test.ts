import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import Bell from "@lucide/svelte/icons/bell";
import { client } from "../client/client.gen";
import type { Area } from "./area";
import type { AutomationForm, AutomationRule } from "./api";
import { words } from "./automations";
import { browserLanguage, msg, showLanguage, t } from "./language.svelte";
import AmountInput from "./AmountInput.svelte";
import Workspace from "./Workspace.svelte";

const me = {
  id: "olle", name: "Olle Berg", email: "", language: "sv", chosenLanguage: "sv", companyLanguage: "", languages: ["en", "sv"], theme: "", assists: false, automates: true,
  permissions: ["customers.view"], company: { id: "acme", name: "Acme", base: "" }, companies: [{ id: "acme", name: "Acme", base: "" }, { id: "beta", name: "Beta", base: "/beta" }],
};
/** What the server answers, by the end of the address. A number is a refusal. */
let answers: Record<string, unknown>;
const asked: string[] = [];

beforeEach(() => {
  answers = { "workspace/me": me, "workspace/signin": { url: "" }, "inbox/unread": { unread: 2 }, "workspace/inbox": { unread: 2, next: "", notices: [{ id: "1", kind: "workspace.automation_message", title: "Ring kunden", text: "", actor: "", at: new Date().toISOString(), count: 1, path: "customers/1", unread: true }] } };
  asked.length = 0;
  vi.stubGlobal("fetch", async (input: Request | string, init?: RequestInit) => {
    const request = typeof input === "string" ? new Request(new URL(input, window.location.href), init) : input;
    const { pathname } = new URL(request.url);
    if (pathname.endsWith("/live")) return new Promise(() => {});
    asked.push(`${request.method} ${pathname}`);
    const answer = Object.entries(answers).find(([end]) => pathname.endsWith(end))?.[1] ?? 404;
    return typeof answer === "number" ? Response.json({ detail: "No." }, { status: answer }) : Response.json(answer);
  });
  history.replaceState(null, "", "/app");
  // Outside a browser, an address has to be whole.
  client.setConfig({ baseUrl: window.location.origin });
});
afterEach(() => vi.unstubAllGlobals());

const customers: Area = {
  id: "customers",
  messages: async () => ({ messages: {} }),
  menu: [{ path: "customers", label: msg("Customers"), icon: Bell, perm: "customers.view" }, { path: "secret", label: msg("Secret"), icon: Bell, perm: "secret.view" }],
  pages: [{ path: "customers", perm: "customers.view", load: () => import("./Home.svelte") }, { path: "secret", perm: "secret.view", load: () => import("./Home.svelte") }],
};

test("shows what the member may see, in their language", async () => {
  render(Workspace, { areas: [customers] });
  const menu = within((await screen.findAllByRole("navigation"))[0]);
  expect(menu.getByRole("link", { name: "Hem" }).getAttribute("href")).toBe("/app");
  expect(menu.getByRole("link", { name: "Customers" }).getAttribute("href")).toBe("/app/customers");
  expect(menu.queryByRole("link", { name: "Secret" })).toBeNull();
  await waitFor(() => expect(document.title).toBe("Hem · Acme"));
  await fireEvent.click(screen.getAllByRole("button", { name: "Acme, byt företag" })[0]);
  expect(screen.getByRole("menuitem", { name: "Beta" }).getAttribute("href")).toBe("/beta/app");
});

test("shows notifications when the bell is pressed", async () => {
  render(Workspace, { areas: [customers] });
  await fireEvent.click(await screen.findByRole("button", { name: /^Notiser, 2/ }));
  expect((await screen.findByRole("link", { name: /Ring kunden/ })).getAttribute("href")).toBe("/app/customers/1");
});

test("a page that isn't allowed doesn't exist", async () => {
  history.replaceState(null, "", "/app/secret");
  render(Workspace, { areas: [customers] });
  expect(await screen.findByText("Sidan finns inte")).toBeTruthy();
});

test("asks for a name and password, and then shows the workspace", async () => {
  answers["workspace/me"] = 401;
  answers["auth/login"] = {};
  render(Workspace, { areas: [] });
  await fireEvent.input(await screen.findByLabelText("Username"), { target: { value: "olle" } });
  await fireEvent.input(screen.getByLabelText("Password"), { target: { value: "hemligt" } });
  answers["workspace/me"] = me;
  await fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect((await screen.findAllByRole("link", { name: "Hem" })).length).toBeGreaterThan(0);
  expect(asked).toContain("POST /auth/login");
});

test("tells somebody who isn't a member", async () => {
  answers["workspace/me"] = 403;
  render(Workspace, { areas: [] });
  expect(await screen.findByText("You aren't a member of this company")).toBeTruthy();
});

test("texts change with the language, and are English where there is none", async () => {
  expect(browserLanguage()).toBe("en");
  await showLanguage("sv", [(lang) => import(`./locales/${lang}.po`)]);
  expect(t("Hello, {name}", { name: "Olle" })).toBe("Hej, Olle");
  expect(t("{n, plural, one {# day} other {# days}}", { n: 2 })).toBe("2 dagar");
  expect(t("Nobody has translated {n, plural, one {# thing} other {# things}}", { n: 1 })).toBe("Nobody has translated 1 thing");
  await showLanguage("en", []);
  expect(t("Hello, {name}", { name: "Olle" })).toBe("Hello, Olle");
});

test("puts an automation into words", async () => {
  await showLanguage("en", []);
  const field = { id: "value", kind: "money", label: "Value", long: false, ops: ["over"], options: [], ref: "", required: false } as const;
  const form = { events: [{ id: "won", label: "A deal is won", subject: "deal" }], actions: [{ id: "tell", label: "Tell somebody", params: [], subjects: [] }], ideas: [], subjects: [{ id: "deal", label: "Deals", about: [], fields: [{ ...field, ops: ["over"], options: [] }] }] } as AutomationForm;
  const rule: AutomationRule = { name: "", event: "won", enabled: true, version: 0, waitMs: 2 * 86_400_000, conditions: [{ field: "value", op: "over", value: "1000000" }], actions: [{ type: "tell", params: {} }] };
  expect(words(form, rule, () => "")).toBe("When a deal is won, if value is over 10,000, wait 2 days, check again and then tell somebody.");
});

test("an amount is kept in the smallest unit", async () => {
  await showLanguage("sv", []);
  const onchange = vi.fn();
  render(AmountInput, { value: 1_250_050, onchange, "aria-label": "Belopp" });
  const input = screen.getByRole<HTMLInputElement>("textbox", { name: "Belopp" });
  expect(input.value.replace(/\s/g, " ")).toBe("12 500,50");
  await fireEvent.input(input, { target: { value: "99,5" } });
  expect(onchange).toHaveBeenLastCalledWith(9950);
  await fireEvent.input(input, { target: { value: "mycket" } });
  expect(onchange).toHaveBeenLastCalledWith(undefined);
  expect(input.getAttribute("aria-invalid")).toBe("true");
});
