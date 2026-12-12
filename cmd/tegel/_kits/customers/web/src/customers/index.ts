// The customers kit's part of the workspace.
import { msg } from "@lingui/core/macro";
import { Building2, Tag, User } from "lucide-react";
import type { Area } from "../workspace";
import { CustomerDialog } from "./CustomerForm";
import { CustomerPage } from "./CustomerPage";
import { Fields } from "./Fields";
import { Import } from "./Import";
import { List } from "./List";
import "./customers.css";

export type { Customer } from "./api";
export { CustomerPick, type Picked } from "./CustomerPick";

// Other kits add to these screens with slots: "customer.actions" (buttons)
// "customer.main" and "customer.end" on a customer's page, and "customers.column" in the
// list, which has a label. Each Part gets { customer }.
export const customers: Area = {
  id: "customers",
  messages: (lang) => import(`./locales/${lang}.po`),
  menu: [{ path: "customers", label: msg`Customers`, icon: Building2, perm: "customers.view" }],
  pages: [
    { path: "customers", perm: "customers.view", Page: List },
    { path: "customers/import", perm: "customers.edit", Page: Import },
    { path: "customers/:id", perm: "customers.view", Page: CustomerPage },
  ],
  create: [{ label: msg`New customer`, icon: Building2, perm: "customers.edit", Dialog: CustomerDialog }],
  settings: [{ path: "customer-fields", label: msg`Customer fields`, perm: "workspace.admin", Section: Fields }],
  actions: { "customer.tag": Tag },
  kinds: {
    customer: { label: msg`Customers`, icon: Building2 },
    contact: { label: msg`Contact people`, icon: User },
  },
};
