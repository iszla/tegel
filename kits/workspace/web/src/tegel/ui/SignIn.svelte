<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ce33da67a6e24471757684fe6a0bb6cdfe71153206f7b140d8a9d4581fef5c52 -->
<!--
@component
The page in front of the others: a username and password, the way to a sign-in
provider, or both. With `first` it makes the first account. What `onsignin`
throws is shown; with tegel's own accounts it is `signIn` from `signin.ts`.
`children` take the place of all that, such as when the server doesn't answer.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Failure from './Failure.svelte'
  import Field from './Field.svelte'
  import Input from './Input.svelte'
  import { Action } from './load.svelte'
  import Notice from './Notice.svelte'
  import type { Credentials } from './signin'
  import { language } from './words.svelte'

  let { brand, title, text, notice, first = false, username = $bindable(''), minlength = 8, onsignin, provider, foot, children }: {
    /** The service's name or mark, as the heading. */
    brand?: Snippet
    /** Without a brand it is the heading, and "Sign in" by itself. */
    title?: string
    text?: string
    /** Such as why someone is back here. */
    notice?: string
    first?: boolean
    username?: string
    /** Of a new password. */
    minlength?: number
    onsignin?: (who: Credentials) => unknown
    provider?: { name: string; href: string }
    foot?: Snippet
    children?: Snippet
  } = $props()

  let password = $state('')
  let field = $state<HTMLInputElement>()
  const action = new Action()
  const button = $derived(first ? language.t.createAccount : language.t.signIn)

  $effect(() => field?.focus())
  function onsubmit(event: SubmitEvent) {
    event.preventDefault()
    void action.run(() => onsignin?.({ username, password }))
  }
</script>

<main class="ui-signin">
  {#if brand}
    <h1 class="ui-signin-brand">{@render brand()}</h1>
    {#if title}<h2>{title}</h2>{/if}
  {:else}
    <h1>{title ?? button}</h1>
  {/if}
  {#if text}<p>{text}</p>{/if}
  {#if notice}<Notice>{notice}</Notice>{/if}
  {#if children}
    {@render children()}
  {:else}
    {#if onsignin}
      <form class="ui-stack" {onsubmit}>
        <Field label={language.t.username}><Input bind:element={field} bind:value={username} name="username" autocomplete="username" autocapitalize="none" spellcheck={false} required /></Field>
        <Field label={language.t.password} help={first ? language.t.passwordLength(minlength) : undefined}>
          <Input bind:value={password} name="password" type="password" autocomplete={first ? 'new-password' : 'current-password'} minlength={first ? minlength : undefined} required />
        </Field>
        <Failure text={action.error} />
        <Button type="submit" variant="primary" busy={action.busy}>{button}</Button>
      </form>
    {/if}
    {#if provider}
      {#if onsignin}<div class="ui-signin-or">{language.t.or}</div>{/if}
      <Button href={provider.href} variant={onsignin ? undefined : 'primary'}>{language.t.signInWith(provider.name)}</Button>
    {/if}
  {/if}
  {@render foot?.()}
</main>
