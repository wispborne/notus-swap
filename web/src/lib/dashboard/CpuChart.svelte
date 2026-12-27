<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { when } from '../format'
  import { cssColor } from '../theme.svelte'
  import { AXIS_W, base, C, line, xAxis, yAxis, type Window } from './charts'
  import CpuReading from './CpuReading.svelte'
  import { align, cpuSource, filled, latest, type DashboardData, type Field, type Host } from './data'
  import UChart from './UChart.svelte'

  // One server's CPU, from llama-swap's readings: the average and
  // busiest logical processor as lines, and each one's use as a row of a
  // heatmap under them. With `perCore`, a row is a physical core and shows the
  // busiest of its logical processors, where the server says which share one.
  // `show` picks the lines, the heatmap, both or neither, and `lines` which
  // lines. `readings` lists the small charts: temperature, clock, power and
  // load average, where the server has them. `place` puts them beside the
  // others or below, or beside when there is room. `fromZero` starts their y
  // axes at 0. A temperature of `warnAt` or more is amber. `hosts` lists every
  // server the widget shows, so their charts can line up.
  let {
    data,
    host,
    named,
    hosts,
    show = 'both',
    lines = ['avg', 'busiest'],
    readings = [],
    perCore = false,
    place = 'auto',
    fromZero = false,
    warnAt = 90,
  }: {
    data: DashboardData
    host: Host
    named: boolean
    hosts: Host[]
    show?: 'both' | 'heat' | 'lines' | 'none'
    lines?: string[]
    readings?: string[]
    perCore?: boolean
    place?: 'auto' | 'beside' | 'below'
    fromZero?: boolean
    warnAt?: number
  } = $props()
  const showAvg = $derived(lines.includes('avg'))
  const showBusiest = $derived(lines.includes('busiest'))

  const win: Window = { from: 0, to: 0 }
  $effect.pre(() => {
    win.from = data.from
    win.to = data.to
  })

  const a = $derived(align(data.series))
  const prefix = $derived(`${host.prefix}core:`)
  const cpus = $derived(
    [...a.bySource.keys()]
      .filter((s) => s.startsWith(prefix) && !s.slice(prefix.length).includes('/'))
      .map((s) => Number(s.slice(prefix.length)))
      .filter((n) => Number.isInteger(n))
      .sort((x, y) => x - y),
  )
  // The physical core of each logical processor. Not used unless it covers every one with readings.
  const coreOf = $derived(perCore && cpus.length && cpus.every((n) => host.cores?.[n] != null) ? host.cores : undefined)
  // The heatmap's rows.
  const rowNames = $derived(coreOf ? [...new Set(cpus.map((n) => coreOf[n]))].sort((x, y) => x - y) : cpus)
  const rowKey = $derived(`${coreOf ? 'core' : 'cpu'}:${rowNames.join(',')}`)
  const rows = $derived(cpus.map((n) => filled(a.xs, a.values(`${prefix}${n}`, 'busy'), data.bucket_s)))
  const across = (pick: (vals: number[]) => number) =>
    a.xs.map((_, i) => {
      const vals: number[] = []
      for (const r of rows) if (r[i] != null) vals.push(r[i]!)
      return vals.length ? pick(vals) : null
    })
  const avg = $derived(across((v) => v.reduce((s, x) => s + x, 0) / v.length))
  const busiest = $derived(across((v) => Math.max(...v)))
  const heatRows = $derived.by(() => {
    if (!coreOf) return rows
    return rowNames.map((core) => {
      const own = rows.filter((_, i) => coreOf[cpus[i]] === core)
      return a.xs.map((_, i) => own.reduce<number | null>((m, r) => (r[i] == null ? m : m == null ? r[i] : Math.max(m, r[i]!)), null))
    })
  })

  // An idle row is the panel colour with a little blue, a busy one the CPU
  // line's blue, and one at 100% near white. The low end follows the theme,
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
    void sync, show, showAvg, showBusiest
    const alone = show === 'lines'
    return untrack(
      () =>
        ({
          ...base(win, sync),
          padding: [6, 8, alone ? 0 : 2, 0],
          scales: { ...base(win).scales, y: { range: [0, 100] } },
          // Over the heatmap only 100% is labelled: the heatmap's "CPU 0" sits right under the 0 line.
          axes: [xAxis(alone), alone ? { ...yAxis((v) => `${v}%`, 3), size: AXIS_W } : { ...yAxis((v) => `${v}%`, 1), size: AXIS_W, splits: () => [100] }],
          series: [{}, { ...line('avg', C.cpu, true), show: showAvg }, { ...line('busiest', C.util), show: showBusiest }],
          cursor: { ...base(win, sync).cursor, y: false },
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const lineData = $derived([a.xs, avg, busiest] as uPlot.AlignedData)

  // The draw hook reads the newest rows without rebuilding the chart.
  let ref = { xs: [] as number[], rows: [] as (number | null)[][], bucket: 1 }
  $effect.pre(() => {
    ref = { xs: a.xs, rows: heatRows, bucket: data.bucket_s }
  })
  const heatOpts = $derived.by(() => {
    void rowKey, sync, show
    return untrack(() => heatOptions(rowNames, coreOf ? 'core' : 'CPU'))
  })
  function heatOptions(names: number[], kind: string): Omit<uPlot.Options, 'width' | 'height'> {
    HEAT = ramp()
    const n = Math.max(names.length, 1)
    return {
      ...base(win, sync),
      // Room for the top half of the "CPU 0" label, which is taller than a row when rows are short.
      padding: [show === 'heat' ? 6 : 5, 8, 0, 0],
      scales: { ...base(win).scales, y: { range: [0, n] } },
      axes: [
        xAxis(true),
        {
          ...yAxis(),
          size: AXIS_W,
          grid: { show: false },
          // Name the first and last, at the middle of their rows.
          splits: () => (names.length > 1 ? [n - 0.5, 0.5] : names.length ? [0.5] : []),
          values: (_u, vals) => vals.map((v) => (v === n - 0.5 ? `${kind} ${names[0]}` : `${names[names.length - 1]}`)),
        },
      ],
      series: [{}, { label: 'rows', show: false }],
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
            // The first is the top row. Rows taller than 3 px get a 1 px gap under them.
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
  let cursorRow = $state<number | null>(null)
  function onLines(idx: number | null) {
    cursorIdx = idx
    cursorRow = null
  }
  function onHeat(idx: number | null, u: uPlot) {
    cursorIdx = idx
    const top = u.cursor.top
    if (top == null || top < 0 || idx == null) return (cursorRow = null)
    const k = Math.floor(top / (u.bbox.height / devicePixelRatio / Math.max(rowNames.length, 1)))
    cursorRow = k >= 0 && k < rowNames.length ? k : null
  }
  // The small charts. A reading with no values in the range is left out.
  type Reading = { key: string; title: string; unit: string; field: Field; color: string; span: number; zero?: boolean; scale?: number; format: (v: number) => string; label?: (v: number) => string; tip?: string }
  const READINGS: Reading[] = [
    { key: 'temp', title: 'Temperature', unit: '°C', field: 'temp_c', color: C.temp, span: 20, format: (v) => `${Math.round(v)}` },
    { key: 'clock', title: 'Clock', unit: 'GHz', field: 'clock_mhz', color: C.system, span: 1, scale: 1 / 1000, format: (v) => v.toFixed(2), label: (v) => v.toFixed(1), tip: 'Average of all cores' },
    { key: 'power', title: 'Power', unit: 'W', field: 'watts', color: C.power, span: 20, zero: true, format: (v) => `${Math.round(v)}` },
    { key: 'load', title: 'Load average', unit: '', field: 'load', color: C.vram, span: 4, zero: true, format: (v) => v.toFixed(1), label: (v) => `${v}` },
  ]
  const shownReadings = $derived(
    READINGS.filter((r) => readings.includes(r.key))
      .map((r) => {
        const raw = a.values(cpuSource(data, host), r.field)
        return { ...r, values: filled(a.xs, r.scale ? raw.map((v) => (v == null ? null : v * r.scale!)) : raw, data.bucket_s) }
      })
      .filter((r) => r.values.some((v) => v != null)),
  )
  // Beside the other charts when there is room for both, two to a column.
  // Every server's take the same width, so the charts beside them line up.
  let width = $state(0)
  const beside = $derived(show !== 'none' && (place === 'beside' || (place === 'auto' && width >= 760)))
  const most = $derived(
    Math.max(...hosts.map((h) => READINGS.filter((r) => readings.includes(r.key) && a.values(cpuSource(data, h), r.field).some((v) => v != null)).length)),
  )
  const columns = $derived(beside ? Math.ceil(most / 2) : shownReadings.length)
  // Never more than half of the widget.
  const besideWidth = $derived(beside && shownReadings.length ? Math.min(columns * 210, Math.round(width / 2)) : 0)
  function onReading(idx: number | null) {
    cursorIdx = idx
    cursorRow = null
  }

  const BUSIEST = 'Busiest logical processor'
  const pctOf = (v: number | null | undefined) => (v == null ? '–' : `${Math.round(v)}%`)
  const now = $derived({ avg: latest(avg), busiest: latest(busiest) })
</script>

<div class="flex h-full min-h-0 flex-col" bind:clientWidth={width}>
  <div class="flex h-4 flex-none items-center gap-3 truncate text-[11px] text-muted" style="margin-right:{besideWidth ? besideWidth + 12 : 0}px">
    {#if named}<span class="font-semibold text-text">{host.name}</span>{/if}
    {#if cursorIdx != null && a.xs[cursorIdx] != null}
      <span class="num text-text">{when(a.xs[cursorIdx] * 1000)}</span>
      {#if showAvg}<span class="num"><span class="text-text">{pctOf(avg[cursorIdx])}</span> avg</span>{/if}
      {#if showBusiest}<span class="num" title={BUSIEST}><span class="text-text">{pctOf(busiest[cursorIdx])}</span> busiest</span>{/if}
      {#if cursorRow != null}<span class="num">{coreOf ? 'core' : 'CPU'} {rowNames[cursorRow]}: <span class="text-text">{pctOf(heatRows[cursorRow][cursorIdx])}</span></span>{/if}
    {:else}
      {#if showAvg}<span class="num"><span class="text-text">{pctOf(now.avg)}</span> avg</span>{/if}
      {#if showBusiest}<span class="num" title={BUSIEST}><span class="text-text">{pctOf(now.busiest)}</span> busiest</span>{/if}
      {#if cpus.length}<span class="num">{coreOf ? `${rowNames.length} cores` : `${cpus.length} logical processors`}</span>{/if}
    {/if}
    <span class="flex-1"></span>
    {#if show === 'both' || show === 'lines'}
      {#if showAvg}<span class="flex items-center gap-1"><span class="inline-block h-2 w-2.5" style="background:{C.cpu}88"></span>avg</span>{/if}
      {#if showBusiest}<span class="flex items-center gap-1" title={BUSIEST}><span class="inline-block h-[2px] w-3" style="background:{C.util}"></span>busiest</span>{/if}
    {/if}
  </div>
  {#if !shownReadings.length && (show === 'none' || !cpus.length)}
    <div class="flex flex-1 items-center justify-center text-center text-muted">{host.problem || 'No CPU readings in this range.'}</div>
  {:else}
    <div class="flex min-h-0 flex-1 {beside ? 'gap-3' : 'flex-col'}">
      {#if show !== 'none'}<div class="flex min-h-0 min-w-0 flex-1 flex-col">
        {#if !cpus.length}
          <div class="flex flex-1 items-center justify-center text-center text-muted">{host.problem || 'No CPU usage from llama-swap in this range.'}</div>
        {:else}
          {#if show !== 'heat'}
            <div class={show === 'lines' ? 'min-h-0 flex-1' : 'h-[46px] flex-none'}><UChart options={lineOpts} data={lineData} onCursor={onLines} /></div>
          {/if}
          {#if show !== 'lines'}
            <div class="min-h-[40px] flex-1"><UChart options={heatOpts} data={heatData} onCursor={onHeat} zoomY={false} /></div>
          {/if}
        {/if}
      </div>{/if}
      {#if shownReadings.length}
        <div
          class="grid gap-x-3 gap-y-1 {show === 'none' ? 'min-h-0 flex-1' : beside ? 'flex-none auto-rows-fr' : 'h-[62px] flex-none'}"
          style="grid-template-columns: repeat({columns}, minmax(0, 1fr)); {beside ? `width: ${besideWidth}px` : ''}"
        >
          {#each shownReadings as r (r.key)}
            {@const v = cursorIdx != null && a.xs[cursorIdx] != null ? r.values[cursorIdx] : r.values[r.values.length - 1]}
            <CpuReading
              title={r.title}
              tip={r.key === 'load' && cpus.length
                ? `Programs running or waiting to run, averaged over one minute. Above ${cpus.length}, some are waiting for a logical processor.`
                : r.tip}
              value={v == null ? '–' : r.format(v)}
              unit={r.unit}
              warn={r.key === 'temp' && v != null && v >= warnAt}
              color={r.color}
              xs={a.xs}
              values={r.values}
              {win}
              {sync}
              span={r.span}
              zero={r.zero || fromZero}
              fill={r.zero}
              label={r.label ?? r.format}
              onCursor={onReading}
            />
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>
