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
  menu?: MenuItem[];
  pages: Page[];
  // create fills the New button; each opens a dialog.
  create?: { label: MessageDescriptor; icon: LucideIcon; perm?: string; Dialog: ComponentType<{ onClose: () => void }> }[];
  // home are the parts of the first page.
  home?: { place: "top" | "main" | "side"; perm?: string; Part: ComponentType }[];
  // settings are sections of the settings page.
  settings?: { path: string; label: MessageDescriptor; perm?: string; Section: ComponentType }[];
  // kinds are the headings and icons of what the kit's search finds.
  kinds?: Record<string, { label: MessageDescriptor; icon: LucideIcon }>;
};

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
