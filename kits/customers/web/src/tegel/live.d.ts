// From tegel modules/live (local). Don't edit: `tegel sync` updates it. sha256:0b8a03303124f3946a15877cb8f97fdfcea186d111441c753f5d4b6d86659d06
import type { Options as StreamOptions } from "./sse.js";

/** What changed, never its data: fetch that through the API. */
export type LiveEvent = { topic: string; type: string; id: string; version?: number };

export type Part = {
  topics: string[];
  /**
   * The sequence number that this part's data goes to, if its endpoint
   * returns one: later events are then sent again and nothing has to be
   * fetched twice.
   */
  since?: number;
  onEvent(event: LiveEvent): void;
  /** Events may have been missed: fetch this part's data again. Also called once connected, for a part without since. */
  onResync(): void;
};

export type Live = {
  /** Hears events on the part's topics until the returned function is called. */
  listen(part: Part): () => void;
  /** Connects again after a refusal, for example once somebody has signed in. Does nothing while connected. */
  retry(): void;
  close(): void;
};

export type Options = Pick<StreamOptions, "onOpen" | "onReconnect" | "onLost" | "keepWhenHidden"> & {
  /** The server said 401, 403 or 404. It is tried again when a new part listens, or by retry. */
  onRefused?: (status: number) => void;
};

/**
 * One stream for a whole page. Its parts come and go with listen, and the
 * stream follows the topics they need. url is where modules/live serves
 * streams, "/live" unless configured.
 */
export function live(url: string | (() => string), options?: Options): Live;
