import type { Post } from "./api";

// What a post's state is called, and how it stands out.
export const states: Record<string, { text: string; tone: "plain" | "info" | "ok" | "warn" }> = {
  draft: { text: "Draft", tone: "plain" },
  scheduled: { text: "Scheduled", tone: "info" },
  published: { text: "Published", tone: "ok" },
  unpublished: { text: "Unpublished", tone: "warn" },
};
export const stateOf = (post: Post) => states[post.state] ?? { text: post.state, tone: "plain" as const };

const format = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
export const time = (at: string) => format.format(new Date(at));
