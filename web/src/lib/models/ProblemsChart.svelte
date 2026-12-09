<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { fixed, pct } from '../format'
  import { bars, xAxis, yAxis } from '../dashboard/charts'
  import UChart from '../dashboard/UChart.svelte'
  import { issueKinds } from '../issues.svelte'
  import { buckets, OLDER, type HistoryEntry } from './history'

  // How often a model's requests failed or had a warning, by day (by week
  // over long ranges), and by build. Each day's grey bar is how many
  // requests it had, with the problems stacked in colour from the bottom.
  // A request with two kinds of problem counts in both. Muted warnings were
  // left out by the server.
  let {
    entries,
    from,
    to,
    builds,
    label,
    model,
    server = '',
    height = 200,
  }: {
    entries: HistoryEntry[]
    from: number
    to: number
    /** How many builds there are; their indexes run from 0. */
    builds: number
    label: (b: number) => string
    model: string
    server?: string
    height?: number
  } = $props()

  const FAILED = 'failed'
  const kindColors = ['#f0b85a', '#b69cff', '#5b8cff', '#ff7a9a', '#18ffff', '#e95cf0', '#c4e36b', '#7cc7ff']
  const failedColor = '#ff5a36'

  const has = (e: HistoryEntry, k: string) => (k === FAILED ? e.state === 'failed' : !!e.issues?.includes(k))
  // The kinds seen in this range, failures first, then in the filter's order.
  const kinds = $derived(
    [[FAILED, 'Failed'] as [string, string], ...issueKinds].filter(([k]) => entries.some((e) => has(e, k))),
  )
  const colorOf = (k: string) => (k === FAILED ? failedColor : kindColors[issueKinds.findIndex(([x]) => x === k) % kindColors.length])

  const b = $derived(buckets(entries, from, to))
  const half = $derived(b.weeks ? 3.5 * 86_400_000 : 43_200_000)

  const options = $derived.by(() => {
    void kinds.map(([k]) => k).join(',')
    return untrack(
      () =>
        ({
          legend: { show: false },
          padding: [10, 8, 0, 0],
          scales: {
            x: { time: true, range: () => [from / 1000, to / 1000] },
            y: { range: (_u: uPlot, _min: number, max: number) => [0, Math.max(1, max) * 1.1] },
          },
          cursor: { points: { show: false }, drag: { x: false, y: false } },
          axes: [xAxis(), yAxis(undefined, 3)],
          // Drawn largest first, so the smaller totals sit in front.
          series: [{}, { ...bars('Requests', OLDER), fill: OLDER + '40' }, ...[...kinds].reverse().map(([k, name]) => bars(name, colorOf(k)))],
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  // Each kind's series is its count plus every kind before it.
  const data = $derived.by(() => {
    const counts = b.list.map((x) => kinds.map(([k]) => x.entries.filter((e) => has(e, k)).length))
    const stacked = kinds.map((_, ki) => counts.map((c) => c.slice(0, ki + 1).reduce((s, v) => s + v, 0) || null))
    return [b.list.map((x) => (x.at + half) / 1000), b.list.map((x) => x.entries.length || null), ...stacked.reverse()] as uPlot.AlignedData
  })

  let hover = $state('')
  function onCursor(idx: number | null) {
    const x = idx == null ? null : b.list[idx]
    if (!x) return void (hover = '')
    const d = new Date(x.at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
    const n = x.entries.length
    const parts = kinds.map(([k, name]) => {
      const c = x.entries.filter((e) => has(e, k)).length
      return c ? `${name} ${pct(c / n)} (${c})` : ''
    })
    hover = [`${b.weeks ? 'Week of ' : ''}${d}: ${fixed(n)} requests`, ...parts.filter(Boolean)].join(' · ')
  }

  // The same shares by build, newest first.
  const byBuild = $derived(
    Array.from({ length: builds }, (_, i) => i)
      .reverse()
      .map((i) => ({ b: i, entries: entries.filter((e) => e.b === i) }))
      .filter((r) => r.entries.length),
  )
  const link = (k: string) =>
    `/notus/requests?model=${encodeURIComponent(model)}${k === FAILED ? '&state=failed' : `&issue=${k}`}${server ? `&server=${encodeURIComponent(server)}` : ''}`
</script>

{#if !kinds.length}
  <div class="text-xs text-muted">No failed requests or warnings in this range.</div>
{:else}
  <div class="mb-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted">
    {#each kinds as [k, name] (k)}
      <span class="flex items-center gap-[4px]"><span class="size-[7px]" style:background={colorOf(k)}></span>{name}</span>
    {/each}
    <span class="flex items-center gap-[4px]"><span class="size-[7px]" style:background="{OLDER}60"></span>Requests</span>
  </div>
  <div class="relative" style:height="{height}px">
    {#if hover}<div class="num pointer-events-none absolute top-0 right-0 left-0 z-10 truncate bg-panel/90 text-[11px] text-text">{hover}</div>{/if}
    <UChart {options} {data} {onCursor} zoomable={false} />
  </div>

  <table class="mt-2 text-[12.5px] [&_td]:py-0.5 [&_td]:pr-5 [&_td]:whitespace-nowrap [&_th]:pr-5 [&_th]:pb-1 [&_th]:text-left [&_th]:font-normal [&_th]:text-muted">
    <thead>
      <tr>
        <th>Build</th>
        <th class="!text-right">Requests</th>
        {#each kinds as [k, name] (k)}
          <th class="!text-right"><a data-nav class="hover:text-primary" href={link(k)} title="Open these requests on the Requests page">{name}</a></th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each byBuild as r (r.b)}
        <tr class="hover:bg-hover">
          <td class="font-mono">{label(r.b)}</td>
          <td class="num text-right">{fixed(r.entries.length)}</td>
          {#each kinds as [k] (k)}
            {@const c = r.entries.filter((e) => has(e, k)).length}
            <td class="num text-right {c ? '' : 'text-dim'}" title="{fixed(c)} of {fixed(r.entries.length)}">{c ? pct(c / r.entries.length) : '–'}</td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
{/if}
