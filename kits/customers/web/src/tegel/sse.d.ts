// From tegel modules/sse (local). Don't edit: `tegel sync` updates it. sha256:adee12c20807da65cd3ebd107ca9022ec8ba5893842709f13483f8bb4fa9453f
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
