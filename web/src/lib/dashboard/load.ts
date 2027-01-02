import { untrack } from 'svelte'
import { appTitle } from '../appTitle.svelte'
import { pollVisible } from '../poll'
import { reachable, serverName, servers, type Server } from '../servers.svelte'
import { fetchDashboard, fetchPeerDashboard, mergeDashboards, type DashboardData, type PeerData, type Range } from './data'

/** How long a refresh waits for the other servers before it draws without the slow ones. */
const WAIT_MS = 500
/** When to give up on a server's answer. */
const LIMIT_MS = 60_000

/**
 * Keeps one range's data fresh until the returned function is called, and
 * calls `draw` with every server's data merged into one.
 *
 * Nothing waits for a slow server. This server's data is drawn first, and
 * each other server's is added when it arrives. Until then it is listed as
 * loading, so widgets can keep a place for it. Later refreshes draw a slow
 * server's last data until its new data arrives. A server is never asked
 * again while it is still answering, so one that takes longer than `every`
 * still gets its data drawn. A server that fails is left out.
 *
 * `shown` says whether the page already shows data, such as another range's.
 * Then the first draw also waits up to WAIT_MS, so that servers that answer
 * quickly all appear at once.
 */
export function watchDashboard(
  range: Range,
  every: number,
  shown: boolean,
  draw: (data: DashboardData) => void,
  fail: (error: unknown) => void,
): () => void {
  let home: DashboardData | undefined
  const peers = new Map<string, DashboardData>() // each server's last data
  const failed = new Set<string>() // servers whose last answer was an error
  const asking = new Map<string, { stop: AbortController; done: Promise<void> }>()
  let refreshing = false
  let waiting = false // the refresh draws soon, so an answer needn't
  let ended = false

  function show() {
    if (!home || ended) return
    const others: PeerData[] = []
    for (const s of servers.list) {
      let data = peers.get(s.id) ?? null
      // In "All", the buckets grow now and then. Older data with another size can't be added up.
      if (data?.bucket_s !== home.bucket_s) data = null
      // A server that failed gets no place while it is asked again, or the place would come and go.
      if (data || (asking.has(s.id) && !failed.has(s.id))) others.push({ server: s.id, name: serverName(s), data })
    }
    draw(mergeDashboards(home, appTitle.text, others))
    shown = true
  }

  async function ask(s: Server, from: number, to: number, stop: AbortController) {
    const limit = setTimeout(() => stop.abort(), LIMIT_MS)
    try {
      peers.set(s.id, await fetchPeerDashboard(s.id, from, to, stop.signal))
      failed.delete(s.id)
    } catch {
      peers.delete(s.id)
      if (failed.has(s.id)) return // it wasn't shown, so nothing changed
      failed.add(s.id)
    } finally {
      clearTimeout(limit)
      asking.delete(s.id)
    }
    if (!waiting) show()
  }

  async function refresh() {
    if (refreshing) return
    refreshing = true
    try {
      // The page can open before the Servers list has arrived.
      const listed = untrack(() => servers.load())
      home = await fetchDashboard(range, AbortSignal.timeout(LIMIT_MS))
      await listed
      if (ended) return
      const others = servers.many ? servers.list.filter((s) => !s.self && reachable(s)) : []
      for (const id of peers.keys()) if (!others.some((s) => s.id === id)) peers.delete(id)
      for (const s of others) {
        if (asking.has(s.id)) continue
        const stop = new AbortController()
        asking.set(s.id, { stop, done: ask(s, home.from, home.to, stop) })
      }
      if (shown && asking.size) {
        waiting = true
        await Promise.race([Promise.all([...asking.values()].map((a) => a.done)), new Promise((r) => setTimeout(r, WAIT_MS))])
        waiting = false
      }
      show()
    } catch (e) {
      if (!ended) fail(e)
    } finally {
      waiting = false
      refreshing = false
    }
  }

  const stopPolling = pollVisible(refresh, every)
  return () => {
    ended = true
    stopPolling()
    for (const a of asking.values()) a.stop.abort()
  }
}
