<!-- @component The value of a project's own field. -->
<script lang="ts">
  import Tag from "../tegel/ui/Tag.svelte";
  import { format } from "../workspace";
  import type { Field } from "./api";
  import { nameOf } from "./names.svelte";

  let { field, values }: { field: Field; values?: string[] | null } = $props();
</script>

{#if values?.length}
  {#if field.kind === "person"}{values.map(nameOf).join(", ")}
  {:else if field.kind === "url"}<a class="ui-link" href={values[0]} target="_blank" rel="noreferrer noopener">{values[0].replace(/^https?:\/\//, "")}</a>
  {:else if field.kind === "multi_select"}<span class="ui-row">{#each values as value (value)}<Tag text={value} />{/each}</span>
  {:else if field.kind === "date"}{format.shortDate(values[0])}
  {:else}{values.join(", ")}{/if}
{/if}
