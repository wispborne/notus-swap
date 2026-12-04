<script lang="ts">
  import { C } from './charts'
  import { align, filled, latest, type DashboardData, type Field } from './data'
  import { zoom } from './zoom.svelte'

  // One row per GPU: its latest utilisation, VRAM, power, temperature and fan
  // speed, each with a small chart of the range. Fan speed and VRAM
  // temperature come from llama-swap, which reads GPUs only while a model is
  // loaded.
  let { data }: { data: DashboardData } = $props()

  const a = $derived(align(data.series))
  const GB = 1024 ** 3
  const series = (source: string, f: Field) => filled(a.xs, a.values(source, f), data.bucket_s)
  const rows = $derived(
    data.cards.map((c) => {
      const s = (f: Field) => series(c.source, f)
      const r = { busy: s('busy'), vram: s('vram_used'), watts: s('watts'), temp: s('temp_c'), memTemp: s('mem_temp_c'), fan: s('fan') }
      const total = latest(a.values(c.source, 'vram_total'))
      return { card: c, ...r, vramTotal: total }
    }),
  )

  // The window the other charts show, so these follow the zoom.
  const span = $derived(zoom.span ? [zoom.span[0] / 1000, zoom.span[1] / 1000] : [data.from / 1000, data.to / 1000])

  // An SVG path for one series, scaled to a 100 by 20 box between 0 and max.
  // A gap breaks the line.
  function path(vals: (number | null)[], max: number) {
    const [x0, x1] = span
    const w = x1 - x0 || 1
    let d = ''
    let pen = false
    for (let i = 0; i < a.xs.length; i++) {
      const v = vals[i]
      const t = a.xs[i]
      if (v == null || t < x0 || t > x1) {
        pen = false
        continue
      }
      const x = (((t - x0) / w) * 100).toFixed(2)
      const y = (20 - (Math.min(v, max) / max) * 19).toFixed(2)
      d += `${pen ? 'L' : 'M'}${x} ${y}`
      pen = true
    }
    return d
  }

  type Col = { title: string; color: string; tip?: string }
  const COLS: Col[] = [
    { title: 'Utilisation %', color: C.util },
    { title: 'VRAM', color: C.vram },
    { title: 'Power W', color: C.power },
    { title: 'Temp °C', color: C.temp, tip: 'Hotspot, then VRAM when the card reports it' },
    { title: 'Fan %', color: C.fan },
  ]
  // The value now: the newest bucket. A reading that stopped, such as the
  // fan while no model is loaded, shows "–" rather than its last value.
  const now = (v: (number | null)[]) => v[v.length - 1] ?? null
  const r0 = (v: number | null) => (v == null ? '–' : `${Math.round(v)}`)
</script>

{#snippet spark(vals: (number | null)[], max: number, color: string, dashed?: (number | null)[])}
  <svg class="block h-[22px] w-full" viewBox="0 0 100 20" preserveAspectRatio="none" aria-hidden="true">
    <path d={path(vals, max)} fill="none" stroke={color} stroke-width="1.5" vector-effect="non-scaling-stroke" />
    {#if dashed}<path d={path(dashed, max)} fill="none" stroke={color} stroke-width="1" stroke-dasharray="3 2" opacity="0.7" vector-effect="non-scaling-stroke" />{/if}
  </svg>
{/snippet}

<div class="h-full overflow-auto">
  <div class="grid min-w-[560px] grid-cols-[minmax(110px,1.2fr)_repeat(5,minmax(70px,1fr))] gap-x-3 text-[11px]">
    <div></div>
    {#each COLS as c}<div class="truncate pb-1 text-muted" title={c.tip}>{c.title}</div>{/each}
    {#each rows as r (r.card.source)}
      <div class="min-w-0 border-t border-line py-1">
        <div class="truncate font-semibold text-text" title={r.card.name}>{r.card.card}</div>
        <div class="truncate text-dim" title={r.card.name}>{r.card.name ?? ''}{r.card.integrated ? ' (built-in)' : ''}</div>
      </div>
      <div class="min-w-0 border-t border-line py-1">
        <div class="num"><span class="font-semibold text-text">{r0(now(r.busy))}</span></div>
        {@render spark(r.busy, 100, COLS[0].color)}
      </div>
      <div class="min-w-0 border-t border-line py-1">
        <div class="num">
          <span class="font-semibold text-text">{now(r.vram) == null ? '–' : (now(r.vram)! / GB).toFixed(1)}</span>{#if r.vramTotal}<span class="text-muted"> / {Math.round(r.vramTotal / GB)} GB</span>{/if}
        </div>
        {@render spark(r.vram, r.vramTotal || Math.max(1, ...r.vram.map((v) => v ?? 0)), COLS[1].color)}
      </div>
      <div class="min-w-0 border-t border-line py-1">
        <div class="num"><span class="font-semibold text-text">{r0(now(r.watts))}</span></div>
        {@render spark(r.watts, Math.max(1, ...r.watts.map((v) => v ?? 0)), COLS[2].color)}
      </div>
      <div class="min-w-0 border-t border-line py-1">
        <div class="num">
          <span class="font-semibold text-text">{r0(now(r.temp))}</span>{#if now(r.memTemp) != null}<span class="text-muted"> / {r0(now(r.memTemp))}</span>{/if}
        </div>
        {@render spark(r.temp, 110, COLS[3].color, r.memTemp.some((v) => v != null) ? r.memTemp : undefined)}
      </div>
      <div class="min-w-0 border-t border-line py-1">
        <div class="num" title={now(r.fan) == null ? 'llama-swap reads fan speed only while a model is loaded.' : ''}>
          <span class="font-semibold text-text">{r0(now(r.fan))}</span>
        </div>
        {@render spark(r.fan, 100, COLS[4].color)}
      </div>
    {/each}
  </div>
</div>
