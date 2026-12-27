<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Card from "../tegel/ui/Card.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { api, type AutomationForm, type AutomationRule, type SavedRule } from "./api";
  import { HERE, icon, noValue, ops, split, subjectOf, units, words, type Condition, type Op, type RuleAction, type Unit } from "./automations";
  import AutomationText from "./AutomationText.svelte";
  import AutomationValue from "./AutomationValue.svelte";
  import { title, workspace } from "./current.svelte";
  import { t } from "./language.svelte";
  import { go, link } from "./nav";
  import { People } from "./people.svelte";
  import Runs from "./Runs.svelte";

  let { form, saved, start }: { form: AutomationForm; saved?: SavedRule; start?: AutomationRule } = $props();

  const people = new People();
  const usable = (event: string) => {
    const s = subjectOf(form, event);
    const about = s ? [s.id, ...s.about] : [];
    return form.actions.filter((a) => a.subjects.length === 0 || a.subjects.some((x) => about.includes(x)));
  };
  /** An action with something sensible chosen. */
  function fresh(type: string, event: string): RuleAction {
    const params: RuleAction["params"] = {};
    for (const p of form.actions.find((a) => a.id === type)?.params ?? []) {
      const ref = subjectOf(form, event)?.fields.find((x) => x.kind === p.kind);
      if (p.kind === "person") params[p.id] = ref ? `{${ref.id}}` : workspace.me.id;
      else if (p.kind === "choice" && p.options.length && p.required) params[p.id] = p.options[0].id;
    }
    return { type, params };
  }
  function first(): AutomationRule {
    if (start) {
      const { name, event, conditions, waitMs, actions, enabled, version } = start;
      return structuredClone({ name, event, conditions, waitMs, actions, enabled, version });
    }
    const event = form.events[0].id;
    return { name: "", event, conditions: [], waitMs: 0, actions: [fresh(usable(event)[0].id, event)], enabled: true, version: 0 };
  }
  let rule = $state(first());
  const saving = new Action();
  title(() => saved?.name ?? t("New automation"));

  const fields = $derived(subjectOf(form, rule.event)?.fields ?? []);
  const subjects = $derived(form.subjects.map((s) => ({ ...s, events: form.events.filter((e) => e.subject === s.id) })).filter((s) => s.events.length > 0));
  function setEvent(event: string) {
    const same = subjectOf(form, event)?.id === subjectOf(form, rule.event)?.id;
    rule.event = event;
    if (same) return;
    // Conditions and values belong to another sort of record.
    rule.conditions = [];
    rule.actions = rule.actions.map((a) => fresh(usable(event).some((x) => x.id === a.type) ? a.type : usable(event)[0].id, event));
  }
  const firstCondition = (id: string): Condition => ({ field: id, op: (fields.find((f) => f.id === id)?.ops[0] ?? "is") as Op, value: "" });
  function setOp(c: Condition, op: Op) {
    c.op = op;
    if (noValue(op)) c.value = "";
  }

  // svelte-ignore state_referenced_locally (where the wait begins)
  let [n, unit] = $state<[number | undefined, Unit]>(rule.waitMs ? split(rule.waitMs) : [7, "day"]);
  const setWait = () => { rule.waitMs = Math.max(1, Math.round(n ?? 1)) * units[unit]; };

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const done = await saving.run(() => (saved ? api.setAutomation(saved.id, $state.snapshot(rule)) : api.addAutomation($state.snapshot(rule))));
    if (!done) return;
    toast.ok(rule.enabled ? t("Saved") : t("Saved, but still off"));
    go(HERE);
  }
  async function remove(which: SavedRule) {
    if (!(await confirm({ title: t("Remove {name}?", { name: which.name }), text: t("What is waiting is cancelled. What it has done stays."), action: t("Remove"), danger: true }))) return;
    if (await saving.run(() => api.deleteAutomation(which.id))) go(HERE);
  }
</script>

<div class="ui-stack page">
  <PageHead title={saved?.name ?? t("New automation")} back={{ href: link(HERE), label: t("Automations") }} />
  <form class="ui-stack" onsubmit={save}>
    <Field label={t("Name")}><Input bind:value={rule.name} maxlength={200} required autocomplete="off" /></Field>
    <Section title={t("When")}>
      <Select aria-label={t("When")} bind:value={() => rule.event, (event) => setEvent(event!)}>
        {#each subjects as s (s.id)}
          <optgroup label={s.label}>{#each s.events as e (e.id)}<option value={e.id}>{e.label}</option>{/each}</optgroup>
        {/each}
      </Select>
    </Section>
    <Section title={t("If")} sub={rule.conditions.length === 0 ? t("Always") : rule.conditions.length > 1 ? t("All of them must match.") : undefined}>
      {#each rule.conditions as c, i (c)}
        {const field = $derived(fields.find((f) => f.id === c.field))}
        <div class="line">
          <Select aria-label={t("Field")} bind:value={() => c.field, (id) => { rule.conditions[i] = firstCondition(id!); }} options={[...(field ? [] : [{ value: c.field, label: "?" }]), ...fields.map((f) => ({ value: f.id, label: f.label }))]} />
          <Select aria-label={t("Comparison")} bind:value={() => c.op, (op) => setOp(c, op!)} options={((field?.ops ?? [c.op]) as Op[]).map((op) => ({ value: op, label: ops(field?.kind ?? "text")[op] }))} />
          {#if field && !noValue(c.op)}<AutomationValue {field} label={t("Value")} members={people.members} bind:value={c.value} />{:else}<span></span>{/if}
          <Button variant="ghost" square aria-label={t("Remove the condition")} onclick={() => { rule.conditions.splice(i, 1); }}><Icon name="x" /></Button>
        </div>
      {/each}
      {#if fields.length > 0 && rule.conditions.length < 20}
        <div><Button onclick={() => { rule.conditions.push(firstCondition(fields[0].id)); }}><Icon name="plus" />{t("Add a condition")}</Button></div>
      {/if}
    </Section>
    <Section title={t("Wait")} sub={rule.waitMs ? t("The conditions are checked again afterwards. If the same thing happens again meanwhile, the wait starts over.") : undefined}>
      <div class="ui-row">
        <Select aria-label={t("Wait")} bind:value={() => (rule.waitMs ? "yes" : ""), (yes) => { if (yes) setWait(); else rule.waitMs = 0; }} options={[{ value: "", label: t("No, at once") }, { value: "yes", label: t("For a while") }]} />
        {#if rule.waitMs}
          <div class="number"><NumberInput aria-label={t("How long")} min={1} max={unit === "day" ? 366 : 9999} decimals={0} required bind:value={() => n, (next) => { n = next; setWait(); }} /></div>
          <Select aria-label={t("Unit")} bind:value={() => unit, (next) => { unit = next!; setWait(); }} options={[{ value: "minute", label: t("minutes") }, { value: "hour", label: t("hours") }, { value: "day", label: t("days") }]} />
        {/if}
      </div>
    </Section>
    <Section title={t("Then")}>
      {#each rule.actions as a, i (a)}
        {const type = $derived(usable(rule.event).find((x) => x.id === a.type))}
        {const Sign = $derived(icon(a.type))}
        <Card>
          <div class="ui-stack">
            <div class="head">
              <Sign class="ui-icon" aria-hidden="true" />
              <Select aria-label={t("What to do")} bind:value={() => a.type, (next) => { rule.actions[i] = fresh(next!, rule.event); }} options={[...(type ? [] : [{ value: a.type, label: t("No longer there") }]), ...usable(rule.event).map((x) => ({ value: x.id, label: x.label }))]} />
              {#if rule.actions.length > 1}<Button variant="ghost" square aria-label={t("Remove")} onclick={() => { rule.actions.splice(i, 1); }}><Icon name="x" /></Button>{/if}
            </div>
            {#each type?.params ?? [] as p (p.id)}
              {#if p.kind === "text"}
                <AutomationText param={p} {fields} bind:value={() => a.params[p.id] ?? "", (value) => { a.params[p.id] = value; }} />
              {:else}
                <Field label={p.label}>
                  <AutomationValue field={p} members={people.members} refs={p.kind === "person" || p.kind === "date" ? fields.filter((f) => f.kind === p.kind) : []} bind:value={() => a.params[p.id] ?? "", (value) => { a.params[p.id] = value; }} />
                </Field>
              {/if}
            {/each}
          </div>
        </Card>
      {/each}
      {#if rule.actions.length < 10}
        <div><Button onclick={() => { rule.actions.push(fresh(usable(rule.event)[0].id, rule.event)); }}><Icon name="plus" />{t("Do one more thing")}</Button></div>
      {/if}
    </Section>
    <p class="reads">{words(form, rule, people.name)}</p>
    <Failure text={saving.error} />
    <div class="ui-row">
      <Button type="submit" variant="primary" busy={saving.busy}>{saved ? t("Save") : t("Save and turn on")}</Button>
      <Button href={link(HERE)}>{t("Cancel")}</Button>
      {#if saved}<Button variant="danger" onclick={() => void remove(saved)}>{t("Remove")}</Button>{/if}
    </div>
    <p class="ui-muted">{t("It can do what you are allowed to do, and runs in your name until somebody else saves it.")}</p>
  </form>
  {#if saved}<Runs rule={saved.id} brief />{/if}
</div>

<style>
  .page {
    max-width: 46rem;
  }
  .line {
    display: grid;
    grid-template-columns: 1fr 1fr 1fr auto;
    gap: 0.5rem;
  }
  .head {
    display: grid;
    grid-template-columns: auto 1fr auto;
    align-items: center;
    gap: 0.6rem;
  }
  .number {
    width: 6rem;
  }
  .reads {
    margin: 0;
    padding: 0.75rem 1rem;
    border-left: 3px solid var(--accent);
    background: var(--surface);
  }
  @media (max-width: 40rem) {
    .line {
      grid-template-columns: 1fr auto;
    }
    .line > :global(:not(:last-child)) {
      grid-column: 1;
    }
  }
</style>
