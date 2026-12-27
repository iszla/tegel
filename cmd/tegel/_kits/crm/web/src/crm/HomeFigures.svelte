<!-- @component The first page's three numbers, in the company's currency. -->
<script lang="ts">
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import { format, link, onLive, t } from "../workspace";
  import { api, TOPIC } from "./api";

  const report = new Load(() => api.report({}));
  onLive(TOPIC, () => void report.reload());
  const r = $derived(report.data);
  const month = $derived(r?.months.at(-1));
  const expected = $derived(r?.forecast.find((x) => x.month === month?.month));
  const open = $derived(r?.stages.reduce((sum, s) => ({ value: sum.value + s.sum.value, count: sum.count + s.sum.count }), { value: 0, count: 0 }));
  const deals = (n: number) => t("{n, plural, one {# deal} other {# deals}}", { n });
</script>

{#if r && open && month}
  <div class="ui-stats">
    <Stat label={t("Open deals")} value={format.money(open.value, r.currency, true)} sub={deals(open.count)} href={link("deals")} />
    <Stat label={t("Expected this month")} value={format.money(expected?.expected ?? 0, r.currency, true)} sub={deals(expected?.sum.count ?? 0)} href={link("reports?show=forecast")} />
    <Stat label={t("Won this month")} value={format.money(month.won.value, r.currency, true)} sub={deals(month.won.count)} href={link("reports?show=decided")} />
  </div>
{/if}
