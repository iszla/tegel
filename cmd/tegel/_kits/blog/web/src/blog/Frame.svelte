<!-- @component What is around the writers' pages. -->
<script lang="ts">
  import AppShell from "../tegel/ui/AppShell.svelte";
  import Pages from "../tegel/ui/Pages.svelte";
  import UserMenu from "../tegel/ui/UserMenu.svelte";
  import type { Me } from "./api";
  import { setMe } from "./me";
  import { link, router } from "./nav";

  let { me }: { me: Me } = $props();
  setMe(() => me);
</script>

<AppShell nav="top" home={link()} groups={[{ items: [{ href: link(), label: "Posts" }] }]} path={router.path}>
  {#snippet brand()}Blog{/snippet}
  {#snippet tools()}<UserMenu name={me.name} sub={me.role === "editor" ? "Editor" : "Writer"} />{/snippet}
  <Pages {router} />
</AppShell>
