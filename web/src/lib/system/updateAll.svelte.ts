// "Update all servers" on the Settings page: updates notus-swap on every
// server in the Servers list that answers, each to the newest release from
// its own update source. This server goes last, because the page's calls to
// the others go through it.
//
// Each server installs its update and restarts on its own, and goes back to
// the old version if the new one doesn't run. This only asks and watches. It
// lives outside the component, so it carries on while other pages are open.
// It is kept in sessionStorage too, because the page reloads once this server
// runs its new version.
import { reachable, servers } from '../servers.svelte'
import { api } from '../serverPath'

export interface Progress {
  phase: 'checking' | 'installing' | 'restarting' | 'updated' | 'current' | 'off' | 'skipped' | 'failed'
  /** The release being installed. */
  tag?: string
  /** Requests the restart waits for. */
  inFlight?: number
  error?: string
  /** When the server's last update before this one ended, to tell the two apart. */
  before?: string
}

interface SystemInfo {
  version: string
  update_configured: boolean
  release_error?: string
  releases: { tag: string }[]
  last_result?: { to: string; outcome: string; reason?: string; at: string }
}

const key = 'update_all'
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

const release = /^\d{4}\.\d\d\.\d\d\.\d{4}-([0-9a-f]+)$/
/**
 * Whether a release is newer than the running version. A server's update
 * source can be behind what it runs. The same commit gets a tag a few
 * minutes apart on Gitea and GitHub.
 */
export function isNewer(tag: string, running: string) {
  if (tag === running) return false
  const a = release.exec(tag)
  const b = release.exec(running)
  return !a || !b || (a[1] !== b[1] && tag > running)
}

async function call(server: string, path: string, body?: unknown) {
  const res = await fetch(api(server, path), body === undefined ? { cache: 'no-store' } : { method: 'POST', body: JSON.stringify(body) })
  if (!res.ok) throw new Error((await res.text()).trim() || res.statusText)
  return res
}

class UpdateAll {
  /** Each server's progress, by its ID in the Servers list. */
  rows = $state<Record<string, Progress>>({})
  running = $derived(Object.values(this.rows).some((r) => ['checking', 'installing', 'restarting'].includes(r.phase)))

  private set(id: string, p: Progress) {
    this.rows[id] = p
    this.keep(this.running)
  }

  /** Keeps the progress for after a reload, or drops it once there is nothing left to watch. */
  private keep(on: boolean) {
    try {
      if (on) sessionStorage.setItem(key, JSON.stringify(this.rows))
      else sessionStorage.removeItem(key)
    } catch {
      // Not kept; the progress is gone after a reload.
    }
  }

  /**
   * Carries on after the page reloaded, which this server's own update does.
   * Returns whether there was anything to carry on or show.
   */
  resume(): boolean {
    if (Object.keys(this.rows).length) return false
    let saved: Record<string, Progress> = {}
    try {
      saved = JSON.parse(sessionStorage.getItem(key) ?? '{}')
      sessionStorage.removeItem(key)
    } catch {
      return false
    }
    for (const [id, p] of Object.entries(saved)) {
      const s = servers.get(id)
      // A download the reload cut off changed nothing on that server.
      if (!s || p.phase === 'checking' || p.phase === 'installing') continue
      this.set(id, p)
      if (p.phase === 'restarting') void this.watch(id, s.self ? '' : id, p)
    }
    return Object.keys(this.rows).length > 0
  }

  async start() {
    if (this.running) return
    this.rows = {}
    const self = servers.list.find((s) => s.self)
    const others = servers.list.filter((s) => !s.self)
    for (const s of others) this.set(s.id, { phase: reachable(s) ? 'checking' : 'skipped' })
    if (self) this.set(self.id, { phase: 'checking' })
    // Others that wait for requests to finish restart without this server.
    await Promise.all(others.filter(reachable).map((s) => this.install(s.id, s.id)))
    if (self) await this.install(self.id, '')
  }

  /** Installs the newest release on one server, and returns once it is about to restart. */
  private async install(id: string, server: string) {
    try {
      const info: SystemInfo = await (await call(server, '/notus/api/system')).json()
      if (!info.update_configured) return this.set(id, { phase: 'off' })
      if (info.release_error) throw new Error(info.release_error)
      const tag = info.releases[0]?.tag
      if (!tag || !isNewer(tag, info.version)) return this.set(id, { phase: 'current' })
      this.set(id, { phase: 'installing', tag })
      await call(server, '/notus/api/update', { tag })
      const p: Progress = { phase: 'restarting', tag, before: info.last_result?.at }
      this.set(id, p)
      void this.watch(id, server, p)
    } catch (e) {
      this.set(id, { phase: 'failed', error: message(e) })
    }
  }

  /**
   * Waits for the new version to answer. The old one keeps answering, with
   * "restarting" set, until no requests are in flight. The 90 seconds count
   * from when it stops.
   */
  private async watch(id: string, server: string, p: Progress) {
    let until = Date.now() + 90_000
    for (let n = 0; Date.now() < until; n++) {
      try {
        const h: { version: string; restarting?: { in_flight: number } } = await (await call(server, '/notus/api/health')).json()
        if (this.rows[id]?.phase !== 'restarting') return // cancelled
        if (h.version === p.tag) {
          this.set(id, { phase: 'updated', tag: p.tag })
          if (!server) {
            // The page loads again with the new version, and shows the results once more.
            this.keep(true)
            location.reload()
          }
          return
        }
        if (h.restarting) {
          until = Date.now() + 90_000
          this.set(id, { ...p, inFlight: h.restarting.in_flight })
        } else {
          if (this.rows[id].inFlight) this.set(id, p)
          // The old version is back, or hasn't stopped yet.
          if (n % 5 === 4) {
            const last = ((await (await call(server, '/notus/api/system')).json()) as SystemInfo).last_result
            if (last?.outcome === 'rolled back' && last.to === p.tag && last.at !== p.before)
              return this.set(id, { phase: 'failed', error: `the previous version was restored${last.reason ? `: ${last.reason}` : ''}` })
          }
        }
      } catch {
        // Restarting, or this server is.
        if (this.rows[id]?.phase === 'restarting' && this.rows[id].inFlight) this.set(id, p)
      }
      await wait(1000)
    }
    this.set(id, { phase: 'failed', error: "notus-swap didn't finish restarting within 90 seconds. Check its log" })
  }

  /** Restarts a server that is waiting for requests, without waiting longer. */
  async restartNow(id: string) {
    await call(servers.get(id)?.self ? '' : id, '/notus/api/restart/notus-swap/now', {})
  }

  /** Drops the update of a server that is waiting for requests. */
  async cancel(id: string) {
    await call(servers.get(id)?.self ? '' : id, '/notus/api/restart/notus-swap/cancel', {})
    delete this.rows[id]
    this.keep(this.running)
  }
}

export const updateAll = new UpdateAll()
