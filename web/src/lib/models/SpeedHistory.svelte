<script lang="ts" module>
  /** One request that counts toward a model's speeds, from store.SpeedPoint. */
  export interface SpeedPoint {
    id: number
    at: number
    /** Index into the builds' rows: the request's build and command. */
    row: number
    gen?: number
    prompt?: number
  }
</script>

<script lang="ts">
  import { rangeMs, ranges } from './range'
  import SpeedChart from './SpeedChart.svelte'

  // A model's speeds over time: one dot per counted request, and a line at
  // the median of each build and command for as long as it ran. A dashed
  // line marks each change of build or command. The medians are the Speed
  // table's, so the chart and the table always agree.
  //
  // label(row) names a row's build and command, such as "b11146 #3".
  // describe(from, to) says what changed between two rows, for the tooltip.
  // height is each chart's height in pixels. range, when given ('1d', '7d',
  // '30d', '90d' or 'all'), is set by the page, and the range buttons are
  // left out.
  let {
    model,
    server = '',
    rows,
    points,
    label,
    describe,
    height = 150,
    range: fixedRange,
  }: {
    model: string
    server?: string
    rows: { gen_per_second: number | null; prompt_per_second: number | null }[]
    points: SpeedPoint[]
    label: (row: number) => string
    describe: (from: number, to: number) => string
    height?: number
    range?: string
  } = $props()

  const rangeKey = 'models_speed_range'
  let range = $state<string>(
    (() => {
      try {
        return localStorage.getItem(rangeKey) ?? 'all'
      } catch {
        return 'all'
      }
    })(),
  )
  function pick(k: string) {
    range = k
    try {
      localStorage.setItem(rangeKey, k)
    } catch {}
  }
  const span = $derived(rangeMs(fixedRange ?? range))
  const shown = $derived(span ? points.filter((p) => p.at >= Date.now() - span) : points)

  const charts = $derived(
    (
      [
        { key: 'gen', title: 'Output speed', digits: 1 },
        { key: 'prompt', title: 'Input speed', digits: 0 },
      ] as const
    ).map((c) => {
      const pts = shown.filter((p) => p[c.key] != null)
      return {
        ...c,
        pts,
        medians: rows.map((r) => r[`${c.key}_per_second`]),
        from: span ? Date.now() - span : (pts[0]?.at ?? 0),
        to: span ? Date.now() : (pts.at(-1)?.at ?? 0),
      }
    }),
  )
</script>

<div class="mb-3">
  {#if fixedRange == null}
  <div class="mb-1 flex items-center gap-1 text-xs text-muted">
    {#each ranges as r}
      <button
        class="rounded border px-1.5 py-px {range === r.key ? 'border-primary text-primary' : 'border-line bg-panel2 hover:text-text'}"
        aria-pressed={range === r.key}
        onclick={() => pick(r.key)}>{r.label}</button
      >
    {/each}
  </div>
  {/if}
  <div class="grid gap-x-4 gap-y-2 xl:grid-cols-2">
    {#each charts as c (c.key)}
      <div class="min-w-0">
        <div class="text-[11px] text-muted">{c.title} <span class="text-dim">(t/s)</span></div>
        {#if c.pts.length}
          <SpeedChart {model} {server} {height} pts={c.pts} key={c.key} digits={c.digits} from={c.from} to={c.to} medians={c.medians} {label} {describe} />
        {:else}
          <div class="flex items-center text-[11px] text-dim" style:height="{height}px">No counted requests in this range.</div>
        {/if}
      </div>
    {/each}
  </div>
</div>
