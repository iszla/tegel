<script lang="ts">
  import AppShell from '../browser/ui/AppShell.svelte'
  import Button from '../browser/ui/Button.svelte'
  import Choice from '../browser/ui/Choice.svelte'
  import Confirm from '../browser/ui/Confirm.svelte'
  import Field from '../browser/ui/Field.svelte'
  import Icon from '../browser/ui/Icon.svelte'
  import PageHead from '../browser/ui/PageHead.svelte'
  import SearchPalette from '../browser/ui/SearchPalette.svelte'
  import Select from '../browser/ui/Select.svelte'
  import Textarea from '../browser/ui/Textarea.svelte'
  import ThemeChoice from '../browser/ui/ThemeChoice.svelte'
  import Toaster from '../browser/ui/Toaster.svelte'
  import { pageTitle } from '../browser/ui/page.svelte'
  import { shortcuts } from '../browser/ui/shortcuts'
  import { language } from '../browser/ui/words.svelte'
  import Example from './Example.svelte'
  import { examples, pages } from './examples'
  import { address } from './router.svelte'

  const files = import.meta.glob<string>('./themes/*.css', { query: '?raw', import: 'default', eager: true })
  const themes = Object.fromEntries(Object.entries(files).map(([file, css]) => [file.replace(/.*\/|\.css$/g, ''), css]))

  const saved = sessionStorage.getItem('demo-theme') ?? 'tegel'
  let theme = $state(saved in themes ? saved : 'tegel')
  let css = $state(sessionStorage.getItem('demo-css') ?? themes[saved] ?? '')
  let editing = $state(false)
  let searching = $state(false)

  // What a service has in its theme.css. Nothing else differs between the themes.
  const sheet = document.head.appendChild(document.createElement('style'))
  $effect(() => {
    sheet.textContent = css
    sessionStorage.setItem('demo-theme', theme)
    sessionStorage.setItem('demo-css', css)
  })

  const page = $derived(pages.find((p) => p.href === address.path) ?? pages[0])
  pageTitle('tegel ui', () => page.label)
</script>

<svelte:window onkeydown={shortcuts({ 'mod+k': () => { searching = true }, '/': () => { searching = true } })} />

<AppShell path={page.href} groups={[{ label: 'Components', items: pages.map((p) => ({ ...p, count: undefined })) }]}>
  {#snippet brand()}tegel ui{/snippet}
  {#snippet search()}
    <button type="button" class="ui-input find" onclick={() => { searching = true }}><Icon name="search" />Find a component <span class="ui-kbd">Ctrl K</span></button>
  {/snippet}

  <div class="page">
    <div class="look">
      <label class="theme">Theme
        <Select bind:value={() => theme, (next) => { theme = next!; css = themes[theme] }} options={Object.keys(themes).map((name) => ({ value: name, label: name }))} />
      </label>
      <ThemeChoice />
      <Choice label="Language" value={language.locale} options={[{ value: 'en', label: 'English' }, { value: 'sv', label: 'Svenska' }]} onchange={(lang) => { document.documentElement.lang = lang }} />
      <Button onclick={() => { editing = !editing }} aria-expanded={editing}>Edit theme.css</Button>
    </div>
    {#if editing}
      <Field label="theme.css" help="Changes show at once. Choose a theme again to start over.">
        <Textarea bind:value={css} rows={16} spellcheck={false} style="font-family: var(--font-mono); font-size: 0.85rem" />
      </Field>
    {/if}

    <PageHead title={page.label} sub={page.sub} />
    {#each examples.filter((example) => example.page === page.id) as example (example.name)}
      <Example {example} />
    {/each}
  </div>
</AppShell>

<SearchPalette bind:open={searching} label="Find a component" search={(text) => examples
  .filter(({ name, about }) => `${name} ${about}`.toLowerCase().includes(text.toLowerCase()))
  .map(({ name, page }) => { const at = pages.find((p) => p.id === page)!; return { label: name, group: at.label, href: `${at.href}#${name}` } })} />
<Confirm />
<Toaster />

<style>
  /* Opens the palette, but looks like the field it is. */
  .find { display: flex; align-items: center; gap: 0.6em; color: var(--muted); text-align: start; cursor: pointer; }
  .find .ui-kbd { margin-inline-start: auto; }
  .page { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.75rem; }
  .look { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; padding-bottom: 1rem; border-bottom: 1px solid var(--line); }
  .theme { display: inline-flex; align-items: center; gap: 0.6rem; font-weight: 600; }
</style>
