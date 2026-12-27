<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:5a8dd75035a198d8d64c3b62b72a0f9a4de53c4233df4a49fa395711819bfcba -->
<!--
@component
Shows the page at the address, with the address's parameters as its properties:
`<Pages {router} />`, usually inside `AppShell`. `missing` replaces what is
shown for an address without a page. Any other property is given to every page.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Empty from './Empty.svelte'
  import Failure from './Failure.svelte'
  import type { Router } from './router.svelte'
  import { language } from './words.svelte'

  let { router, missing, ...shared }: { router: Router<any>; missing?: Snippet; [name: string]: unknown } = $props()

  const route = $derived(router.page?.route)
  const page = $derived(route?.load())
</script>

<!-- So that the page being left goes away before it sees the next one's parameters. -->
{#key router.page?.key}
  {#if page}
    {#await page}
      <p class="ui-muted ui-late">{language.t.loading}</p>
    {:then { default: Page }}
      <Page {...shared} {...router.page?.params} />
    {:catch}
      <!-- Often a new version of the service, which doesn't have the old one's files. -->
      <Failure text={language.t.pageFailed} onretry={() => window.location.reload()} />
    {/await}
  {:else if missing}{@render missing()}{:else}
    <Empty title={language.t.noPage}>
      {#snippet actions()}<Button href="/">{language.t.toStart}</Button>{/snippet}
    </Empty>
  {/if}
{/key}
