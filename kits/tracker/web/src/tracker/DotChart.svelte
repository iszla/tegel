<!-- @component Days on the way up and time to the right, with a dot for each task and lines across. The page has the same as a table. -->
<script lang="ts">
  import { ticks } from "../tegel/ui/chart";
  import { format } from "../workspace";
  import { DAY, iso, utc } from "./days";
  import { days, num } from "./words";

  let { label, from, to, dots, lines }: { label: string; from: string; to: string; dots: { id: string; at: number; value: number; name: string }[]; lines: { name: string; value: number }[] } = $props();

  const axis = $derived(ticks(Math.max(1, ...dots.map((d) => d.value), ...lines.map((l) => l.value)), true));
  const top = $derived(axis.at(-1) ?? 1);
  const [first, last] = $derived([utc(from), utc(to) + DAY]);
  const x = (at: number) => ((at - first) / (last - first)) * 100;
  const y = (value: number) => (value / top) * 100;
  const names = $derived([0, 1, 2, 3, 4].map((i) => first + ((last - DAY - first) * i) / 4));
  let shown = $state<string>();
  const dot = $derived(dots.find((d) => d.id === shown));
</script>

<div class="chart" role="img" aria-label={label}>
  <div class="area" role="presentation" onpointerleave={() => { shown = undefined; }}>
    {#each axis as tick (tick)}<div class="tick" style:bottom="{y(tick)}%"><span>{num(tick)}</span></div>{/each}
    {#each lines as line (line.name)}<div class="line" style:bottom="{y(line.value)}%"><span>{line.name} <b>{num(line.value)}</b></span></div>{/each}
    {#each dots as d (d.id)}<i class={{ on: d.id === shown }} role="presentation" style:left="{x(d.at)}%" style:bottom="{y(d.value)}%" onpointerenter={() => { shown = d.id; }} onpointerdown={() => { shown = d.id; }}></i>{/each}
    {#if dot}<div class="tip" style:bottom="{y(dot.value)}%" style:left={x(dot.at) > 55 ? undefined : `${x(dot.at)}%`} style:right={x(dot.at) > 55 ? `${100 - x(dot.at)}%` : undefined}>{dot.name}<b>{days(dot.value)}</b></div>{/if}
  </div>
  <div class="days">{#each names as at (at)}<span>{format.shortDate(iso(at))}</span>{/each}</div>
</div>

<style>
  .chart {
    padding: 0.75rem 4.5rem 0 2.25rem;
    color: var(--muted);
    font-size: var(--ui-tiny);
  }
  .area {
    position: relative;
    height: 16rem;
  }
  .tick,
  .line {
    position: absolute;
    inset-inline: 0;
    border-bottom: 1px solid var(--line);
  }
  .tick span {
    position: absolute;
    right: calc(100% + 0.5rem);
    translate: 0 -50%;
  }
  .line {
    border-bottom: 1.5px dashed var(--ink-2);
  }
  .line span {
    position: absolute;
    left: calc(100% + 0.5rem);
    color: var(--ink-2);
    line-height: 1.2;
    white-space: nowrap;
  }
  /* Two lines near each other: the upper one's name is above it. */
  .line span:not(.line ~ .line span) {
    top: 100%;
  }
  .line ~ .line span {
    bottom: 0;
  }
  /* The dot itself is smaller than what the pointer has to meet. */
  i {
    position: absolute;
    width: 20px;
    height: 20px;
    border: 5px solid transparent;
    border-radius: 50%;
    background: var(--chart-1) padding-box;
    box-shadow: inset 0 0 0 1.5px var(--surface);
    translate: -50% 50%;
  }
  .on {
    z-index: 1;
    border-width: 3px;
  }
  .tip {
    position: absolute;
    z-index: 2;
    display: grid;
    max-width: 16rem;
    margin: 0 0.75rem 0.5rem;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--line-strong);
    border-radius: var(--radius);
    background: var(--surface);
    box-shadow: var(--shadow);
    color: var(--ink);
    font-size: var(--ui-small);
    pointer-events: none;
  }
  .days {
    display: flex;
    justify-content: space-between;
    margin-top: 0.5rem;
  }
</style>
