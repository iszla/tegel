// The workspace kit's frame. App.tsx mounts <Workspace areas={[…]} /> at
// /app; the other kits' screens use what is exported here.
export { Workspace } from "./Workspace";
export type { Area, MenuItem, Page } from "./area";
export { useCrumb, useToast, useWorkspace } from "./context";
export { useFormat } from "./format";
export { go, link, tenantPrefix, useQuery } from "./nav";
export { unwrap, type Member } from "./api";
export { languageName } from "./language";
export { MemberSelect, useMembers } from "./people";
export * from "./ui";
