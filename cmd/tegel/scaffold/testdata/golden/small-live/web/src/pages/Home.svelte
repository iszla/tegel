<script lang="ts">
  import { pageTitle } from "../tegel/ui/page.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";

  pageTitle("pulse", () => "Home");
</script>

<div class="ui-stack">
  <PageHead title="pulse" />
  <p>This page is web/src/pages/Home.svelte. Run task dev and task web:dev, and changes to it show here at once.</p>
</div>
