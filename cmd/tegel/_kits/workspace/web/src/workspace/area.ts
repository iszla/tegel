import type { Component } from "svelte";
import type { Text, Texts } from "./language.svelte";
import type { Page } from "./nav";

/**
 * What a kit adds to the workspace. Texts are written msg("Customers") and
 * translated where they are shown. Anything with a perm is left out for
 * people without that permission; the server checks it again.
 */
export type Area = {
  id: string;
  /** Loads the kit's texts: (lang) => import(`./locales/${lang}.po`). */
  messages: (lang: string) => Promise<Texts>;
  /** A heading over the area's part of the menu and the settings. */
  label?: Text;
  menu?: MenuItem[];
  /** Below the pages in the menu, such as a list of projects. */
  Side?: Component;
  /** Runs once somebody is signed in, as a component starts: for what the menu always shows. */
  start?: () => void;
  pages: Page[];
  /** Fill the New button; each opens a dialog, which calls onclose. */
  create?: { label: Text; icon: Component; perm?: string; Dialog: Component<{ onclose: () => void }> }[];
  /** The parts of the first page. */
  home?: { place: "top" | "main" | "side"; perm?: string; Part: Component }[];
  /** Sections of the settings page. They get what the address says after the section as rest; wide is for tables. */
  settings?: { path: string; label: Text; perm?: string; wide?: boolean; load: () => Promise<{ default: Component<any> }> }[];
  /** The icons of what the kit's automations can do. */
  actions?: Record<string, Component>;
  /** Parts of pages that belong to other kits, by the name the page gives the place (see Slot). */
  slots?: SlotPart[];
  /** The headings and icons of what the kit's search finds, and of its notifications. */
  kinds?: Record<string, { label: Text; icon: Component }>;
};

/** Gets the properties that the page gives its slot. label is for places with headings, such as a table's columns. */
export type SlotPart = { name: string; perm?: string; label?: Text; Part: Component<any> };

export type MenuItem = {
  path: string;
  label: Text;
  icon: Component;
  perm?: string;
  /** The number shown next to the item; 0 hides it. */
  count?: () => number;
};
