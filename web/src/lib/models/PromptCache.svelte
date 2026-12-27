<script lang="ts">
  import { bytes, fixed, lastUsed, pct, shortTokens } from '../format'
  import InfoTip from '../InfoTip.svelte'
  import { api } from '../serverPath'
  import { pollVisible } from '../poll'

  // A Strata model's prompt cache now: each slot, the conversations kept in
  // RAM, and how much of the prompts was reused. Read every 5 s, only while
  // the model is ready, because asking a model that isn't loaded would load
  // it. server is the one that runs the model, '' for this one.
  let { model, server = '', ready }: { model: string; server?: string; ready: boolean } = $props()

  interface Slot {
    slot: number
    state: string
    held_tokens?: number
    prompt_tokens?: number
    prompt_read?: number
    generated?: number
  }
  interface Conversations {
    enabled: boolean
    budget_mib: number | null
    max_parked: number | null
    min_tokens?: number
    parked: number
    bytes: number
    parks: number
    restores: number
    evictions: number
    refused: Record<string, number>
    last_event: string | null
    last_tokens: number | null
    last_at: number | null
    disk_on: boolean
    disk_files: number
    disk_mib: number
    disk_cap_mib: number
    requests: number
    requests_reused: number
  }
  interface Cache {
    slots: Slot[]
    conversations?: Conversations
    totals?: { since: number; requests: number; prompt_tokens: number; reused: number }
  }

  let cache = $state<Cache | null>(null)
  let error = $state('')

  $effect(() => {
    if (!ready) {
      cache = null
      error = ''
      return
    }
    const url = api(server, `/notus/api/models/${encodeURIComponent(model)}/cache`)
    let stop = false
    const read = () =>
      fetch(url)
        .then(async (r) => (r.ok ? r.json() : Promise.reject((await r.text()).trim() || r.statusText)))
        .then(
          (c: Cache) => {
            if (!stop) [cache, error] = [c, '']
          },
          (e) => {
            if (!stop) error = String(e)
          },
        )
    const stopPolling = pollVisible(read, 5000)
    return () => {
      stop = true
      stopPolling()
    }
  })

  /** 139447 as "139k". */
  function tok(n: number) {
    const s = shortTokens(n)
    return s.n + s.unit
  }

  function slotText(s: Slot) {
    if (s.state === 'idle') return s.held_tokens ? `idle, keeps ${tok(s.held_tokens)} tokens` : 'empty'
    if (s.state === 'reading')
      return s.prompt_read != null && s.prompt_tokens
        ? `reading the prompt, ${tok(s.prompt_read)} of ${tok(s.prompt_tokens)}`
        : 'reading the prompt'
    if (s.state === 'generating') return `writing, ${fixed(s.generated ?? 0)} tokens so far`
    return s.state
  }

  // Strata's reasons for not keeping a conversation, in words.
  function reason(key: string, min?: number) {
    switch (key) {
      case 'short':
        return min ? `shorter than ${fixed(min)} tokens` : 'too short'
      case 'budget':
        return "didn't fit the space left"
      case 'ram_floor':
      case 'ram_after_capture':
        return 'too little free RAM'
      case 'ram_no_progress':
        return "RAM wasn't freed"
      case 'alloc':
        return "couldn't get the memory"
      case 'put':
        return 'refused by the cache'
      case 'estimate':
        return "couldn't estimate the size"
      default:
        return key
    }
  }

  const refused = $derived.by(() => {
    const c = cache?.conversations
    if (!c) return { total: 0, text: '' }
    const list = Object.entries(c.refused).sort((a, b) => b[1] - a[1])
    return {
      total: list.reduce((n, [, v]) => n + v, 0),
      text: list.map(([k, v]) => `${fixed(v)} ${reason(k, c.min_tokens)}`).join(', '),
    }
  })

  function lastText(c: Conversations) {
    if (!c.last_event || c.last_tokens == null) return ''
    const what = c.last_event === 'parked' ? 'kept' : c.last_event === 'restored' ? 'put back' : c.last_event
    return `Last: ${what} a ${tok(c.last_tokens)}-token conversation${c.last_at ? `, ${lastUsed(c.last_at * 1000)}` : ''}.`
  }
</script>

{#if ready && (cache || error)}
  <div class="py-1 text-xs text-muted">
    <div class="flex items-center gap-1.5">
      <span class="font-semibold text-text">Prompt cache</span><InfoTip
        text="Each slot keeps the last conversation it ran, so that conversation's next turn only reads its new tokens. Conversations that leave a slot are kept in RAM and put back into a slot when they continue."
      />
    </div>
    {#if error}
      <div class="text-err">{error}</div>
    {:else if cache}
      {#if cache.slots.length}
        <div>
          {#each cache.slots as s, i}<span>Slot {s.slot}: <span class="text-text">{slotText(s)}</span>{i < cache.slots.length - 1 ? '. ' : '.'}</span>{/each}
        </div>
      {/if}
      {@const c = cache.conversations}
      {#if c?.enabled}
        <div>
          Kept in RAM: <span class="text-text">{fixed(c.parked)}{c.max_parked ? ` of ${fixed(c.max_parked)}` : ''}</span>{' '}{(c.max_parked ?? c.parked) === 1 ? 'conversation' : 'conversations'}{#if c.parked > 0 && c.bytes > 0}, using <span class="text-text">{bytes(c.bytes)}</span>{#if c.budget_mib}{' '}of {bytes(c.budget_mib * 1024 * 1024)}{/if}{:else if c.budget_mib}, with room for {bytes(c.budget_mib * 1024 * 1024)}{/if}.
          {#if c.disk_on}On disk: <span class="text-text">{fixed(c.disk_files)}</span> {c.disk_files === 1 ? 'file' : 'files'}, {bytes(c.disk_mib * 1024 * 1024)} of {bytes(c.disk_cap_mib * 1024 * 1024)}.{/if}
        </div>
        <div>
          {#if cache.totals}Since it loaded ({lastUsed(cache.totals.since * 1000)}):{:else}Since it loaded:{/if}
          <span class="text-text">{fixed(c.parks)}</span> kept,
          <span class="text-text">{fixed(c.restores)}</span> put back into a slot,
          <span class="text-text">{fixed(c.evictions)}</span> dropped to make room{#if refused.total}, <span class="text-text">{fixed(refused.total)}</span> not kept ({refused.text}){/if}.
          {lastText(c)}
        </div>
      {:else if c}
        <div>The conversation cache in RAM is off.</div>
      {/if}
      {#if cache.totals?.prompt_tokens}
        <div>
          Prompt tokens reused since it loaded: <span class="text-text">{pct(cache.totals.reused / cache.totals.prompt_tokens)}</span>
          ({tok(cache.totals.reused)} of {tok(cache.totals.prompt_tokens)}).
          {#if c?.requests}<span class="text-text">{fixed(c.requests_reused)}</span> of the last {fixed(c.requests)} requests reused part of their prompt.{/if}
        </div>
      {/if}
    {/if}
  </div>
{/if}
