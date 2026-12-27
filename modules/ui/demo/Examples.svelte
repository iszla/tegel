<script lang="ts">
  import PageHead from '../browser/ui/PageHead.svelte'
  import { pageTitle } from '../browser/ui/page.svelte'
  import Example from './Example.svelte'
  import { examples, pages } from './examples'
  import { router } from './routes'

  const page = pages.find((p) => p.href === router.page?.route.path)!
  pageTitle('tegel ui', () => page.label)
</script>

<PageHead title={page.label} sub={page.sub} />
{#each examples.filter((example) => example.page === page.id) as example (example.name)}
  <Example {example} />
{/each}
