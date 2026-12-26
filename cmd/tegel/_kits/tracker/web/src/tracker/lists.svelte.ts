import { api, type Period, type SavedView } from "./api";

/** A list that several screens show, fetched when the first of them does. */
class Shared<T> {
  #list = $state.raw<T[]>([]);
  #fetch: () => Promise<T[]>;
  #asked = false;
  constructor(fetch: () => Promise<T[]>) {
    this.#fetch = fetch;
  }
  get list() {
    if (!this.#asked) void this.reload();
    return this.#list;
  }
  /** Fetches it again, after a change. */
  reload = async () => {
    this.#asked = true;
    const list = await this.#fetch().catch(() => undefined);
    if (list) this.#list = list;
    else this.#asked = false;
  };
}

export const periods = new Shared<Period>(() => api.periods());
export const views = new Shared<SavedView>(() => api.views());
