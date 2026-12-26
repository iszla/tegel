<!-- @component The whole signed-in app. `areas` are the kits' parts, in the order their pages are listed in the menu. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Confirm from "../tegel/ui/Confirm.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import { theme } from "../tegel/ui/page.svelte";
  import SignIn from "../tegel/ui/SignIn.svelte";
  import Toaster from "../tegel/ui/Toaster.svelte";
  import { api, NotMember } from "./api";
  import type { Area } from "./area";
  import { workspace } from "./current.svelte";
  import { browserLanguage, showLanguage, t } from "./language.svelte";
  import Shell from "./Shell.svelte";

  let { areas }: { areas: Area[] } = $props();

  let shown = $state<"in" | "out" | "stranger" | "failed">();
  /** Where the OpenID provider signs people in; "" when the service has its own usernames and passwords. */
  let provider = $state("");

  async function load() {
    let next: typeof shown = "in";
    try {
      const me = await api.me();
      if (me) {
        workspace.me = me;
        // Kept on the server, so it follows to another browser.
        theme.set(me.theme || "system");
      } else {
        next = "out";
        provider = await api.signInUrl();
      }
    } catch (e) {
      next = e instanceof NotMember ? "stranger" : "failed";
    }
    // The texts first, so nothing is shown in the wrong language.
    await showLanguage(next === "in" ? workspace.me.language : browserLanguage(), [(lang) => import(`./locales/${lang}.po`), ...areas.map((area) => area.messages)]);
    shown = next;
  }
  // svelte-ignore state_referenced_locally (they are what the app was built with)
  workspace.areas = areas;
  workspace.reload = load;
  void load();
</script>

{#if shown === "in"}
  <Shell />
{:else if shown === "out"}
  {#if provider}
    <SignIn title={t("Sign in")}><Button variant="primary" href={provider}>{t("Continue to sign in")}</Button></SignIn>
  {:else}
    <SignIn onsignin={async (who) => { await api.signIn(who); await load(); }} />
  {/if}
{:else if shown === "stranger"}
  <main>
    <Empty title={t("You aren't a member of this company")}>
      {t("Ask one of its owners to add you.")}
      {#snippet actions()}<Button onclick={() => void api.signOut()}>{t("Sign out")}</Button>{/snippet}
    </Empty>
  </main>
{:else if shown === "failed"}
  <main>
    <Empty title={t("The server didn't answer")}>
      {#snippet actions()}<Button onclick={() => void load()}>{t("Try again")}</Button>{/snippet}
    </Empty>
  </main>
{/if}
<Toaster />
<Confirm />
