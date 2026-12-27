// The CRM kit's part of the workspace.
import CalendarCheck from "@lucide/svelte/icons/calendar-check";
import ChartNoAxesColumn from "@lucide/svelte/icons/chart-no-axes-column";
import Handshake from "@lucide/svelte/icons/handshake";
import Mail from "@lucide/svelte/icons/mail";
import SquareKanban from "@lucide/svelte/icons/square-kanban";
import StickyNote from "@lucide/svelte/icons/sticky-note";
import UserRound from "@lucide/svelte/icons/user-round";
import { msg, type Area } from "../workspace";
import CustomerActions from "./CustomerActions.svelte";
import CustomerHistory from "./CustomerHistory.svelte";
import CustomerMain from "./CustomerMain.svelte";
import DealDialog from "./DealDialog.svelte";
import { countDue, due } from "./due.svelte";
import FollowUpDialog from "./FollowUpDialog.svelte";
import HomeActivity from "./HomeActivity.svelte";
import HomeClosing from "./HomeClosing.svelte";
import HomeFigures from "./HomeFigures.svelte";
import HomeMine from "./HomeMine.svelte";
import LastContact from "./LastContact.svelte";
import OpenValue from "./OpenValue.svelte";

export const crm: Area = {
  id: "crm",
  messages: (lang) => import(`./locales/${lang}.po`),
  start: countDue,
  menu: [
    { path: "followups", label: msg("Follow-ups"), icon: CalendarCheck, perm: "crm.view", count: due },
    { path: "deals", label: msg("Deals"), icon: Handshake, perm: "crm.view" },
    { path: "reports", label: msg("Reports"), icon: ChartNoAxesColumn, perm: "crm.view" },
  ],
  pages: [
    { path: "followups", perm: "crm.view", load: () => import("./FollowUps.svelte") },
    { path: "deals", perm: "crm.view", load: () => import("./Deals.svelte") },
    { path: "reports", perm: "crm.view", load: () => import("./Reports.svelte") },
  ],
  create: [
    { label: msg("New deal"), icon: Handshake, perm: "crm.edit", Dialog: DealDialog },
    { label: msg("New follow-up"), icon: CalendarCheck, perm: "crm.edit", Dialog: FollowUpDialog },
  ],
  home: [
    { place: "top", perm: "crm.view", Part: HomeFigures },
    { place: "main", perm: "crm.view", Part: HomeMine },
    { place: "main", perm: "crm.view", Part: HomeClosing },
    { place: "side", perm: "crm.view", Part: HomeActivity },
  ],
  settings: [
    { path: "stages", label: msg("Deal stages"), perm: "workspace.admin", load: () => import("./Stages.svelte") },
    { path: "templates", label: msg("Email templates"), perm: "workspace.admin", load: () => import("./Templates.svelte") },
    { path: "webhooks", label: msg("Webhooks"), perm: "workspace.admin", load: () => import("./Webhooks.svelte") },
  ],
  slots: [
    { name: "customer.actions", perm: "crm.edit", Part: CustomerActions },
    { name: "customer.main", perm: "crm.view", Part: CustomerMain },
    { name: "customer.end", perm: "crm.view", Part: CustomerHistory },
    { name: "customers.column", perm: "crm.view", label: msg("Open deals"), Part: OpenValue },
    { name: "customers.column", perm: "crm.view", label: msg("Last contact"), Part: LastContact },
  ],
  actions: { "crm.followup": CalendarCheck, "crm.email": Mail, "crm.note": StickyNote, "crm.move": SquareKanban, "crm.owner": UserRound },
  kinds: {
    deal: { label: msg("Deals"), icon: Handshake },
    "crm.assigned": { label: msg("Follow-up given to you"), icon: CalendarCheck },
    "crm.due": { label: msg("Follow-up due"), icon: CalendarCheck },
  },
};
