<!-- @component The writers' screen: sign in, list posts, write and publish. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Confirm from "../tegel/ui/Confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import SignIn from "../tegel/ui/SignIn.svelte";
  import Toaster from "../tegel/ui/Toaster.svelte";
  import { api, type Me } from "./api";
  import Frame from "./Frame.svelte";

  // `signIn` is where the OpenID provider signs people in, or "" for a username and password.
  const load = new Load(async (): Promise<{ me?: Me; signIn?: string }> => {
    const me = await api.me();
    return me ? { me } : { signIn: await api.signInUrl() };
  });
  async function onsignin(who: Parameters<typeof api.signIn>[0]) {
    await api.signIn(who);
    await load.reload();
  }
</script>

{#if load.error}
  <SignIn title="Blog"><Failure text={load.error} onretry={load.reload} /></SignIn>
{:else if load.data?.me}
  <Frame me={load.data.me} />
{:else if load.data?.signIn}
  <SignIn title="Sign in to write"><Button variant="primary" href={load.data.signIn}>Sign in</Button></SignIn>
{:else if load.data}
  <SignIn title="Sign in to write" {onsignin} />
{/if}
<Toaster />
<Confirm />
