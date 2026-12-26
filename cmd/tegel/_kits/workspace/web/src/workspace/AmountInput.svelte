<!-- @component An amount, written as people write amounts and kept in the currency's smallest unit; undefined when it is empty or isn't one. -->
<script lang="ts">
  import type { HTMLInputAttributes } from "svelte/elements";
  import Input from "../tegel/ui/Input.svelte";
  import { format, parseMoney } from "./format";

  let { value = $bindable(), currency = "SEK", suffix = false, onchange, ...rest }: {
    value?: number;
    currency?: string;
    /** Shows the currency in the field. */
    suffix?: boolean;
    onchange?: (value: number | undefined) => void;
  } & Omit<HTMLInputAttributes, "value" | "onchange" | "type"> = $props();

  /** What is being typed; the amount is written out otherwise. */
  let typed = $state<string>();
  const written = $derived(value === undefined ? "" : format.amount(value, currency));
  function type(next: string) {
    typed = next;
    value = parseMoney(next, currency) ?? undefined;
    onchange?.(value);
  }
  function onblur() {
    // What isn't an amount stays, so that it can be mended.
    if (value !== undefined || !typed?.trim()) typed = undefined;
  }
</script>

<Input class="ui-input-end" inputmode="decimal" autocomplete="off" after={suffix ? currency : undefined} aria-invalid={typed?.trim() && value === undefined ? true : undefined} bind:value={() => typed ?? written, type} {onblur} {...rest} />
