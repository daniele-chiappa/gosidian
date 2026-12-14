/**
 * useSSE — singleton EventSource bound to /api/v1/events: opened with a
 * session, closed at its end or for a new one, reopened after the browser
 * gives up, with a `resync` to every topic after a gap (see onopen). Its
 * first open asks for the events since the page's first answers.
 *
 * Usage from a Vue component:
 *
 *   import { useSSE } from '@/composables/useSSE'
 *   const sse = useSSE()
 *   sse.on('tree', () => treeStore.refresh())
 *   sse.on('note', (payload) => editor.handleExternalUpdate(payload))
 *
 * The composable is idempotent: calling useSSE() many times returns
 * the same shared connection, so a tree-store consumer and an
 * editor consumer don't open two parallel sockets. The browser's tabs of
 * a session share one too: one tab holds it and passes its events on
 * (see channel).
 */
import { effectScope, ref, onScopeDispose, watch, type EffectScope } from 'vue'
import { useAuthStore } from '@/stores/auth'
import client from '@/api/client'
import { forgetEventsSeq, oldestEventsSeq } from '@/api/eventsSeq'

export type SSETopic = 'tree' | 'note' | 'sidebar' | 'audit' | 'insight' | 'job'

// ALL_TOPICS is the full known topic set. The singleton subscribes to all of
// them so any consumer's .on() works regardless of which component opened the
// connection first (the Sidebar opens it for 'tree', but the owner insights
// badge still needs 'insight').
const ALL_TOPICS: SSETopic[] = ['tree', 'note', 'sidebar', 'audit', 'insight', 'job']

export interface SSEPayload {
  action?: string
  path?: string
  etag?: string
  source?: string
  [key: string]: unknown
}

type Listener = (payload: SSEPayload) => void

let sharedSource: EventSource | null = null
let sharedToken = ''
// Reopening after the browser gave up (see es.onerror): the delay grows
// from RETRY_MIN_MS to RETRY_MAX_MS and resets once a connection opens.
const RETRY_MIN_MS = 2000
const RETRY_MAX_MS = 30000
let retryDelay = 0
let retryTimer: ReturnType<typeof setTimeout> | null = null
const listeners = new Map<SSETopic, Set<Listener>>()
const status = ref<'idle' | 'connecting' | 'open' | 'closed' | 'error'>('idle')
// A connection has been open in this session: the next open is a
// reconnect, after which every topic gets a `resync` (see onopen).
let opened = false
// Watches the session token: no token, no stream (see watchToken).
let tokenScope: EffectScope | null = null

// One stream for the browser's tabs of a session. Each tab held one, and a
// browser opens six connections to an address over HTTP/1.1: with five
// tabs open the sixth stayed blank, its requests waiting behind the
// streams. The tabs agree on a BroadcastChannel which one holds the
// EventSource (Web Locks would, but only in a secure context, and the
// plain-HTTP addresses are where the limit is): a tab asks, and leads when
// no tab answers in CLAIM_MS; the leader passes every event and its state
// on. A leader that closes says so (bye), one that stops answering is
// replaced when a visible tab asks again (at once, then every ALIVE_MS);
// two tabs that lead at once settle on the later lead (its time, then its
// id). A new leader's stream tells every tab to resync. Without
// BroadcastChannel each tab opens its own.
const CLAIM_MS = 250
const ALIVE_MS = 30_000
const tabId =
  typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
let channel: BroadcastChannel | null = null
let leader = false
let leadAt = 0
// The tab this one follows (itself when it leads), and when it took the lead.
let leaderId: string | null = null
let leaderAt = 0
let claimTimer: ReturnType<typeof setTimeout> | null = null
let aliveTimer: ReturnType<typeof setInterval> | null = null
let pageHooked = false

type StreamStatus = (typeof status)['value']
type Relay =
  | { kind: 'event'; from: string; topic: SSETopic; data: string }
  | { kind: 'status'; from: string; at: number; status: StreamStatus; refused?: boolean }
  | { kind: 'lead'; from: string; at: number }
  | { kind: 'ask'; from: string }
  | { kind: 'bye'; from: string }

function post(msg: Relay) {
  channel?.postMessage(msg)
}

/** A short name for a session, the channel's: tabs of another session (a
 *  sign-in elsewhere) share nothing with these. */
function sessionName(token: string): string {
  let h = 0x811c9dc5
  for (let i = 0; i < token.length; i++) {
    h ^= token.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return `gosidian-events-${(h >>> 0).toString(16)}`
}

function dispatch(topic: SSETopic, raw: string) {
  let payload: SSEPayload = {}
  try {
    payload = JSON.parse(raw) as SSEPayload
  } catch {
    payload = { raw } as SSEPayload
  }
  const subs = listeners.get(topic)
  if (!subs) return
  for (const fn of subs) {
    try {
      fn(payload)
    } catch (err) {
      // Surface to console once; never let one bad listener kill
      // the bus for the others.
      console.error('useSSE listener error for', topic, err)
    }
  }
}

/** An event of the stream, to this tab and to the others. */
function emit(topic: SSETopic, raw: string) {
  dispatch(topic, raw)
  if (leader) post({ kind: 'event', from: tabId, topic, data: raw })
}

function setStatus(s: StreamStatus, refused = false) {
  status.value = s
  if (leader) post({ kind: 'status', from: tabId, at: leadAt, status: s, refused })
}

/** Whether the lead of (at, id) is later than the other's: the later wins. */
function later(at: number, id: string, otherAt: number, otherId: string): boolean {
  return at > otherAt || (at === otherAt && id > otherId)
}

/** Another tab leads (it says so, or sends its state): whether this tab
 *  now follows it. A leader yields to a later lead, and answers an earlier
 *  one with its own; a follower keeps to the latest lead it knows. */
function seeLeader(from: string, at: number): boolean {
  if (leader) {
    if (!later(at, from, leadAt, tabId)) {
      post({ kind: 'lead', from: tabId, at: leadAt })
      return false
    }
    closeStream()
  } else if (leaderId !== from && leaderId !== null && !later(at, from, leaderAt, leaderId)) {
    return false
  }
  leaderId = from
  leaderAt = at
  if (claimTimer) {
    clearTimeout(claimTimer)
    claimTimer = null
  }
  return true
}

/** What the other tabs of the session say. */
function onRelay(msg: Relay) {
  switch (msg.kind) {
    case 'ask':
      if (leader) post({ kind: 'status', from: tabId, at: leadAt, status: status.value })
      break
    case 'lead':
      seeLeader(msg.from, msg.at)
      break
    case 'status':
      // A stream was open: if this tab takes it over, its first open is
      // a reconnect (see onopen).
      if (msg.status === 'open') opened = true
      if (!seeLeader(msg.from, msg.at)) break
      status.value = msg.status
      // The stream refused: a session revoked ends here too (checkSession).
      if (msg.refused) void checkSession()
      break
    case 'event':
      // Before it knows which tab leads, a tab takes any leader's events:
      // they are the ones its first reads may have missed (BUG-168).
      if (!leader && (msg.from === leaderId || leaderId === null)) dispatch(msg.topic, msg.data)
      break
    case 'bye':
      if (msg.from === leaderId) {
        leaderId = null
        leaderAt = 0
        // A little apart, so that the tabs left rarely lead together.
        seek(Math.random() * 100)
      }
      break
  }
}

/** Asks for the tab that leads, after delay, and leads when none answers. */
function seek(delay = 0) {
  if (!channel || leader || claimTimer) return
  const token = sharedToken
  claimTimer = setTimeout(() => {
    post({ kind: 'ask', from: tabId })
    claimTimer = setTimeout(() => {
      claimTimer = null
      if (channel && !leader && sharedToken === token) lead(token)
    }, CLAIM_MS)
  }, delay)
}

function lead(token: string) {
  leader = true
  leadAt = Date.now()
  leaderId = tabId
  leaderAt = leadAt
  post({ kind: 'lead', from: tabId, at: leadAt })
  openStream(token)
}

/** The tab is shown again, hidden, or back from the back-forward cache. */
function hookPage() {
  if (pageHooked || typeof window === 'undefined' || typeof document === 'undefined') return
  pageHooked = true
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') seek()
  })
  window.addEventListener('pagehide', () => {
    if (!leader) return
    post({ kind: 'bye', from: tabId })
    closeStream()
    leaderId = null
  })
  window.addEventListener('pageshow', (e) => {
    if (e.persisted) seek()
  })
}

function connect(token: string) {
  if (sharedToken === token && (sharedSource || channel || retryTimer)) return
  leave()
  sharedToken = token
  status.value = 'connecting'
  if (typeof BroadcastChannel === 'undefined') {
    openStream(token)
    return
  }
  const ch = new BroadcastChannel(sessionName(token))
  ch.onmessage = (e: MessageEvent<Relay>) => {
    if (channel === ch) onRelay(e.data)
  }
  channel = ch
  hookPage()
  aliveTimer = setInterval(() => {
    if (!leader && document.visibilityState === 'visible') seek()
  }, ALIVE_MS)
  seek()
}

function openStream(token: string) {
  setStatus('connecting')
  // The session rides on the HttpOnly gosidian_events cookie the server set
  // at login, never on the URL, which proxy access logs keep (IMP-090);
  // the token only tells a change of session apart.
  const params = new URLSearchParams()
  // Subscribe to the full known topic set so every consumer's .on() is
  // served by the single shared connection.
  params.set('topics', ALL_TOPICS.join(','))
  // The page read its first answers before its stream, a third of a second
  // earlier when it asked the other tabs first: the server sends the events
  // after the oldest of them, or a resync when it no longer holds them all
  // (BUG-168).
  const since = opened ? undefined : oldestEventsSeq()
  if (since !== undefined) params.set('since', String(since))
  const url = `/api/v1/events?${params.toString()}`
  const es = new EventSource(url)
  sharedSource = es

  es.onopen = () => {
    setStatus('open')
    retryDelay = 0
    // Past the first open the hub replays nothing: what happened while the
    // stream was down never arrives. Each topic's listeners get a `resync`
    // and reload what they show, as the server's contract expects; nothing
    // did, and the tree, the access and the open notes stayed as they
    // were before the gap (BUG-117, S7-8). The other tabs too: a stream
    // taken over from a tab that closed is such a gap for all of them.
    if (opened) resync()
    else forgetEventsSeq()
    opened = true
  }
  es.onerror = () => {
    // After a network error the browser reconnects by itself. Any
    // non-200 answer instead closes the EventSource for good: a proxy
    // 502 during a restart, the server's 503 when a start outlasts the
    // time it holds event streams.
    // Reopen it ourselves then, with a growing delay, as long as it is
    // still the current connection.
    if (es.readyState !== EventSource.CLOSED || sharedSource !== es) {
      setStatus('error')
      return
    }
    setStatus('error', true)
    sharedSource = null
    // A session revoked or ended is refused the same way, and the stream
    // asked again every 30 s for good, the tab still showing the account's
    // notes: an ordinary request lets the client's 401 end the session,
    // and the stream with it (watchToken).
    void checkSession()
    retryDelay = Math.min(retryDelay ? retryDelay * 2 : RETRY_MIN_MS, RETRY_MAX_MS)
    const tok = token
    retryTimer = setTimeout(() => {
      retryTimer = null
      if (!sharedSource && sharedToken === tok && (leader || !channel)) openStream(tok)
    }, retryDelay)
  }
  // Wire each topic explicitly. The default `message` handler isn't
  // useful because we always send named events from the server.
  for (const topic of ALL_TOPICS) {
    es.addEventListener(topic, (e) => {
      const data = (e as MessageEvent).data ?? ''
      emit(topic, String(data))
    })
  }
  // The events since `since` were more than the server holds.
  es.addEventListener('resync', resync)
}

/** Asks the server whether the session is still there: the client's 401
 *  handling does the rest. */
async function checkSession() {
  try {
    await client.get('/me')
  } catch {
    /* a 401 ended the session; anything else, the retry tells */
  }
}

/** Tells every topic's listeners, in every tab, that events may have
 *  been missed. */
function resync() {
  for (const topic of ALL_TOPICS) emit(topic, JSON.stringify({ action: 'resync' }))
}

// The stream closes when the session goes (a sign-out, a 401 that cleared
// the token): it stayed open, on a session the server had revoked, until
// the page was left (BUG-117, S7-8). A new token reopens it.
function watchToken(auth: ReturnType<typeof useAuthStore>) {
  if (tokenScope) return
  tokenScope = effectScope(true)
  tokenScope.run(() =>
    watch(
      () => auth.token,
      (token) => {
        if (!token) disconnect()
        else if (sharedToken && token !== sharedToken) connect(token)
      },
    ),
  )
}

/** Closes this tab's stream, the retry with it; it no longer leads. */
function closeStream() {
  leader = false
  if (retryTimer) {
    clearTimeout(retryTimer)
    retryTimer = null
  }
  retryDelay = 0
  if (sharedSource) {
    sharedSource.close()
    sharedSource = null
  }
}

/** Leaves the session's stream: closes it, telling the other tabs, or
 *  stops following it. */
function leave() {
  if (leader) post({ kind: 'bye', from: tabId })
  closeStream()
  if (claimTimer) {
    clearTimeout(claimTimer)
    claimTimer = null
  }
  if (aliveTimer) {
    clearInterval(aliveTimer)
    aliveTimer = null
  }
  channel?.close()
  channel = null
  leaderId = null
  leaderAt = 0
}

function disconnect() {
  leave()
  sharedToken = ''
  opened = false
  // The next session's stream starts from its own answers.
  forgetEventsSeq()
  status.value = 'closed'
}

export function useSSE(_topics: SSETopic[] = []) {
  const auth = useAuthStore()
  watchToken(auth)

  // Open the connection lazily on first use, but only when auth is
  // ready. Components that need SSE call useSSE() and we tie the
  // lifecycle to the auth token presence.
  if (auth.token) connect(auth.token)

  return {
    status,
    on(topic: SSETopic, fn: Listener): () => void {
      let set = listeners.get(topic)
      if (!set) {
        set = new Set()
        listeners.set(topic, set)
      }
      set.add(fn)
      // Auto-remove on the calling component's unmount so
      // /events cache stays small as routes change.
      onScopeDispose(() => set?.delete(fn))
      return () => set?.delete(fn)
    },
    disconnect,
  }
}

/** Test/dev helper: closes the singleton + clears listeners. */
export function _resetSSEForTests() {
  disconnect()
  tokenScope?.stop()
  tokenScope = null
  listeners.clear()
  status.value = 'idle'
}
