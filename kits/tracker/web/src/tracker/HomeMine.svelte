<!-- @component The reader's open tasks, by status. -->
<script lang="ts">
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, isoDay, onLive, t, workspace } from "../workspace";
  import { and, api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import { DAY, utc } from "./days";
  import { periods } from "./lists.svelte";
  import { listLink, taskLink } from "./nav";
  import NoProjects from "./NoProjects.svelte";
  import TypeIcon from "./TypeIcon.svelte";
  import { blockedBy, num } from "./words";

  const load = new Load(() => api.query({ filter: and(leaf("assignee", workspace.me.id), leaf("category", "in_progress", "blocked", "todo")), limit: 200 }));
  onLive("tasks", () => void load.reload());
  const groups = $derived([
    { id: "in_progress", name: t("In progress") },
    { id: "blocked", name: t("Blocked") },
    { id: "todo", name: t("To do") },
  ]);
  const today = isoDay();
  const period = $derived.by(() => {
    const p = periods.list.find((x) => x.start <= today && today <= x.end);
    if (!p) return "";
    const week = Math.floor((utc(today) - utc(p.start)) / (7 * DAY)) + 1;
    return t("{name}, week {week} of {weeks}", { name: p.name, week, weeks: Math.ceil((utc(p.end) + DAY - utc(p.start)) / (7 * DAY)) });
  });
  const sub = $derived([load.data && t("{n, plural, one {# open} other {# open}}", { n: load.data.length }), period].filter(Boolean).join(" · "));
</script>

{#if catalog.known && !catalog.projects.length}<NoProjects />
{:else}
  <Section title={t("My tasks")} {sub}>
    {#snippet actions()}<a class="ui-link" href={listLink({ mine: "1" })}>{t("Open as list")}</a>{/snippet}
    {#if load.data?.length === 0}<p class="ui-muted">{t("No tasks are given to you.")}</p>{/if}
    {#each groups as group (group.id)}
      {const list = $derived((load.data ?? []).filter((x) => x.category === group.id))}
      {#if list.length}
        <Section title={`${group.name} (${num(list.length)})`} level={3}>
          <List label={group.name}>
            {#each list as x (x.id)}
              <ListItem title={x.title} sub={x.key} href={taskLink(x.key)}>
                {#snippet before()}<TypeIcon id={x.typeId} />{/snippet}
                {#snippet after()}
                  {#if x.blockers > 0}<Tag tone="bad" text={blockedBy(x.blockers)} />{/if}
                  {#if x.due}<span class="ui-muted">{t("due {day}", { day: format.shortDate(x.due) })}</span>{/if}
                {/snippet}
              </ListItem>
            {/each}
          </List>
        </Section>
      {/if}
    {/each}
  </Section>
{/if}
