<!-- @component What an app's webhook was sent, the latest first. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, msg, t } from "../workspace";
  import { api } from "./api";
  import { attempt } from "./attempt";
  import { when } from "./words";

  let { app, name }: { app: string; name: string } = $props();

  const load = new Load(() => api.appAttempts(app));
  const took = (ms: number) => (ms < 1000 ? `${ms} ms` : `${format.number(Math.round(ms / 100) / 10)} s`);
</script>

<Failure text={load.error} />
{#if load.data?.length}
  <Table label={t("Webhook: {name}", { name })}>
    <thead><tr><th>{t("Time")}</th><th>{t("Event")}</th><th>{t("Response")}</th><th class="ui-end">{t("Took")}</th><th>{t(msg("Note", "a delivery"))}</th><th><span class="ui-hidden">{t("Redeliver")}</span></th></tr></thead>
    <tbody>
      {#each load.data as a (`${a.deliveryId}-${a.attempt}`)}
        <tr>
          <td>{when(a.at)}</td>
          <td>{a.event}</td>
          <td><Tag tone={a.status === "succeeded" ? "ok" : "bad"} text={String(a.responseCode || a.status)} /></td>
          <td class="ui-end">{took(a.latencyMs)}</td>
          <td class="ui-muted">{a.error || (a.attempt > 1 ? t("Attempt {n}", { n: a.attempt }) : "")}</td>
          <td class="ui-tight"><Button small onclick={() => void attempt(async () => { await api.redeliverApp(app, a.deliveryId); await load.reload(); })}>{t("Redeliver")}</Button></td>
        </tr>
      {/each}
    </tbody>
  </Table>
{:else if load.data}<p class="ui-muted">{t("Nothing sent yet.")}</p>{/if}
<div><Button small onclick={() => void load.reload()}>{t("Refresh")}</Button></div>
