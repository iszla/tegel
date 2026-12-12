import type { ComponentType } from "react";
import type { MessageDescriptor, Messages } from "@lingui/core";
import type { LucideIcon } from "lucide-react";

// An Area is what a kit adds to the workspace. Texts are written
// msg`Customers` and translated where they are shown. Anything with a perm
// is left out for people without that permission; the server checks it
// again.
export type Area = {
  id: string;
  // messages loads the kit's texts: (lang) => import(`./locales/${lang}.po`).
  messages: (lang: string) => Promise<{ messages: Messages }>;
  // label is a heading over the area's part of the menu and the settings.
  label?: MessageDescriptor;
  menu?: MenuItem[];
  // Side is shown below the area's menu items, such as a list of projects.
  // Its links have the class side-item.
  Side?: ComponentType;
  pages: Page[];
  // create fills the New button; each opens a dialog.
  create?: { label: MessageDescriptor; icon: LucideIcon; perm?: string; Dialog: ComponentType<{ onClose: () => void }> }[];
  // home are the parts of the first page.
  home?: { place: "top" | "main" | "side"; perm?: string; Part: ComponentType }[];
  // settings are sections of the settings page. rest is what the address
  // says after the section; wide is for tables.
  settings?: { path: string; label: MessageDescriptor; perm?: string; wide?: boolean; Section: ComponentType<{ rest: string }> }[];
  // actions are the icons of what the kit's automations can do.
  actions?: Record<string, LucideIcon>;
  // slots are parts of pages that belong to other kits, by the name the
  // page gives the place (see Slot).
  slots?: SlotPart[];
  // kinds are the headings and icons of what the kit's search finds, and of
  // its notifications.
  kinds?: Record<string, { label: MessageDescriptor; icon: LucideIcon }>;
};

// A SlotPart gets the props the page gives its slot. label is for places
// with headings, such as a table's columns.
export type SlotPart = { name: string; perm?: string; label?: MessageDescriptor; Part: ComponentType<any> };

export type MenuItem = {
  path: string;
  label: MessageDescriptor;
  icon: LucideIcon;
  perm?: string;
  // useCount is a hook for the number shown next to the item; 0 hides it.
  useCount?: () => number;
};

export type Page = {
  // path is "customers" or "customers/:id"; Page gets the parts with names.
  path: string;
  perm?: string;
  Page: ComponentType<{ params: Record<string, string> }>;
};
