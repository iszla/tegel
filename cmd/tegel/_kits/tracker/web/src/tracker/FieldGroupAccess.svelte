<!-- @component Who may see a restricted group of fields. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import { api } from "./api";
  import { attempt } from "./attempt";
  import { findSomebody } from "./choices";
  import { forgetFields } from "./fields.svelte";
  import { subjectName } from "./names.svelte";
  import Picker from "./Picker.svelte";

  let { group }: { group: string } = $props();

  const load = new Load(() => api.fieldGroupAccess(group));
  const set = (subject: string, role: string) =>
    void attempt(async () => {
      await api.setFieldGroupRole(group, subject, role);
      forgetFields();
      await load.reload();
    });
</script>

{#snippet add()}<Icon name="plus" />{t("Let someone see it")}{/snippet}

<Failure text={load.error} />
{#if load.data?.length}<div class="ui-row">{#each load.data as a (a.subject)}<Tag text={subjectName(a.subject)} onremove={() => set(a.subject, "")} />{/each}</div>
{:else if load.data}<p class="ui-muted">{t("Only owners see these fields.")}</p>{/if}
<div><Picker label={t("Let someone see it")} button={add} search={findSomebody} align="start" onpick={(who) => set(`user:${who.id}`, "tracker-field-viewer")} /></div>
