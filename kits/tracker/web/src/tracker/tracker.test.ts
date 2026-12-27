import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { client } from "../client/client.gen";
import { openPages, path, query, workspace } from "../workspace";
import { newStatusId, type Comment, type Project, type Status, type Task, type TaskType } from "./api";
import BoardPage from "./BoardPage.svelte";
import { catalog } from "./catalog.svelte";
import { csv, quantile } from "./csv";
import { addMonths, formatDuration, monday, parseDuration } from "./days";
import MarkdownInput from "./MarkdownInput.svelte";
import NewTask from "./NewTask.svelte";
import Picker from "./Picker.svelte";
import Planning from "./Planning.svelte";
import ProjectFields from "./ProjectFields.svelte";
import Reports from "./Reports.svelte";
import Roadmap from "./Roadmap.svelte";
import { toFilter, treeRows } from "./rows";
import SettingsStatuses from "./SettingsStatuses.svelte";
import TaskList from "./TaskList.svelte";
import TaskPage from "./TaskPage.svelte";
import Week from "./Week.svelte";

const type = (id: string, name: string, level: number, planning = false) => ({ id, name, level, planning, color: "" }) as TaskType;
const types = [type("epic", "Epic", 2, true), type("task", "Task", 3)];
const statuses: Status[] = [
  { id: "todo", name: "To do", category: "todo" },
  { id: "doing", name: "Doing", category: "in_progress" },
  { id: "done", name: "Done", category: "done" },
];
const project = { id: "p1", key: "BE", name: "Backend", estimates: "points", worklogs: true, private: false, archived: false } as Project;
const task = (n: number, more: Partial<Task> = {}): Task =>
  ({
    id: `t${n}`, key: `BE-${n}`, title: `Task ${n}`, projectId: "p1", typeId: "task", statusId: "todo", category: "todo", parentId: "", parentHidden: false, assigneeId: "", reporterId: "olle",
    description: "", descriptionHtml: "", estimate: 0, size: "", start: "", due: "", periodId: "", labels: [], fields: {}, blockers: 0, archived: false, version: 1,
    created: "2026-03-05T10:00:00Z", updated: "2026-03-05T10:00:00Z", progress: { total: 0, done: 0, points: 0, donePoints: 0, hidden: 0 }, ...more,
  }) as Task;
const comment = (id: string, more: Partial<Comment> = {}) => ({ id, taskId: "t1", author: "olle", body: "Hello", html: "<p>Hello</p>", created: "2026-03-05T10:00:00Z", ...more }) as Comment;

let answers: Record<string, unknown>;
let sent: { method: string; path: string; body: any }[];
const last = (method: string, part = "") => sent.filter((r) => r.method === method && r.path.includes(part)).at(-1);
const at = (address: string, component: any, props = {}) => {
  history.replaceState(null, "", `/app/${address}`);
  openPages([{ path: address.split("?")[0], load: async () => ({ default: component }) }]);
  return render(component, props);
};

beforeEach(async () => {
  sent = [];
  answers = {
    "GET /types": types,
    "GET /statuses": statuses,
    "GET /projects": [project],
    "GET /sizes": [{ id: "M", value: 3 }],
    "GET /people": [{ id: "olle", name: "Olle Berg" }, { id: "tove", name: "Tove Lind" }],
    "GET /labels": [],
    "GET /periods": [],
    "GET /field-groups": [],
    "GET /projects/p1/fields": [],
    "POST /tasks/query": [task(1), task(2)],
    "GET /tasks/BE-1": task(1),
    "GET /tasks/t1/history": [{ seq: 1, field: "status", old: "todo", new: "doing", actor: "olle", time: "2026-03-05T11:00:00Z" }],
    "GET /tasks/t1/comments": [comment("c1"), comment("c2", { parentId: "c1", html: "<p>A reply</p>" })],
    "GET /tasks/t1/watchers": { watchers: ["olle"] },
    "GET /tasks/t1/links": { links: [], hidden: 0 },
    "GET /tasks/t2/links": { links: [], hidden: 0 },
    "GET /tasks/t1/remote-links": [],
    "GET /tasks/t1/attachments": [],
    "GET /tasks/t1/worklogs/total": { minutes: 0 },
  };
  client.setConfig({
    baseUrl: window.location.origin,
    fetch: async (input) => {
      const request = input as Request;
      const { pathname, search } = new URL(request.url);
      const place = pathname.replace("/api/tracker", "");
      const body = request.method === "GET" ? "" : await request.text();
      sent.push({ method: request.method, path: place + search, body: body && JSON.parse(body) });
      if (place.startsWith("/prefs/")) return Response.json({ prefs: null });
      const answer = answers[`${request.method} ${place}`];
      return answer === undefined ? Response.json({ detail: "No." }, { status: 404 }) : Response.json(answer);
    },
  });
  workspace.me = { id: "olle", name: "Olle Berg", email: "", language: "en", chosenLanguage: "", companyLanguage: "", languages: ["en", "sv"], theme: "", assists: false, automates: false, permissions: ["tracker.task.view", "tracker.admin", "tracker.project.create"], company: { id: "a", name: "A", base: "" }, companies: [] };
  await catalog.reload();
});

describe("days and durations", () => {
  it.each([["90m", 90], ["1.5h", 90], ["1,5 h", 90], ["1h 30m", 90], ["1 h 30 min", 90], ["1:30", 90], ["2", 120], ["", 0], ["soon", null], ["1:75", null]])("reads %s", (text, minutes) => expect(parseDuration(text)).toBe(minutes));
  it("writes what it reads", () => expect([0, 45, 60, 465].map(formatDuration)).toEqual(["", "45 min", "1 h", "7 h 45 min"]));
  it("finds weeks and months", () => {
    expect(monday("2026-12-27")).toBe("2026-12-21");
    expect(monday("2026-12-21")).toBe("2026-12-21");
    expect(addMonths("2026-11-30", 3)).toBe("2027-02-01");
  });
});

test("a new status never takes the id of another", () => {
  expect(newStatusId("Väntar på kund", statuses)).toBe("vantar-pa-kund");
  expect(newStatusId("Done", statuses)).not.toBe("done");
});

test("a list's filters are those in its address", () => {
  expect(toFilter(new URLSearchParams("project=p1&mine=1&q=%20pay%20"), "olle")).toEqual({
    op: "and",
    children: [{ field: "project", values: ["p1"] }, { field: "assignee", values: ["olle"] }, { field: "text", values: ["pay"] }],
  });
});

test("a tree keeps what is above a match, and hides what is under a folded task", () => {
  const [epic, one, two] = [task(9, { typeId: "epic" }), task(1, { parentId: "t9" }), task(2)];
  const row = (folded: string[]) => treeRows([one, two], [epic], new Set(folded)).map((r) => [r.task.key, r.depth, r.context]);
  expect(row([])).toEqual([["BE-9", 0, true], ["BE-1", 1, false], ["BE-2", 0, false]]);
  expect(row(["t9"])).toEqual([["BE-9", 0, true], ["BE-2", 0, false]]);
});

test("a CSV file is quoted, and never runs as a formula", () => {
  expect(csv([["a,b", 'say "hi"', "=1+1", -3]])).toBe('"a,b","say ""hi""",\'=1+1,-3\n');
  expect([quantile([], 0.5), quantile([5, 1, 3], 0.5)]).toEqual([0, 3]);
});

describe("the list", () => {
  it("opens a task beside it and keeps the filters", async () => {
    at("tracker/tasks?project=p1", TaskList);
    const link = await screen.findByRole("link", { name: "Task 1" });
    expect(link.getAttribute("href")).toBe("/app/tracker/tasks?project=p1&task=BE-1");
    expect(last("POST")!.body.filter).toEqual({ op: "and", children: [{ field: "project", values: ["p1"] }] });
  });

  it("goes between tasks with j and k, and selects with x", async () => {
    at("tracker/tasks", TaskList);
    const first = await screen.findByRole("link", { name: "Task 1" });
    await fireEvent.keyDown(document.body, { key: "j" });
    expect(document.activeElement).toBe(first);
    await fireEvent.keyDown(first, { key: "j" });
    const second = screen.getByRole("link", { name: "Task 2" });
    expect(document.activeElement).toBe(second);
    await fireEvent.keyDown(second, { key: "x" });
    expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "Select BE-2" }).checked).toBe(true);
  });

  it("sets the status of the selected ones, with a way back", async () => {
    Object.assign(answers, { "PATCH /tasks/t1": task(1), "PATCH /tasks/t2": task(2) });
    at("tracker/tasks", TaskList);
    await fireEvent.click(await screen.findByRole("checkbox", { name: "Select all" }));
    await fireEvent.keyDown(document.body, { key: "s" });
    await fireEvent.click(await screen.findByRole("option", { name: "Doing", hidden: true }));
    await waitFor(() => expect(sent.filter((r) => r.method === "PATCH").map((r) => [r.path, r.body])).toEqual([["/tasks/t1", { statusId: "doing" }], ["/tasks/t2", { statusId: "doing" }]]));
  });

  it("adds a task from one line", async () => {
    answers["POST /tasks"] = task(3);
    at("tracker/tasks", TaskList);
    const title = await screen.findByRole("textbox", { name: "New task's title" });
    await fireEvent.input(title, { target: { value: " Pay " } });
    await fireEvent.submit(title.closest("form")!);
    await waitFor(() => expect(last("POST", "/tasks")).toBeTruthy());
    expect(sent.find((r) => r.method === "POST" && r.path === "/tasks")!.body).toEqual({ projectId: "p1", typeId: "task", title: "Pay" });
  });
});

describe("a task", () => {
  it("shows its history and its comments with their replies", async () => {
    at("tracker/tasks/BE-1", TaskPage, { key: "be-1" });
    const activity = await screen.findByRole("list", { name: "Activity" });
    expect(await within(activity).findByText(/changed the status from To do to Doing/)).toBeTruthy();
    expect(within(within(activity).getByRole("list", { name: "Replies" })).getByText("A reply")).toBeTruthy();
  });

  it("is given to somebody", async () => {
    answers["PATCH /tasks/t1"] = task(1, { assigneeId: "tove" });
    at("tracker/tasks/BE-1", TaskPage, { key: "BE-1" });
    await fireEvent.click(await screen.findByRole("button", { name: /Nobody/ }));
    await fireEvent.click(await screen.findByRole("option", { name: /Tove Lind/, hidden: true }));
    await waitFor(() => expect(last("PATCH")?.body).toEqual({ assigneeId: "tove" }));
  });

  it("keeps what was written when a comment can't be saved", async () => {
    at("tracker/tasks/BE-1", TaskPage, { key: "BE-1" });
    await fireEvent.click(await screen.findByRole("button", { name: "Write a comment…" }));
    const text = screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Write a comment…" });
    await fireEvent.input(text, { target: { value: "Ready" } });
    delete answers["POST /tasks/t1/comments"];
    await fireEvent.keyDown(text, { key: "Enter", ctrlKey: true });
    expect(await screen.findByText("No.")).toBeTruthy();
    expect(text.value).toBe("Ready");
  });

  it("says so when it doesn't exist", async () => {
    client.setConfig({ fetch: async () => Response.json({ detail: "tracker: not found" }, { status: 404 }) });
    at("tracker/tasks/BE-7", TaskPage, { key: "BE-7" });
    expect(await screen.findByText("BE-7 doesn't exist")).toBeTruthy();
  });
});

test("a name after @ is mentioned", async () => {
  render(MarkdownInput, { label: "Text" });
  const box = screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Text" });
  await fireEvent.input(box, { target: { value: "Ask @to" } });
  await screen.findByRole("option", { name: /Tove Lind/, hidden: true });
  await fireEvent.keyDown(box, { key: "ArrowDown" });
  await fireEvent.keyDown(box, { key: "Enter" });
  await waitFor(() => expect(box.value).toBe("Ask @[Tove Lind](user:tove) "));
});

test("Enter before the search has answered picks what it finds", async () => {
  const onpick = vi.fn();
  render(Picker, { label: "Who", button: "Who?", search: async (text: string) => [{ id: text || "all", label: text || "all" }], onpick });
  await fireEvent.click(screen.getByRole("button", { name: "Who?" }));
  const field = await screen.findByRole("combobox", { name: "Who", hidden: true });
  await fireEvent.input(field, { target: { value: "to" } });
  await fireEvent.keyDown(field, { key: "Enter" });
  expect(onpick).not.toHaveBeenCalled();
  await waitFor(() => expect(onpick).toHaveBeenCalledWith({ id: "to", label: "to" }));
});

describe("a board", () => {
  const board = { id: "b1", projectId: "p1", name: "Backend", filter: { field: "project", values: ["p1"] }, doneDays: 14, groupBy: "", columns: statuses.map((s) => ({ name: s.name, statuses: [s.id] })) };
  beforeEach(() => {
    answers["GET /boards/b1/view"] = { board, seq: 4, columns: statuses.map((s) => ({ name: s.name, statuses: [s.id], cards: s.id === "todo" ? [task(1)] : [] })) };
  });

  it("moves a card at once, and saves its status", async () => {
    answers["PATCH /tasks/t1"] = task(1, { statusId: "doing", category: "in_progress", version: 2 });
    at("tracker/boards/b1", BoardPage, { id: "b1" });
    await fireEvent.dragStart(await screen.findByRole("link", { name: /Task 1/ }));
    await fireEvent.drop(screen.getByRole("list", { name: /^Doing/ }));
    expect(within(screen.getByRole("list", { name: /^Doing/ })).getByRole("link")).toBeTruthy();
    await waitFor(() => expect(last("PATCH")?.body).toEqual({ statusId: "doing" }));
  });

  it("puts it back when the server says no", async () => {
    at("tracker/boards/b1", BoardPage, { id: "b1" });
    await fireEvent.dragStart(await screen.findByRole("link", { name: /Task 1/ }));
    await fireEvent.drop(screen.getByRole("list", { name: /^Doing/ }));
    await waitFor(() => expect(within(screen.getByRole("list", { name: /^To do/ })).getByRole("link")).toBeTruthy());
  });
});

test("a new task is made and opened beside the list", async () => {
  answers["POST /tasks"] = task(3);
  const onclose = vi.fn();
  at("tracker/tasks", NewTask, { onclose });
  await fireEvent.input(await screen.findByRole("textbox", { name: "Title" }), { target: { value: "Pay" } });
  await fireEvent.click(screen.getByRole("button", { name: "Create task" }));
  await waitFor(() => expect(onclose).toHaveBeenCalled());
  expect(last("POST")!.body).toMatchObject({ projectId: "p1", typeId: "task", statusId: "todo", title: "Pay" });
  await waitFor(() => expect([path(), query().get("task")]).toEqual(["tracker/tasks", "BE-3"]));
});

test("a task is planned from the backlog", async () => {
  const period = { id: "q1", name: "Q1", start: "2020-01-01", end: "2099-12-31", started: "" };
  Object.assign(answers, { "GET /periods": [period], "GET /periods/q1/plan": { period, projects: [], tasks: [], late: [] }, "PATCH /tasks/t1": task(1) });
  at("tracker/planning", Planning);
  await fireEvent.click(await screen.findByRole("button", { name: "Add BE-1 to Q1" }));
  await waitFor(() => expect(last("PATCH")).toMatchObject({ path: "/tasks/t1", body: { periodId: "q1" } }));
});

test("the roadmap says when a task is, and which blocks which", async () => {
  const month = new Date().toISOString().slice(0, 7);
  answers["POST /tasks/query"] = [task(1, { typeId: "epic", start: `${month}-02`, due: `${month}-20` }), task(2, { typeId: "epic", start: `${month}-10`, due: `${month}-25` })];
  answers["GET /tasks/t1/links"] = { links: [{ kind: "blocks", taskId: "t2" }], hidden: 0 };
  at("tracker/roadmap", Roadmap);
  expect(await screen.findByRole("img", { name: /^BE-1 Task 1: 2 / })).toBeTruthy();
  expect(await screen.findByText("BE-1 blocks BE-2.")).toBeTruthy();
});

test("time is logged in a cell, and what it can't read is marked", async () => {
  answers["GET /worklogs/mine"] = [];
  answers["PUT /worklogs"] = {};
  at("tracker/week", Week);
  const [cell] = await screen.findAllByRole<HTMLInputElement>("textbox", { name: /^Backend, No epic, Mon/ });
  await fireEvent.input(cell, { target: { value: "soon" } });
  await fireEvent.blur(cell);
  expect(cell.getAttribute("aria-invalid")).toBe("true");
  await fireEvent.input(cell, { target: { value: "1:30" } });
  await fireEvent.blur(cell);
  await waitFor(() => expect(last("PUT", "/worklogs")?.body).toMatchObject({ projectId: "p1", minutes: 90 }));
});

test("a report counts without the planning types until told otherwise", async () => {
  answers["POST /reports/flow"] = [{ day: "2026-03-05", count: { done: 2, todo: 3 }, points: {} }];
  at("tracker/reports", Reports);
  await waitFor(() => expect(last("POST", "/reports/flow")).toBeTruthy());
  expect(last("POST")!.body.filter.children).toEqual([{ op: "not", children: [{ field: "type", values: ["epic"] }] }]);
  await fireEvent.click(screen.getByRole("checkbox", { name: "Without planning types" }));
  await waitFor(() => expect(last("POST")!.body.filter.children ?? []).toEqual([]));
});

test("a field gets its options one per line", async () => {
  answers["POST /projects/p1/fields"] = {};
  render(ProjectFields, { project });
  await fireEvent.click(await screen.findByRole("button", { name: "New field" }));
  await fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Where" } });
  await fireEvent.change(screen.getByLabelText("Kind"), { target: { value: "select" } });
  await fireEvent.input(await screen.findByLabelText("Options"), { target: { value: "Test\n Live \n" } });
  await fireEvent.click(screen.getByRole("button", { name: "Add field" }));
  await waitFor(() => expect(last("POST")?.body).toMatchObject({ name: "Where", kind: "select", options: ["Test", "Live"] }));
});

test("a status is renamed where it stands, and keeps its old name when that fails", async () => {
  render(SettingsStatuses);
  const name = screen.getByRole<HTMLInputElement>("textbox", { name: "Name of Doing" });
  await fireEvent.input(name, { target: { value: "Building" } });
  await fireEvent.focusOut(name);
  await waitFor(() => expect(last("PUT")).toMatchObject({ path: "/statuses/doing", body: { name: "Building", category: "in_progress" } }));
  await waitFor(() => expect(name.value).toBe("Doing"));
});
