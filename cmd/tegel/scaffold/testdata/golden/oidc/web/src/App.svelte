<script lang="ts">
  import { router } from "./routes";
  import AppShell from "./tegel/ui/AppShell.svelte";
  import Confirm from "./tegel/ui/Confirm.svelte";
  import Pages from "./tegel/ui/Pages.svelte";
  import ThemeChoice from "./tegel/ui/ThemeChoice.svelte";
  import Toaster from "./tegel/ui/Toaster.svelte";

  const groups = [{ items: [{ href: "/", label: "Home" }] }];
</script>

<AppShell {groups} path={router.path}>
  {#snippet brand()}portal{/snippet}
  {#snippet tools()}<ThemeChoice />{/snippet}
  <Pages {router} />
</AppShell>
<Toaster />
<Confirm />
