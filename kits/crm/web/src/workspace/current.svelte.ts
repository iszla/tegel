import { pageTitle } from "../tegel/ui/page.svelte";
import type { Me } from "./api";
import type { Area, SlotPart } from "./area";

/** Who is signed in, where, and what they may do. It is there for every page and dialog. */
class Workspace {
  me = $state.raw<Me>()!;
  areas: Area[] = [];
  /** Tells whether to show something; the server decides again. */
  can = (perm?: string) => !perm || this.me.permissions.includes(perm);
  /** Fetches me again, after settings changed. */
  reload: () => Promise<void> = async () => {};
}
export const workspace = new Workspace();

/** The other kits' parts for a place on a page, in the areas' order, without those the reader may not see. */
export const slotParts = (name: string): SlotPart[] => workspace.areas.flatMap((area) => area.slots ?? []).filter((part) => part.name === name && workspace.can(part.perm));

/** Titles the browser's tab. Every page calls it while it starts. */
export const title = (page: () => string | undefined) => pageTitle(workspace.me.company.name || workspace.me.company.id, page);
