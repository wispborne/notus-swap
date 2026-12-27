<script lang="ts">
  import { duration, modelColor, num, pct, when } from '../format'
  import ModelMark from '../ModelMark.svelte'
  import { modelLabel, modelTitle } from '../modelNames.svelte'
  import { peerModel } from '../peerModels'
  import { api } from '../serverPath'
  import type { RunningModel } from '../status.svelte'
  import { modelStats, type DashboardData } from './data'

  // Every model llama-swap knows, with its numbers over the range and a
  // load or unload button. `columns` lists the columns shown after the name.
  // `idle` shows models with no requests in the range without a click.
  let { data, known, columns, idle = false }: { data: DashboardData; known: RunningModel[]; columns: string[]; idle?: boolean } = $props()
  const has = $derived(new Set(columns))

  const stats = $derived(modelStats(data.requests))
  // Known models first (in llama-swap's order), then any others seen in requests.
  const rows = $derived.by(() => {
    const names = [...known.filter((m) => !m.unlisted).map((m) => m.model)]
    for (const m of stats.keys()) if (!names.includes(m)) names.push(m)
    const state = new Map(known.map((m) => [m.model, m.state]))
    return names
      .map((m) => ({ model: m, state: state.get(m) ?? 'unknown', s: stats.get(m) }))
      .sort((a, b) => Number(b.state !== 'stopped') - Number(a.state !== 'stopped') || (b.s?.lastUsed ?? 0) - (a.s?.lastUsed ?? 0))
  })
  // Idle models with no requests in the range are folded into one row, so
  // the models with numbers fit in the widget.
  const quiet = (r: (typeof rows)[number]) => r.state === 'stopped' && !r.s?.requests
  let showQuiet = $state(false)
  const shown = $derived(showQuiet || idle ? rows : rows.filter((r) => !quiet(r)))
  const quietCount = $derived(idle ? 0 : rows.filter(quiet).length)

  let busy = $state<string | null>(null)
  async function act(model: string, action: 'load' | 'unload') {
    busy = model
    try {
      // Another server's model (peerModels.ts) is loaded on that server.
      const p = peerModel(model)
      await fetch(api(p?.server ?? '', `/notus/api/models/${encodeURIComponent(p?.model ?? model)}/${action}`), { method: 'POST' })
    } finally {
      setTimeout(() => (busy = null), 1500)
    }
  }

  function spark(trend: [number, number][]) {
    if (trend.length < 2) return ''
    const w = 100, h = 20
    const t0 = trend[0][0], t1 = trend.at(-1)![0]
    const max = Math.max(...trend.map((p) => p[1]))
    return trend
      .map(([t, v], i) => `${i ? 'L' : 'M'}${(((t - t0) / (t1 - t0 || 1)) * (w - 2) + 1).toFixed(1)},${(h - 2 - (v / max) * (h - 4)).toFixed(1)}`)
      .join('')
  }

  const pill: Record<string, string> = {
    ready: 'bg-primary/15 text-primary',
    starting: 'bg-secondary/12 text-secondary pulse',
    stopping: 'bg-warn/15 text-warn',
  }
  const th = 'px-2 py-1.5 font-medium whitespace-nowrap'
</script>

<div class="h-full overflow-auto">
  <table class="w-full border-collapse text-[12.5px]">
    <thead class="sticky top-0 bg-panel">
      <tr class="border-b border-line text-left text-[11px] text-dim">
        <th class={th}>Model</th>
        {#if has.has('state')}<th class={th}>State</th>{/if}
        {#if has.has('requests')}<th class="{th} text-right">Requests</th>{/if}
        {#if has.has('trend')}<th class={th}>Output speed trend</th>{/if}
        {#if has.has('cache')}<th class="{th} text-right" title="Share of prompt tokens reused from the cache">Cache %</th>{/if}
        {#if has.has('out')}<th class="{th} text-right">Out t/s</th>{/if}
        {#if has.has('in')}<th class="{th} text-right">In t/s</th>{/if}
        {#if has.has('ttft')}<th class="{th} text-right" title="Median time to first token">TTFT</th>{/if}
        {#if has.has('jpt')}<th class="{th} text-right">J/tok</th>{/if}
        {#if has.has('used')}<th class={th}>Last used</th>{/if}
        {#if has.has('load')}<th class={th}></th>{/if}
      </tr>
    </thead>
    <tbody>
      {#each shown as r (r.model)}
        <tr class="border-b border-line-soft [&>td]:px-2 [&>td]:py-1 [&>td]:whitespace-nowrap">
          <td><ModelMark model={r.model} class="relative top-px mr-[5px]" /><b class="font-semibold" title={modelTitle(r.model)}>{modelLabel(r.model)}</b></td>
          {#if has.has('state')}<td><span class="rounded-full px-1.5 text-[11px] font-semibold {pill[r.state] ?? 'text-dim'}">{r.state === 'stopped' ? 'idle' : r.state}</span></td>{/if}
          {#if has.has('requests')}<td class="num text-right">{r.s?.requests ?? 0}</td>{/if}
          {#if has.has('trend')}<td>
            {#if r.s && r.s.speedTrend.length > 1}
              <svg width="100" height="20"><path d={spark(r.s.speedTrend)} fill="none" stroke={modelColor(r.model)} stroke-width="1.4" /></svg>
            {/if}
          </td>{/if}
          {#if has.has('cache')}<td class="num text-right">{pct(r.s?.cacheRate)}</td>{/if}
          {#if has.has('out')}<td class="num text-right">{num(r.s?.genSpeed, 1)}</td>{/if}
          {#if has.has('in')}<td class="num text-right">{num(r.s?.promptSpeed)}</td>{/if}
          {#if has.has('ttft')}<td class="num text-right">{duration(r.s?.ttftP50)}</td>{/if}
          {#if has.has('jpt')}<td class="num text-right">{r.s?.joulesPerToken != null ? r.s.joulesPerToken.toFixed(2) : '–'}</td>{/if}
          {#if has.has('used')}<td class="text-muted">{r.s?.lastUsed ? when(r.s.lastUsed) : '–'}</td>{/if}
          {#if has.has('load')}<td class="text-right">
            {#if r.state === 'ready' || r.state === 'starting'}
              <button class="rounded border border-line bg-panel2 px-2 text-xs hover:border-primary disabled:opacity-50" disabled={busy === r.model} onclick={() => act(r.model, 'unload')}>Unload</button>
            {:else if r.state === 'stopped'}
              <button class="rounded border border-line bg-panel2 px-2 text-xs hover:border-primary disabled:opacity-50" disabled={busy === r.model} onclick={() => act(r.model, 'load')}>Load</button>
            {/if}
          </td>{/if}
        </tr>
      {:else}
        {#if !quietCount}<tr><td colspan={columns.length + 1} class="px-2 py-4 text-center text-muted">No models yet.</td></tr>{/if}
      {/each}
      {#if quietCount}
        <tr>
          <td colspan={columns.length + 1} class="px-2 py-1">
            <button class="text-xs text-muted hover:text-text" onclick={() => (showQuiet = !showQuiet)}>
              {showQuiet ? 'Hide' : 'Show'} {quietCount} idle {quietCount === 1 ? 'model' : 'models'} with no requests in this range
            </button>
          </td>
        </tr>
      {/if}
    </tbody>
  </table>
</div>
