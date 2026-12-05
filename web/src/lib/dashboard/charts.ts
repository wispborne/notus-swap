// Shared uPlot settings. Grid, axis text and primary follow the colour theme;
// the series colours stay the same in every theme.
import uPlot from 'uplot'
import { shapes, type Shape } from '../modelColors.svelte'
import { cssColor } from '../theme.svelte'
import { zoom } from './zoom.svelte'

export const C = {
  get grid() {
    return cssColor('grid')
  },
  get axis() {
    return cssColor('dim')
  },
  get text() {
    return cssColor('muted')
  },
  power: '#f0b85a',
  system: '#c9ced6',
  cpu: '#7aa7ff',
  util: '#18ffff',
  vram: '#b69cff',
  ram: '#40d7a3',
  temp: '#ff7a9a',
  // Fan speed is a side reading, so it gets the same light grey as the system estimate.
  fan: '#c9ced6',
  get primary() {
    return cssColor('primary')
  },
}

/** Colours for several cards on one chart. */
export const cardColors = ['#f0b85a', '#ff9f5a', '#ffd88a', '#e08a3c']

/** Left axis width, the same on every chart so stacked charts line up. */
export const AXIS_W = 44

/** Axis numbers: "5k" not "5000", "2.5" not "2.50", "0" not "0.0". */
export function axisNum(v: number): string {
  if (Math.abs(v) >= 1000) return `${+(v / 1000).toPrecision(3)}k`
  return `${+v.toPrecision(3)}`
}

/** The round step (1, 2, 2.5 or 5 times a power of ten) closest to `rough`. */
function niceStep(rough: number): number {
  if (!(rough > 0)) return 1
  const p = 10 ** Math.floor(Math.log10(rough))
  let best = p
  for (const m of [1, 2, 2.5, 5, 10]) if (Math.abs(Math.log(m * p / rough)) < Math.abs(Math.log(best / rough))) best = m * p
  return best
}

/**
 * About `n` ticks at round numbers between min and max. Ticks above
 * `top` (a fraction of the range) are left out, so the top number doesn't sit
 * next to a label drawn above the plot.
 */
export function niceSplits(min: number, max: number, n: number, top = 1): number[] {
  const step = niceStep((max - min) / n)
  const out: number[] = []
  const limit = min + (max - min) * top + step * 1e-9
  for (let v = Math.ceil(min / step) * step; v <= limit; v += step) out.push(+v.toPrecision(12))
  return out
}

/**
 * Ticks for a log scale, as many as fit in `room` gaps. It tries 1, 2 and 5
 * times each power of ten, then 1 and 3, then each power, then every second
 * or third power. The uneven gaps between 1, 2, 5 and 10 show that the scale
 * is a log scale.
 */
function logSplits(min: number, max: number, room: number): number[] {
  const lo = Math.floor(Math.log10(min)), hi = Math.ceil(Math.log10(max))
  const ticks = (mults: number[], every: number) => {
    const out: number[] = []
    for (let d = lo; d <= hi; d++) {
      if (d % every) continue
      for (const m of mults) {
        const v = +(m * 10 ** d).toPrecision(12)
        if (v >= min && v <= max) out.push(v)
      }
    }
    return out
  }
  const tries: [number[], number][] = [[[1, 2, 5], 1], [[1, 3], 1], [[1], 1], [[1], 2], [[1], 3]]
  for (const [mults, every] of tries) {
    const t = ticks(mults, every)
    if (t.length <= room + 1) return t
  }
  return ticks([1], 3)
}

/** How many tick gaps fit the plot's height, keeping labels at least `gap` px apart. */
const fit = (u: uPlot, want: number, gap = 22) => Math.max(1, Math.min(want, Math.floor(u.bbox.height / uPlot.pxRatio / gap)))

export function yAxis(label?: (v: number) => string, splits?: number, opts: { log?: boolean; top?: number } = {}): uPlot.Axis {
  return {
    stroke: C.text,
    size: AXIS_W,
    font: '10px system-ui, sans-serif',
    grid: { stroke: C.grid, width: 1 },
    ticks: { show: false },
    gap: 4,
    values: (_u, vals) => vals.map((v) => (v == null ? '' : (label ?? axisNum)(v))),
    // uPlot labels only the powers of ten on a log axis unless told otherwise.
    filter: opts.log ? (_u, splits) => splits : undefined,
    splits: opts.log
      ? (u, _i, min, max) => logSplits(min, max, fit(u, 100, 14))
      : splits
        ? (u, _i, min, max) => niceSplits(min, max, fit(u, splits), opts.top)
        : undefined,
  }
}

/** A y range from 0 to a little above the largest value. */
export const zeroToMax = (_u: uPlot, _min: number, max: number) => [0, max > 0 ? max * 1.1 : 1] as [number, number]

/** A log y range around the values, for data where a few large values would flatten the rest. */
export const logRange = (_u: uPlot, min: number, max: number) =>
  (min > 0 && max > 0 ? [min / 1.4, max * 1.4] : [1, 10]) as [number, number]

const pad2 = (n: number) => String(n).padStart(2, '0')

/**
 * One line per tick, so it fits the axis: 24-hour times like the rest of the
 * UI, with the date in place of 00:00 (and alone once ticks are a day apart).
 */
function timeLabels(_u: uPlot, splits: number[], _axis: number, _space: number, incr: number) {
  return splits.map((s) => {
    const d = new Date(s * 1000)
    const day = `${d.toLocaleString(undefined, { month: 'short' })} ${d.getDate()}`
    if (incr >= 86400 || (d.getHours() === 0 && d.getMinutes() === 0 && d.getSeconds() === 0)) return day
    const hm = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
    return incr < 60 ? `${hm}:${pad2(d.getSeconds())}` : hm
  })
}

export function xAxis(show = true): uPlot.Axis {
  return {
    show,
    stroke: C.text,
    font: '10px system-ui, sans-serif',
    grid: { stroke: C.grid, width: 1 },
    ticks: { show: false },
    size: show ? 20 : 0,
    gap: 2,
    values: timeLabels,
  }
}

export function line(label: string, stroke: string, fill = false, extra: Partial<uPlot.Series> = {}): uPlot.Series {
  return {
    label,
    stroke,
    width: 1.5,
    fill: fill ? stroke + '22' : undefined,
    points: { show: false },
    spanGaps: false,
    ...extra,
  }
}

/**
 * One dot per value, in the model's shape (`shapePoints`). Dots are
 * see-through, so where many overlap the colour builds up: 50% each, and
 * 30% for the small dots of a crowded chart, which overlap more.
 */
export function dots(label: string, stroke: string, shape: Shape = 'circle'): uPlot.Series {
  const hex = /^#[0-9a-f]{6}$/i.test(stroke)
  const fill = hex ? stroke + '80' : stroke
  return {
    label,
    stroke,
    width: 0,
    paths: () => null,
    points: { show: true, size: 5, fill, stroke: fill, width: 0, paths: shapePoints(shape, fill, hex ? stroke + '4d' : stroke) },
  }
}

// The size shapes are drawn at, in CSS pixels: their 8 pixel grid at one
// canvas pixel per grid pixel, so straight edges stay crisp. Circles are
// 5 px, because corners and points leave less of their box filled.
const SHAPE_PX = 8
const CIRCLE_PX = 5
// A crowded chart draws every point as a small dot this size instead.
const SMALL_PX = 3
// A chart is crowded when it shows more points than its width in CSS pixels
// divided by this.
const CROWD_PX = 3

// Whether each chart is crowded, worked out once per draw for all its series.
const crowd = new WeakMap<uPlot, { key: string; crowded: boolean }>()
function crowded(u: uPlot, i0: number, i1: number): boolean {
  const key = `${u.scales.x.min},${u.scales.x.max},${u.bbox.width},${u.data[0].length},${u.series.map((s) => (s.show ? 1 : 0)).join('')}`
  const c = crowd.get(u)
  if (c?.key === key) return c.crowded
  let n = 0
  for (let si = 1; si < u.series.length; si++) {
    if (!u.series[si].show) continue
    const ys = u.data[si]
    for (let i = i0; i <= i1; i++) if (ys[i] != null) n++
  }
  const crowded = n > u.bbox.width / uPlot.pxRatio / CROWD_PX
  crowd.set(u, { key, crowded })
  return crowded
}

/**
 * Draws a series' points in a model's shape, or as small dots when the chart
 * is crowded. Each point is filled on its own, because one path fills
 * overlapping points only once and the see-through colour wouldn't build up.
 */
function shapePoints(shape: Shape, fill: string, smallFill: string): uPlot.Series.Points.PathBuilder {
  const base = new Path2D(shapes[shape].d)
  return (u, si, i0, i1) => {
    const small = crowded(u, i0, i1)
    const round = small || shape === 'circle'
    const px = (small ? SMALL_PX : round ? CIRCLE_PX : SHAPE_PX) * uPlot.pxRatio
    const half = px / 2
    const k = px / 8
    const xs = u.data[0]
    const ys = u.data[si]
    const scale = u.series[si].scale!
    const ctx = u.ctx
    ctx.save()
    ctx.beginPath()
    ctx.rect(u.bbox.left, u.bbox.top, u.bbox.width, u.bbox.height)
    ctx.clip()
    ctx.fillStyle = small ? smallFill : fill
    const t = ctx.getTransform()
    for (let i = i0; i <= i1; i++) {
      const y = ys[i]
      if (y == null) continue
      const cx = u.valToPos(xs[i], 'x', true)
      const cy = u.valToPos(y, scale, true)
      if (round) {
        ctx.beginPath()
        ctx.arc(cx, cy, half, 0, 2 * Math.PI)
        ctx.fill()
      } else {
        ctx.setTransform(t.multiply(new DOMMatrix([k, 0, 0, k, Math.round(cx - half), Math.round(cy - half)])))
        ctx.fill(base)
        ctx.setTransform(t)
      }
    }
    ctx.restore()
    return { fill: new Path2D(), stroke: null }
  }
}

export function bars(label: string, color: string): uPlot.Series {
  return {
    label,
    stroke: color,
    fill: color + 'cc',
    width: 0,
    paths: uPlot.paths.bars!({ size: [0.7, 40], align: 0 }),
    points: { show: false },
  }
}

/**
 * The time window charts show, in unix ms. Widgets update it in place before
 * new data arrives, so charts keep their state instead of being rebuilt.
 */
export interface Window {
  from: number
  to: number
}

/** Base options: no legend (widgets draw their own), x range from win, or the zoomed window. */
export function base(win: Window, sync?: string): Partial<uPlot.Options> {
  return {
    legend: { show: false },
    padding: [10, 8, 0, 0],
    scales: {
      x: {
        time: true,
        range: () => {
          const [from, to] = zoom.span ?? [win.from, win.to]
          return [from / 1000, to / 1000]
        },
      },
    },
    cursor: {
      sync: sync ? { key: sync } : undefined,
      points: { size: 6 },
      drag: { x: false, y: false },
    },
  }
}
