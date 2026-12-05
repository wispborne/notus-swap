<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { when } from '../format'
  import { AXIS_W, base, C, line, xAxis, yAxis, type Window } from './charts'
  import { align, filled, latest, type DashboardData, type Host } from './data'
  import UChart from './UChart.svelte'

  // One server's RAM, from llama-swap's readings: memory programs use, the
  // cache under it, what's free, and swap in use.
  // `swap` shows swap when any is used, always, or never. `cache` shows the cache band.
  let {
    data,
    host,
    named,
    swap = 'used',
    cache = true,
  }: { data: DashboardData; host: Host; named: boolean; swap?: 'used' | 'always' | 'never'; cache?: boolean } = $props()

  const win: Window = { from: 0, to: 0 }
  $effect.pre(() => {
    win.from = data.from
    win.to = data.to
  })

  const GB = 1024 ** 3
  // The cache is a lighter shade of the RAM colour, because it is RAM too.
  // Swap is light grey: amber is kept for warnings.
  const CACHE = '#9fe8cc'
  const SWAP = C.system

  const a = $derived(align(data.series))
  const src = $derived(`${host.prefix}ram`)
  const has = $derived(a.bySource.has(src))
  const get = (f: 'mem_used' | 'mem_free' | 'mem_total' | 'swap_used' | 'swap_total') =>
    filled(a.xs, a.values(src, f), data.bucket_s).map((v) => (v == null ? null : v / GB))
  const used = $derived(get('mem_used'))
  const free = $derived(get('mem_free'))
  const total = $derived(get('mem_total'))
  const swapUsed = $derived(get('swap_used'))
  const swapTotal = $derived(get('swap_total'))
  // Programs' memory at the bottom, the cache above it, and free memory up to
  // the total. Windows reports no free memory apart from available, so there
  // the cache isn't known and the band has no height.
  const usedPlusCache = $derived(total.map((t, i) => (t == null ? null : free[i] == null ? used[i] : t - free[i]!)))
  const hasSwap = $derived(swap === 'always' ? swapTotal.some((v) => v != null) : swap === 'used' && swapUsed.some((v) => v != null && v > 0))
  const top = $derived(Math.max(1, ...total.map((v) => v ?? 0)))

  const options = $derived.by(() => {
    void hasSwap, cache
    return untrack(() => {
      const series: uPlot.Series[] = [{}, line('apps', C.ram, true), { ...line('apps + cache', CACHE), show: cache }, line('total', C.axis, false, { width: 1 })]
      if (hasSwap) series.push(line('swap', SWAP, false, { dash: [4, 3] }))
      return {
        ...base(win),
        padding: [8, 8, 0, 0],
        // A function, so the top follows the total without rebuilding the chart.
        scales: { ...base(win).scales, y: { range: () => [0, Math.ceil(topRef.v * 1.05)] as [number, number] } },
        axes: [xAxis(), { ...yAxis((v) => `${+v.toFixed(1)}`, 3), size: AXIS_W }],
        series,
        bands: cache ? [{ series: [2, 1], fill: CACHE + '2e' }] : [],
      } as Omit<uPlot.Options, 'width' | 'height'>
    })
  })
  const topRef = { v: 1 }
  $effect.pre(() => {
    topRef.v = top
  })
  const chartData = $derived((hasSwap ? [a.xs, used, usedPlusCache, total, swapUsed] : [a.xs, used, usedPlusCache, total]) as uPlot.AlignedData)

  let cursorIdx = $state<number | null>(null)
  const at = $derived.by(() => {
    const i = cursorIdx
    const pick = (v: (number | null)[]) => (i == null ? latest(v) : v[i])
    const u = pick(used), f = pick(free), t = pick(total)
    const cache = u != null && f != null && t != null ? t - u - f : null
    return { u, t, cache, f: f ?? (u != null && t != null ? t - u : null), su: pick(swapUsed), st: pick(swapTotal) }
  })
  const gb = (v: number | null | undefined) => (v == null ? '–' : v.toFixed(1))
</script>

<div class="flex h-full min-h-0 flex-col">
  <div class="flex h-4 flex-none items-center gap-3 truncate text-[11px] text-muted">
    {#if named}<span class="font-semibold text-text">{host.name}</span>{/if}
    {#if cursorIdx != null && a.xs[cursorIdx] != null}<span class="num text-text">{when(a.xs[cursorIdx] * 1000)}</span>{/if}
    <span class="num"><span class="text-text">{gb(at.u)} / {gb(at.t)}</span> GB used</span>
    <span class="flex-1"></span>
    <span class="num flex items-center gap-1"><span class="inline-block h-2 w-2.5" style="background:{C.ram}88"></span>apps {gb(at.u)} GB</span>
    {#if cache && at.cache != null}<span class="num flex items-center gap-1"><span class="inline-block h-2 w-2.5" style="background:{CACHE}55"></span>cache {gb(at.cache)} GB</span>{/if}
    <span class="num">free {gb(at.f)} GB</span>
    {#if hasSwap && at.st}<span class="num flex items-center gap-1"><span class="inline-block h-[2px] w-3" style="background:{SWAP}"></span>swap {gb(at.su)} / {gb(at.st)} GB</span>{/if}
  </div>
  {#if !has}
    <div class="flex flex-1 items-center justify-center text-center text-muted">{host.problem || 'No RAM readings from llama-swap in this range.'}</div>
  {:else}
    <div class="min-h-0 flex-1"><UChart {options} data={chartData} onCursor={(idx) => (cursorIdx = idx)} /></div>
  {/if}
</div>
