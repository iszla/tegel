<!-- @component The time of a day, written as 90m, 1.5h or 1h 30m. Enter and the arrow keys go to the cells around it. -->
<script lang="ts">
  import Input from "../tegel/ui/Input.svelte";
  import { formatDuration, parseDuration } from "./days";

  let { minutes, cell, label, onsave, onmove }: { minutes: number; cell: string; label: string; onsave: (minutes: number) => void; onmove: (down: number, right: number) => void } = $props();

  let text = $derived(formatDuration(minutes));
  let wrong = $derived((void minutes, false));

  function done() {
    const value = parseDuration(text);
    wrong = value === null || value > 24 * 60;
    if (value === null || wrong) return;
    text = formatDuration(value);
    if (value !== minutes) onsave(value);
  }
  function onkeydown(event: KeyboardEvent & { currentTarget: HTMLInputElement }) {
    const field = event.currentTarget;
    const go = (down: number, right: number) => {
      event.preventDefault();
      onmove(down, right);
    };
    if (event.key === "Enter") go(1, 0);
    else if (event.key === "ArrowDown") go(1, 0);
    else if (event.key === "ArrowUp") go(-1, 0);
    else if (event.key === "ArrowRight" && field.selectionStart === field.value.length) go(0, 1);
    else if (event.key === "ArrowLeft" && field.selectionEnd === 0) go(0, -1);
    else if (event.key === "Escape") {
      event.preventDefault();
      text = formatDuration(minutes);
      wrong = false;
    } else return;
    // In the last row there is nowhere to go, and it is saved all the same.
    if (event.key === "Enter" && document.activeElement === field) field.blur();
  }
</script>

<Input class="ui-input-end" data-cell={cell} aria-label={label} aria-invalid={wrong || undefined} autocomplete="off" bind:value={text} onfocus={(event) => event.currentTarget.select()} onblur={done} {onkeydown} />
