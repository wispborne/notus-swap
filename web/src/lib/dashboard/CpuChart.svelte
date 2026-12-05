<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { when } from '../format'
  import { cssColor } from '../theme.svelte'
  import { AXIS_W, base, C, line, xAxis, yAxis, type Window } from './charts'
  import { align, filled, latest, type DashboardData, type Host } from './data'
  import UChart from './UChart.svelte'

  // One server's CPU, from llama-swap's readings: the average and busiest
  // core as lines, and each core's use as a row of a heatmap under them.
  // `show` picks the lines, the heatmap, or both.
  let { data, host, named, show = 'both' }: { data: DashboardData; host: Host; named: boolean; show?: 'both' | 'heat' | 'lines' } = $props()

  const win: Window = { from: 0, to: 0 }
  $effect.pre(() => {
    win.from = data.from
    win.to = data.to
  })

  const a = $derived(align(data.series))
  const prefix = $derived(`${host.prefix}core:`)
  const cores = $derived(
    [...a.bySource.keys()]
      .filter((s) => s.startsWith(prefix) && !s.slice(prefix.length).includes('/'))
      .map((s) => Number(s.slice(prefix.length)))
      .filter((n) => Number.isInteger(n))
      .sort((x, y) => x - y),
  )
  const coreKey = $derived(cores.join(','))
  const rows = $derived(cores.map((n) => filled(a.xs, a.values(`${prefix}${n}`, 'busy'), data.bucket_s)))
  const across = (pick: (vals: number[]) => number) =>
    a.xs.map((_, i) => {
      const vals: number[] = []
      for (const r of rows) if (r[i] != null) vals.push(r[i]!)
      return vals.length ? pick(vals) : null
    })
  const avg = $derived(across((v) => v.reduce((s, x) => s + x, 0) / v.length))
  const busiest = $derived(across((v) => Math.max(...v)))

  // An idle core is the panel colour with a little blue, a busy one the CPU
  // line's blue, and a core at 100% near white. The low end follows the theme,
  // so idle rows sit quietly on the panel.
  const hex = (c: string): [number, number, number] => {
    const m = /^#([0-9a-f]{6})$/i.exec(c.trim())
    const n = m ? parseInt(m[1], 16) : 0x282c34
    return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
  }
  const mix = (x: number[], y: number[], t: number) => x.map((v, k) => v + (y[k] - v) * t)
  function ramp(): string[] {
    const panel = hex(cssColor('panel')), blue = hex(C.cpu)
    const stops = [mix(panel, blue, 0.1), mix(panel, blue, 0.45), blue, [225, 235, 255]]
    return Array.from({ length: 101 }, (_, p) => {
      const f = (p / 100) * (stops.length - 1)
      const i = Math.min(stops.length - 2, Math.floor(f))
      const c = mix(stops[i], stops[i + 1], f - i).map(Math.round)
      return `rgb(${c[0]},${c[1]},${c[2]})`
    })
  }
  let HEAT = ramp()
  const heat = (v: number) => HEAT[Math.max(0, Math.min(100, Math.round(v)))]

  const sync = $derived(`cpu:${host.prefix}`)
  const lineOpts = $derived.by(() => {
    void sync, show
    const alone = show === 'lines'
    return untrack(
      () =>
        ({
          ...base(win, sync),
          padding: [6, 8, alone ? 0 : 2, 0],
          scales: { ...base(win).scales, y: { range: [0, 100] } },
          // Over the heatmap only 100% is labelled: the heatmap's "core 0" sits right under the 0 line.
          axes: [xAxis(alone), alone ? { ...yAxis((v) => `${v}%`, 3), size: AXIS_W } : { ...yAxis((v) => `${v}%`, 1), size: AXIS_W, splits: () => [100] }],
          series: [{}, line('avg', C.cpu, true), line('busiest core', C.util)],
          cursor: { ...base(win, sync).cursor, y: false },
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const lineData = $derived([a.xs, avg, busiest] as uPlot.AlignedData)

  // The draw hook reads the newest rows without rebuilding the chart.
  let ref = { xs: [] as number[], rows: [] as (number | null)[][], bucket: 1 }
  $effect.pre(() => {
    ref = { xs: a.xs, rows, bucket: data.bucket_s }
  })
  const heatOpts = $derived.by(() => {
    void coreKey, sync, show
    return untrack(() => heatOptions(cores))
  })
  function heatOptions(names: number[]): Omit<uPlot.Options, 'width' | 'height'> {
    HEAT = ramp()
    const n = Math.max(names.length, 1)
    return {
      ...base(win, sync),
      // Alone, the heatmap needs room above for its "core 0" label.
      padding: [show === 'heat' ? 6 : 0, 8, 0, 0],
      scales: { ...base(win).scales, y: { range: [0, n] } },
      axes: [
        xAxis(true),
        {
          ...yAxis(),
          size: AXIS_W,
          grid: { show: false },
          // Name the first and last core, at the middle of their rows.
          splits: () => (names.length > 1 ? [n - 0.5, 0.5] : names.length ? [0.5] : []),
          values: (_u, vals) => vals.map((v) => (v === n - 0.5 ? `core ${names[0]}` : `${names[names.length - 1]}`)),
        },
      ],
      series: [{}, { label: 'cores', show: false }],
      cursor: { ...base(win, sync).cursor, y: false, points: { show: false } },
      hooks: {
        draw: [
          (u: uPlot) => {
            const { xs, rows, bucket } = ref
            const ctx = u.ctx
            ctx.save()
            ctx.beginPath()
            ctx.rect(u.bbox.left, u.bbox.top, u.bbox.width, u.bbox.height)
            ctx.clip()
            // The first core is the top row. Rows taller than 3 px get a 1 px gap under them.
            const rowH = u.bbox.height / n
            const gap = rowH > 3 * devicePixelRatio ? 1 : 0
            for (let k = 0; k < rows.length; k++) {
              const y0 = Math.round(u.bbox.top + k * rowH)
              const h = Math.max(1, Math.round(u.bbox.top + (k + 1) * rowH) - y0 - gap)
              const vals = rows[k]
              for (let i = 0; i < xs.length; i++) {
                const v = vals[i]
                if (v == null) continue
                const x0 = Math.round(u.valToPos(xs[i], 'x', true))
                const x1 = Math.round(u.valToPos(xs[i] + bucket, 'x', true))
                ctx.fillStyle = heat(v)
                ctx.fillRect(x0, y0, Math.max(1, x1 - x0), h)
              }
            }
            ctx.restore()
          },
        ],
      },
    }
  }
  const heatData = $derived([a.xs, a.xs.map(() => null)] as uPlot.AlignedData)

  // Readout: the latest values, or the values under the cursor.
  let cursorIdx = $state<number | null>(null)
  let cursorCore = $state<number | null>(null)
  function onLines(idx: number | null) {
    cursorIdx = idx
    cursorCore = null
  }
  function onHeat(idx: number | null, u: uPlot) {
    cursorIdx = idx
    const top = u.cursor.top
    if (top == null || top < 0 || idx == null) return (cursorCore = null)
    const k = Math.floor(top / (u.bbox.height / devicePixelRatio / Math.max(cores.length, 1)))
    cursorCore = k >= 0 && k < cores.length ? k : null
  }
  const pctOf = (v: number | null | undefined) => (v == null ? '–' : `${Math.round(v)}%`)
  const now = $derived({ avg: latest(avg), busiest: latest(busiest) })
</script>

<div class="flex h-full min-h-0 flex-col">
  <div class="flex h-4 flex-none items-center gap-3 truncate text-[11px] text-muted">
    {#if named}<span class="font-semibold text-text">{host.name}</span>{/if}
    {#if cursorIdx != null && a.xs[cursorIdx] != null}
      <span class="num text-text">{when(a.xs[cursorIdx] * 1000)}</span>
      <span class="num"><span class="text-text">{pctOf(avg[cursorIdx])}</span> avg</span>
      <span class="num"><span class="text-text">{pctOf(busiest[cursorIdx])}</span> busiest core</span>
      {#if cursorCore != null}<span class="num">core {cores[cursorCore]}: <span class="text-text">{pctOf(rows[cursorCore][cursorIdx])}</span></span>{/if}
    {:else}
      <span class="num"><span class="text-text">{pctOf(now.avg)}</span> avg</span>
      <span class="num"><span class="text-text">{pctOf(now.busiest)}</span> busiest core</span>
      <span class="num">{cores.length} cores</span>
    {/if}
    <span class="flex-1"></span>
    {#if show !== 'heat'}
      <span class="flex items-center gap-1"><span class="inline-block h-2 w-2.5" style="background:{C.cpu}88"></span>avg</span>
      <span class="flex items-center gap-1"><span class="inline-block h-[2px] w-3" style="background:{C.util}"></span>busiest core</span>
    {/if}
  </div>
  {#if !cores.length}
    <div class="flex flex-1 items-center justify-center text-center text-muted">{host.problem || 'No CPU readings from llama-swap in this range.'}</div>
  {:else}
    {#if show !== 'heat'}
      <div class={show === 'lines' ? 'min-h-0 flex-1' : 'h-[46px] flex-none'}><UChart options={lineOpts} data={lineData} onCursor={onLines} /></div>
    {/if}
    {#if show !== 'lines'}
      <div class="min-h-[40px] flex-1"><UChart options={heatOpts} data={heatData} onCursor={onHeat} zoomY={false} /></div>
    {/if}
  {/if}
</div>
