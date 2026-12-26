import { api } from "./api";

/** How the reader wants to see something, kept for them on the server. Make it while a component starts. */
export class Prefs<T extends object> {
  #view: () => string;
  #fallback: T;
  #value = $state.raw<T>()!;
  #timer?: ReturnType<typeof setTimeout>;

  constructor(view: () => string, fallback: T) {
    this.#view = view;
    this.#fallback = fallback;
    this.#value = fallback;
    $effect(() => {
      let here = true;
      this.#value = fallback;
      api.prefs(view()).then(
        (kept) => {
          if (here && kept) this.#value = { ...fallback, ...(kept as T) };
        },
        () => {}, // the fallback will do
      );
      return () => {
        here = false;
      };
    });
  }
  get value() {
    return this.#value;
  }
  change = (some: Partial<T>) => {
    this.#value = { ...this.#fallback, ...this.#value, ...some };
    const [view, value] = [this.#view(), this.#value];
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void api.setPrefs(view, value).catch(() => {}), 400);
  };
}
