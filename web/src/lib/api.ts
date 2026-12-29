// Types and calls for notus-swap's /notus/api/. Times are unix milliseconds.
import { api } from './serverPath'

export type State = 'in_flight' | 'done' | 'failed' | 'client_gone' | 'interrupted' | 'cancelled'

export interface Summary {
  id: number
  /**
   * The server the request is on, set by the page that loaded it: another
   * server's ID, or '' or missing for this server. IDs are only unique on
   * their own server.
   */
  server?: string
  started_at: number
  first_byte_at: number | null
  first_token_at: number | null
  finished_at: number | null
  method: string
  path: string
  model: string
  /** The model that answered, when `model` is an alias. Missing when it is `model` or isn't known yet. */
  model_id?: string
  streaming: boolean
  state: State
  status_code: number | null
  error: string | null
  prompt_tokens: number | null
  completion_tokens: number | null
  cached_tokens: number | null
  prompt_ms: number | null
  predicted_ms: number | null
  prompt_per_second: number | null
  predicted_per_second: number | null
  /** Tokens drafted by speculative decoding, and how many the model kept. Null when the server didn't say. */
  draft_n: number | null
  draft_accepted: number | null
  /** What the server reported about the request that its answer doesn't say. Only Strata gives it. */
  server_stats: ServerStats | null
  energy_j: number | null
  /** How long the request waited while the server worked on other requests. Null for older requests. */
  queued_ms: number | null
  /** How long the server worked on the request while it also worked on others. Null for older requests. */
  overlap_ms: number | null
  /** How many other requests it worked on in that time. Null for older requests. */
  overlap_n: number | null
  request_bytes: number
  response_bytes: number
  /** The start of the last user message. */
  preview: string
  /** The end of the last user message. Empty for older requests whose bodies were deleted first. */
  preview_end: string
  /** The start of the last message of any kind, such as a tool result. Empty like preview_end. */
  last_preview: string
  has_bodies: boolean
  finish_reason: string | null
  /** The model's context size per slot, when known. */
  n_ctx: number | null
  /** The server's build, from system_fingerprint, such as "b11146-7fe450e19". */
  build: string | null
  /** What is worth noticing about the request, or null when not worked out. */
  tags: Tag[] | null
  /** Kinds of issue found in the output, leaving out muted ones. */
  issues: string[]
  /** The request this one was sent again from, with the Retry button. */
  retry_of: number | null
  /** The client's address, from X-Forwarded-For behind a reverse proxy. Null for older requests. */
  client_ip: string | null
  /** The client's User-Agent header. Null for older requests. */
  user_agent: string | null
}

/** One thing worth noticing about a request. Only the fields that apply are set. */
export interface Tag {
  kind: string
  /** A count: tool calls, images, words of thinking, or cached tokens. */
  n?: number
  /** For cache_miss: the prompt's size. For tool_results: every tool result in the prompt. */
  of?: number
  /** What the request asked for, a schema name, or the path. */
  text?: string
  /** Tool calls, tool results (name, a tab, and the output), or image formats. */
  items?: string[]
  /** For thinking: how many output tokens were thinking. */
  tokens?: number
  /** Whether tokens is an estimate, made from the share of the output's text that is thinking. */
  est?: boolean
  /** For thinking: the start of the thinking text, cut to about 200 characters. */
  sample?: string
}

/** How far the server has got through a prompt, while it waits for the first token. */
export interface Progress {
  /** Prompt tokens done so far, cached ones included. Missing when the server gives only the prompt's size. */
  processed?: number
  /** Prompt tokens reused from the cache, when the server says. */
  cache?: number
  /** The prompt's full size, when the server says (Strata does, llama-server doesn't). */
  total?: number
  per_second?: number
}

/** capture.ServerStats: Strata's own numbers for one request. Fields it didn't give are missing. */
export interface ServerStats {
  /** The share of expert lookups found in VRAM; the rest were read from RAM. */
  expert_hit_rate?: number
  /** The share of expert work read over PCIe or done by another GPU. */
  pcie_share?: number
  /** Time to the first token on the server's own clock. */
  first_token_ms?: number
  /** How often the server restarted the thinking because it repeated itself. */
  thinking_restarts?: number
  /** The share of recent thinking words in passages seen three times, at the last check. */
  thinking_repeat?: number
  /** Expert data read from disk, in MB. */
  disk_mb?: number
  /** Every expert had a VRAM slot. Strata gives no hit rate then, so notus-swap sets it to 1 and the PCIe share to 0. */
  all_in_vram?: boolean
}

/** The numbers behind an issue. Only the fields that apply are set. */
export interface IssueNumbers {
  cause?: string
  prompt?: number
  output?: number
  limit?: number
  server_limit?: number
  n_ctx?: number
  slots?: number
  room?: number
  message?: string
  /** For thinking_loop: how often the thinking was restarted, and the share of it that repeated. */
  restarts?: number
  repeat?: number
}

export interface Issue {
  kind: string
  level: 'warning' | 'info'
  detail: IssueNumbers
  muted: boolean
}

export interface ToolCall {
  id?: string
  name: string
  arguments: string
}

export interface Parsed {
  content: string
  reasoning: string
  tool_calls: ToolCall[]
  finish_reason?: string
}

export interface Detail extends Summary {
  request: unknown
  response_raw: string
  response: Parsed
  truncated: boolean
  live: boolean
  chunks?: number
  issue_details: Issue[]
}

export interface Start {
  id: number
  started_at: number
  method: string
  path: string
  model: string
  /** The model that answered, which `model` may name by an alias. Missing while it isn't known. */
  model_id?: string
  streaming: boolean
  preview: string
  preview_end: string
  last_preview: string
  request_bytes: number
  /** The tags known from the request alone. */
  tags: Tag[]
  retry_of?: number
  client_ip?: string
  user_agent?: string
}

export interface Flight {
  start: Start
  output: Parsed
  chunks: number
  /** How many of the chunks carried thinking. */
  reasoning_chunks?: number
  first_token_at?: number
  progress?: Progress
}

export type LiveEvent =
  | { type: 'hello'; in_flight: Flight[] }
  | { type: 'start'; id: number; start: Start; at: number }
  | { type: 'delta'; id: number; content?: string; reasoning?: string; chunks: number; reasoning_chunks?: number; tools?: string[]; at: number }
  | { type: 'progress'; id: number; progress: Progress; at: number }
  | { type: 'finish'; id: number; at: number }
  /** A finished request's energy, time queued and overlap were worked out again. */
  | { type: 'settled'; id: number; at: number }

export interface ListFilter {
  q?: string
  model?: string
  state?: string
  /** An issue kind, or "any". */
  issue?: string
  /** Only requests started at or after this time, in unix ms. */
  since?: number
  /**
   * '0' leaves out the models hidden on the server that answers. 'auto' does
   * so only while its own "Show hidden models" is off.
   */
  hidden?: '0' | 'auto'
}

async function getJSON<T>(url: string): Promise<T> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`)
  return res.json()
}

type RequestList = { requests: Summary[]; models?: string[] }

function listURL(f: ListFilter, before?: number, limit = 100, server = '') {
  const p = new URLSearchParams()
  if (f.q) p.set('q', f.q)
  if (f.model) p.set('model', f.model)
  if (f.state) p.set('state', f.state)
  if (f.issue) p.set('issue', f.issue)
  if (f.since) p.set('since', String(f.since))
  if (f.hidden) p.set('hidden', f.hidden)
  if (before) p.set('before', String(before))
  p.set('limit', String(limit))
  return api(server, `/notus/api/requests?${p}`)
}

// Started by prefetchRequests, and used once by the first listRequests that
// asks for the same list within 10 s.
let early: { url: string; at: number; list: Promise<RequestList> } | null = null

/**
 * Starts loading the Requests page's first list while the privacy settings
 * are still loading. With `hidden: 'auto'`, the server decides whether hidden
 * models are left out.
 */
export function prefetchRequests(f: ListFilter, limit?: number) {
  const url = listURL(f, undefined, limit)
  const list = getJSON<RequestList>(url)
  list.catch(() => {}) // the page sees the error when it takes this
  early = { url, at: Date.now(), list }
}

/** One server's requests. '' is this server. */
export function listRequests(f: ListFilter, before?: number, limit = 100, server = '') {
  const url = listURL(f, before, limit, server)
  const e = early
  early = null
  if ((e?.url === url || e?.url === listURL({ ...f, hidden: 'auto' }, before, limit, server)) && Date.now() - e.at <= 10_000) return e.list
  return getJSON<RequestList>(url)
}

/** One model changing state in llama-swap. load_ms is set on the change to "ready" that ends a load. */
export interface ModelEvent {
  at: number
  model: string
  from: string
  to: string
  load_ms?: number
  /** Set on the steps of a load notus-swap started itself. */
  auto?: boolean
}

/** One server's model state changes from a time until now, oldest first. */
export function listModelEvents(since: number, server = '') {
  return getJSON<ModelEvent[]>(api(server, `/notus/api/model-events?since=${Math.floor(since)}`))
}

export function getRequest(id: number, server = '') {
  return getJSON<Detail>(api(server, `/notus/api/requests/${id}`))
}

/**
 * One request's row, without its bodies. A server older than this option
 * sends the whole detail, so the caller still drops the detail's fields.
 */
export function getRequestSummary(id: number, server = '') {
  return getJSON<Detail>(api(server, `/notus/api/requests/${id}?summary=1`))
}

async function post(url: string) {
  const res = await fetch(url, { method: 'POST' })
  if (!res.ok) throw new Error((await res.text()).trim() || `${res.status}`)
  return res
}

/** Ends a request in flight. Its client gets an error, or a stream that stops. */
export async function cancelRequest(id: number, server = '') {
  await post(api(server, `/notus/api/requests/${id}/cancel`))
}

/** Sends a finished request's stored body again, and returns the new request's ID. */
export async function retryRequest(id: number, server = ''): Promise<number> {
  const res = await post(api(server, `/notus/api/requests/${id}/retry`))
  return (await res.json()).id
}

/**
 * The ID of the model that answered a request. A request names its model as
 * the client sent it, which may be an alias, and an alias can move to another
 * model later.
 */
export const servedModel = (r: { model: string; model_id?: string }): string => r.model_id || r.model

/** A request row made from a live "start" event, before the store has more. */
export function summaryFromStart(s: Start): Summary {
  return {
    ...s,
    first_byte_at: null,
    first_token_at: null,
    finished_at: null,
    state: 'in_flight',
    status_code: null,
    error: null,
    prompt_tokens: null,
    completion_tokens: null,
    cached_tokens: null,
    prompt_ms: null,
    predicted_ms: null,
    prompt_per_second: null,
    predicted_per_second: null,
    draft_n: null,
    draft_accepted: null,
    server_stats: null,
    energy_j: null,
    queued_ms: null,
    overlap_ms: null,
    overlap_n: null,
    response_bytes: 0,
    has_bodies: true,
    finish_reason: null,
    n_ctx: null,
    build: null,
    issues: [],
    retry_of: s.retry_of ?? null,
    client_ip: s.client_ip ?? null,
    user_agent: s.user_agent ?? null,
  }
}
