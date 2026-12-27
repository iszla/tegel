<script lang="ts">
  import Avatar from '../../../browser/ui/Avatar.svelte'
  import Menu from '../../../browser/ui/Menu.svelte'
  import MenuItem from '../../../browser/ui/MenuItem.svelte'
  import Icon from '../../../browser/ui/Icon.svelte'
  import Timeline from '../../../browser/ui/Timeline.svelte'
  import TimelineItem from '../../../browser/ui/TimelineItem.svelte'
</script>

<Timeline label="What happened">
  <TimelineItem time="Today 09:12" at="2026-12-26T09:12:00Z">
    {#snippet before()}<Avatar name="Maja Lind" size="sm" />{/snippet}
    {#snippet title()}<b>Maja Lind</b> wrote{/snippet}
    {#snippet after()}<Menu variant="ghost" square small label="More about what Maja wrote">{#snippet button()}<Icon name="more" />{/snippet}<MenuItem>Change</MenuItem></Menu>{/snippet}
    <!-- Text that was written with headings, lists and so on, as HTML from the server. -->
    <div class="ui-prose">
      <p>The new edition has a better <strong>cover</strong>:</p>
      <ul><li>The title can be read from across the room</li><li>The spine matches the first two</li></ul>
      <blockquote>We listened.</blockquote>
    </div>
  </TimelineItem>
  <TimelineItem small icon="right" time="Yesterday 16:40" at="2026-12-25T16:40:00Z">
    {#snippet title()}<b>Olle Ek</b> moved Emma from Wanted to Bought{/snippet}
  </TimelineItem>
  <TimelineItem small icon="plus" title="Added to the library" time="3 Dec" at="2026-12-03T08:00:00Z" />
</Timeline>
