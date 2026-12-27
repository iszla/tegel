import { Load } from "../tegel/ui/load.svelte";
import { onLive } from "../workspace";
import { api, forgetSetup, TOPIC } from "./api";

let count = $state(0);

/** How many of the reader's follow-ups are due. */
export const due = () => count;

/** The menu always shows the number, so this is also where a change of the setup is heard. */
export function countDue() {
  const load = new Load(api.dueCount);
  onLive(TOPIC, () => {
    forgetSetup();
    void load.reload();
  });
  $effect(() => {
    if (load.data) count = load.data.count;
  });
}
