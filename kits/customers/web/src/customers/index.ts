// The customers kit's part of the workspace.
import Building2 from "@lucide/svelte/icons/building-2";
import Tag from "@lucide/svelte/icons/tag";
import User from "@lucide/svelte/icons/user";
import { msg, type Area } from "../workspace";
import CustomerDialog from "./CustomerDialog.svelte";

export type { Customer } from "./api";
export { default as CustomerPick } from "./CustomerPick.svelte";

// Other kits add to these screens with slots: "customer.actions" (buttons)
// "customer.main" and "customer.end" on a customer's page, and "customers.column" in the
// list, which has a label. Each Part gets { customer }.
export const customers: Area = {
  id: "customers",
  messages: (lang) => import(`./locales/${lang}.po`),
  menu: [{ path: "customers", label: msg("Customers"), icon: Building2, perm: "customers.view" }],
  pages: [
    { path: "customers", perm: "customers.view", load: () => import("./List.svelte") },
    { path: "customers/import", perm: "customers.edit", load: () => import("./Import.svelte") },
    { path: "customers/:id", perm: "customers.view", load: () => import("./Customer.svelte") },
  ],
  create: [{ label: msg("New customer"), icon: Building2, perm: "customers.edit", Dialog: CustomerDialog }],
  settings: [{ path: "customer-fields", label: msg("Customer fields"), perm: "workspace.admin", load: () => import("./Fields.svelte") }],
  actions: { "customer.tag": Tag },
  kinds: {
    customer: { label: msg("Customers"), icon: Building2 },
    contact: { label: msg("Contact people"), icon: User },
  },
};
