<!-- @component The tracker's keys, and the list of them (?). -->
<script lang="ts">
  import Dialog from "../tegel/ui/Dialog.svelte";
  import { shortcuts } from "../tegel/ui/shortcuts";
  import { go, msg, t, type Text } from "../workspace";
  import NewTask from "./NewTask.svelte";

  let creating = $state(false);
  let help = $state(false);

  const groups: { title: Text; keys: [Text, string[]][] }[] = [
    {
      title: msg("Go to"),
      keys: [
        [msg("Search"), ["Ctrl", "K"]],
        [msg("Home"), ["G", "H"]],
        [msg("Tasks"), ["G", "L"]],
        [msg("Boards"), ["G", "B"]],
        [msg("Planning"), ["G", "P"]],
        [msg("Roadmap"), ["G", "R"]],
        [msg("My week"), ["G", "W"]],
        [msg("This list"), ["?"]],
      ],
    },
    {
      title: msg("In the list"),
      keys: [
        [msg("Next, previous"), ["J", "K"]],
        [msg("Open task"), ["Enter"]],
        [msg("Select"), ["X"]],
        [msg("Status"), ["S"]],
        [msg("Assignee"), ["A"]],
        [msg("Close panel, clear"), ["Esc"]],
      ],
    },
    {
      title: msg("On tasks"),
      keys: [
        [msg("Create task"), ["C"]],
        [msg("Send a comment"), ["Ctrl", "Enter"]],
      ],
    },
  ];
</script>

<svelte:window
  onkeydown={shortcuts({
    c: () => { creating = true; },
    "?": () => { help = true; },
    "g h": () => void go(""),
    "g l": () => void go("tracker/tasks"),
    "g b": () => void go("tracker/boards"),
    "g p": () => void go("tracker/planning"),
    "g r": () => void go("tracker/roadmap"),
    "g w": () => void go("tracker/week"),
  })}
/>
{#if creating}<NewTask onclose={() => { creating = false; }} />{/if}
<Dialog bind:open={help} title={t("Keyboard shortcuts")} size="lg">
  <p class="ui-muted">{t("S and A act on the task you are at, or on every selected one.")}</p>
  <div class="ui-fields">
    {#each groups as group (group.title)}
      <section>
        <h3>{t(group.title)}</h3>
        <dl>{#each group.keys as [what, keys] (what)}<div><dt>{t(what)}</dt><dd>{#each keys as key (key)}<kbd class="ui-kbd">{key}</kbd>{/each}</dd></div>{/each}</dl>
      </section>
    {/each}
  </div>
</Dialog>

<style>
  h3 {
    margin-bottom: 0.5rem;
    font-size: 1rem;
  }
  dl > div {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    padding-block: 0.3rem;
  }
  dd {
    display: flex;
    gap: 0.25rem;
  }
</style>
