<!-- @component A report: how to read it, the chart, and all of its numbers as a CSV file. -->
<script lang="ts">
  import type { Snippet } from "svelte";
  import Download from "@lucide/svelte/icons/download";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { t } from "../workspace";
  import { csv } from "./csv";

  let { title, read, file, head, rows, error, children }: { title: string; read: string; /** The file's name, without ".csv". */ file: string; head: string[]; rows: (string | number)[][]; error?: string; children: Snippet } = $props();

  function save() {
    const link = document.createElement("a");
    link.href = URL.createObjectURL(new Blob([csv([head, ...rows])], { type: "text/csv" }));
    link.download = `${file}.csv`;
    link.click();
    URL.revokeObjectURL(link.href);
  }
</script>

<Section {title} sub={read}>
  {#snippet actions()}<Button disabled={!rows.length} onclick={save}><Download class="ui-icon" />{t("CSV")}</Button>{/snippet}
  {#if error}<Failure text={error} />{:else}{@render children()}{/if}
</Section>
