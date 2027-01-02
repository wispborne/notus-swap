// Types for /notus/api/dashboard and the numbers the widgets derive from it.
import type { Summary } from '../api'
import { modelId } from '../modelIds.svelte'
import { qualify } from '../peerModels'
import { api } from '../serverPath'

/** 'all' runs from the oldest thing stored until now. */
export type Range = '15m' | '1h' | '6h' | '24h' | '7d' | '30d' | 'all'
export const RANGES: Range[] = ['15m', '1h', '6h', '24h', '7d', '30d', 'all']

/**
 * One source's readings for one bucket. A field the source didn't report is
 * left out. "core:<n>" (one logical processor's busy %) and "ram" (RAM and swap) come
 * from llama-swap's performance monitor, and so do a GPU's fan and mem_temp_c,
 * and the "cpu" row's load. llama-swap reads every few seconds, and notus-swap
 * reads the CPU's temperature and clock as rarely, so those fill only some
 * buckets: see `filled`.
 */
export interface Point {
  t: number // unix seconds
  source: string
  kind: 'gpu' | 'igpu' | 'gpus' | 'cpu' | 'system' | 'core' | 'ram'
  watts?: number | null
  temp_c?: number | null
  vram_used?: number | null
  vram_total?: number | null
  busy?: number | null
  fan?: number | null // percent of top speed
  mem_temp_c?: number | null // VRAM temperature
  mem_used?: number | null // RAM in bytes
  mem_free?: number | null
  mem_total?: number | null
  swap_used?: number | null
  swap_total?: number | null
  clock_mhz?: number | null // average over the CPU's cores
  load?: number | null // 1-minute load average
}

/** A field of Point that holds a reading. */
export type Field = Exclude<keyof Point, 't' | 'source' | 'kind'>

export interface ModelEvent {
  at: number
  model: string
  from: string
  to: string
  load_ms?: number
  /** Set on a load notus-swap started itself, to bring back the default model. */
  auto?: boolean
}

export interface Card {
  source: string
  card: string
  name?: string
  integrated: boolean
}

export interface DashboardData {
  from: number
  to: number
  bucket_s: number
  series: Point[]
  cards: Card[]
  requests: DashRequest[]
  model_events: ModelEvent[]
  energy: {
    today_gpu_wh: number | null
    today_system_wh: number | null
    range_gpu_wh: number | null
    range_system_wh: number | null
  }
  /** The physical core each logical processor (the "core:<n>" sources) is on, by its number. Missing when the system doesn't say. */
  cpu_cores?: number[]
  /** Why llama-swap gives no CPU and RAM readings, such as a version too old to have them. */
  perf_problem?: string
  /**
   * Set by mergeDashboards: each server's prefix for its sources ('' for this
   * one, else "<id>/"), name, cpu_cores and perf_problem, for widgets that show one block per server.
   */
  hosts?: Host[]
}

export interface Host {
  prefix: string
  name: string
  cores?: number[]
  problem?: string
  /** Set while the server's first answer is awaited. Widgets keep a place for it. */
  loading?: boolean
}

/** The servers in the data, for widgets that show one block per server. Without other servers, one with no name. */
export const hostsOf = (d: DashboardData): Host[] => d.hosts ?? [{ prefix: '', name: '', cores: d.cpu_cores, problem: d.perf_problem }]

/** The source of one server's own CPU row. With other servers, "cpu" is all of them added up. */
export const cpuSource = (d: DashboardData, host: Host) => (d.hosts ? `${host.prefix}cpu:own` : 'cpu')

/**
 * The data with each request's model given by its ID, so a request sent to
 * an alias counts as its model in every widget. Model events already use IDs.
 */
export function byModelId(d: DashboardData): DashboardData {
  return { ...d, requests: d.requests.map((r) => (modelId(r.model) === r.model ? r : { ...r, model: modelId(r.model) })) }
}

/** The fields of a request that the Dashboard draws. The server sends only these. */
export type DashRequest = Pick<
  Summary,
  | 'id'
  | 'started_at'
  | 'first_token_at'
  | 'finished_at'
  | 'model'
  | 'state'
  | 'prompt_tokens'
  | 'completion_tokens'
  | 'cached_tokens'
  | 'prompt_ms'
  | 'prompt_per_second'
  | 'predicted_per_second'
  | 'energy_j'
  | 'queued_ms'
>

/** The range picked last time, saved per browser. */
export function savedRange(): Range {
  let r: string | null = null
  try {
    r = localStorage.getItem('dashboard_range')
  } catch {}
  return (RANGES as string[]).includes(r ?? '') ? (r as Range) : '1h'
}

export interface SavedLayout<Item, Opts> {
  v?: number
  items?: Item[]
  opts?: Opts
}

async function getDashboard(range: Range, signal?: AbortSignal): Promise<DashboardData> {
  const res = await fetch(`/notus/api/dashboard?range=${range}`, { signal })
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`)
  return res.json()
}

async function getLayout(): Promise<SavedLayout<unknown, unknown> | null> {
  try {
    return await (await fetch('/notus/api/settings/dashboard_layout')).json()
  } catch {
    return null
  }
}

// Started by prefetchDashboard, and used once by the page's first fetches,
// if the page opens within FRESH_MS.
const FRESH_MS = 10_000
let early: { at: number; range: Range; data?: Promise<DashboardData>; layout?: Promise<SavedLayout<unknown, unknown> | null> } | null = null

/**
 * Starts loading the Dashboard's data and layout at once, while the page's
 * code and the privacy settings are still loading. The page's first
 * fetchDashboard and fetchLayout take these answers instead of asking again.
 */
export function prefetchDashboard() {
  const range = savedRange()
  const data = getDashboard(range)
  data.catch(() => {}) // the page sees the error when it takes this
  early = { at: Date.now(), range, data, layout: getLayout() }
}

function takeEarly<K extends 'data' | 'layout'>(key: K) {
  if (!early) return undefined
  if (Date.now() - early.at > FRESH_MS) {
    early = null // drop the stale answer rather than keep it for the tab's life
    return undefined
  }
  const p = early[key]
  early[key] = undefined
  return p
}

export function fetchDashboard(range: Range, signal?: AbortSignal): Promise<DashboardData> {
  const fresh = early?.range === range ? takeEarly('data') : undefined
  return fresh ?? getDashboard(range, signal)
}

export function fetchLayout<Item, Opts>(): Promise<SavedLayout<Item, Opts> | null> {
  return (takeEarly('layout') ?? getLayout()) as Promise<SavedLayout<Item, Opts> | null>
}

/** Another server's data over the same span as this server's, so the buckets line up. */
export async function fetchPeerDashboard(server: string, from: number, to: number, signal?: AbortSignal): Promise<DashboardData> {
  const res = await fetch(api(server, `/notus/api/dashboard?from=${from}&to=${to}`), { signal })
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`)
  return res.json()
}

/** One other server's data, for mergeDashboards. No data means that it hasn't answered yet. */
export interface PeerData {
  server: string
  name: string
  data: DashboardData | null
}

/**
 * Every server's data as one, so the widgets need not know about servers.
 * Another server's models are named "@<id>:<model>" (peerModels.ts). Each
 * card's source gets its server's ID, and its name gets its server's name.
 * The totals (all GPUs, CPU, system) and the energy are added up, bucket by
 * bucket: every server uses the same bucket size, so the buckets match.
 * Each server's own CPU row is kept too (cpuSource), for the CPU widget.
 *
 * A slow server's data can be from an earlier refresh. The part from before
 * this server's span is dropped. A total ends where the oldest data in it
 * ends, because without that server it would drop.
 *
 * A server that hasn't answered yet is only listed in `hosts`, as loading.
 */
export function mergeDashboards(home: DashboardData, homeName: string, peers: PeerData[]): DashboardData {
  if (!peers.length) return home
  const others = peers.flatMap(({ server, name, data }) => (data ? [{ server, name, data: data.from < home.from ? since(data, home.from) : data }] : []))
  const totals = new Set<Point['kind']>(['gpus', 'cpu', 'system'])
  const ends = new Map<string, number>() // where each total ends, in unix ms
  const summed = new Map<string, Point>()
  const series: Point[] = []
  const plus = (a: number | null, b: number | null) => (a == null ? b : b == null ? a : a + b)
  const most = (a: number | null, b: number | null) => (a == null ? b : b == null ? a : Math.max(a, b))
  const add = (p: Point) => {
    if (!totals.has(p.kind)) return series.push(p)
    const key = `${p.source}|${p.t}`
    const s = summed.get(key)
    if (!s) return summed.set(key, { ...p })
    s.watts = plus(s.watts ?? null, p.watts ?? null)
    s.vram_used = plus(s.vram_used ?? null, p.vram_used ?? null)
    s.vram_total = plus(s.vram_total ?? null, p.vram_total ?? null)
    s.temp_c = most(s.temp_c ?? null, p.temp_c ?? null)
    s.busy = most(s.busy ?? null, p.busy ?? null)
  }
  const addAll = (points: Point[], prefix: string) => {
    for (const p of points) {
      add(totals.has(p.kind) ? p : { ...p, source: prefix + p.source })
      if (p.kind === 'cpu') series.push({ ...p, source: `${prefix}cpu:own` })
    }
  }
  addAll(home.series, '')
  for (const o of others) {
    addAll(o.data.series, `${o.server}/`)
    for (const p of o.data.series) if (totals.has(p.kind)) ends.set(p.source, Math.min(ends.get(p.source) ?? Infinity, o.data.to))
  }
  for (const p of summed.values()) if (p.t * 1000 <= (ends.get(p.source) ?? Infinity)) series.push(p)

  const energy = { ...home.energy }
  for (const o of others) for (const k of Object.keys(energy) as (keyof typeof energy)[]) energy[k] = plus(energy[k], o.data.energy[k])

  return {
    ...home,
    series,
    cards: [
      ...home.cards.map((c) => ({ ...c, card: `${homeName} ${c.card}` })),
      ...others.flatMap((o) => o.data.cards.map((c) => ({ ...c, source: `${o.server}/${c.source}`, card: `${o.name} ${c.card}` }))),
    ],
    requests: [...home.requests, ...others.flatMap((o) => o.data.requests.map((r) => ({ ...r, model: qualify(o.server, r.model) })))].sort(
      (a, b) => b.started_at - a.started_at,
    ),
    model_events: [...home.model_events, ...others.flatMap((o) => o.data.model_events.map((e) => ({ ...e, model: qualify(o.server, e.model) })))].sort((a, b) => a.at - b.at),
    energy,
    hosts: [
      { prefix: '', name: homeName, cores: home.cpu_cores, problem: home.perf_problem },
      ...peers.map((o) => ({ prefix: `${o.server}/`, name: o.name, cores: o.data?.cpu_cores, problem: o.data?.perf_problem, loading: !o.data })),
    ],
  }
}

/** The data from `from` (unix ms) on. */
function since(d: DashboardData, from: number): DashboardData {
  return {
    ...d,
    series: d.series.filter((p) => (p.t + d.bucket_s) * 1000 > from),
    requests: d.requests.filter((r) => r.started_at >= from),
    model_events: d.model_events.filter((e) => e.at >= from),
  }
}

/** Series aligned on one time axis, as uPlot wants: xs in seconds, one array per key. */
export interface Aligned {
  xs: number[]
  bySource: Map<string, Point[]>
  /** Values for a source and field, null where that source has no bucket. */
  values(source: string, field: Field): (number | null)[]
}

export function align(points: Point[]): Aligned {
  const bySource = new Map<string, Point[]>()
  const times = new Set<number>()
  for (const p of points) {
    times.add(p.t)
    let list = bySource.get(p.source)
    if (!list) bySource.set(p.source, (list = []))
    list.push(p)
  }
  const xs = [...times].sort((a, b) => a - b)
  const index = new Map(xs.map((t, i) => [t, i]))
  const cache = new Map<string, (number | null)[]>()
  return {
    xs,
    bySource,
    values(source, field) {
      const key = `${source}|${field}`
      let out = cache.get(key)
      if (!out) {
        out = new Array(xs.length).fill(null)
        for (const p of bySource.get(source) ?? []) out[index.get(p.t)!] = p[field] ?? null
        cache.set(key, out)
      }
      return out
    },
  }
}

/**
 * Values with each gap filled by the value before it, for readings that come
 * less often than the buckets, such as llama-swap's every 5 s or more. A gap
 * longer than three of the source's usual steps stays empty, because the
 * readings stopped there.
 */
export function filled(xs: number[], values: (number | null)[], bucket: number): (number | null)[] {
  const at: number[] = []
  for (let i = 0; i < xs.length; i++) if (values[i] != null) at.push(xs[i])
  const steps = at.slice(1).map((x, i) => x - at[i])
  const limit = 3 * Math.max(bucket, median(steps) ?? bucket) + 0.5
  const out = values.slice()
  let last: number | null = null
  let lastX = -Infinity
  for (let i = 0; i < xs.length; i++) {
    if (values[i] != null) (last = values[i]), (lastX = xs[i])
    else if (last != null && xs[i] - lastX <= limit) out[i] = last
  }
  return out
}

/** The last value that isn't null, or null. */
export const latest = (values: (number | null)[]) => {
  for (let i = values.length - 1; i >= 0; i--) if (values[i] != null) return values[i]
  return null
}

export function median(values: number[]) {
  if (!values.length) return null
  const s = [...values].sort((a, b) => a - b)
  const m = Math.floor(s.length / 2)
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2
}

/** Time to first token, leaving out time spent waiting behind other requests. */
export const ttftOf = (r: DashRequest) => (r.first_token_at ? r.first_token_at - r.started_at - (r.queued_ms ?? 0) : null)

export interface ModelStats {
  model: string
  requests: number
  genSpeed: number | null // tokens/s, weighted by tokens
  promptSpeed: number | null
  cacheRate: number | null // cached prompt tokens over prompt tokens
  ttftP50: number | null
  joulesPerToken: number | null
  lastUsed: number | null
  speedTrend: [number, number][] // [finished ms, tokens/s]
}

/** Per-model numbers over the finished requests in range. */
export function modelStats(requests: DashRequest[]): Map<string, ModelStats> {
  const out = new Map<string, ModelStats>()
  const groups = new Map<string, DashRequest[]>()
  for (const r of requests) {
    if (!r.model) continue
    let g = groups.get(r.model)
    if (!g) groups.set(r.model, (g = []))
    g.push(r)
  }
  for (const [model, rs] of groups) {
    const done = rs.filter((r) => r.state === 'done')
    let genTok = 0, genSec = 0, ppTok = 0, ppSec = 0, joules = 0, jTok = 0
    for (const r of done) {
      if (r.predicted_per_second && r.completion_tokens) {
        genTok += r.completion_tokens
        genSec += r.completion_tokens / r.predicted_per_second
      }
      // prompt_per_second counts only the tokens processed, not the cached
      // ones, so weight by processing time rather than by prompt_tokens.
      if (r.prompt_per_second && r.prompt_ms) {
        ppTok += (r.prompt_ms / 1000) * r.prompt_per_second
        ppSec += r.prompt_ms / 1000
      }
      if (r.energy_j != null && r.completion_tokens) {
        joules += r.energy_j
        jTok += r.completion_tokens
      }
    }
    out.set(model, {
      model,
      requests: rs.length,
      genSpeed: genSec ? genTok / genSec : null,
      promptSpeed: ppSec ? ppTok / ppSec : null,
      cacheRate: cacheRate(done),
      ttftP50: median(done.map(ttftOf).filter((v): v is number => v != null)),
      joulesPerToken: jTok ? joules / jTok : null,
      lastUsed: Math.max(...rs.map((r) => r.started_at)),
      speedTrend: done
        .filter((r) => r.predicted_per_second && r.finished_at)
        .map((r) => [r.finished_at!, r.predicted_per_second!] as [number, number])
        .sort((a, b) => a[0] - b[0]),
    })
  }
  return out
}

/** Cached prompt tokens over prompt tokens, for requests that report a cache count. */
export function cacheRate(requests: DashRequest[]): number | null {
  let cached = 0, prompt = 0
  for (const r of requests)
    if (r.cached_tokens != null && r.prompt_tokens) {
      cached += r.cached_tokens
      prompt += r.prompt_tokens
    }
  return prompt ? cached / prompt : null
}
