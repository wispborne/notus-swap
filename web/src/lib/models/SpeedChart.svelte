<script lang="ts">
  import { untrack } from 'svelte'
  import uPlot from 'uplot'
  import { modelColor, num, when } from '../format'
  import { marksKey } from '../modelColors.svelte'
  import { modelView } from '../servers.svelte'
  import { cssColor } from '../theme.svelte'
  import { dots, xAxis, yAxis, zeroToMax } from '../dashboard/charts'
  import UChart from '../dashboard/UChart.svelte'
  import type { SpeedPoint } from './SpeedHistory.svelte'

  // One speed over time for one model (see SpeedHistory). pts are sorted by
  // time and all have a value for `key`. The chart shows from..to, unix ms.
  let {
    model,
    server = '',
    pts,
    key,
    digits,
    from,
    to,
    medians,
    label,
    describe,
  }: {
    model: string
    server?: string
    pts: SpeedPoint[]
    key: 'gen' | 'prompt'
    digits: number
    from: number
    to: number
    /** Each row's median for this speed, by row index. */
    medians: (number | null)[]
    label: (row: number) => string
    describe: (from: number, to: number) => string
  } = $props()

  // A run is a stretch of requests in a row on one build and command. Its
  // line reaches the start of the next run, so the lines join up as steps.
  interface Run {
    row: number
    from: number
    to: number
  }
  const runs = $derived.by(() => {
    const out: Run[] = []
    for (const p of pts) {
      const last = out.at(-1)
      if (last?.row === p.row) last.to = p.at
      else {
        if (last) last.to = p.at
        out.push({ row: p.row, from: p.at, to: p.at })
      }
    }
    return out
  })

  // Read by the draw hook, which runs outside Svelte. Set before the chart
  // gets new data, so a redraw always uses the matching runs and window.
  const drawn = { runs: [] as Run[], medians: [] as (number | null)[], from: 0, to: 0 }
  $effect.pre(() => {
    drawn.runs = runs
    drawn.medians = medians
    // A little room each side, so the first and last dots aren't cut in half.
    const pad = Math.max((to - from) * 0.015, 60_000)
    drawn.from = from - pad
    drawn.to = to + pad
  })

  /** Lines and change markers, drawn over the dots. */
  function draw(u: uPlot) {
    const ctx = u.ctx
    const pr = uPlot.pxRatio
    const { left, top, width, height } = u.bbox
    const line = cssColor('text')
    const under = cssColor('surface')
    const mark = cssColor('muted')
    ctx.save()
    ctx.beginPath()
    ctx.rect(left, top, width, height)
    ctx.clip()
    // Medians: a light line on a dark edge, so it reads over dots of any colour.
    for (const [w, colour] of [[4, under], [2, line]] as const) {
      ctx.strokeStyle = colour
      ctx.lineWidth = w * pr
      ctx.beginPath()
      for (const r of drawn.runs) {
        const m = drawn.medians[r.row]
        if (m == null) continue
        const y = Math.round(u.valToPos(m, 'y', true))
        ctx.moveTo(u.valToPos(r.from / 1000, 'x', true), y)
        ctx.lineTo(Math.max(u.valToPos(r.to / 1000, 'x', true), u.valToPos(r.from / 1000, 'x', true) + 2 * pr), y)
      }
      ctx.stroke()
    }
    // Changes: a dashed line at the first request of each run after the first.
    ctx.strokeStyle = mark
    ctx.lineWidth = pr
    ctx.setLineDash([3 * pr, 3 * pr])
    ctx.beginPath()
    const xs: number[] = []
    for (const r of drawn.runs.slice(1)) {
      const x = Math.round(u.valToPos(r.from / 1000, 'x', true)) + 0.5
      xs.push(x)
      ctx.moveTo(x, top)
      ctx.lineTo(x, top + height)
    }
    ctx.stroke()
    ctx.restore()
    // Labels above the plot, skipped where they would overlap the one before.
    ctx.save()
    ctx.font = `${10 * pr}px system-ui, sans-serif`
    ctx.fillStyle = mark
    ctx.textBaseline = 'bottom'
    let end = -Infinity
    drawn.runs.slice(1).forEach((r, i) => {
      const x = xs[i]
      if (x < left || x > left + width) return
      const text = label(r.row)
      const w = ctx.measureText(text).width
      let at = x + 3 * pr
      if (at + w > left + width) at = x - 3 * pr - w
      if (at < end + 6 * pr) return
      ctx.fillText(text, at, top - 2 * pr)
      end = at + w
    })
    ctx.restore()
  }

  // Rebuilt only when the model's colour or shape changes.
  const options = $derived.by(() => {
    void marksKey(), model, server
    return untrack(
      () =>
        ({
          legend: { show: false },
          padding: [16, 8, 0, 0],
          scales: {
            x: { time: true, range: () => [drawn.from / 1000, drawn.to / 1000] },
            y: { range: zeroToMax },
          },
          cursor: { points: { size: 6 }, drag: { x: false, y: false } },
          axes: [xAxis(), yAxis(undefined, 3)],
          series: [{}, dots(model, modelView(server).color(model) ?? modelColor(model), modelView(server).shape(model))],
          hooks: { draw: [draw] },
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const data = $derived<uPlot.AlignedData>([pts.map((p) => p.at / 1000), pts.map((p) => p[key]!)])

  // Over a change line, the readout says what changed; otherwise it names
  // the nearest request, which a click opens.
  let hover = $state('')
  let hoverId = $state<number | null>(null)
  function onCursor(idx: number | null, u: uPlot) {
    const left = u.cursor.left ?? -1
    hover = ''
    hoverId = null
    if (left < 0) return
    const runs = drawn.runs
    for (let i = 1; i < runs.length; i++) {
      if (Math.abs(u.valToPos(runs[i].from / 1000, 'x') - left) <= 4) {
        hover = `${label(runs[i].row)}: ${describe(runs[i - 1].row, runs[i].row)}`
        return
      }
    }
    const p = idx == null ? null : pts[idx]
    if (!p) return
    const m = medians[p.row]
    hover = `#${p.id} · ${num(p[key], digits)} t/s · ${label(p.row)}${m != null ? ` (median ${num(m, digits)})` : ''} · ${when(p.at)}`
    hoverId = p.id
  }
  function open() {
    if (hoverId == null) return
    history.pushState(null, '', `/notus/requests?open=${server ? `${server}:${hoverId}` : hoverId}`)
    dispatchEvent(new PopStateEvent('popstate'))
    scrollTo(0, 0)
  }
</script>

<div class="relative h-[150px]">
  {#if hover}
    <div class="num pointer-events-none absolute top-0 right-0 left-0 z-10 truncate bg-panel/90 text-[11px] text-text">{hover}</div>
  {/if}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="h-full {hoverId != null ? 'cursor-pointer' : ''}" onclick={open}>
    <UChart {options} {data} {onCursor} zoomable={false} />
  </div>
</div>
