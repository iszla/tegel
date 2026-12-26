<!-- @component Markdown to write. "@" and a name offers people, and the one picked is mentioned: @[Name](user:id), which the server shows and notifies. -->
<script lang="ts">
  import { tick } from "svelte";
  import { showAt } from "../tegel/ui/popup";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { t } from "../workspace";
  import { api, type Person } from "./api";
  import Face from "./Face.svelte";
  import { remember } from "./names.svelte";

  let { value = $bindable(""), label, rows = 4, autofocus = false, onsend, oncancel }: { value?: string; label: string; rows?: number; autofocus?: boolean; /** Ctrl or Cmd and Enter. */ onsend?: () => void; /** Escape. */ oncancel?: () => void } = $props();

  const id = $props.id();
  let box = $state<HTMLTextAreaElement>();
  /** The @word before the cursor: where it is, and its text. */
  let word = $state.raw<{ at: number; text: string }>();
  let found = $state.raw<Person[]>([]);
  let active = $state(0);
  const offering = $derived(word !== undefined && found.length > 0);

  $effect(() => {
    if (!word) return;
    const { text } = word;
    let here = true;
    const timer = setTimeout(async () => {
      const people = await api.people(text).catch((): Person[] => []);
      remember(people);
      if (!here) return;
      found = people.slice(0, 6);
      active = 0;
    }, 100);
    return () => {
      here = false;
      clearTimeout(timer);
    };
  });

  function look(event: Event & { currentTarget: HTMLTextAreaElement }) {
    box = event.currentTarget;
    const before = box.value.slice(0, box.selectionStart);
    const match = /(^|\s)@([\p{L}\p{N}._-]{0,30})$/u.exec(before);
    word = match ? { at: before.length - match[2].length - 1, text: match[2] } : undefined;
    if (!match) found = [];
  }
  async function mention(person: Person) {
    if (!box || !word) return;
    const token = `@[${person.name.replace(/[[\]]/g, "")}](user:${person.id}) `;
    const cursor = word.at + token.length;
    value = value.slice(0, word.at) + token + value.slice(box.selectionStart);
    word = undefined;
    found = [];
    await tick();
    box.focus();
    box.setSelectionRange(cursor, cursor);
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    const handled = () => {
      event.preventDefault();
      event.stopPropagation();
    };
    if (offering && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
      handled();
      active = (active + (event.key === "ArrowDown" ? 1 : found.length - 1)) % found.length;
    } else if (offering && (event.key === "Enter" || event.key === "Tab") && !event.ctrlKey && !event.metaKey) {
      handled();
      void mention(found[active]);
    } else if (offering && event.key === "Escape") {
      handled();
      word = undefined;
      found = [];
    } else if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && onsend) {
      handled();
      onsend();
    } else if (event.key === "Escape" && oncancel) {
      handled();
      oncancel();
    }
  }
</script>

<Textarea bind:value {rows} grow {autofocus} aria-label={label} placeholder={label} maxlength={100_000} aria-autocomplete="list" aria-controls={offering ? `${id}-people` : undefined} aria-activedescendant={offering ? `${id}-${active}` : undefined} oninput={look} onclick={look} {onkeydown} onblur={() => { word = undefined; found = []; }} />
{#if offering && box}
  {const field = $derived(box)}
  <div popover="manual" class="ui-pop ui-list-pop" id="{id}-people" role="listbox" tabindex="-1" aria-label={t("People")} onmousedown={(event) => event.preventDefault()} {@attach (panel) => showAt(panel, field, { align: "start" })}>
    {#each found as person, i (person.id)}
      <!-- svelte-ignore a11y_click_events_have_key_events (the field has the keys) -->
      <div class="ui-item" id="{id}-{i}" role="option" tabindex="-1" aria-selected={i === active} data-active={i === active} onclick={() => void mention(person)}><Face id={person.id} /><span class="ui-item-text">{person.name}</span></div>
    {/each}
  </div>
{/if}
