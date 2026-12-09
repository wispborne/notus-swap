<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { fixed, joules, num, shortTokens } from '../format'
  import { bars, line, xAxis, yAxis } from '../dashboard/charts'
  import UChart from '../dashboard/UChart.svelte'
  import { buckets, median, OLDER, type HistoryEntry } from './history'

  // Who used a model, by day (by week over long ranges): requests stacked by
  // client, the five busiest by name and the rest as Other, then tokens in
  // and out. Below, the same clients in a table.
  let {
    entries,
    from,
    to,
    height = 160,
  }: { entries: HistoryEntry[]; from: number; to: number; height?: number } = $props()

  const OTHER = '\u0000other'
  const clientColors = ['#40d7a3', '#b69cff', '#f0b85a', '#5b8cff', '#ff7a9a']
  const name = (c: string) => (c === OTHER ? 'Other' : c || 'Unknown')

  // Every client, the most requests first.
  const clients = $derived.by(() => {
    const m = new Map<string, HistoryEntry[]>()
    for (const e of entries) m.set(e.client, [...(m.get(e.client) ?? []), e])
    return [...m.entries()].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))
  })
  const top = $derived(clients.slice(0, 5).map(([c]) => c))
  const groups = $derived(clients.length > 5 ? [...top, OTHER] : top)
  const groupOf = (e: HistoryEntry) => (top.includes(e.client) ? e.client : OTHER)
  const colorOf = (g: string) => (g === OTHER ? OLDER : clientColors[top.indexOf(g)])

  const b = $derived(buckets(entries, from, to))
  const half = $derived(b.weeks ? 3.5 * 86_400_000 : 43_200_000)
  const xs = $derived(b.list.map((x) => (x.at + half) / 1000))

  // Stacked bars: each series is the total of its client and every client
  // before it, drawn largest first so the smaller totals sit in front.
  const reqOptions = $derived.by(() => {
    void groups.join(',')
    return untrack(
      () =>
        ({
          legend: { show: false },
          padding: [10, 8, 0, 0],
          scales: { x: { time: true, range: () => [from / 1000, to / 1000] }, y: { range: (_u: uPlot, _a: number, max: number) => [0, Math.max(1, max) * 1.1] } },
          cursor: { points: { show: false }, drag: { x: false, y: false } },
          axes: [xAxis(), yAxis(undefined, 3)],
          series: [{}, ...[...groups].reverse().map((g) => bars(name(g), colorOf(g)))],
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const reqData = $derived.by(() => {
    const counts = b.list.map((x) => groups.map((g) => x.entries.filter((e) => groupOf(e) === g).length))
    const stacked = groups.map((_, gi) => counts.map((c) => c.slice(0, gi + 1).reduce((s, v) => s + v, 0) || null))
    return [xs, ...stacked.reverse()] as uPlot.AlignedData
  })

  const tokOptions = $derived.by(() =>
    untrack(
      () =>
        ({
          legend: { show: false },
          padding: [10, 8, 0, 0],
          scales: {
            x: { time: true, range: () => [from / 1000, to / 1000] },
            y: { range: (_u: uPlot, _a: number, max: number) => [0, Math.max(1, max) * 1.1] },
            out: { range: (_u: uPlot, _a: number, max: number) => [0, Math.max(1, max) * 1.1] },
          },
          cursor: { points: { size: 5 }, drag: { x: false, y: false } },
          axes: [xAxis(), { ...yAxis(axisTokens, 3), stroke: '#7cc7ff' }, { ...yAxis(axisTokens, 3), scale: 'out', side: 1, grid: { show: false }, stroke: '#f0b85a' }],
          series: [{}, line('Tokens in', '#7cc7ff', true, { spanGaps: true }), line('Tokens out', '#f0b85a', false, { scale: 'out', spanGaps: true })],
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    ),
  )
  const tokens = (v: number) => {
    const t = shortTokens(v)
    return t.n + t.unit
  }
  const axisTokens = (v: number) => (v ? tokens(v) : '0')
  const sum = (es: HistoryEntry[], f: (e: HistoryEntry) => number | undefined) => es.reduce((s, e) => s + (f(e) ?? 0), 0)
  const tokData = $derived<uPlot.AlignedData>([
    xs,
    b.list.map((x) => (x.entries.length ? sum(x.entries, (e) => e.prompt) : null)),
    b.list.map((x) => (x.entries.length ? sum(x.entries, (e) => e.output) : null)),
  ] as uPlot.AlignedData)

  let hover = $state('')
  function onCursor(idx: number | null) {
    const x = idx == null ? null : b.list[idx]
    if (!x) return void (hover = '')
    const d = `${b.weeks ? 'Week of ' : ''}${new Date(x.at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}`
    const parts = groups.map((g) => [name(g), x.entries.filter((e) => groupOf(e) === g).length] as const).filter(([, n]) => n)
    hover = `${d}: ${fixed(x.entries.length)} requests${parts.length ? ' · ' : ''}${parts.map(([n, c]) => `${n} ${fixed(c)}`).join(' · ')} · ${tokens(sum(x.entries, (e) => e.prompt))} tokens in, ${tokens(sum(x.entries, (e) => e.output))} out`
  }
</script>

{#if !entries.length}
  <div class="text-xs text-muted">No requests in this range.</div>
{:else}
  <div class="mb-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted">
    {#each groups as g (g)}
      <span class="flex items-center gap-[4px]"><span class="size-[7px]" style:background={colorOf(g)}></span>{name(g)}</span>
    {/each}
  </div>
  <div class="relative" style:height="{height}px">
    {#if hover}<div class="num pointer-events-none absolute top-0 right-0 left-0 z-10 truncate bg-panel/90 text-[11px] text-text">{hover}</div>{/if}
    <UChart options={reqOptions} data={reqData} {onCursor} zoomable={false} />
  </div>
  <div class="mt-2 text-[11px] text-muted">
    <span style:color="#7cc7ff">Tokens in</span>, cached included, and <span style:color="#f0b85a">tokens out</span>
  </div>
  <div style:height="{Math.round(height * 0.8)}px">
    <UChart options={tokOptions} data={tokData} {onCursor} zoomable={false} />
  </div>

  <table class="mt-2 text-[12.5px] [&_td]:py-0.5 [&_td]:pr-5 [&_td]:whitespace-nowrap [&_th]:pr-5 [&_th]:pb-1 [&_th]:text-left [&_th]:font-normal [&_th]:text-muted">
    <thead>
      <tr>
        <th>Client</th>
        <th class="!text-right">Requests</th>
        <th class="!text-right">In</th>
        <th class="!text-right">Out</th>
        <th class="!text-right" title="Median over the requests that count under the speed filter">Output speed</th>
        <th class="!text-right">Energy</th>
      </tr>
    </thead>
    <tbody>
      {#each clients as [c, es] (c)}
        {@const speed = median(es.flatMap((e) => (e.gen != null ? [e.gen] : [])))}
        {@const energy = sum(es, (e) => e.energy_j)}
        <tr class="hover:bg-hover">
          <td class="flex items-center gap-[5px]"><span class="size-[7px]" style:background={top.includes(c) ? colorOf(c) : OLDER}></span>{name(c)}</td>
          <td class="num text-right">{fixed(es.length)}</td>
          <td class="num text-right" title="{fixed(sum(es, (e) => e.prompt))} tokens">{tokens(sum(es, (e) => e.prompt))}</td>
          <td class="num text-right" title="{fixed(sum(es, (e) => e.output))} tokens">{tokens(sum(es, (e) => e.output))}</td>
          <td class="num text-right">{speed != null ? `${num(speed, 1)} t/s` : '–'}</td>
          <td class="num text-right">{energy ? joules(energy) : '–'}</td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}
