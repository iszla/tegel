import * as sdk from "../client";
import type { CrmChangeDealDto, CrmEmailDto, CrmEntryWriteDto, CrmFollowUpWriteDto, CrmMoveDto, CrmNewDealDto, CrmNewHookDto, CrmSetupDto, CrmStageDto, CrmTemplateDto } from "../client";
import { tenantPrefix, unwrap } from "../workspace";

export type {
  CrmBoardDto as Board,
  CrmDealDto as Deal,
  CrmEntryDto as Entry,
  CrmFollowUpDto as FollowUp,
  CrmHookDto as Hook,
  CrmReportDto as Report,
  CrmSetupDto as Setup,
  CrmStageDto as Stage,
  CrmTemplateDto as Template,
} from "../client";

export const PAGE = 50;

// The live topic everything in the CRM is announced on.
export const TOPIC = "crm";

// The setup seldom changes, and most screens need it.
let setup: Promise<CrmSetupDto> | undefined;
export const forgetSetup = () => {
  setup = undefined;
};

export type DealFilter = { q?: string; status?: "open" | "won" | "lost"; stage?: string; owner?: string; customer?: string; closesBy?: string };

export const api = {
  setup: () => {
    setup ??= unwrap(sdk.crmSetup()).catch((e) => {
      forgetSetup();
      throw e;
    });
    return setup;
  },
  setStages: (body: CrmStageDto[]) => unwrap(sdk.crmSetStages({ body })).finally(forgetSetup),
  templates: () => unwrap(sdk.crmTemplates()),
  setTemplates: (body: CrmTemplateDto[]) => unwrap(sdk.crmSetTemplates({ body })),
  hooks: () => unwrap(sdk.crmWebhooks()),
  addHook: (body: CrmNewHookDto) => unwrap(sdk.crmAddWebhook({ body })),
  deleteHook: (id: string) => unwrap(sdk.crmDeleteWebhook({ path: { id } })),

  board: (owner: string) => unwrap(sdk.crmBoard({ query: { owner } })),
  deals: (f: DealFilter, offset = 0, limit = PAGE) => unwrap(sdk.crmDeals({ query: { ...f, offset, limit } })),
  deal: (id: string) => unwrap(sdk.crmDeal({ path: { id } })),
  createDeal: (body: CrmNewDealDto) => unwrap(sdk.crmCreateDeal({ body })),
  updateDeal: (id: string, body: CrmChangeDealDto) => unwrap(sdk.crmUpdateDeal({ path: { id }, body })),
  move: (id: string, body: CrmMoveDto) => unwrap(sdk.crmMoveDeal({ path: { id }, body })),
  deleteDeal: (id: string) => unwrap(sdk.crmDeleteDeal({ path: { id } })),

  followUps: (query: { person?: string; customer?: string; deal?: string; done?: boolean }) => unwrap(sdk.crmFollowUps({ query })),
  dueCount: () => unwrap(sdk.crmDueCount()),
  putFollowUp: async (id: string | undefined, body: CrmFollowUpWriteDto) => {
    if (id) await unwrap(sdk.crmChangeFollowUp({ path: { id }, body }));
    else await unwrap(sdk.crmAddFollowUp({ body }));
  },
  setDone: (id: string, done: boolean) => unwrap(sdk.crmSetDone({ path: { id }, body: { done } })),
  deleteFollowUp: (id: string) => unwrap(sdk.crmDeleteFollowUp({ path: { id } })),

  entries: (query: { customer?: string; deal?: string; written?: boolean; after?: string; limit?: number }) => unwrap(sdk.crmEntries({ query })),
  write: (body: CrmEntryWriteDto) => unwrap(sdk.crmWrite({ body })),
  rewrite: (id: string, text: string) => unwrap(sdk.crmRewrite({ path: { id }, body: { text } })),
  deleteEntry: (id: string) => unwrap(sdk.crmDeleteEntry({ path: { id } })),
  upload: async (files: File[], to: { customer: string; deal?: string; text: string }) => {
    const body = new FormData();
    body.set("customer", to.customer);
    body.set("deal", to.deal ?? "");
    body.set("text", to.text);
    for (const f of files) body.append("file", f);
    const res = await fetch(`${tenantPrefix()}/api/crm/files`, { method: "POST", body });
    if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.detail || res.statusText);
  },
  sendEmail: (body: CrmEmailDto) => unwrap(sdk.crmSendEmail({ body })),
  retryEmail: (id: string) => unwrap(sdk.crmRetryEmail({ path: { id } })),

  report: (query: { owner?: string; currency?: string }) => unwrap(sdk.crmReport({ query })),
  about: batch(),
};

export const fileUrl = (id: string) => `${tenantPrefix()}/api/crm/files/${id}`;

// batch asks about many customers at once: every row of a list asks for
// its own, in the same moment.
function batch() {
  type About = { open: Record<string, number>; lastContact?: string };
  let ids: string[] = [];
  let answer: Promise<Map<string, About>> | undefined;
  return async (id: string): Promise<About> => {
    ids.push(id);
    answer ??= new Promise((r) => setTimeout(r)).then(async () => {
      const ask = ids;
      ids = [];
      answer = undefined;
      const list = await unwrap(sdk.crmCustomers({ query: { ids: [...new Set(ask)] } }));
      return new Map(list.map((a) => [a.customer, a]));
    });
    return (await answer).get(id) ?? { open: {} };
  };
}
