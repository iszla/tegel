import { toast } from "../tegel/ui/toast.svelte";

/** Runs what a click asks for where there is no place for an error, which is told as a toast. Tells whether it worked. */
export async function attempt(what: () => Promise<unknown>): Promise<boolean> {
  try {
    await what();
    return true;
  } catch (e) {
    toast.bad((e as Error).message);
    return false;
  }
}
