// The workspace kit's frame. App.tsx mounts <Workspace areas={[…]} /> at
// /app; the other kits' screens use what is exported here.
export { Workspace } from "./Workspace";
export { Columns, type Series } from "./chart";
export type { Area, MenuItem, Page, SlotPart } from "./area";
export { Slot, useSlot } from "./Slot";
export { useEvents, useLive, type LiveEvent } from "./live";
export { useCrumb, useToast, useWorkspace } from "./context";
export { day, daysFromNow, isoDay, minor, parseMoney, useFormat } from "./format";
export { go, link, opensRow, tenantPrefix, useQuery } from "./nav";
export { unwrap, type Member } from "./api";
export { languageName } from "./language";
export { MemberSelect, useMembers } from "./people";
export * from "./ui";
