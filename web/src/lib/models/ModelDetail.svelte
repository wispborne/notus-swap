<script lang="ts">
  import LogPanel from '../logs/LogPanel.svelte'
  import { modelView } from '../servers.svelte'
  import type { RunningModel } from '../status.svelte'
  import type { ModelProps } from './caps'
  import LoadsList from './LoadsList.svelte'
  import ModelInfo from './ModelInfo.svelte'
  import RecentRequests from './RecentRequests.svelte'
  import SpeedTab from './SpeedTab.svelte'
  import type { DetailTab } from './tabs'

  // The quick look under a model's row on the Models page. The model's own
  // page shows the same parts at full width.
  // The parent owns the tab: the buttons on its row's second line pick it.
  // server is the one that runs the model, '' for this one.
  let {
    model,
    server = '',
    known,
    props,
    picked = $bindable('log'),
  }: { model: string; server?: string; known?: RunningModel; props?: ModelProps; picked?: DetailTab } = $props()

  // A model no longer in the config has no log to show.
  const tab = $derived(picked === 'log' && !known ? 'requests' : picked)
</script>

<!-- Indented to line up with the name and buttons of the model's row. -->
<div class="border-t border-line-soft bg-surface pt-2 pr-3 pb-3 pl-[32px]">
  <ModelInfo {model} {server} {known} {props} />

  {#if tab === 'log' && known}
    <div class="h-[380px]">
      <LogPanel source="model:{model}" id="model" {server}>
        {#snippet title()}<span class="text-xs font-semibold">{modelView(server).label(model)}'s output</span>{/snippet}
      </LogPanel>
    </div>
    <p class="mt-1 text-[11px] text-dim">llama-swap keeps the newest 100 KB of each model's output. This log is empty until the model runs after llama-swap starts.</p>
  {:else if tab === 'loads'}
    <LoadsList {model} {server} />
  {:else if tab === 'builds'}
    <SpeedTab {model} {server} />
  {:else if tab === 'requests'}
    <RecentRequests {model} {server} />
  {/if}
</div>
