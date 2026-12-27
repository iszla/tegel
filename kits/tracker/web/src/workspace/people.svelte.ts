import { Load } from "../tegel/ui/load.svelte";
import { api, type Member } from "./api";
import { t } from "./language.svelte";

// Several parts of a page want the names in the same moment; they get one answer.
let asked: Promise<Member[]> | undefined;
const members = () => (asked ??= api.members().finally(() => { asked = undefined; }));

/** The company's people. Make it while a component starts. */
export class People {
  #load = new Load(members);
  get members() {
    return this.#load.data ?? [];
  }
  /** Somebody's name by id, and nothing until it is known. */
  name = (id: string) => (this.#load.data ? this.members.find((m) => m.id === id)?.name || t("Former user") : "");
}
