<!-- @component Which notifications to get. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Switch from "../tegel/ui/Switch.svelte";
  import { api } from "./api";
  import { kinds } from "./kinds";
  import { t } from "./language.svelte";

  const choices = new Load(api.noticeKinds);
  const change = new Action();
  const all = kinds();
  const turn = (id: string, on: boolean) =>
    change.run(async () => {
      await api.setNoticeKind(id, on);
      await choices.reload();
    });
</script>

<Section title={t("Notifications")} sub={t("What you are told about, behind the bell.")}>
  <div class="ui-options">
    {#each choices.data ?? [] as { id, name, on } (id)}<Switch checked={on} onchange={(wanted) => void turn(id, wanted)}>{all[id] ? t(all[id].label) : name}</Switch>{/each}
  </div>
  <Failure text={change.error ?? choices.error} />
</Section>
