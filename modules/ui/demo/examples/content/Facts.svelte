<script lang="ts">
  import Fact from '../../../browser/ui/Fact.svelte'
  import Facts from '../../../browser/ui/Facts.svelte'
  import Tag from '../../../browser/ui/Tag.svelte'
</script>

<Facts>
  <Fact label="Author" value="Tove Jansson" href="/tables" />
  <Fact label="Published" value="June 1957" />
  <Fact label="Translated by" value="" />
  <Fact label="Tags"><Tag text="Classic" /> <Tag text="Winter" /></Fact>
</Facts>
