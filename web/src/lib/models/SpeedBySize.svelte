<script lang="ts">
  import InfoTip from '../InfoTip.svelte'
  import { buildColors, OLDER, type HistoryEntry } from './history'
  import SizeChart from './SizeChart.svelte'

  // Speed against prompt size, by build. Prompt size moves speed more than
  // anything else, so this shows whether a new build is faster for long
  // prompts, short ones or both. Output speed is drawn against the whole
  // prompt, cached tokens included; input speed against the new tokens only.
  let {
    entries,
    label,
    server = '',
    height = 220,
  }: { entries: HistoryEntry[]; label: (b: number) => string; server?: string; height?: number } = $props()

  const gen = $derived(entries.filter((e) => e.gen != null && e.prompt != null))
  const pp = $derived(entries.filter((e) => e.prompt_ps != null && e.prompt != null && e.prompt - e.cached > 0))
  const colors = $derived(buildColors([...gen, ...pp]))
  const older = $derived([...gen, ...pp].some((e) => !colors.has(e.b)))
</script>

<div class="mb-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted">
  {#each colors as [b, color] (b)}
    <span class="flex items-center gap-[4px]"><span class="size-[7px] rounded-full" style:background={color}></span>{label(b)}</span>
  {/each}
  {#if older}<span class="flex items-center gap-[4px]"><span class="size-[7px] rounded-full" style:background={OLDER}></span>Older builds</span>{/if}
  <InfoTip text="Each line runs through a build's median speed in each band of sizes (512, 1k, 2k, 4k tokens and so on) that has 5 or more requests. Only requests that count under the speed filter are shown." />
</div>
<div class="grid gap-x-4 gap-y-2 xl:grid-cols-2">
  <div class="min-w-0">
    <div class="text-[11px] text-muted">Output speed <span class="text-dim">(t/s)</span> by prompt size <span class="text-dim">(tokens)</span></div>
    {#if gen.length}
      <SizeChart entries={gen} x={(e) => e.prompt!} y={(e) => e.gen!} xName="prompt tokens" digits={1} {colors} {label} {server} {height} />
    {:else}
      <div class="flex items-center text-[11px] text-dim" style:height="{height}px">No counted requests in this range.</div>
    {/if}
  </div>
  <div class="min-w-0">
    <div class="text-[11px] text-muted">Input speed <span class="text-dim">(t/s)</span> by new prompt tokens</div>
    {#if pp.length}
      <SizeChart entries={pp} x={(e) => e.prompt! - e.cached} y={(e) => e.prompt_ps!} xName="new prompt tokens" digits={0} {colors} {label} {server} {height} />
    {:else}
      <div class="flex items-center text-[11px] text-dim" style:height="{height}px">No counted requests in this range.</div>
    {/if}
  </div>
</div>
