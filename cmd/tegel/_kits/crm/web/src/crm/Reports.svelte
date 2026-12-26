<!-- @component Sums of the deals. -->
<script lang="ts">
  import BarList from "../tegel/ui/BarList.svelte";
  import ColumnChart from "../tegel/ui/ColumnChart.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import Tabs from "../tegel/ui/Tabs.svelte";
  import { format, link, MemberSelect, msg, query, setQuery, t, title } from "../workspace";
  import { api } from "./api";
  import { reason, upper } from "./words";

  title(() => t("Reports"));
  const show = $derived(query().get("show") ?? "");
  const owner = $derived(query().get("owner") ?? "");
  const currency = $derived(query().get("currency") ?? "");
  const load = new Load(() => api.report({ owner, currency }));
  const r = $derived(load.data);

  const reports = $derived([
    { value: "", label: t("Open deals by stage") },
    { value: "decided", label: t("Won and lost") },
    { value: "forecast", label: t("Expected income") },
    { value: "reasons", label: t("Why deals are lost") },
  ]);
  function address(value: string) {
    const q = new URLSearchParams(query());
    if (value) q.set("show", value);
    else q.delete("show");
    return link(q.size ? `reports?${q}` : "reports");
  }
  const money = (value: number) => format.money(value, r!.currency, true);
  const deals = (n: number) => t("{n, plural, one {# deal} other {# deals}}", { n });
</script>

<div class="ui-stack">
  <PageHead title={t("Reports")}>
    <div><MemberSelect aria-label={t("Responsible")} none={t("Everyone's")} bind:value={() => owner, (id) => setQuery({ owner: id ?? "" })} /></div>
    {#if r && r.currencies.length > 1}
      <div><Select aria-label={t("Currency")} bind:value={() => r.currency, (value) => setQuery({ currency: value ?? "" })} options={r.currencies.map((c) => ({ value: c, label: c }))} /></div>
    {/if}
  </PageHead>
  <Tabs label={t("Report")} value={show} items={reports.map((report) => ({ ...report, href: address(report.value) }))} />
  <Failure text={load.error} />
  {#if r && show === "decided"}
    {#if r.months.some((m) => m.won.count || m.lost.count)}
      {const won = $derived(t(msg("Won", "several deals")))}
      {const lost = $derived(t(msg("Lost", "several deals")))}
      <ColumnChart label={t("Won and lost")} series={[won, lost]} data={r.months.map((m) => ({ name: format.shortMonth(m.month), title: upper(format.month(m.month)), values: [m.won.value, m.lost.value] }))} format={money} />
      <Table label={t("Won and lost")}>
        <thead><tr><th>{t("Month")}</th><th class="ui-end">{won}</th><th class="ui-end">{t("Value won")}</th><th class="ui-end">{lost}</th><th class="ui-end">{t("Value lost")}</th></tr></thead>
        <tbody>
          {#each r.months as m (m.month)}
            <tr><td>{upper(format.month(m.month))}</td><td class="ui-end">{m.won.count}</td><td class="ui-end">{money(m.won.value)}</td><td class="ui-end">{m.lost.count}</td><td class="ui-end">{money(m.lost.value)}</td></tr>
          {/each}
        </tbody>
      </Table>
    {:else}<Empty title={t("No deals decided in the last 12 months")} />{/if}
  {:else if r && show === "forecast"}
    {#if r.forecast.length}
      <p class="ui-muted">{t("The value of open deals times the probability of their stage, in the month they are expected to close.")}</p>
      <BarList label={t("Expected income")} format={money} items={r.forecast.map((x) => ({ name: x.month ? upper(format.month(x.month)) : t("No date"), value: x.expected, note: `${deals(x.sum.count)} · ${t("{value} if all are won", { value: money(x.sum.value) })}` }))} />
    {:else}<Empty title={t("No open deals")} />{/if}
  {:else if r && show === "reasons"}
    {#if r.reasons.length}
      <p class="ui-muted">{t("Number of deals lost in the last 12 months.")}</p>
      <BarList label={t("Why deals are lost")} items={r.reasons.map((x) => ({ name: reason(x.reason), value: x.sum.count, note: money(x.sum.value) }))} />
    {:else}<Empty title={t("No lost deals in the last 12 months")} />{/if}
  {:else if r}
    {#if r.stages.some((s) => s.sum.count)}
      <BarList label={t("Open deals by stage")} format={money} items={r.stages.map((s) => ({ name: s.name, value: s.sum.value, note: `${deals(s.sum.count)} · ${t("{percent} probable", { percent: format.percent(s.probability / 100) })} · ${t("{value} expected", { value: money(Math.round((s.sum.value * s.probability) / 100)) })}` }))} />
    {:else}<Empty title={t("No open deals")} />{/if}
  {/if}
</div>
