<script lang="ts">
  import { onMount } from 'svelte'
  import InfoTip from '../InfoTip.svelte'
  import { api } from '../servers.svelte'

  /** The server this section acts on. '' is this server. */
  let { server = '' }: { server?: string } = $props()

  interface State {
    supported: boolean
    enabled: boolean
  }

  let saved = $state<State | null>(null)
  let error = $state('')
  let busy = $state(false)

  async function call(init?: RequestInit) {
    try {
      const res = await fetch(api(server, '/notus/api/startup'), init)
      // Another server can run a version from before this setting.
      if (res.status === 404) throw new Error('Update notus-swap on that server to use this.')
      if (!res.ok) throw new Error(await res.text())
      saved = await res.json()
      error = ''
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  onMount(() => {
    call()
  })

  async function toggle() {
    if (!saved) return
    busy = true
    await call({ method: 'PUT', body: JSON.stringify({ enabled: !saved.enabled }) })
    busy = false
  }

  const on = $derived(!!saved?.supported && !!saved?.enabled)
</script>

<svelte:window onfocus={() => call()} />

<section id="startup" class="mb-4 scroll-mt-[calc(var(--bar-h)_+_14px)] rounded-lg border border-line bg-panel p-4">
  <h2 class="flex items-center gap-1.5 text-sm font-semibold">Startup<InfoTip
      text={"notus-swap starts when you sign in to Windows, and runs in the background. Its icon is in the notification area, by the clock.\n\nIt uses the settings it last ran with."}
    /></h2>

  {#if error}<div class="mt-2 text-[12.5px] text-err">{error}</div>{/if}

  {#if saved}
    <div class="mt-3 flex flex-wrap items-center gap-3 text-[12.5px]">
      <label class="flex items-center gap-2 {saved.supported ? 'cursor-pointer' : 'opacity-50'}">
        <button
          role="switch"
          aria-checked={on}
          aria-label="Start with Windows"
          class="relative h-5 w-9 flex-none rounded-full transition-colors {on ? 'bg-primary' : 'bg-line'}"
          disabled={!saved.supported || busy}
          onclick={toggle}
        >
          <span class="absolute top-0.5 left-0.5 size-4 rounded-full bg-text transition-transform {on ? 'translate-x-4' : ''}"></span>
        </button>
        Start with Windows
      </label>
    </div>
    {#if !saved.supported}<div class="mt-2 text-[12.5px] text-muted">Windows only.</div>{/if}
  {/if}
</section>
