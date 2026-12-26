// From tegel modules/sse (local). Don't edit: `tegel sync` updates it. sha256:71abf4a2227b9f7c572ac6440f30144311514a2571c222753bcfa18d585883d0
export type Message = {
  /** The event's name; "message" for one without. */
  event: string;
  /** The last id the server gave, on this message or an earlier one. */
  id: string;
};

export type Options = {
  /** What to do with each event, by its name. Data is parsed as JSON. Other events are ignored. */
  on?: Record<string, (data: any, message: Message) => void>;
  /** Connected for the first time. */
  onOpen?: () => void;
  /** Connected again after a gap, whatever caused it: fetch what may have been missed. */
  onReconnect?: () => void;
  /**
   * The server can't be reached, or went silent: what the page shows may be
   * old. Called once, until onOpen or onReconnect tells that it is back. Not
   * for a stream that is connected again at the first try, such as when its
   * lifetime ran out, nor in a hidden tab that let go.
   */
  onLost?: () => void;
  /** The server said 401, 403 or 404. The stream doesn't try again. */
  onRefused?: (status: number) => void;
  /** The server said that nothing more will come. */
  onEnd?: () => void;
  /**
   * Stay connected in a hidden tab. By default the connection is let go
   * after five seconds, since a browser without HTTP/2 has only six for an
   * address: with more tabs than that, pages stop loading.
   */
  keepWhenHidden?: boolean;
};

export type Stream = {
  /** Stop listening, for good. */
  close(): void;
};

/** Listens to the stream at url, and connects again when it is lost, until close. */
export function open(url: string, options?: Options): Stream;
