<script lang="ts">
  import { fixed } from '../format'
  import MarkPicker from '../MarkPicker.svelte'
  import ModelMark from '../ModelMark.svelte'
  import PromptCache from './PromptCache.svelte'
  import { modelShow } from '../modelNames.svelte'
  import { modelView } from '../servers.svelte'
  import type { RunningModel } from '../status.svelte'
  import { capWords, engineTitle, engineWords, type ModelProps } from './caps'

  // What is known about a model: its other names, context size, what it can
  // do, Strata's engine settings, and its colour and shape. known is its
  // entry in llama-swap's config, when it is still there. server is the one
  // that runs the model, '' for this one.
  let { model, server = '', known, props }: { model: string; server?: string; known?: RunningModel; props?: ModelProps } = $props()
  const caps = $derived(props?.caps ? capWords(props.caps) : null)
  let picking = $state(false)
</script>

{#if known && (known.aliases?.length || known.description || known.name)}
  <div class="py-1 text-xs text-muted">
    {#if known.name && known.name !== model}<span>{#if modelShow.show === 'name'}ID <code class="text-text">{model}</code>{:else}Name <span class="text-text">{known.name}</span>{/if}. </span>{/if}
    {#if known.aliases?.length}<span>Aliases: {known.aliases.join(', ')}. </span>{/if}
    {#if known.description}<em>{known.description}</em>{/if}
  </div>
{/if}

<!-- Context size and capabilities. llama-swap's number is the configured size; llama-server's is what one request can use. -->
<div class="py-1 text-xs text-muted">
  {#if known?.context_length && props?.n_ctx === known.context_length}
    <span>Context: <span class="text-text">{fixed(known.context_length)}</span> tokens, with {fixed(props.slots)} {props.slots === 1 ? 'slot' : 'slots'}. </span>
  {:else}
    {#if known?.context_length}<span>Context: <span class="text-text">{fixed(known.context_length)}</span> tokens. </span>{/if}
    {#if props}<span>Each request can use up to <span class="text-text">{fixed(props.n_ctx)}</span> tokens, with {fixed(props.slots)} {props.slots === 1 ? 'slot' : 'slots'}. </span>{/if}
  {/if}
  {#if caps}
    {#if caps.yes.length}<span>Supports <span class="text-text">{caps.yes.join(', ')}</span>. </span>{/if}
    {#if caps.no.length}<span>Doesn't support {caps.no.join(', ')}.</span>{/if}
  {:else}
    <span class="text-dim">Capabilities are read from llama-server when the model next loads.</span>
  {/if}
</div>
{#if props?.engine}
  <div class="py-1 text-xs text-muted" title={engineTitle(props.engine)}>
    Strata engine{props.build ? ` ${props.build.replace(/^Strata\s*/, '')}` : ''}: <span class="text-text">{engineWords(props.engine).join(', ')}</span>.
  </div>
  <PromptCache {model} {server} ready={known?.state === 'ready'} />
{/if}

<!-- The model's dot opens its colour and shape picker. -->
<div class="mb-2 py-1 text-xs text-muted">
  <div class="flex items-center gap-[2px]">
    Colour and shape
    <button
      class="grid size-[17px] translate-y-px place-items-center rounded border {picking ? 'border-primary' : 'border-transparent hover:border-line'}"
      title="Choose colour and shape"
      aria-expanded={picking}
      onclick={() => (picking = !picking)}
    >
      <ModelMark {model} color={modelView(server).color(model)} shape={modelView(server).shape(model)} />
    </button>
  </div>
  {#if picking}<div class="mt-1.5"><MarkPicker {model} {server} /></div>{/if}
</div>
