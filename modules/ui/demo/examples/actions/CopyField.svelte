<script lang="ts">
  import CopyField from '../../../browser/ui/CopyField.svelte'
</script>

<div class="ui-stack">
  <CopyField label="Address of the feed" value="https://books.example/opds/v2/catalog" help="Paste it in your reading app." />
  <CopyField label="Run this in a terminal" rows={3} value="curl --header &quot;Authorization: Bearer 4f1c…&quot; --output catalog.xml https://books.example/opds/v2/catalog" />
</div>
