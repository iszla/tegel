import { link, query } from "../workspace";

/** The address of a deal over the page, whose filters stay in it. */
export function dealLink(id: string) {
  const q = new URLSearchParams(query());
  q.set("deal", id);
  return link(`deals?${q}`);
}
