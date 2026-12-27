<!-- @component The page of one automation; "new" is for another one, from an idea when the address says which. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import { api } from "./api";
  import AutomationEditor from "./AutomationEditor.svelte";
  import { query } from "./nav";

  let { id }: { id: string } = $props();

  const idea = $derived(query().get("idea"));
  const page = new Load(async () => {
    const [form, rule] = await Promise.all([api.automationForm(), id === "new" ? undefined : api.automation(id)]);
    return { form, rule };
  });
</script>

<Failure text={page.error} />
{#if page.data}
  {const { form, rule } = $derived(page.data)}
  {#key page.data}<AutomationEditor {form} saved={rule} start={rule ?? (idea ? form.ideas[Number(idea)]?.rule : undefined)} />{/key}
{/if}
