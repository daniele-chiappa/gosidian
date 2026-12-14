/**
 * The client of the gosidian REST API, on fetch. It replaced axios, and the
 * first load is 17.5 KB gzip lighter for it:
 *
 *  1. Attach the Bearer token from the auth store to every outgoing
 *     request, so handlers don't repeat the header dance.
 *  2. Centralise 401 handling: clear the auth store and route the
 *     user back to /login with a `next=` query so the SPA can
 *     resume after re-auth. A session that ended is marked in the
 *     store for the login page, after the editors kept their drafts
 *     (BUG-142).
 *  3. Raise the password-change and TOTP-enrolment gates when the
 *     server answers 403 with their codes.
 *  4. Surface 412 ("etag mismatch") as a typed event the editor
 *     conflict dialog listens for. Other 4xx/5xx pass through as
 *     HttpError rejections — call sites decide whether to toast,
 *     retry, or render an error pane.
 *
 * The calls keep axios's shape: get/delete(url, config), post/put/patch(url,
 * body, config), an answer of { data, status, headers }, and the failed
 * answer as the error's `response`.
 *
 * The 401 handler imports the router when it redirects. The cycle that
 * import once broke (the router imported the stores that import this
 * client) is gone: the router imports the auth store alone.
 */
import { useAuthStore } from '@/stores/auth'
import { HttpError, isHttpError, type ApiResponse } from './httpError'
import { sawEventsSeq } from './eventsSeq'

export { HttpError, isHttpError, isCanceled, type ApiResponse } from './httpError'

export interface RequestConfig {
  /** The query, after the address: strings, numbers and booleans; an
   *  undefined or null value is left out. */
  params?: object
  headers?: Record<string, string>
  /** A successful answer read as bytes or as text; by default JSON when it
   *  parses, else its text. A failed one is always read the default way,
   *  for the server's message. */
  responseType?: 'json' | 'text' | 'blob' | 'arraybuffer'
  signal?: AbortSignal
  /** The statuses that resolve; the others reject (default 2xx). */
  validateStatus?: (status: number) => boolean
  /** The bytes of the body sent so far. The request goes by XMLHttpRequest,
   *  which tells them (fetch does not), and its answer is read as text. */
  onUploadProgress?: (e: { loaded: number; total: number }) => void
  /** The body of a DELETE. */
  data?: unknown
}

const BASE = '/api/v1'

function addressOf(url: string, params: RequestConfig['params']): string {
  let full = /^https?:\/\//.test(url) ? url : BASE + url
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params ?? {}) as [string, unknown][])
    if (v !== undefined && v !== null) q.append(k, String(v))
  const query = q.toString()
  if (query) full += (full.includes('?') ? '&' : '?') + query
  return full
}

/** The body as sent: bytes and files as they are, in the caller's type; a
 *  form in the browser's; any other value as JSON, a string too unless the
 *  caller names its type. */
function bodyOf(data: unknown, headers: Record<string, string>): BodyInit | undefined {
  if (data === undefined || data === null) return undefined
  const typeKey = Object.keys(headers).find((k) => k.toLowerCase() === 'content-type')
  if (data instanceof FormData) {
    // A form's type carries its boundary, which only the browser knows: a
    // type the caller gave (multipart/form-data) would go without it, and
    // the server refuses the form, as axios knew.
    if (typeKey) delete headers[typeKey]
    return data
  }
  if (
    data instanceof Blob ||
    data instanceof URLSearchParams ||
    data instanceof ArrayBuffer ||
    ArrayBuffer.isView(data)
  ) {
    return data as BodyInit
  }
  if (typeof data === 'string' && typeKey) return data
  if (!typeKey) headers['Content-Type'] = 'application/json'
  return JSON.stringify(data)
}

/** JSON when the text parses, else the text (empty stays empty). */
function parsed(text: string): unknown {
  if (!text.trim()) return text
  try {
    return JSON.parse(text)
  } catch {
    return text
  }
}

type BodyRead = 'text' | 'blob' | 'arraybuffer'

interface Answer {
  status: number
  headers: Record<string, string>
  read: (as: BodyRead) => Promise<unknown>
}

async function byFetch(
  method: string,
  url: string,
  headers: Record<string, string>,
  body: BodyInit | undefined,
  signal?: AbortSignal,
): Promise<Answer> {
  const res = await fetch(url, { method, headers, body, signal })
  return {
    status: res.status,
    headers: Object.fromEntries([...res.headers.entries()].map(([k, v]) => [k.toLowerCase(), v])),
    read: (as) =>
      as === 'blob' ? res.blob() : as === 'arraybuffer' ? res.arrayBuffer() : res.text(),
  }
}

function headersOf(raw: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of raw.trim().split(/[\r\n]+/)) {
    const i = line.indexOf(':')
    if (i > 0) out[line.slice(0, i).trim().toLowerCase()] = line.slice(i + 1).trim()
  }
  return out
}

function byXHR(
  method: string,
  url: string,
  headers: Record<string, string>,
  body: BodyInit | undefined,
  cfg: RequestConfig,
): Promise<Answer> {
  return new Promise((resolve, reject) => {
    const signal = cfg.signal
    if (signal?.aborted) return reject(new DOMException('canceled', 'AbortError'))
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    for (const [k, v] of Object.entries(headers)) xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => cfg.onUploadProgress?.({ loaded: e.loaded, total: e.total })
    xhr.onload = () =>
      resolve({
        status: xhr.status,
        headers: headersOf(xhr.getAllResponseHeaders()),
        read: async () => xhr.responseText,
      })
    xhr.onerror = () => reject(new TypeError('Network Error'))
    xhr.onabort = () => reject(new DOMException('canceled', 'AbortError'))
    signal?.addEventListener('abort', () => xhr.abort(), { once: true })
    xhr.send((body ?? null) as XMLHttpRequestBodyInit | null)
  })
}

const is2xx = (s: number) => s >= 200 && s < 300

/** Sends the request and reads its answer, and whether its status is accepted. */
async function send<T>(
  method: string,
  address: string,
  headers: Record<string, string>,
  body: BodyInit | undefined,
  cfg: RequestConfig,
): Promise<{ response: ApiResponse<T>; ok: boolean }> {
  const answer = cfg.onUploadProgress
    ? await byXHR(method, address, headers, body, cfg)
    : await byFetch(method, address, headers, body, cfg.signal)
  const ok = (cfg.validateStatus ?? is2xx)(answer.status)
  const as: BodyRead =
    ok && (cfg.responseType === 'blob' || cfg.responseType === 'arraybuffer')
      ? cfg.responseType
      : 'text'
  let data = await answer.read(as)
  if (as === 'text' && !(ok && cfg.responseType === 'text')) data = parsed(data as string)
  return { response: { data: data as T, status: answer.status, headers: answer.headers }, ok }
}

async function request<T>(
  method: string,
  url: string,
  data: unknown,
  cfg: RequestConfig = {},
): Promise<ApiResponse<T>> {
  const headers: Record<string, string> = {
    Accept: 'application/json, text/plain, */*',
    ...cfg.headers,
  }
  const auth = useAuthStore()
  if (auth.token) headers['Authorization'] = `Bearer ${auth.token}`
  const body = bodyOf(data, headers)
  const config = { method, url }
  let sent: { response: ApiResponse<T>; ok: boolean }
  try {
    sent = await send<T>(method, addressOf(url, cfg.params), headers, body, cfg)
  } catch (e) {
    if (cfg.signal?.aborted || (e instanceof DOMException && e.name === 'AbortError')) {
      throw new HttpError('canceled', undefined, 'ERR_CANCELED', config)
    }
    throw new HttpError('Network Error', undefined, 'ERR_NETWORK', config)
  }
  // How recent what the answer read is, for the event stream (BUG-168).
  sawEventsSeq(sent.response.headers['x-events-seq'])
  if (sent.ok) return sent.response
  const { status } = sent.response
  const err = new HttpError(
    `Request failed with status code ${status}`,
    sent.response,
    status >= 500 ? 'ERR_BAD_RESPONSE' : 'ERR_BAD_REQUEST',
    config,
  )
  await failed(err, status)
  throw err
}

/** The client: axios's calls, on fetch. `T` is what the caller expects the
 *  body to be; like axios, unchecked. */
/* eslint-disable @typescript-eslint/no-explicit-any */
const client = {
  get: <T = any>(url: string, cfg?: RequestConfig) => request<T>('GET', url, undefined, cfg),
  delete: <T = any>(url: string, cfg?: RequestConfig) => request<T>('DELETE', url, cfg?.data, cfg),
  post: <T = any>(url: string, data?: unknown, cfg?: RequestConfig) =>
    request<T>('POST', url, data, cfg),
  put: <T = any>(url: string, data?: unknown, cfg?: RequestConfig) =>
    request<T>('PUT', url, data, cfg),
  patch: <T = any>(url: string, data?: unknown, cfg?: RequestConfig) =>
    request<T>('PATCH', url, data, cfg),
}
/* eslint-enable @typescript-eslint/no-explicit-any */

/**
 * `note.concurrency-conflict` event payload. Emitted on PUT /notes
 * 412 responses so the editor's ConflictDialog (Phase 2bis) can pick
 * up the current_etag without re-fetching the note.
 */
export type ConcurrencyConflictDetail = {
  path: string
  current_etag: string
  current_size: number
  current_content_excerpt: string
}

const eventBus = new EventTarget()

/** Subscribe to a named API client event (today: concurrency conflict). */
export function onApiEvent(
  name: 'note.concurrency-conflict',
  handler: (detail: ConcurrencyConflictDetail) => void,
): () => void {
  const wrapped = (e: Event) => {
    const ce = e as CustomEvent<ConcurrencyConflictDetail>
    handler(ce.detail)
  }
  eventBus.addEventListener(name, wrapped)
  return () => eventBus.removeEventListener(name, wrapped)
}

/** Subscribe to the end of the session, told before the auth store is
 *  cleared: the account is still known (BUG-142). */
export function onSessionExpired(handler: () => void): () => void {
  eventBus.addEventListener('session.expired', handler)
  return () => eventBus.removeEventListener('session.expired', handler)
}

// The login page is on its way: the other requests that fail with the same
// session do not send the browser there again.
let toLogin = false

type ErrorBody = { error?: { code?: string; details?: Record<string, unknown> } } | undefined

/** What a failed answer does before its caller hears of it. */
/** Whether the server still runs open mode; true when it cannot tell. */
async function openModeOn(): Promise<boolean> {
  try {
    const res = await fetch(`${BASE}/version`, { headers: { Accept: 'application/json' } })
    if (!res.ok) return true
    return Boolean(((await res.json()) as { open_mode?: boolean }).open_mode)
  } catch {
    return true
  }
}

async function failed(err: HttpError, status: number): Promise<void> {
  const code = (err.response?.data as ErrorBody)?.error?.code

  if (status === 401) {
    const auth = useAuthStore()
    // A session that ended, not a request that never had one: the editors
    // keep their drafts while they still know the account.
    if (auth.token) {
      eventBus.dispatchEvent(new Event('session.expired'))
      auth.endSession()
    } else if (!auth.isAnonymous || !(await openModeOn())) auth.clear()
    // The open mode's guest asked for what needs an account (a client's
    // consent, the tokens): it goes to sign in and stays a guest, so the
    // way back leads to the notes it read, not to the login page again.
    // Unless the server no longer runs open mode: a guest no more.
    // Several requests fail together when a session ends: the first one
    // sends the browser to the login page, and the others must not wrap
    // that page's own address in a new next=, which lost the deep link
    // after the sign-in (S6-11).
    if (window.location.pathname !== '/login' && !toLogin) {
      toLogin = true
      try {
        const next = encodeURIComponent(window.location.pathname + window.location.search)
        // The router when it redirects (see the header).
        const { router } = await import('@/router')
        await router.push(`/login?next=${next}`)
      } finally {
        toLogin = false
      }
    }
    return
  }

  if (status === 403 && code === 'auth.password_change_required') {
    // The owner chose this account's password (IMP-063): every route but
    // the change is refused until the account sets its own.
    useAuthStore().requirePasswordChange()
  }

  if (status === 403 && code === 'auth.enrollment_required') {
    // The server gates every non-enrolment route until the user enrols a TOTP
    // secret (BUG-020). Raise the interstitial so the SPA mirrors the server
    // state even mid-session (e.g. the owner just made TOTP required).
    useAuthStore().requireEnrollment()
  }

  if (status === 412 && code === 'concurrency.etag_mismatch') {
    const details = (err.response?.data as ErrorBody)?.error?.details ?? {}
    const detail: ConcurrencyConflictDetail = {
      path: extractPath(err.config?.url),
      current_etag: String(details.current_etag ?? ''),
      current_size: Number(details.current_size ?? 0),
      current_content_excerpt: String(details.current_content_excerpt ?? ''),
    }
    eventBus.dispatchEvent(new CustomEvent('note.concurrency-conflict', { detail }))
  }
}

/**
 * True for the 412 that `note.concurrency-conflict` already announced, so a
 * caller can leave it to the conflict banner instead of an error pane.
 */
export function isConcurrencyConflict(e: unknown): boolean {
  if (!isHttpError(e)) return false
  const data = e.response?.data as { error?: { code?: string } } | undefined
  return e.response?.status === 412 && data?.error?.code === 'concurrency.etag_mismatch'
}

// Call sites pass URLs relative to /api/v1 (`/notes/…`); the absolute form
// is kept for requests built outside this client.
const NOTE_URL_PREFIXES = ['/notes/', '/api/v1/notes/']

function extractPath(url: string | undefined): string {
  if (!url) return ''
  const prefix = NOTE_URL_PREFIXES.find((p) => url.startsWith(p))
  return decodeURIComponent(prefix ? url.slice(prefix.length) : url)
}

export default client
