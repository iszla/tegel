import { onEvents, workspace } from "../workspace";
import { api, type Project, type Size, type Status, type TaskType } from "./api";
import { forgetFields } from "./fields.svelte";

type Lists = { types: TaskType[]; statuses: Status[]; projects: Project[]; sizes: Size[] };

/** What every screen needs to say what a task is, and what the reader may do. The tracker's pages open once it is there. */
class Catalog {
  #lists = $state.raw<Lists>();
  #asked?: Promise<void>;

  /** Whether it is there: only parts of other pages have to ask. */
  get known() {
    return !!this.#lists;
  }
  get types() {
    return this.#lists?.types ?? [];
  }
  get statuses() {
    return this.#lists?.statuses ?? [];
  }
  get projects() {
    return this.#lists?.projects ?? [];
  }
  get sizes() {
    return this.#lists?.sizes ?? [];
  }
  type = (id: string) => this.types.find((x) => x.id === id);
  status = (id: string) => this.statuses.find((x) => x.id === id);
  project = (id: string) => this.projects.find((x) => x.id === id);
  /** The types that work is planned in, such as epics. */
  get planning() {
    return this.types.filter((x) => x.planning);
  }

  get admin() {
    return workspace.can("tracker.admin");
  }

  reload = async () => {
    const [types, statuses, projects, sizes] = await Promise.all([api.types(), api.statuses(), api.projects(), api.sizes()]);
    this.#lists = { types, statuses, projects, sizes };
  };
  /** Fetches it, unless that is done. */
  ready = () =>
    (this.#asked ??= this.reload().catch((e: unknown) => {
      this.#asked = undefined;
      throw e;
    }));
}
export const catalog = new Catalog();

/** The menu always shows the projects, so this is where changes of the catalog are heard. */
export function startCatalog() {
  if (!workspace.can("tracker.task.view")) return;
  const reload = () => void catalog.reload().catch(() => {});
  void catalog.ready().catch(() => {});
  onEvents(
    () => ["statuses"],
    (e) => (e.type === "fields.changed" ? forgetFields() : reload()),
    () => {
      forgetFields();
      reload();
    },
  );
}
