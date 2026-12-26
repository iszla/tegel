<script lang="ts">
  import { greet } from "../client";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import { pageTitle } from "../tegel/ui/page.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";

  pageTitle("portal", () => "Home");

  const greeting = new Load(async () => {
    const { data, error } = await greet({ path: { name: "world" } });
    if (!data) throw new Error(error?.detail ?? "The server can't be reached.");
    return data.message;
  });
</script>

<div class="ui-stack">
  <PageHead title="portal" />
  <Failure text={greeting.error} onretry={greeting.reload} />
  {#if greeting.data}<p>{greeting.data}</p>{/if}
  <p><a class="ui-link" href="/docs">API docs</a></p>
</div>
