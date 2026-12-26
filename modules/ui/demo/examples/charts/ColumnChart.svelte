<script lang="ts">
  import ColumnChart from '../../../browser/ui/ColumnChart.svelte'
  import { language } from '../../../browser/ui/words.svelte'

  const format = (hours: number) => `${language.number(hours, { maximumFractionDigits: 1 })} h`
  const days = Array.from({ length: 30 }, (_, i) => ({ name: String(i + 1), title: `${i + 1} November`, values: [Math.round(Math.abs(Math.sin(i * 1.7)) * 35) / 10] }))
  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'].map((name, i) => ({ name, values: [2 + (i * 3) % 5, (i * 2) % 4, i % 3] }))
</script>

<div class="ui-stack">
  <ColumnChart label="Hours read each day" series={['Hours']} {format} data={days} />
  <ColumnChart label="Books read each month, by format" series={['EPUB', 'CBZ', 'Audio']} data={months} />
</div>
