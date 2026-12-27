// The workspace kit's frame. main.ts mounts <Workspace areas={[…]} /> at
// /app; the other kits' screens use what is exported here, and the
// components in tegel/ui.
export { default as Workspace } from "./Workspace.svelte";
export type { Area, MenuItem, SlotPart } from "./area";
export { default as Slot } from "./Slot.svelte";
export { slotParts, title, workspace } from "./current.svelte";
export { onEvents, onLive, type LiveEvent } from "./live.svelte";
export { day, daysFromNow, format, isoDay, minor, parseMoney } from "./format";
export { go, guard, link, openPages, path, query, setQuery, tenantPrefix, type Page } from "./nav";
export { unwrap, type Member } from "./api";
export { languageName, locale, msg, t, type Text } from "./language.svelte";
export { default as AmountInput } from "./AmountInput.svelte";
export { default as MemberSelect } from "./MemberSelect.svelte";
export { default as Sentence } from "./Sentence.svelte";
export { People } from "./people.svelte";
