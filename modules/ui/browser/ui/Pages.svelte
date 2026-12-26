<!--
@component
Shows the page at the address, with the address's parameters as its properties:
`<Pages {router} />`, usually inside `AppShell`. `missing` replaces what is
shown for an address without a page.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Empty from './Empty.svelte'
  import Failure from './Failure.svelte'
  import type { Router } from './router.svelte'
  import { language } from './words.svelte'

  let { router, missing }: { router: Router<any>; missing?: Snippet } = $props()

  const route = $derived(router.page?.route)
  // Asked for once per route: other parameters of the same page don't load it again.
  const page = $derived(route?.load())
</script>

<!-- By route, so that the page being left goes away before it sees the next one's parameters. -->
{#key route}
  {#if page}
    {#await page}
      <p class="ui-muted">{language.t.loading}</p>
    {:then { default: Page }}
      <Page {...router.page?.params} />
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
