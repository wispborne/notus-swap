<script module lang="ts">
  /** One heading in a widget's settings menu, with its answers under it. */
  export interface SettingGroup {
    title: string
    options: { value: string; label: string; on: boolean }[]
    /** Several can be on at once. Otherwise picking one replaces the other. */
    many?: boolean
    /** With `many`, whether the last one on can be turned off too. */
    none?: boolean
    /** The default answer, marked in the menu. */
    def?: string
    pick: (value: string) => void
  }
</script>

<script lang="ts">
  import { onMount } from 'svelte'

  // A widget's settings menu. It stays open after a pick, so several settings
  // can be changed at once. A click elsewhere or Escape closes it.
  let { groups, changed, reset, close }: { groups: SettingGroup[]; changed: boolean; reset: () => void; close: () => void } = $props()

  let menu: HTMLDivElement
  // The menu opens from the widget's right edge. In a narrow widget on the left, that would push it
  // past the edge of the dashboard, so there it opens from the widget's left edge instead.
  let fromLeft = $state(false)
  onMount(() => {
    const edge = menu.closest('.grid-stack')?.getBoundingClientRect().left ?? 0
    fromLeft = menu.getBoundingClientRect().left < edge
  })
  function outside(e: PointerEvent) {
    const t = e.target as Element
    // The gear itself opens and closes the menu.
    if (!menu.contains(t) && !t.closest('[data-widget-gear]')) close()
  }
</script>

<svelte:window onpointerdown={outside} onkeydown={(e) => e.key === 'Escape' && close()} />

<div bind:this={menu} class="absolute top-6 {fromLeft ? 'left-1' : 'right-1'} z-20 max-h-[70vh] w-max max-w-64 min-w-44 overflow-y-auto rounded-md border border-line bg-panel py-1 text-xs shadow-lg">
  {#each groups as g, i (g.title)}
    <div class="px-3 pb-1 text-dim {i ? 'mt-1 border-t border-line pt-1.5' : ''}">{g.title}</div>
    {#each g.options as o (o.value)}
      {@const last = !!g.many && !g.none && o.on && g.options.filter((x) => x.on).length === 1}
      <button
        class="flex w-full items-center gap-2 px-3 py-1 text-left {last ? 'cursor-default text-dim' : 'hover:bg-hover'}"
        title={last ? 'At least one must be shown' : ''}
        role={g.many ? 'menuitemcheckbox' : 'menuitemradio'}
        aria-checked={o.on}
        onclick={() => !last && g.pick(o.value)}
      >
        <span class="w-3 flex-none text-primary">{o.on ? '✓' : ''}</span>{o.label}{#if o.value === g.def}<span class="text-dim">(default)</span>{/if}
      </button>
    {/each}
  {/each}
  {#if changed}
    <button class="mt-1 block w-full border-t border-line px-3 pt-1.5 pb-1 text-left text-muted hover:text-text" onclick={reset}>Reset to default</button>
  {/if}
</div>
