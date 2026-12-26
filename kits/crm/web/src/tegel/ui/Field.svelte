<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:14c1ae3533aeeffbcb0f10c39c38515d5996220df399d861ba94fc86bfe3fced -->
<!--
@component
A name for the control inside it, with help and what is wrong. The control is
tied to them by itself: `<Field label="Name"><Input bind:value={name} /></Field>`.
One control in each; Checkbox, Switch, Radio and Choice have names of their own.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import { provideField } from './field'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { label, help, error, optional = false, children }: {
    label: string
    help?: string | Snippet
    error?: string
    optional?: boolean
    children: Snippet
  } = $props()

  const id = $props.id()
  provideField(() => ({
    id,
    'aria-describedby': [error && `${id}-error`, help && `${id}-help`].filter(Boolean).join(' ') || undefined,
    'aria-invalid': error ? true : undefined,
  }))
</script>

<div class="ui-field">
  <label class="ui-field-label" for={id}>{label}{#if optional}<span class="ui-field-optional">{` (${language.t.optional})`}</span>{/if}</label>
  {@render children()}
  {#if error}<p class="ui-field-error" id="{id}-error"><Icon name="bad" />{error}</p>{/if}
  {#if help}<p class="ui-field-help" id="{id}-help">{#if typeof help === 'string'}{help}{:else}{@render help()}{/if}</p>{/if}
</div>
