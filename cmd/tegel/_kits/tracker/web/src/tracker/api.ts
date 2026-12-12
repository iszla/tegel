import * as sdk from "../client";
import { client } from "../client/client.gen";
import { tenantPrefix } from "./nav";
import type {
  AccessDto,
  BoardDto,
  BoardViewDto,
  ChangeDto,
  AttachmentDto,
  CommentDto,
  SavedViewDto,
  InboxEntryDto,
  InboxPrefDto,
  FieldDto,
  LinkDto,
  FieldGroupDto,
  FilterDto,
  MeDto,
  MemberDto,
  NewTaskDto,
  PatchDto,
  PersonDto,
  ProjectDto,
  SizeDto,
  QueryDto,
  StatusDto,
  TaskDto,
  TypeDto,
  PeriodDto,
  PlanDto,
  WorklogDto,
  AppDto,
  AppManifestDto,
  AttemptDto,
  InstalledAppDto,
  RemoteLinkDto,
  RemoteLinkInDto,
} from "../client";

// Types from the generated client, so they follow the Go DTOs.
export type Task = TaskDto;
export type App = AppDto;
export type AppManifest = AppManifestDto;
export type Attempt = AttemptDto;
export type InstalledApp = InstalledAppDto;
export type RemoteLink = RemoteLinkDto;
export type Project = ProjectDto;
export type Size = SizeDto;
export type EstimateScheme = ProjectDto["estimates"];
export type Status = StatusDto;
export type TaskType = TypeDto;
export type Person = PersonDto;
export type Member = MemberDto;
export type Access = AccessDto;
export type Change = ChangeDto;
export type Me = MeDto;
export type Comment = CommentDto;
export type SavedView = SavedViewDto;
export type Period = PeriodDto;
export type Plan = PlanDto;
export type Worklog = WorklogDto;
export type Attachment = AttachmentDto;
export type InboxEntry = InboxEntryDto;
export type InboxPref = InboxPrefDto;
export type Filter = FilterDto;
export type Category = Status["category"];
export type Board = BoardDto;
export type BoardView = BoardViewDto;
export type Column = NonNullable<Board["columns"]>[number];
export type Field = FieldDto;
export type FieldGroup = FieldGroupDto;
export type FieldKind = Field["kind"];
export type LinkKind = LinkDto["kind"];

type Result<T> = { data?: T; error?: { detail?: string; status?: number } };

// Every call goes under the tenant's path prefix ("" outside path mode).
const prefix = tenantPrefix();
client.setConfig({ baseUrl: prefix });

// unwrap returns the data or throws the problem's detail. Lists are typed
// nullable (Go slices), but the handlers always send arrays.
async function unwrap<T>(p: Promise<Result<T>>): Promise<NonNullable<T>> {
  const { data, error } = await p;
  if (error) throw new Error(error.detail || "The server said no.");
  return data as NonNullable<T>;
}

export const api = {
  me: async (): Promise<Me | null> => {
    const { data, error, response } = await sdk.trackerMe();
    // Signed in, but not a member of this tenant: signing in again won't help.
    if (response?.status === 403) throw new Error(error?.detail || "You aren't a member here.");
    return data ?? null;
  },
  types: () => unwrap(sdk.trackerTypes()),
  statuses: () => unwrap(sdk.trackerStatuses()),
  putStatus: (s: Status) => unwrap(sdk.trackerPutStatus({ path: { id: s.id }, body: { name: s.name, category: s.category } })),
  deleteStatus: (id: string) => unwrap(sdk.trackerDeleteStatus({ path: { id } })),
  projects: (archived = false) => unwrap(sdk.trackerProjects({ query: { archived } })),
  createProject: (key: string, name: string, priv: boolean) => unwrap(sdk.trackerCreateProject({ body: { key, name, private: priv } })),
  setEstimates: (ref: string, estimates: EstimateScheme) => unwrap(sdk.trackerSetProjectEstimates({ path: { ref }, body: { estimates } })),
  sizes: () => unwrap(sdk.trackerSizes()),
  putSize: (id: string, value: number) => unwrap(sdk.trackerPutSize({ path: { id }, body: { value } })),
  deleteSize: (id: string) => unwrap(sdk.trackerDeleteSize({ path: { id } })),
  renameProjectKey: (ref: string, key: string) => unwrap(sdk.trackerRenameProjectKey({ path: { ref }, body: { key } })),
  apps: () => unwrap(sdk.trackerApps()).then((l) => l ?? []),
  appEvents: () => unwrap(sdk.trackerAppEvents()).then((l) => l ?? []),
  installApp: (body: AppManifest) => unwrap(sdk.trackerInstallApp({ body })),
  uninstallApp: (id: string) => unwrap(sdk.trackerUninstallApp({ path: { id } })),
  rotateAppToken: (id: string) => unwrap(sdk.trackerRotateAppToken({ path: { id } })).then((r) => r.value),
  rotateAppSecret: (id: string) => unwrap(sdk.trackerRotateAppSecret({ path: { id } })).then((r) => r.value),
  enableAppWebhook: (id: string) => unwrap(sdk.trackerEnableAppWebhook({ path: { id } })),
  appAttempts: (id: string) => unwrap(sdk.trackerAppAttempts({ path: { id } })).then((l) => l ?? []),
  redeliverApp: (id: string, delivery: string) => unwrap(sdk.trackerRedeliverApp({ path: { id, delivery } })),
  remoteLinks: (ref: string) => unwrap(sdk.trackerRemoteLinks({ path: { ref } })).then((l) => l ?? []),
  setRemoteLink: (ref: string, body: RemoteLinkInDto) => unwrap(sdk.trackerSetRemoteLink({ path: { ref }, body })),
  deleteRemoteLink: (id: string) => unwrap(sdk.trackerDeleteRemoteLink({ path: { id } })),
  archiveProject: (ref: string, archived: boolean) => unwrap(sdk.trackerArchiveProject({ path: { ref }, body: { archived } })),
  access: (ref: string) => unwrap(sdk.trackerProjectAccess({ path: { ref } })),
  setRole: (ref: string, subject: string, role: string) => unwrap(sdk.trackerSetProjectRole({ path: { ref }, body: { subject, role } })),
  query: (body: QueryDto) => unwrap(sdk.trackerQueryTasks({ body })),
  task: (ref: string) => unwrap(sdk.trackerTask({ path: { ref } })),
  create: (body: NewTaskDto) => unwrap(sdk.trackerCreateTask({ body })),
  update: (ref: string, body: PatchDto) => unwrap(sdk.trackerUpdateTask({ path: { ref }, body })),
  archive: (ref: string, archived: boolean) => unwrap(sdk.trackerArchiveTask({ path: { ref }, body: { archived } })),
  history: (ref: string) => unwrap(sdk.trackerTaskHistory({ path: { ref } })),
  links: (ref: string) => unwrap(sdk.trackerTaskLinks({ path: { ref } })),
  link: (ref: string, kind: LinkKind, taskId: string) => unwrap(sdk.trackerLinkTask({ path: { ref }, body: { kind, taskId } })),
  unlink: (ref: string, kind: LinkKind, other: string) => unwrap(sdk.trackerUnlinkTask({ path: { ref, kind, other } })),
  // ids go as one comma-separated value: the server reads ids=a,b, not ids=a&ids=b.
  people: (q: string, ids?: string[]) => unwrap(sdk.trackerPeople({ query: ids ? { ids: [ids.join(",")] } : { q } })),
  boards: () => unwrap(sdk.trackerBoards()),
  boardView: (id: string) => unwrap(sdk.trackerBoardView({ path: { id } })),
  createBoard: (body: Board) => unwrap(sdk.trackerCreateBoard({ body })),
  updateBoard: (body: Board) => unwrap(sdk.trackerUpdateBoard({ path: { id: body.id }, body })),
  deleteBoard: (id: string) => unwrap(sdk.trackerDeleteBoard({ path: { id } })),
  fields: (project: string) => unwrap(sdk.trackerFields({ path: { ref: project } })),
  createField: (project: string, body: Field) => unwrap(sdk.trackerCreateField({ path: { ref: project }, body })),
  updateField: (body: Field) => unwrap(sdk.trackerUpdateField({ path: { id: body.id }, body })),
  archiveField: (id: string) => unwrap(sdk.trackerArchiveField({ path: { id } })),
  fieldGroups: () => unwrap(sdk.trackerFieldGroups()),
  createFieldGroup: (name: string, restricted: boolean) => unwrap(sdk.trackerCreateFieldGroup({ body: { name, restricted } })),
  updateFieldGroup: (g: FieldGroup) => unwrap(sdk.trackerUpdateFieldGroup({ path: { id: g.id }, body: g })),
  deleteFieldGroup: (id: string) => unwrap(sdk.trackerDeleteFieldGroup({ path: { id } })),
  fieldGroupAccess: (id: string) => unwrap(sdk.trackerFieldGroupAccess({ path: { id } })),
  setFieldGroupRole: (id: string, subject: string, role: string) => unwrap(sdk.trackerSetFieldGroupRole({ path: { id }, body: { subject, role } })),
  prefs: async (view: string) => (await unwrap(sdk.trackerViewPrefs({ path: { view } }))).prefs,
  setPrefs: (view: string, prefs: unknown) => unwrap(sdk.trackerSetViewPrefs({ path: { view }, body: { prefs } })),
  comments: (ref: string) => unwrap(sdk.trackerComments({ path: { ref } })),
  addComment: (ref: string, body: string, parentId?: string) => unwrap(sdk.trackerAddComment({ path: { ref }, body: { body, parentId } })),
  editComment: (id: string, body: string) => unwrap(sdk.trackerEditComment({ path: { id }, body: { body } })),
  deleteComment: (id: string) => unwrap(sdk.trackerDeleteComment({ path: { id } })),
  watchers: (ref: string) => unwrap(sdk.trackerWatchers({ path: { ref } })),
  watch: (ref: string, on: boolean) => unwrap(on ? sdk.trackerWatch({ path: { ref } }) : sdk.trackerUnwatch({ path: { ref } })),
  setLabels: (ref: string, labels: string[]) => unwrap(sdk.trackerSetLabels({ path: { ref }, body: { labels } })),
  labels: () => unwrap(sdk.trackerLabels()),
  attachments: (ref: string) => unwrap(sdk.trackerAttachments({ path: { ref } })),
  deleteAttachment: (id: string) => unwrap(sdk.trackerDeleteAttachment({ path: { id } })),
  upload: async (ref: string, files: File[]) => {
    const form = new FormData();
    for (const f of files) form.append("file", f, f.name);
    const res = await fetch(`${prefix}/api/tracker/tasks/${encodeURIComponent(ref)}/attachments`, { method: "POST", body: form });
    if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.detail || "The upload failed.");
  },
  views: () => unwrap(sdk.trackerSavedViews()),
  periods: () => unwrap(sdk.trackerPeriods()).then((l) => l ?? []),
  createPeriod: (body: { name: string; start: string; end: string }) => unwrap(sdk.trackerCreatePeriod({ body: body as Period })),
  renamePeriod: (id: string, name: string) => unwrap(sdk.trackerRenamePeriod({ path: { id }, body: { name } })),
  deletePeriod: (id: string) => unwrap(sdk.trackerDeletePeriod({ path: { id } })),
  plan: (id: string) => unwrap(sdk.trackerPlan({ path: { id } })),
  takePeriodStart: (id: string) => unwrap(sdk.trackerTakePeriodStart({ path: { id } })),
  setWorklogs: (ref: string, worklogs: boolean) => unwrap(sdk.trackerSetProjectWorklogs({ path: { ref }, body: { worklogs } })),
  logTime: (body: { day: string; taskId?: string; projectId?: string; minutes: number }) => unwrap(sdk.trackerLogTime({ body: body as Worklog })),
  myWorklogs: (from: string, to: string) => unwrap(sdk.trackerMyWorklogs({ query: { from, to } })).then((l) => l ?? []),
  projectWorklogs: (ref: string, from: string, to: string) => unwrap(sdk.trackerProjectWorklogs({ path: { ref }, query: { from, to } })).then((l) => l ?? []),
  reportFlow: (body: { filter: Filter; from: string; to: string }) => unwrap(sdk.trackerReportFlow({ body })).then((l) => l ?? []),
  reportCompletions: (body: { filter: Filter; from: string; to: string }) => unwrap(sdk.trackerReportCompletions({ body })).then((l) => l ?? []),
  reportAging: (body: { filter: Filter }) => unwrap(sdk.trackerReportAging({ body })).then((l) => l ?? []),
  reportPlanned: (body: { filter: Filter }) => unwrap(sdk.trackerReportPlanned({ body })).then((l) => l ?? []),
  worklogTotal: (ref: string) => unwrap(sdk.trackerWorklogTotal({ path: { ref } })),
  saveView: (body: SavedView) => unwrap(sdk.trackerSaveView({ body })),
  deleteView: (id: string) => unwrap(sdk.trackerDeleteView({ path: { id } })),
  inbox: (unread: boolean, after?: string) => unwrap(sdk.trackerInbox({ query: { unread, after } })),
  unread: async () => (await unwrap(sdk.trackerInboxUnread())).unread,
  markRead: (id: string) => unwrap(sdk.trackerInboxRead({ path: { id } })),
  markAllRead: () => unwrap(sdk.trackerInboxReadAll()),
  inboxPrefs: () => unwrap(sdk.trackerInboxPrefs()),
  setInboxPref: (id: string, on: boolean) => unwrap(sdk.trackerSetInboxPref({ path: { id }, body: { on } })),
  members: () => unwrap(sdk.trackerMembers()),
  addMember: (id: string) => unwrap(sdk.trackerAddMember({ body: { id } })),
  removeMember: (id: string) => unwrap(sdk.trackerRemoveMember({ path: { id } })),
  // Where to sign in with the OpenID provider, coming back to this page;
  // "" when the service has its own usernames and passwords.
  signInUrl: async (): Promise<string> => {
    const { url } = await unwrap(sdk.trackerSignIn());
    if (!url) return "";
    const { pathname, search } = window.location;
    return prefix + url + "?return_to=" + encodeURIComponent(pathname + search);
  },
  signIn: async (username: string, password: string) => {
    const res = await fetch(prefix + "/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    });
    if (!res.ok) throw new Error("Wrong username or password.");
  },
};

// leaf is a filter on one field.
export const leaf = (field: string, ...values: string[]): Filter => ({ field, values });
export const and = (...children: Filter[]): Filter => ({ op: "and", children });

export const categoryLabel: Record<Category, string> = {
  todo: "To do",
  in_progress: "In progress",
  blocked: "Blocked",
  done: "Done",
};
