import * as sdk from "../client";
import { client } from "../client/client.gen";
import type { WorkspaceAutomationRunsData, WorkspaceChoicesDto, WorkspaceMeDto, WorkspaceNewAssistantDto, WorkspaceRoleDto, WorkspaceRuleDto, WorkspaceSettingsDto } from "../client";
import { tenantPrefix } from "./nav";

export type { WorkspaceAssistantDto as Assistant, WorkspaceAutomationFormDto as AutomationForm, WorkspaceCompanyDto as Company, WorkspaceGroupDto as SearchGroup, WorkspaceMemberDto as Member, WorkspaceMeDto as Me, WorkspaceNoticeDto as Notice, WorkspacePersonDto as Person, WorkspaceRuleDto as AutomationRule, WorkspaceRunDto as Run, WorkspaceSavedRuleDto as SavedRule } from "../client";
export type Role = WorkspaceRoleDto["role"];

const prefix = tenantPrefix();
client.setConfig({ baseUrl: prefix });

type Result<T> = { data?: T; error?: { detail?: string }; response?: Response };

// unwrap returns the data, or throws the answer's explanation. Lists are
// typed nullable (Go slices), but the handlers always send arrays.
export async function unwrap<T>(answer: Promise<Result<T>>): Promise<NonNullable<T>> {
  const { data, error } = await answer;
  if (error) throw new Error(error.detail || "The server refused.");
  return data as NonNullable<T>;
}

// NotMember: signed in, but not a member of this company. Signing in again
// won't help.
export class NotMember extends Error {}

export const api = {
  // me is null for somebody who isn't signed in.
  me: async (): Promise<WorkspaceMeDto | null> => {
    const { data, error, response } = await sdk.workspaceMe();
    if (data) return data;
    if (response?.status === 401) return null;
    if (response?.status === 403) throw new NotMember();
    throw new Error(error?.detail || "The server didn't answer.");
  },
  setChoices: (body: WorkspaceChoicesDto) => unwrap(sdk.workspaceSetChoices({ body })),
  setCompany: (body: WorkspaceSettingsDto) => unwrap(sdk.workspaceSetCompany({ body })),
  members: () => unwrap(sdk.workspaceMembers()),
  setMember: (id: string, role: Role) => unwrap(sdk.workspaceSetMember({ path: { id }, body: { role } })),
  removeMember: (id: string) => unwrap(sdk.workspaceRemoveMember({ path: { id } })),
  findUsers: (q: string) => unwrap(sdk.workspaceFindUsers({ query: { q } })),
  search: (q: string, signal: AbortSignal) => unwrap(sdk.workspaceSearch({ query: { q }, signal })),

  notices: () => unwrap(sdk.workspaceInbox()),
  unread: () => unwrap(sdk.workspaceUnread()),
  markRead: (id: string) => unwrap(sdk.workspaceRead({ path: { id } })),
  noticeKinds: () => unwrap(sdk.workspaceNoticeKinds()),
  setNoticeKind: (id: string, on: boolean) => unwrap(sdk.workspaceSetNoticeKind({ path: { id }, body: { on } })),
  markAllRead: () => unwrap(sdk.workspaceReadAll()),

  assistants: () => unwrap(sdk.workspaceAssistants()),
  addAssistant: (body: WorkspaceNewAssistantDto) => unwrap(sdk.workspaceAddAssistant({ body })),
  removeAssistant: (id: string) => unwrap(sdk.workspaceRemoveAssistant({ path: { id } })),
  // assistantUrl is where an assistant connects to this company.
  assistantUrl: `${window.location.origin}${prefix}/mcp`,

  automationForm: () => unwrap(sdk.workspaceAutomationForm()),
  automations: () => unwrap(sdk.workspaceAutomations()),
  automation: (id: string) => unwrap(sdk.workspaceAutomation({ path: { id } })),
  addAutomation: (body: WorkspaceRuleDto) => unwrap(sdk.workspaceAddAutomation({ body })),
  setAutomation: (id: string, body: WorkspaceRuleDto) => unwrap(sdk.workspaceSetAutomation({ path: { id }, body })),
  switchAutomation: (id: string, enabled: boolean) => unwrap(sdk.workspaceSwitchAutomation({ path: { id }, body: { enabled } })),
  deleteAutomation: (id: string) => unwrap(sdk.workspaceDeleteAutomation({ path: { id } })),
  automationRuns: (query: WorkspaceAutomationRunsData["query"]) => unwrap(sdk.workspaceAutomationRuns({ query })),

  // signInUrl is where to sign in with the OpenID provider, coming back to
  // this page; "" when the service has its own usernames and passwords.
  signInUrl: async (): Promise<string> => {
    const { url } = await unwrap(sdk.workspaceSignIn());
    if (!url) return "";
    const { pathname, search } = window.location;
    return `${prefix}${url}?return_to=${encodeURIComponent(pathname + search)}`;
  },
  // signIn reports whether the username and password were right.
  signIn: async (username: string, password: string): Promise<boolean> => {
    const res = await fetch(prefix + "/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username, password }) });
    if (!res.ok && res.status !== 401) throw new Error((await res.json().catch(() => ({})))?.detail || "The server refused.");
    return res.ok;
  },
  signOut: async () => {
    if (await api.signInUrl()) {
      // The provider's own sign-out page follows, so the browser goes there.
      const form = Object.assign(document.createElement("form"), { method: "post", action: prefix + "/auth/logout" });
      document.body.append(form);
      form.submit();
      return;
    }
    await fetch(prefix + "/auth/logout", { method: "POST" });
    window.location.reload();
  },
};
