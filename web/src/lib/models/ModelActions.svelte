<script lang="ts">
  import { untrack } from 'svelte'
  import { api } from '../serverPath'
  import { modelView } from '../servers.svelte'

  // A model's Load or Unload button, then Restart. Each takes two clicks:
  // the first turns the button into "Click to confirm …", and the second
  // acts. The button goes back after 5 s, or on a click anywhere else.
  // server is the one that runs the model, '' for this one. state is the
  // model's state in llama-swap, and up whether llama-swap answers.
  // onerror gets the message when an action fails.
  let {
    model,
    server = '',
    state: modelState,
    up,
    onerror,
  }: { model: string; server?: string; state: string; up: boolean; onerror?: (message: string) => void } = $props()

  type Action = 'load' | 'unload' | 'restart'

  // A button stays disabled until the model's state changes, so it can't be
  // pressed twice while llama-swap acts on it. A restart waits for ready, as
  // it passes through stopping and stopped on the way.
  let busy = $state<Action | null>(null)
  let last = untrack(() => modelState)
  $effect(() => {
    const s = modelState
    if (s === last) return
    last = s
    if (untrack(() => busy) && (untrack(() => busy) !== 'restart' || s === 'ready')) busy = null
  })

  async function act(action: Action) {
    busy = action
    onerror?.('')
    try {
      const res = await fetch(api(server, `/notus/api/models/${encodeURIComponent(model)}/${action}`), { method: 'POST' })
      if (!res.ok) throw new Error((await res.text()).trim() || res.statusText)
    } catch (e) {
      onerror?.(`Couldn't ${action} ${modelView(server).label(model)}: ${e instanceof Error ? e.message : e}`)
      busy = null
    }
    // Give up waiting for a state change. A restart includes a load, which can take minutes.
    setTimeout(() => busy === action && (busy = null), action === 'restart' ? 300_000 : 30_000)
  }

  let armed = $state<Action | null>(null)
  let disarm: ReturnType<typeof setTimeout> | undefined
  function confirmed(action: Action) {
    clearTimeout(disarm)
    if (armed === action) {
      armed = null
      return true
    }
    armed = action
    disarm = setTimeout(() => (armed = null), 5000)
    return false
  }
  let box = $state<HTMLElement>()
  function windowClick(e: MouseEvent) {
    if (armed && !box?.contains(e.target as Node)) armed = null
  }

  const doing = { load: 'Loading…', unload: 'Unloading…', restart: 'Restarting…' }
  const label = { load: 'Load', unload: 'Unload', restart: 'Restart' }
  // The same height as the Models page's tab buttons beside them.
  const cls = 'inline-flex h-[20px] items-center rounded border border-line bg-panel2 px-2 text-[11.5px] hover:border-primary disabled:opacity-50 disabled:hover:border-line'
  const armedCls = 'border-warn! bg-warn/10 text-warn'
</script>

<svelte:window onclick={windowClick} />

<span bind:this={box} class="contents">
  {#if modelState === 'stopped'}
    {@render button('load', !!busy || !up)}
  {:else}
    {@render button('unload', !!busy || modelState === 'stopping')}
  {/if}
  {@render button('restart', !!busy || !up || modelState !== 'ready', modelState === 'ready' ? 'Unload the model and load it again' : 'Only a loaded model can be restarted')}
</span>

{#snippet button(action: Action, disabled: boolean, title?: string)}
  <button
    class="{cls} {armed === action ? armedCls : ''}"
    {disabled}
    {title}
    onclick={(e) => (e.stopPropagation(), confirmed(action) && act(action))}
    >{busy === action ? doing[action] : armed === action ? `Click to confirm ${action}` : label[action]}</button
  >
{/snippet}
