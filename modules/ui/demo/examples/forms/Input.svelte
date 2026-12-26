<script lang="ts">
  import Input from '../../../browser/ui/Input.svelte'

  let site = $state('example.org')
</script>

<div class="ui-stack">
  <Input aria-label="Title" placeholder="A title" />
  <Input aria-label="Website" before="https://" bind:value={site} />
  <Input aria-label="Price" after="kr" value="120" />
  <Input aria-label="Read only" readonly value="Can be read and copied" />
  <Input aria-label="Disabled" disabled value="Disabled" />
</div>
