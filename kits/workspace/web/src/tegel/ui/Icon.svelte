<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2574b0df78efb0517d407b8a1465d49274816949dcf3e9b43b68df0077bd01a1 -->
<!-- @component One of the few icons that the components need. A service has its own for the rest. -->
<script lang="ts" module>
  const paths = {
    x: 'M6 6l12 12M18 6L6 18',
    check: 'M5 12.5l4.5 4.5L19 7.5',
    plus: 'M12 5v14M5 12h14',
    down: 'M6 9.5l6 6 6-6',
    up: 'M6 14.5l6-6 6 6',
    left: 'M14.5 6l-6 6 6 6',
    right: 'M9.5 6l6 6-6 6',
    'arrow-up': 'M12 19V5M6 11l6-6 6 6',
    'arrow-down': 'M12 5v14M6 13l6 6 6-6',
    bell: 'M6 16.500V11a6 6 0 0 1 12 0v5.500l1.500 2h-15zM10 21h4',
    search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14M16 16l4.5 4.5',
    copy: 'M9 9h10.5v11.5H9zM5 15H4V3.500h10.500V5',
    menu: 'M4 7h16M4 12h16M4 17h16',
    more: 'M5.500 12h.01M12 12h.01M18.500 12h.01',
    sort: 'M8 5v14M4.500 15.500L8 19l3.500-3.500M16 19V5M12.500 8.500L16 5l3.500 3.500',
    columns: 'M4 5h16v14H4zM9.500 5v14M14.500 5v14',
    grip: 'M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01',
    info: 'M12 3.500a8.500 8.500 0 1 0 0 17 8.500 8.500 0 0 0 0-17M12 11v5.500M12 7.750h.01',
    ok: 'M12 3.500a8.500 8.500 0 1 0 0 17 8.500 8.500 0 0 0 0-17M8.250 12.250l2.750 2.750 5-5.500',
    warn: 'M12 4L2.750 20h18.500zM12 10v4.500M12 17.250h.01',
    bad: 'M8.500 3.500h7l5 5v7l-5 5h-7l-5-5v-7zM12 8v5M12 16h.01',
    upload: 'M12 16V4.500M7 9.500l5-5 5 5M4.500 16v3.500h15V16',
    sun: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8M12 2.500v2M12 19.500v2M2.500 12h2M19.500 12h2M5.300 5.300l1.400 1.400M17.300 17.300l1.400 1.400M18.700 5.300l-1.400 1.400M6.700 17.300l-1.400 1.400',
    moon: 'M20 14.500A8.500 8.500 0 0 1 9.500 4a8.500 8.500 0 1 0 10.500 10.500z',
    system: 'M3.500 5h17v11h-17zM9 20h6M12 16v4',
    'sign-out': 'M10 4H5v16h5M15 8l4 4-4 4M19 12H10',
    spinner: 'M12 3.500a8.500 8.500 0 1 0 8.500 8.500',
    empty: 'M4 13l3-8h10l3 8v6H4zM4 13h5l1 2.500h4l1-2.500h5',
  }
  export type IconName = keyof typeof paths
</script>

<script lang="ts">
  import type { SVGAttributes } from 'svelte/elements'

  /** `label` is for an icon that says something no text beside it does. */
  let { name, label, class: extra, ...rest }: { name: IconName; label?: string } & Omit<SVGAttributes<SVGSVGElement>, 'name'> = $props()
</script>

<svg viewBox="0 0 24 24" class={['ui-icon', name === 'spinner' && 'ui-spin', (name === 'more' || name === 'grip') && 'ui-icon-dots', extra]} role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : 'true'} {...rest}><path d={paths[name]} /></svg>
