<!-- @component The bell in the top bar, with the newest notifications. -->
<script lang="ts">
  import Inbox from "../tegel/ui/Inbox.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import { api, type Notice } from "./api";
  import { workspace } from "./current.svelte";
  import { format } from "./format";
  import { kinds } from "./kinds";
  import { t } from "./language.svelte";
  import { onLive } from "./live.svelte";
  import { link } from "./nav";

  const unread = new Load(api.unread);
  let notices = $state.raw<Notice[]>();
  let error = $state<string>();
  async function fetchAll() {
    try {
      notices = (await api.notices()).notices;
      error = undefined;
    } catch (e) {
      error = (e as Error).message;
    }
  }
  const reload = () => void Promise.all([unread.reload(), notices && fetchAll()]);
  onLive(() => `user:${workspace.me.id}`, reload);

  const notes = $derived.by(() => {
    const all = kinds();
    return notices?.map((n) => ({
      id: n.id,
      title: n.title || t("No longer there"),
      text: [all[n.kind] && t(all[n.kind].label), n.text, n.actor, format.ago(n.at).replaceAll(" ", "\u00a0")].filter(Boolean).join(" · "),
      icon: all[n.kind]?.icon,
      href: n.path ? link(n.path) : undefined,
      unread: n.unread,
    }));
  });
  // What fails here is only that it stays unread.
  const then = (done: Promise<unknown>) => void done.then(reload, () => undefined);
</script>

<Inbox unread={unread.data?.unread} {notes} {error} onopen={() => void fetchAll()} onpick={(note) => { if (note.unread) then(api.markRead(note.id)); }} onreadall={() => then(api.markAllRead())} />
