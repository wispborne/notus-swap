// Hidden models: models the UI keeps off screen unless "show hidden models"
// is on. Everything is still captured and measured; only the UI filters.
//
// Filter through `visible()` (or the helpers below) wherever a model name
// could appear. They take a model ID or an alias: hiding a model hides its
// aliases too. The settings arrive with every status poll, so a change made
// on one device reaches every open page within 2 seconds.
//
// Which models are hidden is kept on the server. Whether they show is too, for
// every browser, unless this browser is set to keep its own choice.
import type { DashboardData } from './dashboard/data'
import { modelAliases, modelId } from './modelIds.svelte'
import { peerModel } from './peerModels'

const ownKey = 'show_hidden'

function savedOwn(): boolean | null {
  try {
    const v = localStorage.getItem(ownKey)
    return v == null ? null : v === 'true'
  } catch {
    return null
  }
}

class Privacy {
  hidden = $state<string[]>([])
  /** This browser's own choice, or null when it follows the server's. */
  own = $state(savedOwn())
  private saved = $state(false)
  /** Whether hidden models show in this browser. */
  showHidden = $derived(this.own ?? this.saved)
  /** False until the settings have been read once; pages wait for it. */
  ready = $state(false)
  private hiddenSet = $derived(new Set(this.hidden))
  /** Every name of the hidden models: their IDs and aliases. */
  private hiddenNames = $derived(this.hidden.flatMap((m) => [m, ...modelAliases(m)]))

  /** Whether a model may appear on screen right now. */
  visible = (model: string) => {
    if (this.showHidden) return true
    // Another server's model (peerModels.ts) is hidden there or not.
    const p = peerModel(model)
    return p ? p.view.visible(p.model) : !this.hiddenSet.has(modelId(model))
  }

  isHidden = (model: string) => this.hiddenSet.has(modelId(model))

  /** Whether a log line may appear: it names no hidden model. */
  logLine = (line: string) => this.showHidden || !this.hiddenNames.some((m) => line.includes(m))

  /**
   * Whether a log source may appear. The combined output of all models can't
   * be split by model, and a hidden model's output rarely names the model, so
   * that log is off while any model is hidden.
   */
  logSource = (source: string) => {
    if (this.showHidden) return true
    if (source === 'upstream') return !this.hidden.length
    return !source.startsWith('model:') || this.visible(source.slice(6))
  }

  async load() {
    try {
      const [h, s] = await Promise.all(
        ['hidden_models', 'show_hidden'].map((k) => fetch(`/notus/api/settings/${k}`).then((r) => r.json())),
      )
      this.apply({ hidden_models: h ?? [], show_hidden: !!s })
    } catch {
      // Stay not-ready, so pages keep waiting; the next status poll
      // carries the settings too.
    }
  }

  apply(p: { hidden_models: string[]; show_hidden: boolean }) {
    if (JSON.stringify(p.hidden_models) !== JSON.stringify(this.hidden)) this.hidden = p.hidden_models
    this.saved = p.show_hidden
    this.ready = true
  }

  async setHidden(model: string, hide: boolean) {
    const next = hide ? [...new Set([...this.hidden, model])].sort() : this.hidden.filter((m) => m !== model)
    this.hidden = next
    await put('hidden_models', next)
  }

  async setShowHidden(show: boolean) {
    if (this.own !== null) return this.setOwn(show)
    this.saved = show
    await put('show_hidden', show)
  }

  /** Keeps this browser's own choice, or follows the server's again with null. */
  setOwn(show: boolean | null) {
    this.own = show
    try {
      if (show === null) localStorage.removeItem(ownKey)
      else localStorage.setItem(ownKey, String(show))
    } catch {
      // Not saved; it still applies until the page reloads.
    }
  }

  /** Follows a change made in another tab of this browser. */
  watchTabs() {
    const changed = (e: StorageEvent) => {
      if (e.key === ownKey || e.key === null) this.own = savedOwn()
    }
    addEventListener('storage', changed)
    return () => removeEventListener('storage', changed)
  }

  /** The Dashboard's data without hidden models' requests and events. */
  dashboard(d: DashboardData): DashboardData {
    if (this.showHidden || (!this.hidden.length && !d.requests.some((r) => peerModel(r.model)) && !d.model_events.some((e) => peerModel(e.model)))) return d
    return {
      ...d,
      requests: d.requests.filter((r) => this.visible(r.model)),
      model_events: d.model_events.filter((e) => this.visible(e.model)),
    }
  }
}

function put(key: string, value: unknown) {
  return fetch(`/notus/api/settings/${key}`, { method: 'PUT', body: JSON.stringify(value) })
}

export const privacy = new Privacy()

/**
 * The status poll's path. It says whether this browser shows hidden models,
 * once known, because the server leaves out their colours and shapes otherwise.
 */
export const statusPath = () =>
  privacy.ready || privacy.own !== null ? `/notus/api/status?show_hidden=${privacy.showHidden ? 1 : 0}` : '/notus/api/status'
