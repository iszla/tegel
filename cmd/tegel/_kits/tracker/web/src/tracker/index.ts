// The tracker kit's part of the workspace.
import { msg } from "@lingui/core/macro";
import { AtSign, Bookmark, CalendarRange, ChartArea, Columns3, Folder, GanttChart, ListTodo, MessageSquare, SquareCheck, Unplug, UserRound } from "lucide-react";
import type { Area } from "../workspace";
import { Board } from "./Board";
import { Boards } from "./Boards";
import { NewTask } from "./CreateTask";
import { Initiatives, MyWork, NeedsBreakdown, WeekPart } from "./Home";
import { page } from "./Page";
import { Planning } from "./Planning";
import { Reports } from "./Reports";
import { Roadmap } from "./Roadmap";
import { Apps, FieldGroups, Periods, Projects, ProjectSettings, section, Sizes, Statuses } from "./Settings";
import { Side } from "./Side";
import { TaskPage } from "./TaskDetail";
import { TaskList } from "./TaskList";
import { Week } from "./Week";

const view = "tracker.task.view";
const admin = "tracker.admin";

const planning = page(Planning, { peeks: true });
const reports = page(Reports);
const settings = page(ProjectSettings);

export const tracker: Area = {
  id: "tracker",
  messages: (lang) => import(`./locales/${lang}.po`),
  label: msg`Tracker`,
  menu: [
    { path: "tracker/tasks", label: msg`Tasks`, icon: ListTodo, perm: view },
    { path: "tracker/boards", label: msg`Boards`, icon: Columns3, perm: view },
    { path: "tracker/planning", label: msg`Planning`, icon: CalendarRange, perm: view },
    { path: "tracker/roadmap", label: msg`Roadmap`, icon: GanttChart, perm: view },
    { path: "tracker/reports", label: msg`Task reports`, icon: ChartArea, perm: view },
  ],
  Side,
  pages: [
    { path: "tracker/tasks", perm: view, Page: page(TaskList, { peeks: true }) },
    { path: "tracker/tasks/:key", perm: view, Page: page(TaskPage) },
    { path: "tracker/boards", perm: view, Page: page(Boards) },
    { path: "tracker/boards/:id", perm: view, Page: page(Board, { peeks: true }) },
    { path: "tracker/week", perm: view, Page: page(Week, { peeks: true }) },
    { path: "tracker/planning", perm: view, Page: planning },
    { path: "tracker/planning/:id", perm: view, Page: planning },
    { path: "tracker/roadmap", perm: view, Page: page(Roadmap, { peeks: true }) },
    { path: "tracker/reports", perm: view, Page: reports },
    { path: "tracker/reports/:kind", perm: view, Page: reports },
    { path: "tracker/projects/:key/settings", perm: view, Page: settings },
    { path: "tracker/projects/:key/settings/:section", perm: view, Page: settings },
  ],
  create: [{ label: msg`New task`, icon: SquareCheck, perm: view, Dialog: NewTask }],
  home: [
    { place: "main", perm: view, Part: MyWork },
    { place: "main", perm: view, Part: NeedsBreakdown },
    { place: "side", perm: view, Part: Initiatives },
    { place: "side", perm: view, Part: WeekPart },
  ],
  settings: [
    { path: "projects", label: msg`Projects`, perm: "tracker.project.create", wide: true, Section: section(Projects) },
    { path: "statuses", label: msg`Task statuses`, perm: admin, wide: true, Section: section(Statuses) },
    { path: "sizes", label: msg`Task sizes`, perm: admin, wide: true, Section: section(Sizes) },
    { path: "field-groups", label: msg`Field groups`, perm: admin, wide: true, Section: section(FieldGroups) },
    { path: "periods", label: msg`Periods`, perm: admin, wide: true, Section: section(Periods) },
    { path: "apps", label: msg`Apps and webhooks`, perm: admin, wide: true, Section: section(Apps) },
  ],
  kinds: {
    task: { label: msg`Tasks`, icon: ListTodo },
    "tracker.project": { label: msg`Projects`, icon: Folder },
    "tracker.view": { label: msg`Saved views`, icon: Bookmark },
    "tracker.mention": { label: msg`Mentioned you`, icon: AtSign },
    "tracker.assigned": { label: msg`Task given to you`, icon: UserRound },
    "tracker.comment": { label: msg`Comment on your task`, icon: MessageSquare },
    "tracker.watched": { label: msg`Change in a task you follow`, icon: ListTodo },
    "tracker.app.disabled": { label: msg`An app's webhook was turned off`, icon: Unplug },
  },
};
