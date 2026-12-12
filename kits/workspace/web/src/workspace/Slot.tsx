import type { SlotPart } from "./area";
import { useWorkspace } from "./context";

// useSlot is the other kits' parts for a place on a page, in the areas'
// order, without those the reader may not see.
export function useSlot(name: string): SlotPart[] {
  const { areas, can } = useWorkspace();
  return areas.flatMap((a) => a.slots ?? []).filter((s) => s.name === name && can(s.perm));
}

// Slot shows those parts: <Slot name="customer.main" props={{ customer }} />.
// An area fills it with slots: [{ name: "customer.main", Part: Deals }].
export function Slot({ name, props }: { name: string; props: Record<string, unknown> }) {
  return useSlot(name).map(({ Part }, i) => <Part key={i} {...props} />);
}
