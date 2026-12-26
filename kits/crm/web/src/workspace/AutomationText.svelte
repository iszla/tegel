<!-- @component A text in which the record's values can be put. -->
<script lang="ts">
  import { tick } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import type { FormField } from "./automations";
  import { t } from "./language.svelte";

  let { param, value = $bindable(), fields }: { param: FormField; value: string; fields: FormField[] } = $props();

  let box = $state<HTMLElement>();
  async function insert(field: FormField) {
    const input = box!.querySelector<HTMLInputElement | HTMLTextAreaElement>("input, textarea")!;
    const what = `{${field.id}}`;
    const from = input.selectionStart ?? value.length;
    value = value.slice(0, from) + what + value.slice(input.selectionEnd ?? from);
    await tick();
    input.focus();
    input.setSelectionRange(from + what.length, from + what.length);
  }
</script>

<div class="ui-stack text" bind:this={box}>
  <Field label={param.label}>
    {#if param.long}<Textarea bind:value rows={5} maxlength={20_000} required={param.required} />
    {:else}<Input bind:value maxlength={1000} required={param.required} autocomplete="off" />{/if}
  </Field>
  {#if fields.length > 0}
    <div class="ui-row" role="group" aria-label={t("Insert")}>
      <span class="ui-muted" aria-hidden="true">{t("Insert")}</span>
      {#each fields as field (field.id)}<Button small onclick={() => void insert(field)}>{field.label}</Button>{/each}
    </div>
  {/if}
</div>

<style>
  .text {
    gap: 0.5rem;
  }
  .text .ui-muted {
    font-size: 0.85em;
  }
</style>
