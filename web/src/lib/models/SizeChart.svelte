<script lang="ts">
  import { untrack } from 'svelte'
  import uPlot from 'uplot'
  import { num, when } from '../format'
  import { axisNum, C, dots, yAxis, zeroToMax } from '../dashboard/charts'
  import UChart from '../dashboard/UChart.svelte'
  import { cssColor } from '../theme.svelte'
  import { median, OLDER, openRequest, type HistoryEntry } from './history'

  // One speed against a token count, on a log scale (see SpeedBySize). A
  // dot per request, coloured by its build, and for each coloured build a
  // line through its median speed in each band of sizes, where the band has
  // 5 or more requests. Bands double: 512, 1k, 2k, 4k tokens and so on.
  let {
    entries,
    x,
    y,
    xName,
    digits,
    colors,
    label,
    server = '',
    height = 220,
  }: {
    /** Only the requests with both values. */
    entries: HistoryEntry[]
    x: (e: HistoryEntry) => number
    y: (e: HistoryEntry) => number
    /** What x counts, for the readout: "prompt tokens". */
    xName: string
    digits: number
    /** Colours of the newest builds, by build index; the rest are grey. */
    colors: Map<number, string>
    label: (b: number) => string
    server?: string
    height?: number
  } = $props()

  const pts = $derived([...entries].filter((e) => x(e) > 0).sort((a, b) => x(a) - x(b)))
  const groups = $derived([...colors.keys()])

  // A line per coloured build: [x, y] at the median of each band with 5 or more requests.
  const lines = $derived.by(() => {
    const out: { color: string; points: [number, number][] }[] = []
    for (const [b, color] of colors) {
      const bands = new Map<number, HistoryEntry[]>()
      for (const e of pts) {
        if (e.b !== b) continue
        const k = Math.floor(Math.log2(x(e) / 512))
        bands.set(k, [...(bands.get(k) ?? []), e])
      }
      const points = [...bands.entries()]
        .filter(([, es]) => es.length >= 5)
        .sort(([a], [b]) => a - b)
        .map(([, es]) => [median(es.map(x))!, median(es.map(y))!] as [number, number])
      if (points.length) out.push({ color, points })
    }
    return out
  })
  // Read by the draw hook, which runs outside Svelte.
  const drawn = { lines: [] as typeof lines }
  $effect.pre(() => {
    drawn.lines = lines
  })

  function draw(u: uPlot) {
    const ctx = u.ctx
    const pr = uPlot.pxRatio
    const { left, top, width, height } = u.bbox
    ctx.save()
    ctx.beginPath()
    ctx.rect(left, top, width, height)
    ctx.clip()
    ctx.lineJoin = 'round'
    for (const l of drawn.lines) {
      for (const [w, colour] of [[4, cssColor('surface')], [2, l.color]] as const) {
        ctx.strokeStyle = colour
        ctx.lineWidth = w * pr
        ctx.beginPath()
        l.points.forEach(([px, py], i) => {
          const cx = u.valToPos(px, 'x', true)
          const cy = u.valToPos(py, 'y', true)
          if (i) ctx.lineTo(cx, cy)
          else ctx.moveTo(cx, cy)
        })
        // A band alone still gets a short mark.
        if (l.points.length === 1) {
          const cx = u.valToPos(l.points[0][0], 'x', true)
          ctx.moveTo(cx - 6 * pr, u.valToPos(l.points[0][1], 'y', true))
          ctx.lineTo(cx + 6 * pr, u.valToPos(l.points[0][1], 'y', true))
        }
        ctx.stroke()
      }
    }
    ctx.restore()
  }

  /** Ticks at 1, 2 and 5 times each power of ten, as many as fit. */
  function splits(u: uPlot, _i: number, min: number, max: number) {
    const room = Math.max(2, Math.floor(u.bbox.width / uPlot.pxRatio / 50))
    for (const mults of [[1, 2, 5], [1, 3], [1]]) {
      const out: number[] = []
      for (let d = Math.floor(Math.log10(min)); d <= Math.ceil(Math.log10(max)); d++)
        for (const m of mults) {
          const v = m * 10 ** d
          if (v >= min && v <= max) out.push(v)
        }
      if (out.length <= room) return out
    }
    return [min, max]
  }

  const options = $derived.by(() => {
    void groups.join(','), [...colors.values()].join(',')
    return untrack(
      () =>
        ({
          legend: { show: false },
          padding: [10, 12, 0, 0],
          scales: {
            x: { time: false, distr: 3, log: 10, range: (_u: uPlot, min: number, max: number) => [min / 1.2, max * 1.2] },
            y: { range: zeroToMax },
          },
          cursor: { points: { size: 6 }, drag: { x: false, y: false } },
          axes: [
            {
              stroke: C.text,
              font: '10px system-ui, sans-serif',
              grid: { stroke: C.grid, width: 1 },
              ticks: { show: false },
              size: 20,
              gap: 2,
              splits,
              filter: (_u: uPlot, s: number[]) => s,
              values: (_u: uPlot, vals: number[]) => vals.map((v) => (v == null ? '' : axisNum(v))),
            },
            yAxis(undefined, 3),
          ],
          series: [{}, ...groups.map((b) => dots(label(b), colors.get(b)!)), dots('Older', OLDER)],
          hooks: { draw: [draw] },
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const data = $derived<uPlot.AlignedData>([
    pts.map(x),
    ...groups.map((b) => pts.map((e) => (e.b === b ? y(e) : null))),
    pts.map((e) => (colors.has(e.b) ? null : y(e))),
  ] as uPlot.AlignedData)

  let hover = $state('')
  let hoverId = $state<number | null>(null)
  function onCursor(idx: number | null) {
    const e = idx == null ? null : pts[idx]
    hover = e ? `#${e.id} · ${num(y(e), digits)} t/s · ${num(x(e))} ${xName} · ${label(e.b)} · ${when(e.at)}` : ''
    hoverId = e?.id ?? null
  }
</script>

<div class="relative" style:height="{height}px">
  {#if hover}
    <div class="num pointer-events-none absolute top-0 right-0 left-0 z-10 truncate bg-panel/90 text-[11px] text-text">{hover}</div>
  {/if}
  <!-- Clicking a dot opens its request. -->
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="h-full {hoverId != null ? 'cursor-pointer' : ''}" onclick={() => hoverId != null && openRequest(hoverId, server)}>
    <UChart {options} {data} {onCursor} zoomable={false} />
  </div>
</div>
