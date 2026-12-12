// The customers kit's part of the workspace.
import { msg } from "@lingui/core/macro";
import { Building2, User } from "lucide-react";
import type { Area } from "../workspace";
import { CustomerDialog } from "./CustomerForm";
import { CustomerPage } from "./CustomerPage";
import { Fields } from "./Fields";
import { Import } from "./Import";
import { List } from "./List";
import "./customers.css";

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
  kinds: {
    customer: { label: msg`Customers`, icon: Building2 },
    contact: { label: msg`Contact people`, icon: User },
  },
};
