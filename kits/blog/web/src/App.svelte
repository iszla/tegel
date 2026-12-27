<script lang="ts">
  import Button from "./tegel/ui/Button.svelte";
  import SignIn from "./tegel/ui/SignIn.svelte";
</script>

<SignIn title="Blog kit">
  <Button variant="primary" href="/admin/blog">Write</Button>
  <Button href="/blog">Read</Button>
  <Button href="/docs">API docs</Button>
</SignIn>
