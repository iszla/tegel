<!-- @component What a `Picker` opens: a field that filters, and what there is to pick. -->
<script lang="ts">
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { t } from "../workspace";
  import type { Choice } from "./choices";
  import Face from "./Face.svelte";
  import StatusIcon from "./StatusIcon.svelte";
  import TypeIcon from "./TypeIcon.svelte";

  let { label, value, choices = [], search, onpick }: { label: string; value?: string; choices?: Choice[]; search?: (text: string) => Promise<Choice[]>; onpick: (choice: Choice) => void } = $props();

  const id = $props.id();
  let text = $state("");
  let active = $derived((void text, 0));
  let found = $state.raw<{ text: string; list: Choice[] }>();
  let failed = $state(false);
  // Enter before the answer for what was typed is here picks its first when it comes.
  let eager = false;

  const ready = $derived(!search || found?.text === text);
  const list = $derived(search ? (found?.list ?? []) : choices.filter((c) => `${c.label} ${c.hint ?? ""}`.toLowerCase().includes(text.trim().toLowerCase())));

  $effect(() => {
    if (!search) return;
    const [ask, asked] = [search, text];
    let here = true;
    const timer = setTimeout(
      async () => {
        const answer = await ask(asked).catch(() => undefined);
        if (!here) return;
        failed = !answer;
        found = { text: asked, list: answer ?? [] };
        if (eager && answer?.[0]) onpick(answer[0]);
        eager = false;
      },
      asked ? 150 : 0,
    );
    return () => {
      here = false;
      clearTimeout(timer);
    };
  });

  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (event.key === "Enter") {
      event.preventDefault();
      if (!ready) eager = true;
      else if (list[active]) onpick(list[active]);
    } else if ((event.key === "ArrowDown" || event.key === "ArrowUp") && list.length) {
      event.preventDefault();
      active = (active + (event.key === "ArrowDown" ? 1 : list.length - 1)) % list.length;
      document.getElementById(`${id}-${active}`)?.scrollIntoView({ block: "nearest" });
    }
  }
</script>

<div class="picker">
  <Input bind:value={text} aria-label={label} placeholder={label} autofocus autocomplete="off" spellcheck={false} role="combobox" aria-expanded="true" aria-controls="{id}-list" aria-activedescendant={list.length ? `${id}-${active}` : undefined} {onkeydown} />
  <div class="list" id="{id}-list" role="listbox" aria-label={label}>
    {#each list as choice, i (choice.id)}
      <!-- svelte-ignore a11y_click_events_have_key_events (the field has the keys) -->
      <div id="{id}-{i}" class="ui-item" role="option" tabindex="-1" aria-selected={choice.id === value} data-active={i === active} onmousedown={(event) => event.preventDefault()} onclick={() => onpick(choice)}>
        {#if choice.person !== undefined}<Face id={choice.person} />{:else if choice.type}<TypeIcon id={choice.type} />{:else if choice.category}<StatusIcon category={choice.category} />{/if}
        <span class="ui-item-text">{choice.label}</span>
        {#if choice.hint}<span class="ui-item-hint">{choice.hint}</span>{/if}
        <Icon name="check" class="ui-item-check" />
      </div>
    {/each}
  </div>
  {#if !list.length}<p class="ui-muted" role="status">{failed ? t("The search didn't work") : ready ? t("Nothing matches") : t("Loading…")}</p>{/if}
</div>

<style>
  .picker {
    display: grid;
    gap: 0.4rem;
    width: min(20rem, 80vw);
  }
  .list {
    max-height: 18rem;
    overflow-y: auto;
  }
</style>
