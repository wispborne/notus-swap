<script lang="ts">
  import { untrack } from 'svelte'
  import type uPlot from 'uplot'
  import { base, line, niceSplits, xAxis, yAxis, type Window } from './charts'
  import UChart from './UChart.svelte'

  // One of the CPU's readings, such as its temperature: the value now, or
  // under the cursor, above a small chart. `sync` joins its cursor to the
  // other charts of the same CPU. `span` is the least the y axis covers, so a
  // steady reading doesn't look like a jumping one.
  let {
    title,
    tip = '',
    value,
    unit,
    warn = false,
    color,
    xs,
    values,
    win,
    sync,
    span,
    zero = false,
    fill = false,
    label,
    onCursor,
  }: {
    title: string
    tip?: string
    value: string
    unit: string
    warn?: boolean
    color: string
    xs: number[]
    values: (number | null)[]
    win: Window
    sync: string
    span: number
    /** Start the y axis at 0. */
    zero?: boolean
    /** Fill the area under the line. */
    fill?: boolean
    label: (v: number) => string
    onCursor: (idx: number | null) => void
  } = $props()

  function range(_u: uPlot, min: number | null, max: number | null): [number, number] {
    if (min == null || max == null) return [0, span]
    if (zero) return [0, Math.max(max * 1.1, span)]
    const pad = Math.max((span - (max - min)) / 2, (max - min) * 0.1)
    return [Math.max(0, min - pad), max + pad]
  }
  const options = $derived.by(() => {
    void color, sync, span, zero, fill
    return untrack(
      () =>
        ({
          ...base(win, sync),
          padding: [5, 4, 3, 0],
          scales: { ...base(win).scales, y: { range } },
          axes: [xAxis(false), { ...yAxis(label), size: 30, splits: (_u: uPlot, _i: number, min: number, max: number) => niceSplits(min, max, 2) }],
          series: [{}, line(title, color, fill)],
          cursor: { ...base(win, sync).cursor, y: false },
        }) as Omit<uPlot.Options, 'width' | 'height'>,
    )
  })
  const data = $derived([xs, values] as uPlot.AlignedData)
</script>

<div class="flex min-h-0 min-w-0 flex-col">
  <div class="flex h-[14px] flex-none items-baseline gap-1.5 text-[11px] leading-[14px] text-muted" title={tip}>
    <span class="min-w-0 truncate">{title}</span>
    <span class="num flex-none"><span class="font-semibold {warn ? 'text-warn' : 'text-text'}">{value}</span> {unit}</span>
  </div>
  <div class="min-h-0 flex-1"><UChart {options} {data} {onCursor} /></div>
</div>
