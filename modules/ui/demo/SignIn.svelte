<script lang="ts">
  import SignIn from '../browser/ui/SignIn.svelte'

  const show = new URLSearchParams(location.search).get('signin')
  // A service passes `signIn` from signin.ts, or does more around it.
  const onsignin = async () => { throw new Error('Nobody can sign in to a demo.') }
</script>

<SignIn
  first={show === 'first'}
  text={show === 'first' ? 'Choose a name and password for the first account.' : undefined}
  onsignin={show === 'provider' ? undefined : onsignin}
  provider={show === 'first' ? undefined : { name: 'grind', href: '#' }}
>
  {#snippet brand()}aklat{/snippet}
</SignIn>
