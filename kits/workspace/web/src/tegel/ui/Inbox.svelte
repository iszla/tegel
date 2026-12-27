<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:0539e9b466f6b78db1cc8560cbbb8db9bb246084e7a0e347c4f66273eba54824 -->
<!--
@component
The bell in the bar at the top, with how much is unread, and the newest
notifications behind it. `onopen` is when to fetch them: until `notes` are
there it says that they are coming. Goes with tegel's `inbox` module.
-->
<script lang="ts" module>
  import type { Component } from 'svelte'
  import type { IconName } from './Icon.svelte'

  export interface Note {
    id: string
    title: string
    /** What it is about, who did it and when. */
    text?: string
    icon?: IconName | Component<any>
    href?: string
    unread?: boolean
  }
</script>

<script lang="ts" generics="N extends Note">
  import Button from './Button.svelte'
  import Failure from './Failure.svelte'
  import Icon from './Icon.svelte'
  import Popover from './Popover.svelte'
  import { language } from './words.svelte'

  let { unread = 0, notes, error, onopen, onpick, onreadall }: {
    unread?: number
    notes?: N[]
    error?: string
    onopen?: () => void
    /** One was opened, so it is read. */
    onpick?: (note: N) => void
    onreadall?: () => void
  } = $props()

  let open = $state(false)
  $effect(() => { if (open) onopen?.() })
</script>

{#snippet bell()}<Icon name="bell" />{#if unread}<span class="ui-count">{unread > 99 ? '99+' : language.number(unread)}</span>{/if}{/snippet}

<span class="ui-inbox">
  <Popover bind:open button={bell} label={unread ? language.t.unread(language.number(unread)) : language.t.inbox} panelLabel={language.t.inbox} variant="ghost" square align="end" panelClass="ui-inbox-list">
    {#snippet children(close)}
      <div class="ui-inbox-head">
        <b>{language.t.inbox}</b>
        {#if unread && onreadall}<Button variant="ghost" small onclick={onreadall}>{language.t.readAll}</Button>{/if}
      </div>
      <Failure text={error} />
      {#each notes ?? [] as note (note.id)}
        <svelte:element this={note.href === undefined ? 'button' : 'a'} href={note.href} type={note.href === undefined ? 'button' : undefined} role={note.href === undefined ? undefined : 'link'} class={['ui-item', note.unread && 'ui-inbox-unread']}
          onclick={() => { onpick?.(note); setTimeout(close) }}>
          {#if typeof note.icon === 'string'}<Icon name={note.icon} />{:else if note.icon}<note.icon class="ui-icon" aria-hidden="true" />{:else}<Icon name="bell" />{/if}
          <span class="ui-item-text"><b>{note.title}</b>{#if note.unread}<span class="ui-hidden"> ({language.t.new})</span>{/if}{#if note.text}<span class="ui-item-hint">{note.text}</span>{/if}</span>
        </svelte:element>
      {:else}
        {#if !error}<p class="ui-list-note" role="status">{notes ? language.t.noNotes : language.t.loading}</p>{/if}
      {/each}
    {/snippet}
  </Popover>
</span>
