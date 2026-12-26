// The tracker kit's part of the workspace.
import AtSign from "@lucide/svelte/icons/at-sign";
import Bookmark from "@lucide/svelte/icons/bookmark";
import CalendarRange from "@lucide/svelte/icons/calendar-range";
import ChartArea from "@lucide/svelte/icons/chart-area";
import ChartGantt from "@lucide/svelte/icons/chart-gantt";
import Columns3 from "@lucide/svelte/icons/columns-3";
import Folder from "@lucide/svelte/icons/folder";
import ListTodo from "@lucide/svelte/icons/list-todo";
import MessageSquare from "@lucide/svelte/icons/message-square";
import SquareCheck from "@lucide/svelte/icons/square-check";
import Unplug from "@lucide/svelte/icons/unplug";
import UserRound from "@lucide/svelte/icons/user-round";
import { msg, type Area } from "../workspace";
import { catalog, startCatalog } from "./catalog.svelte";
import HomeBreakdown from "./HomeBreakdown.svelte";
import HomeMine from "./HomeMine.svelte";
import HomeTop from "./HomeTop.svelte";
import HomeWeek from "./HomeWeek.svelte";
import NewTask from "./NewTask.svelte";
import Side from "./Side.svelte";

const view = "tracker.task.view";
const admin = "tracker.admin";

/** A screen opens once the types, statuses and projects are there, so that it needn't wait for them itself. */
const page =
  <T>(load: () => Promise<T>) =>
  async () =>
    (await Promise.all([load(), catalog.ready()]))[0];

export const tracker: Area = {
  id: "tracker",
  messages: (lang) => import(`./locales/${lang}.po`),
  label: msg("Tracker"),
  start: startCatalog,
  menu: [
    { path: "tracker/tasks", label: msg("Tasks"), icon: ListTodo, perm: view },
    { path: "tracker/boards", label: msg("Boards"), icon: Columns3, perm: view },
    { path: "tracker/planning", label: msg("Planning"), icon: CalendarRange, perm: view },
    { path: "tracker/roadmap", label: msg("Roadmap"), icon: ChartGantt, perm: view },
    { path: "tracker/reports", label: msg("Task reports"), icon: ChartArea, perm: view },
  ],
  Side,
  pages: [
    { path: "tracker/tasks", perm: view, load: page(() => import("./TaskList.svelte")) },
    { path: "tracker/tasks/:key", perm: view, load: page(() => import("./TaskPage.svelte")) },
    { path: "tracker/boards", perm: view, load: page(() => import("./Boards.svelte")) },
    { path: "tracker/boards/:id", perm: view, load: page(() => import("./BoardPage.svelte")) },
    { path: "tracker/week", perm: view, load: page(() => import("./Week.svelte")) },
    { path: "tracker/planning/:id?", perm: view, load: page(() => import("./Planning.svelte")) },
    { path: "tracker/roadmap", perm: view, load: page(() => import("./Roadmap.svelte")) },
    { path: "tracker/reports/:kind?", perm: view, load: page(() => import("./Reports.svelte")) },
    { path: "tracker/projects/:key/settings/:section?", perm: view, load: page(() => import("./ProjectSettings.svelte")) },
  ],
  create: [{ label: msg("New task"), icon: SquareCheck, perm: view, Dialog: NewTask }],
  home: [
    { place: "main", perm: view, Part: HomeMine },
    { place: "main", perm: view, Part: HomeBreakdown },
    { place: "side", perm: view, Part: HomeTop },
    { place: "side", perm: view, Part: HomeWeek },
  ],
  settings: [
    { path: "projects", label: msg("Projects"), perm: "tracker.project.create", wide: true, load: page(() => import("./SettingsProjects.svelte")) },
    { path: "statuses", label: msg("Task statuses"), perm: admin, wide: true, load: page(() => import("./SettingsStatuses.svelte")) },
    { path: "sizes", label: msg("Task sizes"), perm: admin, wide: true, load: page(() => import("./SettingsSizes.svelte")) },
    { path: "field-groups", label: msg("Field groups"), perm: admin, wide: true, load: page(() => import("./SettingsFieldGroups.svelte")) },
    { path: "periods", label: msg("Periods"), perm: admin, wide: true, load: page(() => import("./SettingsPeriods.svelte")) },
    { path: "apps", label: msg("Apps and webhooks"), perm: admin, wide: true, load: page(() => import("./SettingsApps.svelte")) },
  ],
  kinds: {
    task: { label: msg("Tasks"), icon: ListTodo },
    "tracker.project": { label: msg("Projects"), icon: Folder },
    "tracker.view": { label: msg("Saved views"), icon: Bookmark },
    "tracker.mention": { label: msg("Mentioned you"), icon: AtSign },
    "tracker.assigned": { label: msg("Task given to you"), icon: UserRound },
    "tracker.comment": { label: msg("Comment on your task"), icon: MessageSquare },
    "tracker.watched": { label: msg("Change in a task you follow"), icon: ListTodo },
    "tracker.app.disabled": { label: msg("An app's webhook was turned off"), icon: Unplug },
  },
};
