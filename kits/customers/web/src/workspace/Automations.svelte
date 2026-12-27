<!-- @component The settings section: the automations, and the log next to them. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Tabs from "../tegel/ui/Tabs.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { api, type SavedRule } from "./api";
  import { HERE, icon, statuses, when, words } from "./automations";
  import { t } from "./language.svelte";
  import { link, query, setQuery } from "./nav";
  import { People } from "./people.svelte";
  import Runs from "./Runs.svelte";

  let { rest }: { rest: string } = $props();

  const form = new Load(api.automationForm);
  const rules = new Load(api.automations);
  const people = new People();
  const change = new Action();
  let creating = $state(false);

  async function turn(rule: SavedRule, on: boolean) {
    const done = await change.run(async () => {
      try {
        await api.switchAutomation(rule.id, on);
      } catch (e) {
        throw new Error(`${rule.name}: ${(e as Error).message}`);
      }
      await rules.reload();
    });
    if (done) toast.ok(on ? t("On") : t("Off. What was waiting is cancelled."));
  }
  function problem(rule: SavedRule) {
    if (rule.paused === "limit") return t("Paused: it ran too many times in an hour. Turn it on again when you have checked it.");
    if (rule.latest?.status !== "failed") return "";
    return rule.latest.message ? t("Failed last time: {failed}", { failed: rule.latest.message }) : t("Failed last time");
  }

  const status = $derived(query().get("status") ?? "");
  const rule = $derived(query().get("rule") ?? "");
</script>

<Section title={t("Automations")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { creating = true; }}><Icon name="plus" />{t("New automation")}</Button>{/snippet}
  <Tabs label={t("Automations")} value={rest === "log" ? "log" : ""} items={[{ value: "", label: t("Automations"), href: link(HERE) }, { value: "log", label: t("Log"), href: link(`${HERE}/log`) }]} />
  {#if rest === "log"}
    <div class="ui-row">
      <Select aria-label={t("Result")} bind:value={() => status, (value) => setQuery({ status: value ?? "" })} options={[{ value: "", label: t("Everything") }, ...Object.entries(statuses()).map(([value, label]) => ({ value, label }))]} />
      <Select aria-label={t("Automation")} bind:value={() => rule, (value) => setQuery({ rule: value ?? "" })} options={[{ value: "", label: t("All automations") }, ...(rules.data ?? []).map((r) => ({ value: r.id, label: r.name }))]} />
    </div>
    {#key `${status} ${rule}`}<Runs {status} {rule} />{/key}
  {:else}
    <Failure text={change.error ?? form.error ?? rules.error} />
    {#if form.data && rules.data?.length === 0}
      <Empty title={t("No automations yet")}>
        {t("Let reminders, email and other routine things happen by themselves.")}
        {#snippet actions()}<Button onclick={() => { creating = true; }}>{t("See what it can do")}</Button>{/snippet}
      </Empty>
    {:else if form.data && rules.data}
      <List label={t("Automations")}>
        {#each rules.data as r (r.id)}
          {const wrong = $derived(problem(r))}
          <ListItem title={r.name} href={link(`${HERE}/${r.id}`)} sub={words(form.data, r, people.name)}>
            {#snippet before()}<input type="checkbox" role="switch" checked={r.enabled} aria-label={r.name} onchange={(event) => { event.currentTarget.checked = r.enabled; void turn(r, !r.enabled); }} />{/snippet}
            {#snippet after()}<span class="ui-muted">{r.latest ? t("Ran {when}", { when: when(r.latest.created) }) : t("Never run")}</span>{/snippet}
            {#if wrong}<p class="wrong"><Icon name="warn" />{wrong}</p>{/if}
          </ListItem>
        {/each}
      </List>
    {/if}
  {/if}
</Section>

<Dialog bind:open={creating} size="lg" title={t("New automation")}>
  <List label={t("New automation")}>
    {#each form.data?.ideas ?? [] as idea, i (idea.name)}<ListItem icon={icon(idea.rule.actions[0]?.type)} title={idea.name} sub={idea.about} href={link(`${HERE}/new?idea=${i}`)} />{/each}
    <ListItem icon="plus" title={t("Start from an empty one")} href={link(`${HERE}/new`)} />
  </List>
</Dialog>

<style>
  .wrong {
    display: flex;
    gap: 0.4rem;
    margin: 0.25rem 0 0;
    color: var(--warn);
    font-size: 0.9em;
  }
</style>
