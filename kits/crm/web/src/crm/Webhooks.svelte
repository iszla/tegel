<!-- @component The settings section for telling other systems about events. -->
<script lang="ts">
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Webhook from "@lucide/svelte/icons/webhook";
  import Button from "../tegel/ui/Button.svelte";
  import CheckboxGroup from "../tegel/ui/CheckboxGroup.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import CopyField from "../tegel/ui/CopyField.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import { api, type Hook } from "./api";

  const load = new Load(api.hooks);
  const change = new Action();
  const kinds = $derived<Record<string, string>>({ "deal.*": t("Deals"), "followup.*": t("Follow-ups"), "activity.*": t("Notes, calls, meetings and email"), "customer.*": t("Customers") });
  let adding = $state<{ url: string; events: string[] }>();
  let secret = $state("");

  async function save() {
    const { url, events } = $state.snapshot(adding!);
    if (!events.length) throw new Error(t("Choose at least one."));
    const made = await api.addHook({ url: url.trim(), events });
    await load.reload();
    secret = made.secret;
  }
  async function remove(hook: Hook) {
    if (!(await confirm({ title: t("Remove the webhook?"), text: hook.url, action: t("Remove"), danger: true }))) return;
    await change.run(async () => {
      await api.deleteHook(hook.id);
      await load.reload();
    });
  }
</script>

<Section title={t("Webhooks")} sub={t("Tell another system when something happens, such as a deal being won.")}>
  {#if load.data?.length}
    <List label={t("Webhooks")}>
      {#each load.data as h (h.id)}
        <ListItem title={h.url} sub={h.events.map((kind) => kinds[kind] ?? kind).join(", ")} icon={Webhook}>
          {#snippet after()}
            {#if !h.enabled || h.failing}<Tag tone="bad" text={h.enabled ? t("Doesn't answer") : t("Stopped: it didn't answer")} />{/if}
            <Button variant="ghost" square aria-label={t("Remove {name}", { name: h.url })} onclick={() => void remove(h)}><Trash2 class="ui-icon" /></Button>
          {/snippet}
        </ListItem>
      {/each}
    </List>
  {/if}
  <Failure text={change.error ?? load.error} />
  <div><Button onclick={() => { adding = { url: "", events: ["deal.*"] }; }}><Icon name="plus" />{t("Add a webhook")}</Button></div>
</Section>

{#if adding}
  <FormDialog open title={t("New webhook")} onsave={save} onclose={() => { adding = undefined; }}>
    <Field label={t("Address")}><Input bind:value={adding.url} type="url" placeholder="https://" required autofocus autocomplete="off" /></Field>
    <CheckboxGroup label={t("Tell it about")} bind:value={adding.events} options={Object.entries(kinds).map(([value, label]) => ({ value, label }))} />
  </FormDialog>
{/if}
<Dialog bind:open={() => secret !== "", (open) => { if (!open) secret = ""; }} title={t("The webhook's secret")}>
  <p>{t("The receiver uses it to check that a message is from here. Copy it now; it isn't shown again.")}</p>
  <CopyField label={t("The webhook's secret")} value={secret} />
</Dialog>
