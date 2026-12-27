<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2bff7e51767ca7dae355557eb42324b79838d2c6bf0555487ee5aaecd321ef18 -->
<!-- @component Light, dark or as the system. -->
<script lang="ts">
  import Choice from './Choice.svelte'
  import { theme } from './page.svelte'
  import { language } from './words.svelte'
</script>

<Choice label={language.t.theme} bind:value={() => theme.choice, (choice) => theme.set(choice)}
  options={[{ value: 'light', label: language.t.light, icon: 'sun' }, { value: 'dark', label: language.t.dark, icon: 'moon' }, { value: 'system', label: language.t.system, icon: 'system' }]} />
