<!-- @component A button that shows a value, and a list with a search to pick another from. The choices are `choices`, or what `search` finds. -->
<script lang="ts">
  import type { Snippet } from "svelte";
  import Popover from "../tegel/ui/Popover.svelte";
  import type { Choice } from "./choices";
  import PickerList from "./PickerList.svelte";

  let { open = $bindable(false), label, button, value, choices, search, small = false, variant = "plain", align, onpick }: {
    open?: boolean;
    /** What is picked, for the search field and for who can't see the button. */
    label: string;
    button: Snippet | string;
    value?: string;
    choices?: Choice[];
    search?: (text: string) => Promise<Choice[]>;
    small?: boolean;
    variant?: "plain" | "primary" | "ghost";
    align?: "start" | "end";
    onpick: (choice: Choice) => void;
  } = $props();
</script>

<Popover bind:open {button} {small} {variant} {align} panelLabel={label}>
  {#snippet children(close)}
    <PickerList {label} {value} {choices} {search} onpick={(choice) => { close(); onpick(choice); }} />
  {/snippet}
</Popover>
