import Zap from "@lucide/svelte/icons/zap";
import type { Area } from "./area";
import { workspace } from "./current.svelte";
import { msg } from "./language.svelte";

/** What the workspace itself and its areas tell about, and find. */
export const kinds = (): NonNullable<Area["kinds"]> =>
  Object.assign(
    {
      "workspace.automation_problem": { label: msg("An automation doesn't work"), icon: Zap },
      "workspace.automation_message": { label: msg("Automation"), icon: Zap },
    },
    ...workspace.areas.map((area) => area.kinds),
  );
