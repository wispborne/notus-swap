<script lang="ts">
  import { onMount } from 'svelte'
  import { fixed, joules, lastUsed } from '../lib/format'
  import LogPanel from '../lib/logs/LogPanel.svelte'
  import ModelMark from '../lib/ModelMark.svelte'
  import type { ModelProps } from '../lib/models/caps'
  import LoadsList from '../lib/models/LoadsList.svelte'
  import ModelActions from '../lib/models/ModelActions.svelte'
  import ModelInfo from '../lib/models/ModelInfo.svelte'
  import { buildLabel, cmdNumbers } from '../lib/models/builds'
  import type { History } from '../lib/models/history'
  import ProblemsChart from '../lib/models/ProblemsChart.svelte'
  import { rangeMs, ranges } from '../lib/models/range'
  import SpeedBySize from '../lib/models/SpeedBySize.svelte'
  import UsageChart from '../lib/models/UsageChart.svelte'
  import RecentRequests from '../lib/models/RecentRequests.svelte'
  import SpeedTab from '../lib/models/SpeedTab.svelte'
  import { api } from '../lib/serverPath'
  import ServerMark from '../lib/ServerMark.svelte'
  import { modelView, peerStatus, serverName, servers, serverTone } from '../lib/servers.svelte'
  import { status } from '../lib/status.svelte'

  // One model's own page, at /notus/models/<id>: the Models page's detail at
  // full width, with its history over a range of time. server is the one
  // that runs the model, '' for this one. model may be an alias; the page
  // shows the model it belongs to.
  let { model: asked, server = '' }: { model: string; server?: string } = $props()

  const mv = $derived(modelView(server))
  const model = $derived(mv.id(asked))
  const st = $derived(server ? peerStatus.get(server)?.current : status.current)
  const known = $derived(st?.llama_swap.known.find((m) => m.model === model))
  const host = $derived(server ? servers.get(server) : servers.list.find((s) => s.self))

  // The model's totals and what its llama-server last reported, from the
  // Models page's endpoint.
  interface Stat {
    model: string
    requests: number
    failed: number
    last_used: number | null
    prompt_tokens: number
    completion_tokens: number
    energy_j: number | null
  }
  let stat = $state<Stat | null>(null)
  let modelProps = $state<ModelProps | undefined>()
  let error = $state('')
  function loadStats() {
    fetch(api(server, '/notus/api/models'))
      .then((r) => (r.ok ? r.json() : Promise.reject(r.statusText)))
      .then(
        (b: { stats: Stat[]; props: Record<string, ModelProps> }) => {
          stat = b.stats.find((s) => s.model === model) ?? null
          modelProps = b.props?.[model]
        },
        (e) => (error = `Couldn't load the model's numbers: ${e}`),
      )
  }
  onMount(() => {
    status.start()
    loadStats()
    const t = setInterval(loadStats, 30_000)
    return () => clearInterval(t)
  })

  // One time range for every chart on the page, saved per browser.
  const shownRanges = ranges.filter((r) => r.key !== '1d')
  const rangeKey = 'model_page_range'
  let range = $state(
    (() => {
      try {
        const v = localStorage.getItem(rangeKey)
        return v && shownRanges.some((r) => r.key === v) ? v : '30d'
      } catch {
        return '30d'
      }
    })(),
  )
  function pick(k: string) {
    range = k
    try {
      localStorage.setItem(rangeKey, k)
    } catch {}
  }

  // Every request in the range, for the sections below Speed. Fetched again
  // when the range changes, and every minute. Answers to older fetches are dropped.
  let hist = $state<History | null>(null)
  let now = $state(Date.now())
  let fetches = 0
  function loadHistory() {
    const n = ++fetches
    const ms = rangeMs(range)
    now = Date.now()
    fetch(api(server, `/notus/api/models/${encodeURIComponent(model)}/history${ms ? `?since=${now - ms}` : ''}`))
      .then((r) => (r.ok ? r.json() : r.text().then((t) => Promise.reject(t.trim() || r.statusText))))
      .then(
        (h: History) => n === fetches && (hist = h),
        (e) => n === fetches && (error = `Couldn't load the model's history: ${e}`),
      )
  }
  $effect(() => {
    void range, model
    loadHistory()
    const t = setInterval(loadHistory, 60_000)
    return () => clearInterval(t)
  })
  const entries = $derived(hist?.requests ?? [])
  const span = $derived.by(() => {
    const ms = rangeMs(range)
    return { from: ms ? now - ms : Math.min(entries[0]?.at ?? now - 86_400_000, now - 86_400_000), to: now }
  })
  const numbers = $derived(cmdNumbers(hist?.builds ?? []))
  const histLabel = (b: number) => buildLabel(hist?.builds[b], numbers)

  const sections = $derived(
    [
      ['speed', 'Speed'],
      ['by-size', 'Speed by prompt size'],
      ['problems', 'Problems'],
      ['usage', 'Usage'],
      ['loads', 'Loads'],
      ['requests', 'Recent requests'],
      known ? ['log', 'Log'] : null,
    ].filter((s): s is [string, string] => !!s),
  )

  const pill: Record<string, string> = { ready: 'bg-primary/15 text-primary', starting: 'bg-secondary/15 text-secondary', stopping: 'bg-warn/15 text-warn' }
  const dot: Record<string, string> = { ready: 'bg-primary', starting: 'bg-secondary pulse', stopping: 'bg-warn pulse' }
  const sectionCls = 'mb-3 scroll-mt-[calc(var(--bar-h)_+_14px)] rounded-lg border border-line bg-panel px-3 py-2.5'
  const headCls = 'mb-1.5 text-[13px] font-semibold'
</script>

<a data-nav href="/notus/models{server ? `?server=${encodeURIComponent(server)}` : ''}" class="text-xs text-muted hover:text-text">← Models</a>

{#if !mv.visible(model)}
  <!-- A hidden model's name never shows while hidden models are off, not even from the address. -->
  <p class="mt-3 text-[13px] text-muted">No model with this name.</p>
{:else}
  <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
    <h1 class="flex items-center gap-[5px] text-[17px] font-semibold" title={mv.title(model)}>
      <ModelMark {model} color={mv.color(model)} shape={mv.shape(model)} />{mv.label(model)}
    </h1>
    {#if servers.many && host}
      <span class="flex items-center gap-[5px] text-[12.5px] text-muted"><ServerMark server={host} tone={serverTone(host)} />{serverName(host)}</span>
    {/if}
    {#if !known}
      <span class="text-xs text-dim">No longer in llama-swap's config</span>
    {:else if known.state === 'stopped'}
      <span class="text-xs text-dim">not loaded</span>
    {:else}
      <span class="inline-flex items-center gap-1.5 rounded-full px-2 py-px text-xs font-medium {pill[known.state] ?? 'bg-line text-text'}">
        <span class="size-2 rounded-full {dot[known.state] ?? 'bg-line'}"></span>{known.state}
      </span>
    {/if}
    {#if known}
      <span class="flex items-center gap-1"><ModelActions {model} {server} state={known.state} up={st?.llama_swap.up ?? false} onerror={(m) => (error = m)} /></span>
    {/if}
  </div>

  {#if stat}
    <div class="mt-1 text-xs text-muted">
      {fixed(stat.requests)} requests{#if stat.failed}, <span class="text-err">{fixed(stat.failed)} failed</span>{/if}.
      {fixed(stat.prompt_tokens)} tokens in, {fixed(stat.completion_tokens)} out.
      {#if stat.energy_j != null}{joules(stat.energy_j)} of GPU energy.{/if}
      {#if stat.last_used}Last used {lastUsed(stat.last_used)}.{/if}
    </div>
  {/if}
  {#if error}<div class="mt-1 text-xs text-err">{error}</div>{/if}

  <div class="mt-1"><ModelInfo {model} {server} {known} props={modelProps} /></div>

  <!-- The range and the links to each section stay in view below the status bar. -->
  <div class="sticky top-(--bar-h) z-20 -mx-4 mb-3 flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line bg-surface px-4 py-1.5 text-xs">
    <div class="flex items-center gap-1 text-muted">
      {#each shownRanges as r}
        <button
          class="rounded border px-1.5 py-px {range === r.key ? 'border-primary text-primary' : 'border-line bg-panel2 hover:text-text'}"
          aria-pressed={range === r.key}
          onclick={() => pick(r.key)}>{r.label}</button
        >
      {/each}
    </div>
    <nav class="flex flex-wrap gap-x-3">
      {#each sections as [id, label] (id)}<a href="#{id}" class="text-muted hover:text-primary">{label}</a>{/each}
    </nav>
  </div>

  <section id="speed" class={sectionCls}>
    <h2 class={headCls}>Speed</h2>
    <SpeedTab {model} {server} {range} chartHeight={220} />
  </section>

  <section id="by-size" class={sectionCls}>
    <h2 class={headCls}>Speed by prompt size</h2>
    {#if hist}<SpeedBySize {entries} label={histLabel} {server} />{:else}<div class="text-xs text-muted">Loading…</div>{/if}
  </section>

  <section id="problems" class={sectionCls}>
    <h2 class={headCls}>Problems</h2>
    {#if hist}
      <ProblemsChart {entries} from={span.from} to={span.to} builds={hist.builds.length} label={histLabel} {model} {server} />
    {:else}<div class="text-xs text-muted">Loading…</div>{/if}
  </section>

  <section id="usage" class={sectionCls}>
    <h2 class={headCls}>Usage</h2>
    {#if hist}<UsageChart {entries} from={span.from} to={span.to} />{:else}<div class="text-xs text-muted">Loading…</div>{/if}
  </section>

  <section id="loads" class={sectionCls}>
    <h2 class={headCls}>Loads</h2>
    <LoadsList {model} {server} limit={50} />
  </section>

  <section id="requests" class={sectionCls}>
    <h2 class={headCls}>Recent requests</h2>
    <RecentRequests {model} {server} limit={25} />
  </section>

  {#if known}
    <section id="log" class={sectionCls}>
      <div class="h-[420px]">
        <LogPanel source="model:{model}" id="model" {server}>
          {#snippet title()}<span class="text-xs font-semibold">Log</span>{/snippet}
        </LogPanel>
      </div>
    </section>
  {/if}
{/if}
