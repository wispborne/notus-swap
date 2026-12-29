import { appTitle } from './appTitle.svelte'
import { pollVisible } from './poll'
import { privacy, statusPath } from './privacy.svelte'
import { setModelColors, setModelMarks, type Mark } from './modelColors.svelte'
import { setModelAliases } from './modelIds.svelte'
import { servers, type Server } from './servers.svelte'

// Polls /notus/api/status every 2 seconds for the status bar. The server
// answers from values its own monitors keep, so polling is cheap.

export interface GPU {
  card: string
  pci?: string
  name?: string
  watts: number | null
  power_cap_watts?: number
  temp_c: number | null
  vram_used: number | null
  vram_total: number | null
  busy_percent: number | null
  integrated: boolean
  power_label?: string
}

export interface RunningModel {
  model: string
  name?: string
  description?: string
  state: 'stopped' | 'starting' | 'ready' | 'stopping' | string
  unlisted?: boolean
  context_length?: number
  aliases?: string[]
}

export interface Status {
  version: string
  llama_swap: { up: boolean; error?: string; models: RunningModel[]; known: RunningModel[]; checked_at: number }
  gpus: GPU[]
  total_watts: number | null
  in_flight: number
  cpu_watts: number | null
  cpu_problem?: string
  cpu_source?: 'rapl' | 'energy_meter' | 'ppt'
  /** Percent, the average of every logical processor. Null without llama-swap's readings. */
  cpu_busy?: number | null
  /** Percent, the busiest logical processor. */
  cpu_peak?: number | null
  /** 1-minute load average. Null on Windows. */
  cpu_load?: number | null
  /** Null when the system doesn't report it, as on Windows. */
  cpu_temp_c?: number | null
  cpu_clock_mhz?: number | null
  system_watts: number | null
  system_base_watts: number
  psu_efficiency: number
  ram_used: number | null
  ram_total: number | null
  privacy: { hidden_models: string[]; show_hidden: boolean }
  /** The app's name, or '' for the default. See appTitle.svelte.ts. */
  app_title: string
  /** Each model's palette index, kept for good once given. See modelColors.svelte.ts. */
  model_colors: Record<string, number>
  /** Each model's chosen colour outside the palette and its shape, if any. */
  model_marks: Record<string, Mark>
  /** A newer release was seen on the server's last check (every 15 minutes). */
  update_available: boolean
  /** The Servers list. See servers.svelte.ts. */
  servers?: Server[]
}

/**
 * AMD built-in graphics whose power sensor is labelled PPT report the whole
 * CPU socket. That is CPU power, so it stays out of GPU totals.
 */
export const isSocketSensor = (g: GPU) => g.integrated && g.power_label === 'PPT'

class StatusPoller {
  current = $state<Status | null>(null)
  /** False when notus-swap itself did not answer the last poll. */
  reachable = $state(true)
  private started = false

  start() {
    if (this.started) return
    this.started = true
    // A server that has gone quiet doesn't refuse the call, so without this
    // a new poll would start every 2 s while the others still wait.
    let waiting = false
    const poll = async () => {
      if (waiting) return
      waiting = true
      try {
        const res = await fetch(statusPath())
        if (!res.ok) throw new Error(String(res.status))
        const next: Status = await res.json()
        privacy.apply(next.privacy)
        appTitle.apply(next.app_title)
        setModelColors(next.model_colors ?? {})
        setModelMarks(next.model_marks ?? {})
        setModelAliases(next.llama_swap.known ?? [])
        servers.apply(next.servers)
        this.current = next
        this.reachable = true
      } catch {
        this.reachable = false
      } finally {
        waiting = false
      }
    }
    pollVisible(poll, 2000)
  }
}

export const status = new StatusPoller()
