<!-- @component The settings section for apps: what each may do, what it is told, and what it was sent lately. -->
<script lang="ts">
  import Unplug from "@lucide/svelte/icons/unplug";
  import Button from "../tegel/ui/Button.svelte";
  import Card from "../tegel/ui/Card.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import CopyField from "../tegel/ui/CopyField.svelte";
  import Details from "../tegel/ui/Details.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import Facts from "../tegel/ui/Facts.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, t } from "../workspace";
  import { api, type App } from "./api";
  import AppInstall from "./AppInstall.svelte";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import Deliveries from "./Deliveries.svelte";
  import { nameOf } from "./names.svelte";
  import { roleName } from "./words";

  const load = new Load(() => api.apps());
  let installing = $state(false);
  let secrets = $state.raw<{ app: string; token?: string; secret?: string }>();

  function hookState({ webhook: hook }: App): { text: string; tone?: "ok" | "bad" } | undefined {
    if (!hook) return;
    if (hook.enabled) return hook.failingSince ? { text: t("Failing"), tone: "bad" } : { text: t("Active"), tone: "ok" };
    return hook.disabledReason === "failing" ? { text: t("Turned off, because it failed"), tone: "bad" } : { text: t("Paused") };
  }
  const change = (what: () => Promise<unknown>) =>
    void attempt(async () => {
      await what();
      await load.reload();
    });
  async function uninstall(a: App) {
    if (await confirm({ title: t("Uninstall {name}?", { name: a.name }), action: t("Uninstall"), danger: true })) change(() => api.uninstallApp(a.id));
  }
</script>

{#snippet install()}<Button variant="primary" onclick={() => { installing = true; }}><Icon name="plus" />{t("Install an app")}</Button>{/snippet}
{#snippet dots()}<Icon name="more" />{/snippet}

<Section title={t("Installed apps")} sub={t("An app has its own token, and can only do what its role allows in the projects you choose.")} actions={load.data?.length ? install : undefined}>
  <Failure text={load.error} />
  {#if load.data?.length === 0}<Empty icon={Unplug} title={t("No apps yet.")} actions={install} />{/if}
  {#each load.data ?? [] as a (a.id)}
    {const state = $derived(hookState(a))}
    <Card>
      <article class="ui-stack">
        <div class="head">
          <div>
            <h3>{a.name} <span class="ui-muted">app:{a.id}</span></h3>
            <p class="ui-muted">{[t("Installed {day} by {by}", { day: format.shortDate(a.installed), by: nameOf(a.installedBy) }), a.description].filter(Boolean).join(" · ")}</p>
          </div>
          <Menu button={dots} label={t("More for {name}", { name: a.name })} variant="ghost" square align="end">
            {#if a.webhook && !a.webhook.enabled}<MenuItem onclick={() => change(() => api.enableAppWebhook(a.id))}>{t("Turn webhook on")}</MenuItem>{/if}
            <MenuItem onclick={() => change(async () => { secrets = { app: a.id, token: await api.rotateAppToken(a.id) }; })}>{t("New token")}</MenuItem>
            {#if a.webhook}<MenuItem onclick={() => change(async () => { secrets = { app: a.id, secret: await api.rotateAppSecret(a.id) }; })}>{t("New secret")}</MenuItem>{/if}
            <MenuItem danger onclick={() => void uninstall(a)}>{t("Uninstall")}</MenuItem>
          </Menu>
        </div>
        <Facts>
          <Fact label={roleName(a.role)} value={a.projects?.length ? a.projects.map((id) => catalog.project(id)?.name ?? id).join(", ") : t("every project")} />
          {#if state}
            <Fact label={t("Webhook")}><span class="ui-row"><span class="url">{a.webhookUrl}</span><Tag {...state} /></span></Fact>
            <Fact label={t("Gets events")} value={a.events?.join(", ")} />
          {/if}
        </Facts>
        {#if a.webhook}<Details label={t("What it was sent")}><Deliveries app={a.id} name={a.name} /></Details>{/if}
      </article>
    </Card>
  {/each}
</Section>
{#if installing}<AppInstall onclose={() => { installing = false; }} oninstalled={async (got) => { secrets = { app: got.app.id, token: got.token, secret: got.secret }; await load.reload(); }} />{/if}
<Dialog bind:open={() => !!secrets, (open) => { if (!open) secrets = undefined; }} title={t("Copy now")}>
  <p>{t("Shown only once for app:{app}", { app: secrets?.app ?? "" })}</p>
  {#if secrets?.token}<CopyField label={t("API token")} value={secrets.token} />{/if}
  {#if secrets?.secret}<CopyField label={t("Webhook secret")} value={secrets.secret} />{/if}
</Dialog>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
  }
  h3 {
    font-size: 1rem;
  }
  h3 span {
    font-weight: 400;
  }
  .url {
    overflow-wrap: anywhere;
  }
</style>
