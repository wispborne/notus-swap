<script lang="ts" module>
  /**
   * What a server's mark says, by colour: up, up with a problem, down,
   * asleep or off, and not checked yet (which pulses).
   */
  export type Tone = 'up' | 'warn' | 'down' | 'off' | 'checking'
</script>

<script lang="ts">
  import ServerIcon from './ServerIcon.svelte'
  import type { Server } from './servers.svelte'

  // A server's icon in place of a state dot, so one mark says both which
  // server and how it is. Up, it takes the server's own colour; otherwise
  // the colour of its state. The tooltip should still give the state in words.
  let { server, tone, class: cls = '', title }: { server?: Server; tone: Tone; class?: string; title?: string } = $props()

  const color: Record<Exclude<Tone, 'up'>, string> = {
    warn: 'text-warn',
    down: 'text-err',
    off: 'text-dim',
    checking: 'pulse text-dim',
  }
</script>

<ServerIcon {server} tint={tone === 'up'} class="{tone === 'up' ? '' : color[tone]} {cls}" {title} />
