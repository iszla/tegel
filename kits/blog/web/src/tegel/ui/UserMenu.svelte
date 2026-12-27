<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:66a7cd9f636a600214e9cfb63c12cd15fbfba3cb699786f545a4615cfee74043 -->
<!-- @component Who is signed in, and what is about them: the service's `MenuItem`s, the theme and signing out. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Avatar from './Avatar.svelte'
  import Menu from './Menu.svelte'
  import MenuItem from './MenuItem.svelte'
  import { theme, type ThemeChoice } from './page.svelte'
  import { language } from './words.svelte'

  let { name, id, sub, src, fixed = false, onsignout, children }: {
    name: string
    id?: string
    /** Such as the e-mail address. */
    sub?: string
    src?: string
    /** For a service that is always dark, or always light. */
    fixed?: boolean
    onsignout?: () => void
    children?: Snippet
  } = $props()

  const themes = $derived<{ value: ThemeChoice; label: string; icon: 'sun' | 'moon' | 'system' }[]>([
    { value: 'light', label: language.t.light, icon: 'sun' }, { value: 'dark', label: language.t.dark, icon: 'moon' }, { value: 'system', label: language.t.system, icon: 'system' },
  ])
</script>

{#snippet button()}<Avatar {name} {id} {src} alone />{/snippet}

<Menu {button} variant="ghost" square align="end">
  <div class="ui-menu-head"><b>{name}</b>{#if sub}<br />{sub}{/if}</div>
  {#if children}<hr />{@render children()}{/if}
  {#if !fixed}
    <hr />
    <div class="ui-menu-head">{language.t.theme}</div>
    {#each themes as { value, label, icon } (value)}
      <MenuItem {icon} checked={theme.choice === value} onclick={() => theme.set(value)}>{label}</MenuItem>
    {/each}
  {/if}
  {#if onsignout}<hr /><MenuItem icon="sign-out" onclick={onsignout}>{language.t.signOut}</MenuItem>{/if}
</Menu>
