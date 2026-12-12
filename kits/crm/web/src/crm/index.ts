// The CRM kit's part of the workspace.
import { msg } from "@lingui/core/macro";
import { CalendarCheck, ChartNoAxesColumn, Handshake, Mail, SquareKanban, StickyNote, UserRound } from "lucide-react";
import { useLive, useLoad, type Area } from "../workspace";
import { api, forgetSetup, TOPIC } from "./api";
import { Actions, History, LastContact, Main, OpenValue } from "./Customer";
import { DealDialog } from "./DealForm";
import { Deals } from "./Deals";
import { FollowUpDialog, FollowUps } from "./FollowUps";
import { Activity, Closing, Figures, Mine } from "./Home";
import { Reports } from "./Reports";
import { Stages, Templates, Webhooks } from "./Settings";
import "./crm.css";

// useDue is how many of the reader's follow-ups are due. The menu always
// shows it, so this is also where a change of the setup is heard.
function useDue(): number {
  const { data, reload } = useLoad(api.dueCount);
  useLive(TOPIC, () => {
    forgetSetup();
    void reload();
  });
  return data?.count ?? 0;
}

export const crm: Area = {
  id: "crm",
  messages: (lang) => import(`./locales/${lang}.po`),
  menu: [
    { path: "followups", label: msg`Follow-ups`, icon: CalendarCheck, perm: "crm.view", useCount: useDue },
    { path: "deals", label: msg`Deals`, icon: Handshake, perm: "crm.view" },
    { path: "reports", label: msg`Reports`, icon: ChartNoAxesColumn, perm: "crm.view" },
  ],
  pages: [
    { path: "followups", perm: "crm.view", Page: FollowUps },
    { path: "deals", perm: "crm.view", Page: Deals },
    { path: "reports", perm: "crm.view", Page: Reports },
  ],
  create: [
    { label: msg`New deal`, icon: Handshake, perm: "crm.edit", Dialog: DealDialog },
    { label: msg`New follow-up`, icon: CalendarCheck, perm: "crm.edit", Dialog: FollowUpDialog },
  ],
  home: [
    { place: "top", perm: "crm.view", Part: Figures },
    { place: "main", perm: "crm.view", Part: Mine },
    { place: "main", perm: "crm.view", Part: Closing },
    { place: "side", perm: "crm.view", Part: Activity },
  ],
  settings: [
    { path: "stages", label: msg`Deal stages`, perm: "workspace.admin", Section: Stages },
    { path: "templates", label: msg`Email templates`, perm: "workspace.admin", Section: Templates },
    { path: "webhooks", label: msg`Webhooks`, perm: "workspace.admin", Section: Webhooks },
  ],
  slots: [
    { name: "customer.actions", perm: "crm.edit", Part: Actions },
    { name: "customer.main", perm: "crm.view", Part: Main },
    { name: "customer.end", perm: "crm.view", Part: History },
    { name: "customers.column", perm: "crm.view", label: msg`Open deals`, Part: OpenValue },
    { name: "customers.column", perm: "crm.view", label: msg`Last contact`, Part: LastContact },
  ],
  actions: { "crm.followup": CalendarCheck, "crm.email": Mail, "crm.note": StickyNote, "crm.move": SquareKanban, "crm.owner": UserRound },
  kinds: {
    deal: { label: msg`Deals`, icon: Handshake },
    "crm.assigned": { label: msg`Follow-up given to you`, icon: CalendarCheck },
    "crm.due": { label: msg`Follow-up due`, icon: CalendarCheck },
  },
};
