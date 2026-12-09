<script lang="ts">
  import { serverColor, serverIcon, type Server } from './servers.svelte'
  import { serverIcons, type ServerIconName } from './serverIcons'

  // A server's icon, in the server's colour. `icon` and `color` override the
  // server's own, for the picker. With `tint` off it takes the text colour, so
  // a class can colour it.
  let {
    server,
    icon,
    color,
    tint = true,
    size = 15,
    class: cls = '',
    title,
  }: { server?: Server; icon?: ServerIconName; color?: string; tint?: boolean; size?: number; class?: string; title?: string } = $props()

  const i = $derived(serverIcons[icon ?? serverIcon(server)])
</script>

<span class="inline-flex flex-none {cls}" style:color={tint ? (color ?? serverColor(server)) : undefined} {title}>
  <svg width={size} height={size} viewBox="0 0 12 12" fill="currentColor" fill-rule="evenodd" aria-hidden="true"
    ><path d={i.d} /></svg
  >
</span>
