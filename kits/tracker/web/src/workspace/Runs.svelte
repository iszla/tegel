<!-- @component What automations have done, the latest first. `brief` is for one automation's own page. -->
<script lang="ts">
  import ArrowRight from "@lucide/svelte/icons/arrow-right";
  import Clock from "@lucide/svelte/icons/clock";
  import type { Component } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import type { IconName } from "../tegel/ui/Icon.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { api, type Run } from "./api";
  import { HERE, statuses, when, why } from "./automations";
  import { t } from "./language.svelte";
  import { link } from "./nav";

  let { status = "", rule, brief = false }: { status?: string; rule: string; brief?: boolean } = $props();

  let runs = $state.raw<Run[]>();
  let more = $state(false);
  const load = new Action();
  const next = () =>
    load.run(async () => {
      const page = await api.automationRuns({ status: (status || undefined) as Run["status"] | undefined, rule: rule || undefined, before: runs?.at(-1)?.id });
      runs = [...(runs ?? []), ...page];
      more = page.length === 50;
    });
  void next();

  const icons: Record<Run["status"], IconName | Component> = { done: "check", waiting: Clock, skipped: ArrowRight, failed: "warn", stopped: "x" };
</script>

{#snippet list(shown: Run[])}
  <List label={t("Log")}>
    {#each shown as run (run.id)}
      <ListItem icon={icons[run.status]} title={`${statuses()[run.status]} · ${run.record || t("No longer there")}`} href={run.record ? link(run.path) : undefined} sub={why(run)}>
        {#snippet after()}
          {#if !brief}<a class="ui-link" href={link(`${HERE}/${run.rule}`)}>{run.ruleName}</a>{/if}
          <time class="ui-muted" datetime={run.created}>{when(run.created)}</time>
        {/snippet}
      </ListItem>
    {/each}
  </List>
{/snippet}

{#if runs?.length && brief}
  <Section title={t("Latest")}>{@render list(runs.slice(0, 10))}</Section>
{:else if runs?.length}
  {@render list(runs)}
  {#if more}<div><Button busy={load.busy} onclick={() => void next()}>{t("Show more")}</Button></div>{/if}
{:else if runs && !brief}
  <Empty title={t("Nothing here")}>{t("What the automations do is shown here.")}</Empty>
{/if}
<Failure text={load.error} />
