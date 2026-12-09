// A model's requests over time, for its own page: GET /notus/api/models/{model}/history.
import { palette } from '../modelColors.svelte'
import type { BuildCmd } from './builds'

/** One finished, failed or cancelled request, from store.HistoryEntry. */
export interface HistoryEntry {
  id: number
  /** When it started, unix ms. */
  at: number
  state: string
  /** Its build and command, as an index into History.builds. */
  b: number
  /** The client's short name; '' when it named none. */
  client: string
  prompt?: number
  cached: number
  output?: number
  /** Output speed, only when it counts under the speed filter. */
  gen?: number
  /** Input speed, only when it counts under the speed filter. */
  prompt_ps?: number
  energy_j?: number
  /** Warning kinds, leaving out muted ones. */
  issues?: string[]
}

export interface History {
  /** Each build and command, in order of first use. */
  builds: BuildCmd[]
  /** Oldest first. */
  requests: HistoryEntry[]
}

/**
 * Colours for builds: the newest `n` builds seen in `entries` get one
 * each, newest first; older ones are grey (undefined here).
 */
export function buildColors(entries: HistoryEntry[], n = 4): Map<number, string> {
  const seen = [...new Set(entries.map((e) => e.b))].sort((a, b) => b - a).slice(0, n)
  const colors = ['#40d7a3', '#f0b85a', '#5b8cff', '#ff7a9a']
  return new Map(seen.map((b, i) => [b, colors[i] ?? palette[i]]))
}

/** The grey for older builds, other clients and the like. */
export const OLDER = '#8f98a8'

/** Buckets for charts by time: a day each, or a week each for long ranges. */
export interface Bucket {
  /** Start, unix ms, at local midnight. */
  at: number
  entries: HistoryEntry[]
}

const DAY = 86_400_000

/** Splits entries into days, or Monday-to-Sunday weeks when they span more than 60 days. Empty days are kept, so gaps show. */
export function buckets(entries: HistoryEntry[], from: number, to: number): { list: Bucket[]; weeks: boolean } {
  const weeks = to - from > 60 * DAY
  const start = (t: number) => {
    const d = new Date(t)
    d.setHours(0, 0, 0, 0)
    if (weeks) d.setDate(d.getDate() - ((d.getDay() + 6) % 7))
    return d.getTime()
  }
  const step = (t: number) => {
    const d = new Date(t)
    d.setDate(d.getDate() + (weeks ? 7 : 1))
    return d.getTime()
  }
  const list: Bucket[] = []
  const at = new Map<number, Bucket>()
  for (let t = start(from); t <= to; t = step(t)) {
    const b = { at: t, entries: [] }
    list.push(b)
    at.set(t, b)
  }
  for (const e of entries) at.get(start(e.at))?.entries.push(e)
  return { list, weeks }
}

/** The middle value, or null for none. */
export function median(v: number[]): number | null {
  if (!v.length) return null
  const s = [...v].sort((a, b) => a - b)
  const m = s.length >> 1
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2
}

/** Opens a request on the Requests page, without reloading. server is the one that ran it, '' for this one. */
export function openRequest(id: number, server = '') {
  history.pushState(null, '', `/notus/requests?open=${server ? `${server}:${id}` : id}`)
  dispatchEvent(new PopStateEvent('popstate'))
  scrollTo(0, 0)
}
