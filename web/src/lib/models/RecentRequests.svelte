<script lang="ts">
  import { listRequests, type Summary } from '../api'
  import { num, shortBuild, when } from '../format'
  import StatusPill from '../StatusPill.svelte'

  // A model's newest requests. server is the one that runs the model, '' for
  // this one.
  let { model, server = '', limit = 15 }: { model: string; server?: string; limit?: number } = $props()

  let requests = $state<Summary[] | null>(null)
  let error = $state('')
  $effect(() => {
    listRequests({ model }, undefined, limit, server).then((r) => (requests = r.requests), (e) => (error = String(e)))
  })
</script>

{#if error}
  <div class="text-xs text-err">{error}</div>
{:else if !requests}
  <div class="text-xs text-muted">Loading…</div>
{:else if !requests.length}
  <div class="text-xs text-muted">No requests for this model yet.</div>
{:else}
  <table class="w-full text-[12.5px] [&_td]:py-0.5 [&_td]:pr-4 [&_td]:whitespace-nowrap">
    <tbody>
      {#each requests as r (r.id)}
        <tr class="hover:bg-hover">
          <td><a data-nav class="text-primary hover:underline" href="/notus/requests?open={server ? `${server}:${r.id}` : r.id}">#{r.id}</a></td>
          <td class="text-muted">{when(r.started_at)}</td>
          <td><StatusPill row={r} /></td>
          <td class="num text-right">{num(r.completion_tokens)} tok</td>
          <td class="num text-right">{num(r.predicted_per_second, 1)} t/s</td>
          <td class="font-mono text-muted" title={r.build ?? ''}>{r.build ? shortBuild(r.build) : ''}</td>
          <td class="max-w-[320px] truncate text-muted">{r.preview}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  <a data-nav class="mt-1 inline-block text-xs text-primary hover:underline" href="/notus/requests?model={encodeURIComponent(model)}{server ? `&server=${server}` : ''}">All of this model's requests →</a>
{/if}
