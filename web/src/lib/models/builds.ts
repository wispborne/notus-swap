// A model's builds and commands, shared by the Speed tab and the model page.
import { shortBuild } from '../format'
import { cmdDiff, showValue, type Change } from './cmdDiff'
import type { SpeedPoint } from './SpeedHistory.svelte'

/** One build and command, from store.BuildStat. */
export interface BuildStat {
  build: string
  cmd_hash: string
  requests: number
  first_used: number
  last_used: number
  current: boolean
  gen_per_second: number | null
  gen_counted: number
  prompt_per_second: number | null
  prompt_counted: number
  gen_change: number | null
  gen_compared: number
  prompt_change: number | null
  prompt_compared: number
  /** Strata only: the median share of expert work done from the VRAM cache, over the output speed requests. */
  experts_in_vram: number | null
}

/** GET /notus/api/models/{model}/builds, from store.Builds. */
export interface Builds {
  rows: BuildStat[]
  clients: { name: string; requests: number }[]
  requests: number
  gen_counted: number
  prompt_counted: number
  points?: SpeedPoint[]
}

/** A build and command, as little as the labels need. */
export interface BuildCmd {
  build: string
  cmd_hash: string
}

/**
 * Commands numbered 1, 2, 3 in the order the model first used them. `rows`
 * must be in that order, or carry first_used to sort by.
 */
export function cmdNumbers(rows: (BuildCmd & { first_used?: number })[]): Map<string, number> {
  const order = rows.filter((b) => b.cmd_hash)
  if (order.every((b) => b.first_used != null)) order.sort((a, b) => a.first_used! - b.first_used!)
  const n = new Map<string, number>()
  for (const b of order) if (!n.has(b.cmd_hash)) n.set(b.cmd_hash, n.size + 1)
  return n
}

/** A build and command as "b11146 #3". */
export function buildLabel(b: BuildCmd | undefined, numbers: Map<string, number>): string {
  if (!b) return ''
  return `${b.build ? shortBuild(b.build) : 'unknown build'} ${b.cmd_hash ? `#${numbers.get(b.cmd_hash)}` : ''}`.trim()
}

/** One changed setting as a line of text, with full values. */
export function changeText(c: Change): string {
  if (c.kind === 'note') return c.text
  if (c.kind === 'changed') return `${c.flag} ${showValue(c.from)} → ${showValue(c.to)}`.trim()
  return `${c.kind} ${c.flag} ${showValue(c.value)}`.trim()
}

/** What changed from one build and command to another, with the changed flags. */
export function buildChange(a: BuildCmd | undefined, b: BuildCmd | undefined, numbers: Map<string, number>, cmds: Record<string, string[]>): string {
  if (!a || !b) return ''
  const out: string[] = []
  if (a.build !== b.build) out.push(`build ${a.build ? shortBuild(a.build) : 'unknown'} → ${b.build ? shortBuild(b.build) : 'unknown'}`)
  if (a.cmd_hash !== b.cmd_hash) {
    const diff = a.cmd_hash && b.cmd_hash && cmds[a.cmd_hash] && cmds[b.cmd_hash] ? cmdDiff(cmds[a.cmd_hash], cmds[b.cmd_hash]) : []
    const name = (h: string) => (h ? `#${numbers.get(h)}` : 'unknown')
    out.push(`settings ${name(a.cmd_hash)} → ${name(b.cmd_hash)}${diff.length ? ` (${diff.map(changeText).join(', ')})` : ''}`)
  }
  return out.join(', ') || 'no change'
}
