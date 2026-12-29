<!-- @component One period: what is planned against what usually gets done, its tasks with their days, and the backlog to plan from. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { format, isoDay, link, onLive, t, title } from "../workspace";
  import AddPeriod from "./AddPeriod.svelte";
  import { api } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import { DAY, utc } from "./days";
  import Keys from "./Keys.svelte";
  import Peek from "./Peek.svelte";
  import PlanBody from "./PlanBody.svelte";
  import { range } from "./words";

  let { id }: { id?: string } = $props();

  const today = isoDay();
  const periods = new Load(() => api.periods());
  const all = $derived(periods.data ?? []);
  const period = $derived(all.find((p) => p.id === id) ?? all.find((p) => p.start <= today && today <= p.end) ?? all.at(-1));
  const at = $derived(period ? all.indexOf(period) : -1);
  title(() => period?.name ?? t("Planning"));

  const periodId = $derived(period?.id);
  const plan = new Load(async () => (periodId ? await api.plan(periodId) : undefined));
  onLive("tasks", () => void plan.reload());

  const sub = $derived.by(() => {
    if (!period) return "";
    const week = Math.floor((utc(today) - utc(period.start)) / (7 * DAY)) + 1;
    const weeks = Math.ceil((utc(period.end) - utc(period.start) + DAY) / (7 * DAY));
    const recorded = period.started
      ? t("plan recorded {started}, for “planned and delivered”", { started: format.shortDate(period.started) })
      : period.start > today
        ? t("the plan is recorded when the period starts")
        : t("no plan recorded at the start yet");
    return [range(period.start, period.end), week >= 1 && week <= weeks && t("week {week} of {weeks}", { week, weeks }), recorded].filter(Boolean).join(" · ");
  });
  let adding = $state(false);

  async function record() {
    if (await attempt(() => api.takePeriodStart(period!.id))) toast.ok(t("Saved"));
    await periods.reload();
  }
</script>

{#snippet add()}<Button onclick={() => { adding = true; }}><Icon name="plus" />{period ? t("Next period") : t("Add period")}</Button>{/snippet}
{#snippet to(i: number, label: string, icon: "left" | "right")}
  {#if all[i]}<Button square aria-label={label} href={link(`tracker/planning/${all[i].id}`)}><Icon name={icon} /></Button>{:else}<Button square aria-label={label} disabled><Icon name={icon} /></Button>{/if}
{/snippet}

<div class="ui-stack" data-full-width>
  <Failure text={periods.error ?? plan.error} />
  {#if period}
    <PageHead title={period.name} {sub}>
      {@render to(at - 1, t("Previous period"), "left")}
      {@render to(at + 1, t("Next period"), "right")}
      {#if catalog.admin && period.start <= today}
        <Button title={t("Record what is planned for the period now, for “planned and delivered”")} onclick={() => void record()}>{period.started ? t("Retake start record") : t("Record plan now")}</Button>
      {/if}
      {#if catalog.admin && !all[at + 1]}{@render add()}{/if}
    </PageHead>
    {#if plan.data?.period.id === period.id}<PlanBody plan={plan.data} {period} changed={plan.reload} />{/if}
  {:else if periods.data}
    <PageHead title={t("Planning")} />
    <Empty title={t("A period is a stretch of time, such as a quarter, that tasks are planned for. There are none yet.")} actions={catalog.admin ? add : undefined}>
      {#if !catalog.admin}{t("An owner adds the first period.")}{/if}
    </Empty>
  {/if}
</div>
{#if adding}<AddPeriod last={all.at(-1)} onclose={() => { adding = false; }} onadded={periods.reload} />{/if}
<Peek />
<Keys />
