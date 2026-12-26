<!-- @component Opened with Ctrl+K: pages at once, and what the kits find after two letters. -->
<script lang="ts">
  import SearchPalette, { type Hit } from "../tegel/ui/SearchPalette.svelte";
  import { api } from "./api";
  import { workspace } from "./current.svelte";
  import { kinds } from "./kinds";
  import { t } from "./language.svelte";
  import { link } from "./nav";

  let { open = $bindable(false) }: { open?: boolean } = $props();

  let stop = new AbortController();
  async function search(text: string): Promise<Hit[]> {
    stop.abort();
    stop = new AbortController();
    const all = kinds();
    const pages = workspace.areas
      .flatMap((area) => area.menu ?? [])
      .filter((m) => workspace.can(m.perm) && t(m.label).toLowerCase().includes(text.toLowerCase()))
      .map((m) => ({ label: t(m.label), href: link(m.path), icon: m.icon, group: t("Pages") }));
    const groups = text.length < 2 ? [] : await api.search(text, stop.signal);
    return [
      ...groups.flatMap(({ kind, hits }) => hits.map((h) => ({ label: h.title, hint: h.detail, href: link(h.path), icon: all[kind]?.icon, group: all[kind] ? t(all[kind].label) : kind }))),
      ...pages,
    ];
  }
</script>

<SearchPalette bind:open {search} label={t("Search everything")} />
