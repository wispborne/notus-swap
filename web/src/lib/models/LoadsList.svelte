<script lang="ts">
  import { loadTime, when } from '../format'
  import { api } from '../serverPath'

  // A model's loads and unloads, newest first. server is the one that runs
  // the model, '' for this one.
  let { model, server = '', limit = 30 }: { model: string; server?: string; limit?: number } = $props()

  interface ModelEvent {
    at: number
    from: string
    to: string
    load_ms?: number
    auto?: boolean
  }
  let events = $state<ModelEvent[] | null>(null)
  let error = $state('')
  $effect(() => {
    fetch(api(server, `/notus/api/models/${encodeURIComponent(model)}/events?limit=${limit}`))
      .then((r) => (r.ok ? r.json() : Promise.reject(r.statusText)))
      .then((e) => (events = e), (e) => (error = String(e)))
  })
</script>

{#if error}
  <div class="text-xs text-err">{error}</div>
{:else if !events}
  <div class="text-xs text-muted">Loading…</div>
{:else if !events.length}
  <div class="text-xs text-muted">No loads recorded since notus-swap was installed.</div>
{:else}
  <table class="text-[12.5px] [&_td]:py-0.5 [&_td]:pr-5">
    <tbody>
      {#each events as e}
        <tr>
          <td class="text-muted">{when(e.at)}</td>
          <td>{e.from} → <b class="font-semibold">{e.to}</b>{#if e.auto}<span class="ml-1.5 text-dim" title="notus-swap started this load after the idle timeout">(default model)</span>{/if}</td>
          <td class="num text-muted">{e.load_ms != null ? `loaded in ${loadTime(e.load_ms)}` : ''}</td>
        </tr>
      {/each}
    </tbody>
  </table>
{/if}
