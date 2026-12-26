<!-- @component The time of the roadmap: a bar for each row, to drag to other days, over the months and the periods. The task itself has the same days as fields. -->
<script module lang="ts">
  /** The heights in pixels of a row, and of the periods and months above them. */
  export const ROW = 44;
  export const HEAD = 56;
</script>

<script lang="ts">
  import { format, isoDay, t } from "../workspace";
  import { api, type Period, type Task } from "./api";
  import { attempt } from "./attempt";
  import { addMonths, DAY, iso, utc } from "./days";
  import { doneShare, type Row } from "./rows";
  import { monthName, range } from "./words";

  let { rows, start, end, periods, blocks, short, changed }: { rows: Row[]; /** The first day, and the day after the last. */ start: string; end: string; periods: Period[]; blocks: { from: string; to: string }[]; /** Little room for the months' names. */ short: boolean; changed: () => Promise<unknown> } = $props();

  type Span = { from: number; to: number; faint?: Period };
  /** From the start to the day due. A missing end is the period's, and a task with only a period has a faint bar. */
  function span(task: Task): Span | undefined {
    const p = periods.find((x) => x.id === task.periodId);
    const from = task.start ? utc(task.start) : p ? utc(p.start) : task.due ? utc(task.due) - 14 * DAY : undefined;
    const to = task.due ? utc(task.due) + DAY : p ? utc(p.end) + DAY : task.start ? utc(task.start) + 14 * DAY : undefined;
    if (from === undefined || to === undefined) return;
    return { from, to: Math.max(to, from + DAY), faint: task.start || task.due ? undefined : p };
  }

  let width = $state(1);
  let drag = $state.raw<{ id: string; part: "start" | "end" | "both"; x: number; days: number }>();
  const [first, last] = $derived([utc(start), utc(end)]);
  const at = (ms: number) => ((ms - first) / (last - first)) * 100;
  const spans = $derived(
    new Map(
      rows.map(({ task }) => {
        const s = span(task);
        if (!s || drag?.id !== task.id) return [task.id, s];
        const by = drag.days * DAY;
        return [task.id, { ...s, from: drag.part === "end" ? s.from : Math.min(s.from + by, drag.part === "start" ? s.to - DAY : Infinity), to: drag.part === "start" ? s.to : Math.max(s.to + by, drag.part === "end" ? s.from + DAY : 0) }];
      }),
    ),
  );
  const months = $derived.by(() => {
    const all: string[] = [];
    for (let m = start; m < end; m = addMonths(m, 1)) all.push(m);
    return all;
  });
  const rowOf = $derived(new Map(rows.map((r, i) => [r.task.id, i])));
  const lines = $derived(
    blocks.flatMap(({ from, to }) => {
      const [a, b, i, j] = [spans.get(from), spans.get(to), rowOf.get(from), rowOf.get(to)];
      return a && b && i !== undefined && j !== undefined ? [{ key: from + to, x1: at(a.to), x2: at(b.from), i, j, late: a.to > b.from, text: t("{from} blocks {to}.", { from: rows[i].task.key, to: rows[j].task.key }) }] : [];
    }),
  );
  const today = utc(isoDay());
  const middle = (i: number) => HEAD + (i + 0.5) * ROW;

  function grab(event: PointerEvent & { currentTarget: HTMLElement }, id: string) {
    if (event.button !== 0) return;
    const { left, right } = event.currentTarget.getBoundingClientRect();
    const part = event.clientX - left < 8 ? "start" : right - event.clientX < 8 ? "end" : "both";
    event.currentTarget.setPointerCapture?.(event.pointerId);
    drag = { id, part, x: event.clientX, days: 0 };
  }
  const follow = (event: PointerEvent) => {
    if (drag) drag = { ...drag, days: Math.round(((event.clientX - drag.x) / width) * ((last - first) / DAY)) };
  };
  async function drop() {
    const to = drag && spans.get(drag.id);
    const moved = drag;
    if (to && moved?.days) {
      await attempt(() => api.update(moved.id, { start: iso(to.from), due: iso(to.to - DAY) }));
      await changed();
    }
    drag = undefined;
  }
</script>

<div class="time" style:--head="{HEAD}px" style:height="{HEAD + rows.length * ROW}px" bind:clientWidth={width}>
  {#each periods as p (p.id)}
    {const from = $derived(Math.max(0, at(utc(p.start))))}
    {const to = $derived(Math.min(100, at(utc(p.end) + DAY)))}
    {#if to > 0 && from < 100}<div class="period" style:left="{from}%" style:width="{to - from}%"><b title={p.name}>{p.name}</b></div>{/if}
  {/each}
  {#each months as m (m)}<span class="month" style:left="{at(utc(m))}%" style:width="{at(utc(addMonths(m, 1))) - at(utc(m))}%">{monthName(m, short)}</span>{/each}
  {#each rows as { task, depth, under }, i (task.id)}
    <div class="row" style:top="{HEAD + i * ROW}px"></div>
    {const s = $derived(spans.get(task.id))}
    {#if s && s.to > first && s.from < last}
      {const share = $derived(doneShare(task))}
      <div
        class={["bar", depth === 0 && under > 0 && "top", s.faint && "faint", drag?.id === task.id && "dragged"]}
        role="img"
        aria-label={`${task.key} ${task.title}: ${range(iso(s.from), iso(s.to - DAY))}`}
        title={`${task.key} ${task.title}: ${range(iso(s.from), iso(s.to - DAY))}`}
        style:top="{middle(i)}px"
        style:left="{at(s.from)}%"
        style:width="{at(s.to) - at(s.from)}%"
        onpointerdown={(event) => grab(event, task.id)}
        onpointermove={follow}
        onpointerup={() => void drop()}
        onpointercancel={() => { drag = undefined; }}
      >
        {#if !s.faint}<i style:width="{share * 100}%"></i>{/if}
        <span style:padding-inline-start={at(s.from) < 0 ? `calc(${(-at(s.from) / (at(s.to) - at(s.from))) * 100}% + 0.5rem)` : undefined}>{s.faint ? t("Target: {name}", { name: s.faint.name }) : format.percent(Math.round(share * 100) / 100)}</span>
      </div>
    {/if}
  {/each}
  {#if today >= first && today < last}<div class="today" style:left="{at(today)}%" title={t("Today")}></div>{/if}
  <svg aria-hidden="true">
    {#each lines as l (l.key)}
      <g class={{ late: l.late }}>
        <line x1="{l.x1}%" y1={middle(l.i)} x2="{l.x2}%" y2={middle(l.j)} />
        <circle cx="{l.x2}%" cy={middle(l.j)} r="3" />
      </g>
    {/each}
  </svg>
  <ul class="ui-hidden">{#each lines as l (l.key)}<li>{l.text}</li>{/each}</ul>
</div>

<style>
  .time {
    position: relative;
    overflow: clip;
  }
  .period {
    position: absolute;
    inset-block: 0;
    container-type: inline-size;
    border-inline-start: 1px solid var(--line);
  }
  .period:nth-child(odd) {
    background: color-mix(in oklab, var(--ink) 2.5%, transparent);
  }
  .period b,
  .month {
    overflow: hidden;
    padding-inline: 0.5rem;
    color: var(--muted);
    font-size: var(--ui-tiny);
    line-height: calc(var(--head) / 2);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .period b {
    display: block;
  }
  /* No room for a name: it is in the title. */
  @container (max-width: 3.5rem) {
    .period b {
      visibility: hidden;
    }
  }
  .month {
    position: absolute;
    top: calc(var(--head) / 2);
    border-top: 1px solid var(--line);
    border-inline-start: 1px solid var(--line);
  }
  .row {
    position: absolute;
    inset-inline: 0;
    border-top: 1px solid var(--line);
  }
  .bar {
    position: absolute;
    display: flex;
    align-items: center;
    height: 1.5rem;
    overflow: hidden;
    border: 1px solid var(--line-strong);
    border-radius: var(--radius-sm);
    background: var(--surface);
    font-size: var(--ui-tiny);
    font-weight: 600;
    white-space: nowrap;
    cursor: grab;
    touch-action: pan-y;
    translate: 0 -50%;
    user-select: none;
  }
  .bar::before,
  .bar::after {
    position: absolute;
    z-index: 1;
    inset-block: 0;
    width: 8px;
    content: "";
    cursor: ew-resize;
  }
  .bar::before {
    inset-inline-start: 0;
  }
  .bar::after {
    inset-inline-end: 0;
  }
  .bar i {
    position: absolute;
    inset-block: 0;
    inset-inline-start: 0;
    background: var(--accent-soft);
  }
  .bar span {
    position: relative;
    padding-inline: 0.5rem;
  }
  .top {
    border-color: var(--accent);
  }
  .faint {
    border-style: dashed;
    background: none;
    color: var(--muted);
  }
  .dragged {
    box-shadow: var(--shadow);
    cursor: grabbing;
  }
  .today {
    position: absolute;
    top: var(--head);
    bottom: 0;
    width: 2px;
    background: var(--accent);
  }
  svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    pointer-events: none;
  }
  g {
    fill: var(--icon);
    stroke: var(--icon);
    stroke-width: 1.5;
  }
  .late {
    fill: var(--bad);
    stroke: var(--bad);
  }
  .late line {
    stroke-dasharray: 4 3;
  }
</style>
