<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:b2de2081cf1a0129a0cc50614b7311055a133cecea8f59403e98249016de5e32 -->
<!-- @component A person's picture, or their initials on a colour that is always theirs. Their name should stand beside it; `alone` says it otherwise. -->
<script lang="ts">
  let { name, id = name, src, size = 'md', alone = false }: {
    name: string
    /** What the colour comes from, so that a new name keeps it. */
    id?: string
    src?: string
    size?: 'sm' | 'md' | 'lg'
    alone?: boolean
  } = $props()

  let broken = $state<string>()
  const hue = $derived((Math.abs([...id].reduce((hash, letter) => (hash * 31 + letter.codePointAt(0)!) | 0, 0)) % 6) + 1)
  const initials = $derived.by(() => {
    const words = name.trim().split(/\s+/).map((word) => [...word][0] ?? '')
    return ((words[0] ?? '') + (words.length > 1 ? words.at(-1) : '')).toLocaleUpperCase() || '?'
  })
</script>

<span class={['ui-avatar', size !== 'md' && `ui-avatar-${size}`]} style:--ui-hue="var(--chart-{hue})" title={name} role={alone ? 'img' : undefined} aria-label={alone ? name : undefined} aria-hidden={alone ? undefined : 'true'}>
  {#if src && src !== broken}<img {src} alt="" onerror={() => { broken = src }} />{:else}{initials}{/if}
</span>
