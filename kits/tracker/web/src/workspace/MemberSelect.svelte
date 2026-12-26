<!-- @component Chooses a member, the reader first, or nobody when `none` has a text. -->
<script lang="ts">
  import type { HTMLSelectAttributes } from "svelte/elements";
  import Select from "../tegel/ui/Select.svelte";
  import { workspace } from "./current.svelte";
  import { People } from "./people.svelte";

  let { value = $bindable(""), none, ...rest }: { value?: string; none?: string } & Omit<HTMLSelectAttributes, "value" | "multiple"> = $props();

  const people = new People();
  const options = $derived.by(() => {
    const { me } = workspace;
    const some = [{ value: me.id, label: me.name || me.id }, ...people.members.filter((m) => m.id !== me.id && m.name).map((m) => ({ value: m.id, label: m.name }))];
    if (none !== undefined) some.unshift({ value: "", label: none });
    // Somebody who has left, or whose name isn't here yet.
    if (!some.some((o) => o.value === value)) some.push({ value, label: value && people.name(value) });
    return some;
  });
</script>

<Select bind:value {options} {...rest} />
