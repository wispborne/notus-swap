<script lang="ts">
  import { untrack } from 'svelte'
  import { num, pct, shortBuild, when } from '../format'
  import InfoTip from '../InfoTip.svelte'
  import { api } from '../serverPath'
  import { buildChange, buildLabel, changeText, cmdNumbers, type BuildStat, type Builds } from './builds'
  import { cmdDiff, cmdLine, shortPaths, showValue, type Change } from './cmdDiff'
  import SpeedFilterPanel from './SpeedFilterPanel.svelte'
  import SpeedHistory from './SpeedHistory.svelte'
  import { loadSpeedFilter, sameFilter, type SpeedFilter } from './speedFilter'

  // A model's speed on each build and command: the speed filter, a chart of
  // speed over time and the table of medians. server is the one that runs
  // the model, '' for this one. chartHeight is each chart's height in
  // pixels. range, when given, sets the chart's time range from outside
  // (see SpeedHistory), and its own range buttons are left out.
  let {
    model,
    server = '',
    chartHeight = 150,
    range,
  }: { model: string; server?: string; chartHeight?: number; range?: string } = $props()

  let builds = $state<Builds | null>(null)
  let cmds = $state<Record<string, string[]>>({})
  let error = $state('')
  const name = $derived(model)
  // Which requests count toward speeds. While the draft differs from the
  // saved filter, the table shows the draft as a preview.
  let saved = $state<SpeedFilter | null>(null)
  let draft = $state<SpeedFilter | null>(null)
  let defaults = $state<SpeedFilter | null>(null)
  let showFilter = $state(false)
  // svelte-ignore state_referenced_locally
  loadSpeedFilter(server).then(
    (f) => {
      saved = f.filter
      draft = structuredClone(f.filter)
      defaults = f.default
    },
    (e) => (error = `Couldn't load speed filters: ${e}`),
  )
  const preview = $derived(draft && saved && !sameFilter(draft, saved) ? JSON.stringify(draft) : '')

  // Refetches when the model or the previewed filter changes, a moment
  // after the last change. Answers to older fetches are dropped.
  let asked = 0
  $effect(() => {
    const m = name
    const q = `?points=1${preview ? `&filter=${encodeURIComponent(preview)}` : ''}`
    const n = ++asked
    const t = setTimeout(
      () =>
        fetch(api(server, `/notus/api/models/${encodeURIComponent(m)}/builds${q}`))
          .then((r) => (r.ok ? r.json() : r.text().then((t) => Promise.reject(t.trim() || r.statusText))))
          .then(
            (b: { builds: Builds; cmds: Record<string, string[]> }) => {
              if (n !== asked) return
              builds = b.builds
              cmds = b.cmds
            },
            (e) => n === asked && (error = String(e)),
          ),
      untrack(() => builds) ? 300 : 0,
    )
    return () => clearTimeout(t)
  })
  const rows = $derived(builds?.rows ?? [])
  const showExperts = $derived(rows.some((b) => b.experts_in_vram != null))
  const count = (n: number) => n.toLocaleString('en-US')

  // Changed settings are hidden by default, so the numbers line up row under
  // row. A row's "N changed" button shows its own; the checkbox shows them all,
  // saved per browser.
  const changesKey = 'models_speed_changes'
  let allChanges = $state(
    (() => {
      try {
        return localStorage.getItem(changesKey) === '1'
      } catch {
        return false
      }
    })(),
  )
  function toggleAllChanges() {
    allChanges = !allChanges
    try {
      localStorage.setItem(changesKey, allChanges ? '1' : '0')
    } catch {}
  }
  let opened = $state(new Set<string>())
  const rowKey = (b: BuildStat) => b.build + '/' + b.cmd_hash
  function toggleRow(b: BuildStat) {
    const s = new Set(opened)
    if (!s.delete(rowKey(b))) s.add(rowKey(b))
    opened = s
  }
  const showsChanges = (i: number) => !!rows[i] && changed(i).length > 0 && (allChanges || opened.has(rowKey(rows[i])))

  // "Oct 30 20:48 – 21:14": the day is left off the end when it's the same.
  function span(from: number, to: number) {
    const a = when(from, false)
    const b = when(to, false)
    if (a === b) return a
    return `${a} – ${new Date(from).toDateString() === new Date(to).toDateString() ? b.slice(-5) : b}`
  }

  // Commands are numbered 1, 2, 3 in the order the model first used them.
  const cmdNumber = $derived(cmdNumbers(rows))

  // The flags that changed from the row below to row i, when both commands are known.
  function changed(i: number): Change[] {
    const now = rows[i]?.cmd_hash
    const before = rows[i + 1]?.cmd_hash
    if (!now || !before || now === before || !cmds[now] || !cmds[before]) return []
    return cmdDiff(cmds[before], cmds[now])
  }

  // For the chart: a row's build and command as "b11146 #3", and what
  // changed from one row to another.
  const rowLabel = (i: number) => buildLabel(rows[i], cmdNumber)
  const rowChange = (from: number, to: number) => buildChange(rows[from], rows[to], cmdNumber, cmds)

  const speedCols = [
    { key: 'gen', label: 'Output speed', digits: 1, kinds: 'client, prompt size range, and JSON or schema output' },
    { key: 'prompt', label: 'Input speed', digits: 0, kinds: 'new-token count range and total prompt size range' },
  ] as const
</script>

{#if error}<div class="text-xs text-err">{error}</div>{/if}
  <div class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
    <button
      class="inline-flex items-center gap-1.5 rounded border px-2 py-0.5 {showFilter ? 'border-primary text-primary' : 'border-line bg-panel2 hover:text-text'}"
      aria-expanded={showFilter}
      onclick={() => (showFilter = !showFilter)}
    >
      <!-- A gear: a ring with eight teeth, on a 12-pixel grid. -->
      <svg viewBox="0 0 12 12" class="block size-3" fill="currentColor" aria-hidden="true">
        <path fill-rule="evenodd" d="M5 0h2v2.1l1.4.6 1.5-1.5 1.4 1.4-1.5 1.5.6 1.4H12v2H9.9l-.6 1.4 1.5 1.5-1.4 1.4-1.5-1.5-1.4.6V12H5V9.9l-1.4-.6-1.5 1.5-1.4-1.4 1.5-1.5L1.6 7H0V5h1.6l.6-1.4L.7 2.1 2.1.7l1.5 1.5L5 1.6zM6 4a2 2 0 1 0 0 4a2 2 0 1 0 0-4z" />
      </svg>
      Speed filters
    </button>
    {#if builds}
      <span class="flex items-center gap-1.5">
        {count(builds.gen_counted)} of {count(builds.requests)} finished requests count toward output speed, {count(builds.prompt_counted)} toward input speed.
        <InfoTip class="translate-y-px" text="Speeds are medians, with the number of requests counted in brackets. Change compares a row with the row below on the same kinds of requests. Each kind needs at least 10 requests in both rows." />
      </span>
    {/if}
    {#if preview}<span class="text-warn">Showing unsaved changes.</span>{/if}
    <label class="flex cursor-pointer items-center gap-1.5">
      <input type="checkbox" checked={allChanges} onchange={toggleAllChanges} class="accent-primary" />
      Show changed settings
    </label>
  </div>
  {#if showFilter && draft && saved && defaults}
    <SpeedFilterPanel bind:draft bind:saved {defaults} {server} clients={builds?.clients ?? []} counts={builds} />
  {/if}
  {#if !builds}
    <div class="text-xs text-muted">Loading…</div>
  {:else if !rows.length}
    <div class="text-xs text-muted">No finished requests for this model yet.</div>
  {:else}
    {#if builds.points?.length}
      <SpeedHistory {model} {server} {rows} points={builds.points} label={rowLabel} describe={rowChange} height={chartHeight} {range} />
    {/if}
    <table class="text-[12.5px] [&_td]:py-0.5 [&_td]:pr-5 [&_td]:whitespace-nowrap [&_th]:pr-5 [&_th]:pb-1 [&_th]:text-left [&_th]:font-normal [&_th]:text-muted">
      <thead>
        <tr>
          <th>Build</th><th title="The command llama-swap started the model with">Settings</th><th>Used</th><th class="!text-right">Requests</th>
          {#each speedCols as c}
            <th class="!text-right" title="Median speed and number of included requests">{c.label}</th>
            <th title="Change from the row below, grouped by {c.kinds}">Change</th>
          {/each}
          {#if showExperts}<th class="!text-right" title="Strata only: the median share of the expert work while generating that was done from the VRAM cache, over the requests counted for output speed">Experts in VRAM</th>{/if}
        </tr>
      </thead>
      <tbody>
        {#each rows as b, i (rowKey(b))}
          {@const diff = changed(i)}
          <!-- Lines above and below a row with its changed settings showing keep them together. -->
          <tr class="hover:bg-hover {i && (showsChanges(i) || showsChanges(i - 1)) ? 'border-t border-line-soft [&>td]:pt-1' : ''}">
            <!-- A build the same as the row above is dimmed, so the rows where it changed stand out. -->
            <td class="font-mono {i && b.build === rows[i - 1].build ? 'text-muted' : ''}" title={b.build}>
              {b.build ? shortBuild(b.build) : 'unknown'}
              {#if b.current}<span class="ml-1 rounded bg-primary/15 px-1 font-sans text-[10px] text-primary uppercase" title="Build and settings from the latest finished request with speed data. Used for speeds in the Models table.">current</span>{/if}
            </td>
            <td class="text-muted" title={cmds[b.cmd_hash] ? cmdLine(cmds[b.cmd_hash]) : b.cmd_hash ? undefined : 'notus-swap records the command when the model loads. These requests ran before it did.'}>
              {b.cmd_hash ? `#${cmdNumber.get(b.cmd_hash)}` : 'unknown'}
              {#if diff.length}
                <button
                  class="ml-1 text-[11px] {showsChanges(i) ? 'text-primary' : 'text-dim hover:text-text'}"
                  title={diff.map(changeText).join('\n')}
                  aria-expanded={showsChanges(i)}
                  onclick={() => toggleRow(b)}>{diff.length} changed</button
                >
              {/if}
            </td>
            <td class="text-muted" title="{when(b.first_used)} – {when(b.last_used)}">{span(b.first_used, b.last_used)}</td>
            <td class="num text-right">{count(b.requests)}</td>
            {#each speedCols as c}
              {@const speed = b[`${c.key}_per_second`]}
              {@const counted = b[`${c.key}_counted`]}
              {@const ch = b[`${c.key}_change`]}
              {@const compared = b[`${c.key}_compared`]}
              <td class="num text-right" title="Median of {count(counted)} included requests">
                {#if speed != null}{num(speed, c.digits)} t/s <span class="text-[11px] text-dim">({count(counted)})</span>{:else}<span class="text-dim">–</span>{/if}
              </td>
              <td class="num">
                {#if ch != null}
                  <span class="text-[11px] {ch >= 0 ? 'text-primary' : 'text-err'}" title="Based on {count(compared)} requests across this row and the row below, grouped by {c.kinds}">{ch >= 0 ? '+' : ''}{pct(ch)}</span>
                {:else if i + 1 < rows.length && speed != null && rows[i + 1][`${c.key}_per_second`] != null}
                  <span class="text-[11px] text-dim" title="Not comparable: no kind of request has at least 10 requests in both rows. Kinds are by {c.kinds}.">–</span>
                {/if}
              </td>
            {/each}
            {#if showExperts}<td class="num text-right">{#if b.experts_in_vram != null}{pct(b.experts_in_vram)}{:else}<span class="text-dim">–</span>{/if}</td>{/if}
          </tr>
          {#if showsChanges(i)}
            <tr>
              <td></td>
              <!-- w-0 min-w-full keeps the changes from widening the table; they wrap to its width instead. -->
              <td colspan={showExperts ? 8 : 7} class="!whitespace-normal pb-1.5 text-[11.5px] text-muted">
                <div class="flex w-0 min-w-full flex-wrap gap-x-4 gap-y-0.5">
                  <span>Changed from #{cmdNumber.get(rows[i + 1].cmd_hash)}:</span>
                  {#each diff as c}{@render change(c)}{/each}
                </div>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
    {#if Object.keys(cmds).length}
      <details class="mt-2 text-[11.5px]">
        <summary class="cursor-pointer text-muted hover:text-text">Commands</summary>
        {#each [...cmdNumber] as [hash, n] (hash)}
          {#if cmds[hash]}
            <div class="mt-1"><span class="text-muted">#{n}</span> <code class="break-all">{cmdLine(cmds[hash])}</code></div>
          {/if}
        {/each}
      </details>
    {/if}
  {/if}

<!-- One setting that changed. Paths show only the folders that changed;
     the tooltip has the full values. -->
{#snippet change(c: Change)}
  {#if c.kind === 'note'}
    <span class="text-text">{c.text}</span>
  {:else if c.kind === 'changed'}
    {@const [from, to] = shortPaths(c.from, c.to)}
    <span class="inline-block font-mono [overflow-wrap:anywhere]" title={`${c.flag} ${c.from} → ${c.to}`.trim()}>
      {#if c.flag}{c.flag}{' '}{/if}<span class="text-dim">{showValue(from)}</span> → <span class="text-text">{showValue(to)}</span>
    </span>
  {:else}
    <span class="inline-block font-mono [overflow-wrap:anywhere]">
      <span class="font-sans">{c.kind}</span> {c.flag}{#if c.value}{' '}<span class={c.kind === 'added' ? 'text-text' : 'text-dim'}>{showValue(c.value)}</span>{/if}
    </span>
  {/if}
{/snippet}
