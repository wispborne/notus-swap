<script lang="ts">
  import { GridStack, type GridStackNode } from 'gridstack'
  import 'gridstack/dist/gridstack.min.css'
  import { onMount, tick, untrack } from 'svelte'
  import { duration, num, pct, when } from '../lib/format'
  import { C } from '../lib/dashboard/charts'
  import {
    byModelId,
    cacheRate,
    fetchDashboard,
    fetchLayout,
    fetchPeerDashboard,
    hostsOf,
    median,
    mergeDashboards,
    modelStats,
    RANGES,
    savedRange,
    ttftOf,
    type DashboardData,
    type PeerData,
    type Range,
  } from '../lib/dashboard/data'
  import { appTitle } from '../lib/appTitle.svelte'
  import { qualify } from '../lib/peerModels'
  import { pollVisible } from '../lib/poll'
  import { peerStatus, reachable, serverName, servers } from '../lib/servers.svelte'
  import Gauge from '../lib/dashboard/Gauge.svelte'
  import Lists from '../lib/dashboard/Lists.svelte'
  import { splitShared } from '../lib/dashboard/shortNames'
  import ModelMark from '../lib/ModelMark.svelte'
  import { modelLabel, modelTitle } from '../lib/modelNames.svelte'
  import ModelScatter from '../lib/dashboard/ModelScatter.svelte'
  import ModelsTable from '../lib/dashboard/ModelsTable.svelte'
  import PowerChart from '../lib/dashboard/PowerChart.svelte'
  import RequestsPerBucket from '../lib/dashboard/RequestsPerBucket.svelte'
  import Timeline from '../lib/dashboard/Timeline.svelte'
  import WidgetSettings, { type SettingGroup } from '../lib/dashboard/WidgetSettings.svelte'
  import CpuChart from '../lib/dashboard/CpuChart.svelte'
  import GpuTable from '../lib/dashboard/GpuTable.svelte'
  import MemoryChart from '../lib/dashboard/MemoryChart.svelte'
  import { zoom } from '../lib/dashboard/zoom.svelte'
  import { privacy } from '../lib/privacy.svelte'
  import { isSocketSensor, status, type Status } from '../lib/status.svelte'

  // ---- Widgets and the default layout (12 columns) ----
  type Item = { id: string; x: number; y: number; w: number; h: number }
  // How a gauge shows more than one GPU or server: only the highest, the arc split into one piece
  // each, all on the one arc, or one arc for the total.
  type GpuMode = 'highest' | 'split' | 'stacked' | 'combined'
  const GPU_MODES: Record<GpuMode, string> = { highest: 'Show highest only', split: 'Split', stacked: 'Stacked', combined: 'Combined' }
  // How a per-model chart shows its legend: each model's shortened name, only its coloured dot (the name
  // is the dot's tooltip), or nothing.
  type LegendMode = 'names' | 'dots' | 'hidden'
  const LEGEND_MODES: Record<LegendMode, string> = { names: 'Names', dots: 'Dots only', hidden: 'Hidden' }
  // A setting with one answer, such as what a chart shows, and a list of things that can each be
  // turned off, such as a table's columns. `none` lets the last one be turned off too. The keys of
  // a widget's lists are saved in one place, so no two may be the same.
  type Choice = { key: string; title: string; options: Record<string, string>; def: string }
  type Toggles = { key: string; title: string; options: Record<string, string>; none?: boolean }
  type Widget = {
    title: string
    minW: number
    minH: number
    /** Several readings on one gauge: one per GPU, or one per server. */
    gpu?: { modes: GpuMode[]; def: GpuMode; of?: 'server' }
    legend?: boolean
    choices?: Choice[]
    toggles?: Toggles[]
    /** Each server can be turned off, when there is more than one. */
    servers?: boolean
  }
  // The values are the amber limits. Red is 10 above for a temperature, and 10 above, up to 98, for a percentage.
  const warnAt = (unit: string, def: string, ...values: number[]): Choice => ({
    key: 'warn',
    title: 'Warning at',
    options: { ...Object.fromEntries(values.map((v) => [String(v), `${v}${unit}`])), off: 'Off' },
    def,
  })
  const LAYER_COLORS = ['#ff7a9a', '#18ffff', '#7aa7ff']
  const WIDGETS: Record<string, Widget> = {
    g_power: { title: 'GPU power', minW: 2, minH: 3, gpu: { modes: ['highest', 'split', 'stacked', 'combined'], def: 'combined' } },
    g_vram: { title: 'VRAM', minW: 2, minH: 3, gpu: { modes: ['highest', 'split', 'stacked', 'combined'], def: 'split' } },
    g_ram: {
      title: 'RAM',
      minW: 2,
      minH: 3,
      gpu: { modes: ['highest', 'split', 'stacked', 'combined'], def: 'combined', of: 'server' },
      choices: [warnAt('%', '85', 75, 85, 95)],
      servers: true,
    },
    // Adding temperatures together means nothing, so there is no Combined.
    g_temp: { title: 'GPU temperature', minW: 2, minH: 3, gpu: { modes: ['highest', 'split', 'stacked'], def: 'stacked' }, choices: [warnAt(' °C', '90', 70, 80, 90)] },
    g_cpu: {
      title: 'CPU utilisation',
      minW: 2,
      minH: 3,
      gpu: { modes: ['highest', 'split', 'stacked'], def: 'stacked', of: 'server' },
      choices: [{ key: 'show', title: 'Show', options: { avg: 'Average', peak: 'Busiest logical processor' }, def: 'avg' }, warnAt('%', 'off', 80, 90, 95)],
      servers: true,
    },
    g_cputemp: {
      title: 'CPU temperature',
      minW: 2,
      minH: 3,
      gpu: { modes: ['highest', 'split', 'stacked'], def: 'stacked', of: 'server' },
      choices: [warnAt(' °C', '90', 70, 80, 90)],
      servers: true,
    },
    t_energy: {
      title: 'Energy today',
      minW: 2,
      minH: 2,
      choices: [
        { key: 'show', title: 'Show', options: { system: 'Whole system (estimate)', gpus: 'GPUs' }, def: 'system' },
        { key: 'total', title: 'Range total', options: { show: 'Show', hide: 'Hide' }, def: 'show' },
      ],
    },
    t_speed: {
      title: 'Output speed',
      minW: 2,
      minH: 2,
      choices: [{ key: 'sort', title: 'Sort by', options: { used: 'Most used', speed: 'Fastest', name: 'Name' }, def: 'used' }],
    },
    t_ttft: { title: 'Time to first token', minW: 2, minH: 2, choices: [{ key: 'show', title: 'Show', options: { median: 'Median', avg: 'Average', max: 'Maximum' }, def: 'median' }] },
    t_cache: { title: 'Cache hits', minW: 2, minH: 2, choices: [{ key: 'show', title: 'Show', options: { pct: 'Percent', tokens: 'Tokens' }, def: 'pct' }] },
    timeline: {
      title: 'Timeline',
      minW: 6,
      minH: 7,
      toggles: [
        {
          key: 'strips',
          title: 'Show',
          options: { lanes: 'Models', power: 'Power', util: 'GPU utilisation', vram: 'VRAM', temp: 'Temperature', fan: 'Fan', speed: 'Output speed' },
        },
      ],
    },
    inflight: { title: 'Active requests', minW: 3, minH: 2, choices: [{ key: 'text', title: 'Text', options: { show: 'Show', hide: 'Hide' }, def: 'show' }] },
    swaps: {
      title: 'Model loads',
      minW: 3,
      minH: 2,
      choices: [
        { key: 'auto', title: 'Automatic loads', options: { show: 'Show', hide: 'Hide' }, def: 'show' },
        { key: 'max', title: 'Show at most', options: { '10': '10', '30': '30', '100': '100' }, def: '30' },
      ],
    },
    energy: {
      title: 'Energy per token by model',
      minW: 3,
      minH: 2,
      choices: [{ key: 'sort', title: 'Sort by', options: { low: 'Lowest first', high: 'Highest first', name: 'Name' }, def: 'low' }],
    },
    models: {
      title: 'Models',
      minW: 6,
      minH: 3,
      choices: [{ key: 'idle', title: 'Idle models with no requests', options: { fold: 'Hide', show: 'Show' }, def: 'fold' }],
      toggles: [
        {
          key: 'columns',
          title: 'Columns',
          options: {
            state: 'State',
            requests: 'Requests',
            trend: 'Output speed trend',
            cache: 'Cache %',
            out: 'Out t/s',
            in: 'In t/s',
            ttft: 'TTFT',
            jpt: 'J/tok',
            used: 'Last used',
            load: 'Load and Unload',
          },
        },
      ],
    },
    gen: { title: 'Output speed (t/s)', minW: 3, minH: 3, legend: true },
    pp: { title: 'Input speed (t/s)', minW: 3, minH: 3, legend: true },
    ttft: { title: 'Time to first token (s)', minW: 3, minH: 3, legend: true },
    cache: { title: 'Cache hits (%)', minW: 3, minH: 3, legend: true },
    jpt: { title: 'Energy per token (J/tok)', minW: 3, minH: 3, legend: true },
    rpm: {
      title: 'Requests',
      minW: 4,
      minH: 3,
      choices: [
        {
          key: 'per',
          title: 'Interval',
          options: { auto: 'Automatic', '60': '1 minute', '300': '5 minutes', '900': '15 minutes', '3600': '1 hour', '86400': '1 day' },
          def: 'auto',
        },
      ],
    },
    power: { title: 'Power', minW: 4, minH: 3, toggles: [{ key: 'lines', title: 'Show', options: { gpus: 'GPUs', cpu: 'CPU', system: 'Whole system (estimate)' } }] },
    gpus: {
      title: 'GPUs',
      minW: 6,
      minH: 3,
      choices: [
        { key: 'label', title: 'Main text', options: { name: 'Name', card: 'Card' }, def: 'name' },
        { key: 'igpu', title: 'Built-in graphics', options: { show: 'Show', hide: 'Hide' }, def: 'show' },
      ],
      toggles: [{ key: 'columns', title: 'Columns', options: { busy: 'Utilisation', vram: 'VRAM', watts: 'Power', temp: 'Temperature', fan: 'Fan' } }],
    },
    cpu: {
      title: 'CPU',
      minW: 4,
      minH: 4,
      choices: [
        { key: 'show', title: 'Show', options: { both: 'Lines and heatmap', heat: 'Heatmap only', lines: 'Lines only', none: 'Readings only' }, def: 'both' },
        // A core's row is the busiest of its logical processors.
        { key: 'rows', title: 'Heatmap rows', options: { cpu: 'Logical processors', core: 'Cores' }, def: 'cpu' },
        { key: 'place', title: 'Position of readings', options: { auto: 'Automatic', beside: 'Right', below: 'Bottom' }, def: 'auto' },
        { key: 'zero', title: 'Scale of readings', options: { fit: 'Automatic', zero: 'Start at 0' }, def: 'fit' },
        { ...warnAt(' °C', '90', 70, 80, 90), title: 'Temperature warning at' },
      ],
      toggles: [
        { key: 'lines', title: 'Lines', options: { avg: 'Average', busiest: 'Busiest logical processor' } },
        { key: 'readings', title: 'Readings', options: { temp: 'Temperature', clock: 'Clock', power: 'Power', load: 'Load average' }, none: true },
      ],
      servers: true,
    },
    mem: {
      title: 'Memory',
      minW: 4,
      minH: 3,
      choices: [
        { key: 'swap', title: 'Swap', options: { used: 'When used', always: 'Always', never: 'Never' }, def: 'used' },
        { key: 'cache', title: 'Cache', options: { show: 'Show', hide: 'Hide' }, def: 'show' },
      ],
      servers: true,
    },
  }
  const DEFAULT: Item[] = [
    { id: 'g_power', x: 0, y: 0, w: 2, h: 3 },
    { id: 'g_vram', x: 2, y: 0, w: 2, h: 3 },
    { id: 'g_ram', x: 4, y: 0, w: 2, h: 3 },
    { id: 'g_temp', x: 6, y: 0, w: 2, h: 3 },
    { id: 't_energy', x: 8, y: 0, w: 2, h: 3 },
    { id: 't_speed', x: 10, y: 0, w: 2, h: 3 },
    { id: 'timeline', x: 0, y: 3, w: 8, h: 10 },
    { id: 't_ttft', x: 8, y: 3, w: 2, h: 2 },
    { id: 't_cache', x: 10, y: 3, w: 2, h: 2 },
    { id: 'inflight', x: 8, y: 5, w: 4, h: 3 },
    { id: 'swaps', x: 8, y: 8, w: 4, h: 3 },
    { id: 'energy', x: 8, y: 11, w: 4, h: 2 },
    { id: 'models', x: 0, y: 13, w: 12, h: 5 },
    { id: 'gen', x: 0, y: 18, w: 4, h: 5 },
    { id: 'pp', x: 4, y: 18, w: 4, h: 5 },
    { id: 'ttft', x: 8, y: 18, w: 4, h: 5 },
    { id: 'jpt', x: 0, y: 23, w: 4, h: 5 },
    { id: 'rpm', x: 4, y: 23, w: 8, h: 5 },
    { id: 'gpus', x: 0, y: 28, w: 12, h: 4 },
    { id: 'g_cpu', x: 0, y: 32, w: 2, h: 3 },
    { id: 'g_cputemp', x: 0, y: 35, w: 2, h: 3 },
    { id: 'cpu', x: 2, y: 32, w: 10, h: 6 },
    { id: 'mem', x: 0, y: 38, w: 12, h: 4 },
  ]
  // Widgets each layout version added. A saved layout from before gets them at the bottom, once.
  const ADDED: [number, string[]][] = [
    [6, ['gpus', 'cpu', 'mem']],
    [7, ['g_cpu', 'g_cputemp']],
  ]

  let items = $state<Item[]>([])
  // Positions as gridstack reports them. Kept outside Svelte's state so that
  // dragging does not re-render the widgets.
  const pos = new Map<string, Item>()
  let gridEl: HTMLDivElement
  let grid: GridStack | undefined
  let editing = $state(false)
  let adding = $state(false)
  // Each widget's own settings, keyed by widget ID and saved with the layout.
  type WidgetOpts = { gpu?: GpuMode; legend?: LegendMode; pick?: Record<string, string>; hide?: string[] }
  let opts = $state<Record<string, WidgetOpts>>({})
  let settingsFor = $state<string | null>(null)
  const gpuMode = (id: string): GpuMode => {
    const g = WIDGETS[id].gpu!
    const m = opts[id]?.gpu
    return m && g.modes.includes(m) ? m : g.def
  }
  const legendMode = (id: string): LegendMode => opts[id]?.legend ?? 'dots'
  // A widget's answer to one of its choices, or the default.
  const pick = (id: string, key: string): string => {
    const c = WIDGETS[id].choices?.find((c) => c.key === key)
    const v = opts[id]?.pick?.[key]
    return c && v && v in c.options ? v : (c?.def ?? '')
  }
  // What a widget shows of one of its lists, in the list's order.
  const shown = (id: string, key: string): string[] => {
    const hide = opts[id]?.hide ?? []
    return Object.keys(WIDGETS[id].toggles?.find((t) => t.key === key)?.options ?? {}).filter((k) => !hide.includes(k))
  }
  // The servers a widget shows. A server is saved as "server:<id>", with no ID for this one.
  // When every one left in the list is hidden (such as after one was removed), all are shown.
  const serverKey = (id: string) => `server:${id}`
  function onServers<T>(id: string, list: T[], server: (x: T) => string): T[] {
    const hide = opts[id]?.hide ?? []
    const left = list.filter((x) => !hide.includes(serverKey(server(x))))
    return left.length ? left : list
  }
  function change(id: string, o: WidgetOpts) {
    opts = { ...opts, [id]: { ...opts[id], ...o } }
    save()
  }
  function toggle(id: string, k: string) {
    const hide = opts[id]?.hide ?? []
    change(id, { hide: hide.includes(k) ? hide.filter((h) => h !== k) : [...hide, k] })
  }
  function resetWidget(id: string) {
    const { [id]: _, ...rest } = opts
    opts = rest
    save()
  }
  const isChanged = (id: string) => {
    const o = opts[id]
    return !!o && !!(o.gpu || o.legend || o.hide?.length || Object.keys(o.pick ?? {}).length)
  }

  // A widget's settings, for its menu.
  function settingsOf(id: string): SettingGroup[] {
    const w = WIDGETS[id]
    const groups: SettingGroup[] = []
    const one = (title: string, options: Record<string, string>, now: string, def: string, pick: (v: string) => void) =>
      groups.push({ title, options: Object.entries(options).map(([value, label]) => ({ value, label, on: value === now })), def, pick })
    const list = (title: string, options: [string, string][], none = false) => {
      const hide = opts[id]?.hide ?? []
      groups.push({ title, many: true, none, options: options.map(([value, label]) => ({ value, label, on: !hide.includes(value) })), pick: (k) => toggle(id, k) })
    }
    const setPick = (key: string) => (v: string) => change(id, { pick: { ...opts[id]?.pick, [key]: v } })
    for (const c of w.choices ?? []) one(c.title, c.options, pick(id, c.key), c.def, setPick(c.key))
    for (const t of w.toggles ?? []) list(t.title, Object.entries(t.options), t.none)
    if (w.gpu && (w.gpu.of !== 'server' || servers.many)) {
      const modes = Object.fromEntries(w.gpu.modes.map((m) => [m, GPU_MODES[m]]))
      one(w.gpu.of === 'server' ? 'With more than one server' : 'With more than one GPU', modes, gpuMode(id), w.gpu.def, (m) => change(id, { gpu: m as GpuMode }))
    }
    if (w.legend) one('Legend', LEGEND_MODES, legendMode(id), 'dots', (m) => change(id, { legend: m as LegendMode }))
    if (w.servers && servers.many) list('Servers', servers.list.map((s) => [serverKey(s.self ? '' : s.id), serverName(s)]))
    return groups
  }

  // ---- Time range and data ----
  let range = $state<Range>(savedRange())
  // Up to 20,000 requests per server, replaced whole on each refresh, so it
  // needs no deep reactivity.
  let raw = $state.raw<DashboardData | null>(null)
  // Aliases become their model's ID, and hidden models are removed, here,
  // once, before any widget sees the data.
  const data = $derived(raw && privacy.dashboard(byModelId(raw)))
  let error = $state('')
  // The charts zoom inside the loaded range. Choosing another range ends the zoom.
  $effect.pre(() => {
    if (raw) zoom.full = [raw.from, raw.to]
  })
  $effect.pre(() => {
    void range
    untrack(() => zoom.reset())
  })
  // This server's data, then every other server that answers over the same
  // span, merged into one (mergeDashboards). A server that fails is left out.
  // Only the newest refresh's answer is used, so a slower, older one can't
  // replace it.
  let refreshSeq = 0
  async function refresh() {
    const seq = ++refreshSeq
    try {
      const home = await fetchDashboard(range)
      const peers = servers.many ? servers.list.filter((s) => !s.self && reachable(s)) : []
      const others = await Promise.all(
        peers.map((s) =>
          fetchPeerDashboard(s.id, home.from, home.to).then(
            (data): PeerData => ({ server: s.id, name: serverName(s), data }),
            () => null,
          ),
        ),
      )
      if (seq !== refreshSeq) return
      raw = mergeDashboards(home, appTitle.text, others.filter((o) => o !== null))
      error = ''
    } catch (e) {
      if (seq === refreshSeq) error = String(e)
    }
  }
  $effect(() => {
    const r = range
    try {
      localStorage.setItem('dashboard_range', r)
    } catch {}
    const every = r === '15m' || r === '1h' ? 5_000 : r === '6h' || r === 'all' ? 15_000 : 60_000
    return pollVisible(refresh, every)
  })

  // ---- Layout: load, grid, save ----
  function initGrid() {
    const g = GridStack.init(
      {
        column: 12,
        cellHeight: 42,
        margin: 5,
        mode: 'top',
        staticGrid: !editing,
        handle: '.drag-handle',
        columnOpts: { breakpoints: [{ w: 768, c: 1 }], layout: 'list' },
      },
      gridEl,
    )
    if (!g) return
    grid = g
    for (const it of items) pos.set(it.id, { ...it })
    g.on('change', (_e: Event, nodes: GridStackNode[]) => {
      if (g.getColumn() !== 12) return // the phone's one-column view is not saved
      for (const n of nodes) if (n.id) pos.set(String(n.id), { id: String(n.id), x: n.x ?? 0, y: n.y ?? 0, w: n.w ?? 1, h: n.h ?? 1 })
      save()
    })
  }

  let saveTimer: ReturnType<typeof setTimeout>
  function save() {
    clearTimeout(saveTimer)
    saveTimer = setTimeout(() => {
      const layout = { v: 7, items: items.map((it) => pos.get(it.id) ?? it), opts }
      fetch('/notus/api/settings/dashboard_layout', { method: 'PUT', body: JSON.stringify(layout) })
    }, 600)
  }

  onMount(() => {
    status.start()
    let cancelled = false
    ;(async () => {
      const saved = await fetchLayout<Item, Record<string, WidgetOpts>>()
      if (cancelled) return
      items = (saved?.items ?? DEFAULT).filter((it) => WIDGETS[it.id])
      opts = saved?.opts ?? {}
      if (saved?.items && (saved.v ?? 1) < 2 && !items.some((it) => it.id === 'g_ram')) {
        const bottom = Math.max(0, ...items.map((it) => it.y + it.h))
        items = [...items, { id: 'g_ram', x: 0, y: bottom, w: 2, h: 3 }]
        save()
      }
      // Layouts saved before the prompt cache tile existed get it at the bottom.
      if (saved?.items && (saved.v ?? 1) < 3 && !items.some((it) => it.id === 't_cache')) {
        const bottom = Math.max(0, ...items.map((it) => it.y + it.h))
        items = [...items, { id: 't_cache', x: 0, y: bottom, w: 2, h: 2 }]
        save()
      }
      // Layouts saved before the energy per token chart existed get it at the bottom.
      if (saved?.items && (saved.v ?? 1) < 4 && !items.some((it) => it.id === 'jpt')) {
        const bottom = Math.max(0, ...items.map((it) => it.y + it.h))
        items = [...items, { id: 'jpt', x: 0, y: bottom, w: 4, h: 5 }]
        save()
      }
      // Layouts from before v5 got the energy per token chart added alone on
      // the bottom row, at a third of the width. Widen it to fill that row.
      if (saved?.items && (saved.v ?? 1) < 5) {
        const jpt = items.find((it) => it.id === 'jpt')
        const alone = jpt && !items.some((it) => it !== jpt && it.y < jpt.y + jpt.h && jpt.y < it.y + it.h)
        if (jpt && alone && jpt.w < 12) {
          items = items.map((it) => (it === jpt ? { ...it, x: 0, w: 12 } : it))
          save()
        }
      }
      for (const [v, ids] of ADDED) {
        if (!saved?.items || (saved.v ?? 1) >= v) continue
        // Each goes to the right of the one before it while the row has room.
        let last: Item | undefined
        for (const id of ids) {
          if (items.some((it) => it.id === id)) continue
          const d = DEFAULT.find((it) => it.id === id)!
          const bottom = Math.max(0, ...items.map((it) => it.y + it.h))
          const next: Item = last && last.x + last.w + d.w <= 12 ? { ...d, x: last.x + last.w, y: last.y } : { ...d, x: 0, y: bottom }
          items = [...items, next]
          last = next
        }
        save()
      }
      await tick()
      initGrid()
    })()
    return () => {
      cancelled = true
      grid?.destroy(false)
    }
  })

  function toggleEdit() {
    editing = !editing
    adding = false
    settingsFor = null
    grid?.setStatic(!editing)
  }

  function remove(id: string) {
    const el = gridEl.querySelector(`[gs-id="${id}"]`) as HTMLElement | null
    if (el) grid?.removeWidget(el, false)
    items = items.filter((it) => it.id !== id)
    pos.delete(id)
    const { [id]: _, ...rest } = opts
    opts = rest
    save()
  }

  async function add(id: string) {
    const d = DEFAULT.find((it) => it.id === id) ?? { id, x: 0, y: 0, w: 6, h: 5 }
    items = [...items, { ...d, y: 1000 }]
    await tick()
    const el = gridEl.querySelector(`[gs-id="${id}"]`) as HTMLElement
    grid?.makeWidget(el)
    adding = false
    save()
  }

  async function reset() {
    grid?.destroy(false)
    pos.clear()
    items = []
    opts = {}
    settingsFor = null
    await tick()
    items = DEFAULT.map((it) => ({ ...it }))
    await tick()
    initGrid()
    save()
  }

  const missing = $derived(Object.keys(WIDGETS).filter((id) => !items.some((it) => it.id === id)))

  // ---- Numbers for the gauges and tiles ----
  const st = $derived(status.current)
  // Every server that answers, with its latest status. With other servers,
  // each card is named by its server, and the numbers cover them all.
  const machines = $derived(
    servers.many
      ? servers.list.filter((s) => s.self || reachable(s)).map((s) => ({ id: s.self ? '' : s.id, name: serverName(s), st: s.self ? status.current : (peerStatus.get(s.id)?.current ?? null) }))
      : [{ id: '', name: '', st: status.current }],
  )
  const gpus = $derived(machines.flatMap((m) => (m.st?.gpus ?? []).map((g) => (m.name ? { ...g, card: `${m.name} ${g.card}` } : g))))
  const cards = $derived(gpus.filter((g) => !g.integrated))
  // The power gauge counts every card, built-in graphics included, like the status bar.
  const allCards = $derived(gpus.filter((g) => !isSocketSensor(g)))
  const powerMax = $derived(allCards.reduce((s, g) => s + (g.power_cap_watts ?? (g.integrated ? 0 : 300)), 0) || 300)
  const powerDetail = $derived(allCards.length > 1 ? allCards.map((g) => `${g.card}${g.integrated ? ' (built-in)' : ''}: ${Math.round(g.watts ?? 0)} W`).join('\n') : '')
  const vramUsed = $derived(cards.reduce((s, g) => s + (g.vram_used ?? 0), 0) / 1024 ** 3)
  const vramTotal = $derived(cards.reduce((s, g) => s + (g.vram_total ?? 0), 0) / 1024 ** 3)
  const withRam = $derived(onServers('g_ram', machines, (m) => m.id).filter((m) => m.st?.ram_used != null && m.st.ram_total))
  const ramUsed = $derived(withRam.length ? withRam.reduce((s, m) => s + m.st!.ram_used!, 0) / 1024 ** 3 : null)
  const ramTotal = $derived(withRam.reduce((s, m) => s + m.st!.ram_total!, 0) / 1024 ** 3)
  const ramDetail = $derived(
    withRam.length > 1
      ? withRam.map((m) => `${m.name}: ${(m.st!.ram_used! / 1024 ** 3).toFixed(1)} of ${(m.st!.ram_total! / 1024 ** 3).toFixed(1)} GB`).join('\n')
      : 'Available RAM includes reclaimable cache',
  )
  // The CPU gauges' readings, one per server. Adding up percentages or temperatures means nothing,
  // so the number in the middle is the highest.
  const cpuParts = (id: string, read: (s: Status) => number | null | undefined): Part[] =>
    onServers(id, machines, (m) => m.id).flatMap((m) => {
      const v = m.st && read(m.st)
      return v == null ? [] : [{ card: m.name, value: v, max: 100 }]
    })
  const highest = (parts: Part[]) => (parts.length ? Math.max(...parts.map((p) => p.value)) : null)
  const busyParts = $derived(cpuParts('g_cpu', (s) => (pick('g_cpu', 'show') === 'peak' ? s.cpu_peak : s.cpu_busy)))
  const cpuBusy = $derived(byMode('g_cpu', C.cpu, busyParts, { value: highest(busyParts), max: 100 }, (p) => p.value))
  const tempParts = $derived(cpuParts('g_cputemp', (s) => s.cpu_temp_c))
  const cpuTemp = $derived(byMode('g_cputemp', C.primary, tempParts, { value: highest(tempParts), max: 100 }, (p) => p.value))
  const perServer = (parts: Part[], unit: string) => (parts.length > 1 ? parts.map((p) => `${p.card}: ${Math.round(p.value)}${unit}`).join('\n') : '')
  const ram = $derived(
    byMode(
      'g_ram',
      C.ram,
      withRam.map((m) => ({ card: m.name, value: m.st!.ram_used! / 1024 ** 3, max: m.st!.ram_total! / 1024 ** 3 })),
      { value: ramUsed, max: ramTotal },
      (p) => p.value / p.max,
    ),
  )
  // A gauge's amber and red limits, from its Warning at setting.
  function limits(id: string, percent = false) {
    const v = pick(id, 'warn')
    if (v === 'off') return {}
    return { warnAt: +v, dangerAt: percent ? Math.min(98, +v + 10) : +v + 10 }
  }
  const totalWatts = $derived.by(() => {
    const w = machines.map((m) => m.st?.total_watts).filter((v): v is number => v != null)
    return w.length ? w.reduce((a, b) => a + b, 0) : null
  })
  // Every server's models for the models table. Another server's are named
  // "@<id>:<model>" (peerModels.ts), as in the merged data.
  const knownModels = $derived(
    servers.many
      ? servers.list
          .filter((s) => s.self || reachable(s))
          .flatMap((s) => (s.self ? (status.current?.llama_swap.known ?? []) : (peerStatus.get(s.id)?.current?.llama_swap.known ?? []).map((m) => ({ ...m, model: qualify(s.id, m.model) }))))
      : (st?.llama_swap.known ?? []),
  )
  const temp = $derived(cards.length ? Math.max(...cards.map((g) => g.temp_c ?? 0)) : null)
  const perCard = (f: (g: (typeof cards)[number]) => string) => (cards.length > 1 ? cards.map((g) => `${g.card}: ${f(g)}`).join('\n') : '')


  // Gauge settings for a widget that can show several GPUs or servers, following its setting. `whole` is
  // the combined reading, also the number in the middle for Split and Stacked. `rank` picks the
  // card for "Show highest only". The per-card modes show dedicated cards only. In Stacked, the
  // first card takes the widget's colour and the others take `LAYER_COLORS`. These are far from
  // every widget's colour, because layers of close colours could not be told apart.
  type Part = { card: string; value: number; max: number }
  function byMode(id: string, color: string, parts: Part[], whole: { value: number | null; max: number }, rank: (p: Part) => number) {
    const mode = gpuMode(id)
    const none = { card: '', segments: [] as Part[], layers: [] as (Part & { label: string; color: string })[] }
    if (parts.length < 2) return { ...whole, ...none }
    if (mode === 'highest') {
      const p = parts.reduce((a, b) => (rank(b) > rank(a) ? b : a))
      return { ...none, value: p.value, max: p.max, card: p.card }
    }
    if (mode === 'split') return { ...whole, ...none, segments: parts }
    if (mode === 'stacked') return { ...whole, ...none, layers: parts.map((p, i) => ({ ...p, label: p.card, color: i === 0 ? color : LAYER_COLORS[(i - 1) % LAYER_COLORS.length] })) }
    return { ...whole, ...none }
  }
  const GB = 1024 ** 3
  const powerParts = $derived(cards.map((g) => ({ card: g.card, value: g.watts ?? 0, max: g.power_cap_watts ?? 300 })))
  const power = $derived(
    byMode(
      'g_power',
      C.power,
      powerParts,
      gpuMode('g_power') === 'combined' || powerParts.length < 2
        ? { value: totalWatts, max: powerMax }
        : { value: powerParts.reduce((s, p) => s + p.value, 0), max: powerParts.reduce((s, p) => s + p.max, 0) },
      (p) => p.value,
    ),
  )
  const vram = $derived(
    byMode(
      'g_vram',
      C.vram,
      cards.map((g) => ({ card: g.card, value: (g.vram_used ?? 0) / GB, max: (g.vram_total ?? 0) / GB })),
      { value: cards.length ? vramUsed : null, max: vramTotal || 32 },
      (p) => (p.max > 0 ? p.value / p.max : 0),
    ),
  )
  const gpuTemp = $derived(
    byMode(
      'g_temp',
      C.primary,
      cards.map((g) => ({ card: g.card, value: g.temp_c ?? 0, max: 110 })),
      { value: temp, max: 110 },
      (p) => p.value,
    ),
  )
  const withCard = (label: string, card: string) => (card ? `${label} · ${card}` : label)

  const done = $derived((data?.requests ?? []).filter((r) => r.state === 'done'))
  // Models run at very different speeds, so the tile shows each model's own
  // speed, most used first by default, rather than one average over all of them.
  const genSpeeds = $derived(
    [...modelStats(data?.requests ?? []).values()]
      .filter((s) => s.genSpeed != null)
      .sort((a, b) => {
        const by = pick('t_speed', 'sort')
        if (by === 'name') return modelLabel(a.model).localeCompare(modelLabel(b.model))
        return by === 'speed' ? b.genSpeed! - a.genSpeed! : b.requests - a.requests
      }),
  )
  const genNames = $derived(splitShared(genSpeeds.map((s) => modelLabel(s.model))))
  const ttfts = $derived(done.map(ttftOf).filter((v): v is number => v != null))
  const ttftShown = $derived.by(() => {
    const by = pick('t_ttft', 'show')
    if (!ttfts.length || by === 'median') return median(ttfts)
    return by === 'max' ? ttfts.reduce((a, b) => Math.max(a, b)) : ttfts.reduce((a, b) => a + b, 0) / ttfts.length
  })
  const cacheHit = $derived(cacheRate(done))
  const cacheTokens = $derived(done.reduce((s, r) => s + (r.cached_tokens ?? 0), 0))
  const kwh = (wh: number | null | undefined) => (wh == null ? '–' : wh >= 1000 ? `${(wh / 1000).toFixed(2)} kWh` : `${Math.round(wh)} Wh`)
</script>

<div class="mb-3 flex flex-wrap items-center gap-3">
  <h1 class="text-[17px] font-semibold">Dashboard</h1>
  <span class="flex-1"></span>
  {#if zoom.span || zoom.yZoomed}
    <button class="rounded-md border border-primary/60 px-2.5 py-1 text-primary hover:bg-hover" title="Double-click a chart to do the same" onclick={() => zoom.reset()}>
      {zoom.span ? `Zoomed ${when(zoom.span[0])} – ${when(zoom.span[1])}` : 'Zoomed'} · Reset
    </button>
  {/if}
  <div class="inline-flex overflow-hidden rounded-md border border-line">
    {#each RANGES as r}
      <button class="px-2.5 py-1 {range === r ? 'bg-panel2 text-text' : 'text-muted hover:text-text'}" onclick={() => (range = r)}>{r === 'all' ? 'All' : r}</button>
    {/each}
  </div>
  <div class="hidden items-center gap-2 md:flex">
    {#if editing}
      <div class="relative">
        <button class="rounded-md border border-line bg-panel2 px-2.5 py-1 hover:border-primary disabled:opacity-50" disabled={!missing.length} onclick={() => (adding = !adding)}>+ Add widget</button>
        {#if adding}
          <div class="absolute right-0 z-30 mt-1 w-56 rounded-md border border-line bg-panel py-1 shadow-lg">
            {#each missing as id}
              <button class="block w-full px-3 py-1 text-left hover:bg-hover" onclick={() => add(id)}>{WIDGETS[id].title}</button>
            {/each}
          </div>
        {/if}
      </div>
      <button class="rounded-md border border-line bg-panel2 px-2.5 py-1 hover:border-primary" onclick={reset}>Reset layout</button>
    {/if}
    <button class="rounded-md border px-2.5 py-1 {editing ? 'border-primary bg-primary font-semibold text-sunken' : 'border-line bg-panel2 hover:border-primary'}" onclick={toggleEdit}>
      {editing ? 'Done' : 'Edit layout'}
    </button>
  </div>
</div>

{#if error}<div class="mb-2 text-err">Could not load the dashboard: {error}</div>{/if}

<div class="grid-stack -mx-[5px]" bind:this={gridEl}>
  {#each items as it (it.id)}
    {@const w = WIDGETS[it.id]}
    <!-- While its settings menu is open, a widget lets the menu hang out below it, above the widgets around it. -->
    <div class="grid-stack-item {settingsFor === it.id ? 'z-30' : ''}" {...{ 'gs-id': it.id, 'gs-x': it.x, 'gs-y': it.y, 'gs-w': it.w, 'gs-h': it.h, 'gs-min-w': w.minW, 'gs-min-h': w.minH }}>
      <div class="grid-stack-item-content group/widget flex flex-col {settingsFor === it.id ? 'overflow-visible!' : 'overflow-hidden!'} rounded-lg border bg-panel {editing ? 'border-primary/50' : 'border-line'}">
        <div class="flex h-6 flex-none items-center gap-1.5 px-2.5 pt-1 text-xs text-muted">
          {#if editing}<span class="drag-handle cursor-grab text-dim select-none" title="Drag to move">⠿</span>{/if}
          <span class="truncate font-semibold text-text">{w.title}</span>
          <span class="flex-1"></span>
          <!-- Shown while the mouse is over the widget, and all the time in Edit layout. -->
          <button
            data-widget-gear
            class="hidden size-[18px] flex-none items-center justify-center rounded focus-visible:opacity-100 md:flex {settingsFor === it.id ? 'text-primary' : 'text-dim hover:text-text'} {editing || settingsFor === it.id ? '' : 'opacity-0 group-hover/widget:opacity-100'}"
            title="Options"
            aria-label="{w.title} options"
            aria-expanded={settingsFor === it.id}
            onclick={() => (settingsFor = settingsFor === it.id ? null : it.id)}
          >
            <!-- A gear: a ring with eight teeth, on a 12-pixel grid. -->
            <svg viewBox="0 0 12 12" width="12" height="12" class="block" fill="currentColor" aria-hidden="true">
              <path fill-rule="evenodd" d="M5 0h2v2.1l1.4.6 1.5-1.5 1.4 1.4-1.5 1.5.6 1.4H12v2H9.9l-.6 1.4 1.5 1.5-1.4 1.4-1.5-1.5-1.4.6V12H5V9.9l-1.4-.6-1.5 1.5-1.4-1.4 1.5-1.5L1.6 7H0V5h1.6l.6-1.4L.7 2.1 2.1.7l1.5 1.5L5 1.6zM6 4a2 2 0 1 0 0 4a2 2 0 1 0 0-4z" />
            </svg>
          </button>
          {#if editing}<button class="px-1 text-dim hover:text-err" title="Remove" onclick={() => remove(it.id)}>✕</button>{/if}
        </div>
        {#if settingsFor === it.id}
          <WidgetSettings groups={settingsOf(it.id)} changed={isChanged(it.id)} reset={() => resetWidget(it.id)} close={() => (settingsFor = null)} />
        {/if}
        <div class="min-h-0 flex-1 px-2.5 pt-1 pb-2">
          {#if it.id === 'g_power'}
            <Gauge value={power.value} max={power.max} unit="W" label={withCard('GPU power', power.card)} color={C.power} segments={power.segments} layers={power.layers} detail={powerDetail} />
          {:else if it.id === 'g_vram'}
            <Gauge value={vram.value} max={vram.max} unit="GB" label={withCard('VRAM used', vram.card)} color={C.vram} segments={vram.segments} layers={vram.layers} detail={perCard((g) => `${((g.vram_used ?? 0) / GB).toFixed(1)} GB`)} />
          {:else if it.id === 'g_ram'}
            {@const at = limits('g_ram', true)}
            <Gauge value={ram.value} max={ram.max} unit="GB" label={withCard('RAM in use', ram.card)} color={C.ram} segments={ram.segments} layers={ram.layers} detail={ramDetail} warnAt={at.warnAt} dangerAt={at.dangerAt} warnShare warnNote="nearly full" />
          {:else if it.id === 'g_temp'}
            <Gauge value={gpuTemp.value} max={110} unit="°C" label={cards.length > 1 ? withCard('hottest GPU', gpuTemp.card) : 'GPU hotspot'} color={C.primary} segments={gpuTemp.segments} layers={gpuTemp.layers} detail={perCard((g) => `${Math.round(g.temp_c ?? 0)} °C`)} {...limits('g_temp')} />
          {:else if it.id === 'g_cpu'}
            <Gauge value={cpuBusy.value} max={100} unit="%" label={withCard(pick('g_cpu', 'show') === 'peak' ? 'Busiest logical processor' : 'CPU utilisation', cpuBusy.card)} color={C.cpu} segments={cpuBusy.segments} layers={cpuBusy.layers} detail={perServer(busyParts, '%')} {...limits('g_cpu', true)} />
          {:else if it.id === 'g_cputemp'}
            <Gauge value={cpuTemp.value} max={100} unit="°C" label={withCard('CPU temperature', cpuTemp.card)} color={C.primary} segments={cpuTemp.segments} layers={cpuTemp.layers} detail={cpuTemp.value == null ? 'Not reported by this system' : perServer(tempParts, ' °C')} {...limits('g_cputemp')} />
          {:else if it.id === 't_energy'}
            {@const system = pick('t_energy', 'show') === 'system'}
            <div class="text-[26px] leading-tight font-semibold num">{system && data?.energy.today_system_wh != null ? `≈ ${kwh(data.energy.today_system_wh)}` : kwh(data?.energy.today_gpu_wh)}</div>
            <div class="text-[11px] text-muted">
              {system && data?.energy.today_system_wh != null ? `whole system (estimate) · GPUs ${kwh(data?.energy.today_gpu_wh)}` : 'GPUs'}
            </div>
            {#if pick('t_energy', 'total') === 'show'}<div class="text-[11px] text-muted">Range total: {kwh((system ? data?.energy.range_system_wh : null) ?? data?.energy.range_gpu_wh)}</div>{/if}
          {:else if it.id === 't_speed'}
            {#if genSpeeds.length <= 1}
              <div class="text-[26px] leading-tight font-semibold num">{num(genSpeeds[0]?.genSpeed, 1)} <span class="text-sm font-normal text-muted">t/s</span></div>
              {#if genSpeeds[0]}
                <div class="flex min-w-0 items-center gap-[4px] text-[11px] text-muted" title={modelTitle(genSpeeds[0].model)}>
                  <ModelMark model={genSpeeds[0].model} /><span class="truncate">{modelLabel(genSpeeds[0].model)}</span>
                </div>
              {/if}
              <div class="text-[11px] text-muted">Average for this range</div>
            {:else}
              <!-- One line per model. Names that start alike cut the shared start short, so the end that tells them apart stays in view. -->
              <div class="min-h-0 overflow-auto text-[12.5px]">
                {#each genSpeeds as s (s.model)}
                  {@const [head, tail] = genNames.get(modelLabel(s.model)) ?? ['', modelLabel(s.model)]}
                  <div class="flex items-center gap-[5px] py-px">
                    <ModelMark model={s.model} />
                    <span class="flex min-w-0 flex-1" title={modelTitle(s.model)}
                      >{#if head}<span class="min-w-0 truncate whitespace-pre text-muted">{head}</span>{/if}<span class="max-w-full truncate whitespace-pre {head ? 'flex-none' : ''}">{tail}</span></span
                    >
                    <span class="num flex-none font-semibold">{num(s.genSpeed, 1)}</span>
                    <span class="flex-none text-[11px] text-muted">t/s</span>
                  </div>
                {/each}
              </div>
              <div class="text-[11px] text-muted">Average per model for this range</div>
            {/if}
          {:else if it.id === 't_ttft'}
            <div class="text-[26px] leading-tight font-semibold num">{duration(ttftShown)}</div>
            <div class="text-[11px] text-muted">{WIDGETS.t_ttft.choices![0].options[pick('t_ttft', 'show')]} for this range</div>
          {:else if it.id === 't_cache'}
            {#if pick('t_cache', 'show') === 'tokens'}
              <div class="text-[26px] leading-tight font-semibold num">{cacheTokens.toLocaleString('en-US')}</div>
              <div class="text-[11px] text-muted">prompt tokens reused · {pct(cacheHit)}</div>
            {:else}
              <div class="text-[26px] leading-tight font-semibold num">{pct(cacheHit)}</div>
              <div class="text-[11px] text-muted">of prompt tokens reused · {cacheTokens.toLocaleString('en-US')} tokens</div>
            {/if}
          {:else if !data}
            <div class="text-muted">Loading…</div>
          {:else if it.id === 'timeline'}
            <Timeline {data} strips={shown('timeline', 'strips')} />
          {:else if it.id === 'inflight'}
            <Lists kind="inflight" {data} preview={pick('inflight', 'text') === 'show'} />
          {:else if it.id === 'swaps'}
            <Lists kind="swaps" {data} auto={pick('swaps', 'auto') === 'show'} max={+pick('swaps', 'max')} />
          {:else if it.id === 'energy'}
            <Lists kind="energy" {data} sort={pick('energy', 'sort') as 'low' | 'high' | 'name'} />
          {:else if it.id === 'models'}
            <ModelsTable {data} known={knownModels.filter((m) => privacy.visible(m.model))} columns={shown('models', 'columns')} idle={pick('models', 'idle') === 'show'} />
          {:else if it.id === 'gen'}
            <ModelScatter {data} legend={legendMode(it.id)} value={(r) => r.predicted_per_second} format={(v) => v.toFixed(1)} unit=" t/s" />
          {:else if it.id === 'pp'}
            <ModelScatter {data} legend={legendMode(it.id)} value={(r) => r.prompt_per_second} format={(v) => num(v)} unit=" t/s" log />
          {:else if it.id === 'ttft'}
            <ModelScatter {data} legend={legendMode(it.id)} value={(r) => { const t = ttftOf(r); return t == null ? null : t / 1000 }} format={(v) => v.toFixed(1)} unit=" s" />
          {:else if it.id === 'cache'}
            <ModelScatter {data} legend={legendMode(it.id)} value={(r) => (r.cached_tokens != null && r.prompt_tokens ? (r.cached_tokens / r.prompt_tokens) * 100 : null)} format={(v) => `${Math.round(v)}`} unit="%" max={100} />
          {:else if it.id === 'jpt'}
            <ModelScatter {data} legend={legendMode(it.id)} value={(r) => (r.energy_j != null && r.completion_tokens ? r.energy_j / r.completion_tokens : null)} format={(v) => (v < 10 ? v.toFixed(2) : v.toFixed(1))} unit=" J/tok" log />
          {:else if it.id === 'rpm'}
            <RequestsPerBucket {data} per={pick('rpm', 'per')} />
          {:else if it.id === 'power'}
            <PowerChart {data} lines={shown('power', 'lines')} />
          {:else if it.id === 'gpus'}
            <GpuTable {data} columns={shown('gpus', 'columns')} igpu={pick('gpus', 'igpu') === 'show'} byName={pick('gpus', 'label') === 'name'} />
          {:else if it.id === 'cpu' || it.id === 'mem'}
            {@const hosts = onServers(it.id, hostsOf(data), (h) => h.prefix.slice(0, -1))}
            <div class="flex h-full flex-col gap-2">
              {#each hosts as h (h.prefix)}
                <div class="min-h-0 flex-1">
                  {#if it.id === 'cpu'}<CpuChart {data} host={h} named={!!data.hosts} {hosts} show={pick('cpu', 'show') as 'both' | 'heat' | 'lines' | 'none'} lines={shown('cpu', 'lines')} readings={shown('cpu', 'readings')} perCore={pick('cpu', 'rows') === 'core'} place={pick('cpu', 'place') as 'auto' | 'beside' | 'below'} fromZero={pick('cpu', 'zero') === 'zero'} warnAt={pick('cpu', 'warn') === 'off' ? Infinity : +pick('cpu', 'warn')} />{:else}<MemoryChart {data} host={h} named={!!data.hosts} swap={pick('mem', 'swap') as 'used' | 'always' | 'never'} cache={pick('mem', 'cache') === 'show'} />{/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    </div>
  {/each}
</div>
