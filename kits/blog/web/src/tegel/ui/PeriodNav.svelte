<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:99668e7634c3e05dd508103c9865d935db700d51825c70558e62cdf8d487a08f -->
<!-- @component Goes from one day, week, month or year to the next. `value` is its first day, "2026-12-21". -->
<script lang="ts">
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { formatDay, move, startOf, today, weekOf, type PeriodKind } from './period'
  import { language } from './words.svelte'

  let { kind, value = $bindable(today()), max, onchange }: {
    kind: PeriodKind
    value?: string
    /** No later than the period with this day. */
    max?: string
    onchange?: (first: string) => void
  } = $props()

  const first = $derived(startOf(kind, value))
  const now = $derived(startOf(kind, today()))
  const text = $derived.by(() => {
    if (kind === 'week') { const { week, year } = weekOf(first); return language.t.week(week, year) }
    if (kind === 'year') return first.slice(0, 4)
    return formatDay(first, language.locale, kind === 'day' ? { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' } : { month: 'long', year: 'numeric' })
  })
  const back = $derived({ day: language.t.today, week: language.t.thisWeek, month: language.t.thisMonth, year: language.t.thisYear }[kind])
  const last = $derived(max !== undefined && first >= startOf(kind, max))

  function go(to: string) {
    value = to
    onchange?.(to)
  }
</script>

<div class="ui-period" role="group" aria-label={text}>
  <Button variant="ghost" square aria-label={language.t.previous} onclick={() => go(move(kind, first, -1))}><Icon name="left" /></Button>
  <span class="ui-period-text" aria-live="polite">{text}</span>
  <Button variant="ghost" square aria-label={language.t.next} aria-disabled={last} onclick={() => { if (!last) go(move(kind, first, 1)) }}><Icon name="right" /></Button>
  {#if first !== now}<Button small onclick={() => go(now)}>{back}</Button>{/if}
</div>
