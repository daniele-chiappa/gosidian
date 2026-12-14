import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { useSSE, _resetSSEForTests } from '@/composables/useSSE'
import { useAuthStore } from '@/stores/auth'
import { forgetEventsSeq, sawEventsSeq } from '@/api/eventsSeq'

// The API client, as far as a stream that closed asks it: a test says
// whether the session is still there (the real client ends it on a 401).
const api = vi.hoisted(() => ({ get: vi.fn(async (_url: string) => ({ data: {} })) }))
vi.mock('@/api/client', () => ({ default: { get: api.get } }))

// Minimal EventSource: records every instance so a test can drive its
// readyState and handlers the way a browser would.
class FakeEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  static instances: FakeEventSource[] = []
  readyState = FakeEventSource.CONNECTING
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  private named = new Map<string, (e: { data: string }) => void>()
  constructor(public url: string) {
    FakeEventSource.instances.push(this)
  }
  addEventListener(topic: string, fn: (e: { data: string }) => void) {
    this.named.set(topic, fn)
  }
  /** The server sends a named event. */
  send(topic: string, data: string) {
    this.named.get(topic)?.({ data })
  }
  close() {
    this.readyState = FakeEventSource.CLOSED
  }
}

// The browser's channels between the tabs: a message reaches the other
// channels of its name a little later, never its own.
class FakeChannel {
  static all: FakeChannel[] = []
  onmessage: ((e: { data: unknown }) => void) | null = null
  closed = false
  constructor(public name: string) {
    FakeChannel.all.push(this)
  }
  postMessage(data: unknown) {
    const copy = structuredClone(data)
    for (const c of FakeChannel.all) {
      if (c !== this && c.name === this.name && !c.closed) {
        queueMicrotask(() => !c.closed && c.onmessage?.({ data: copy }))
      }
    }
  }
  close() {
    this.closed = true
  }
}

const last = () => FakeEventSource.instances[FakeEventSource.instances.length - 1]!
const live = () => FakeEventSource.instances.filter((es) => es.readyState !== FakeEventSource.CLOSED)

/** What a browser does on a non-200 answer: close for good, fire error. */
function refuse(es: FakeEventSource) {
  es.readyState = FakeEventSource.CLOSED
  es.onerror?.()
}

// A tab alone asks for a leader and, with no answer, leads: its stream
// opens a moment after useSSE().
const CLAIM = 300

describe('useSSE reconnect', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal('BroadcastChannel', FakeChannel)
    FakeEventSource.instances = []
    FakeChannel.all = []
    setActivePinia(createPinia())
    useAuthStore().token = 'tok-1'
  })
  afterEach(() => {
    _resetSSEForTests()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('keeps the session token out of the URL (IMP-090)', () => {
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(last().url).toMatch(/^\/api\/v1\/events\?topics=/)
    expect(last().url).not.toContain('tok-1')
    expect(last().url).not.toContain('token=')
  })

  it('leaves a network error to the browser', () => {
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(FakeEventSource.instances).toHaveLength(1)
    last().onerror?.() // still CONNECTING: the browser retries by itself
    vi.advanceTimersByTime(60_000)
    expect(FakeEventSource.instances).toHaveLength(1)
  })

  it('reopens a connection the browser closed, with a growing delay', () => {
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    refuse(last()) // e.g. the 503 while the server starts
    vi.advanceTimersByTime(1999)
    expect(FakeEventSource.instances).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(FakeEventSource.instances).toHaveLength(2)

    refuse(last())
    vi.advanceTimersByTime(2000)
    expect(FakeEventSource.instances).toHaveLength(2) // now 4 s
    vi.advanceTimersByTime(2000)
    expect(FakeEventSource.instances).toHaveLength(3)

    // An open connection resets the delay.
    last().onopen?.()
    refuse(last())
    vi.advanceTimersByTime(2000)
    expect(FakeEventSource.instances).toHaveLength(4)
  })

  it('stops retrying on disconnect', () => {
    const sse = useSSE()
    vi.advanceTimersByTime(CLAIM)
    refuse(last())
    sse.disconnect()
    vi.advanceTimersByTime(60_000)
    expect(FakeEventSource.instances).toHaveLength(1)
  })

  it('tells the listeners to reload after a reconnect, not after the first open (BUG-117, S7-8)', () => {
    const seen: string[] = []
    const scope = effectScope()
    scope.run(() => {
      const sse = useSSE()
      sse.on('tree', (p) => seen.push(`tree:${p.action}`))
      sse.on('note', (p) => seen.push(`note:${p.action}`))
    })
    vi.advanceTimersByTime(CLAIM)
    last().onopen?.()
    expect(seen).toEqual([])
    // The browser's own reconnect after a network error.
    last().onerror?.()
    last().onopen?.()
    expect(seen).toEqual(['tree:resync', 'note:resync'])
    // A connection reopened by us after a refusal.
    refuse(last())
    vi.advanceTimersByTime(2000)
    last().onopen?.()
    expect(seen).toHaveLength(4)
    scope.stop()
  })

  it('closes the stream when the session goes (BUG-117, S7-8)', async () => {
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    const es = last()
    useAuthStore().token = ''
    await nextTick()
    expect(es.readyState).toBe(FakeEventSource.CLOSED)
    // A new session opens a new stream, which is no reconnect.
    useAuthStore().token = 'tok-2'
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(FakeEventSource.instances).toHaveLength(2)
  })

  it('without BroadcastChannel opens its stream at once', () => {
    vi.stubGlobal('BroadcastChannel', undefined)
    useSSE()
    expect(FakeEventSource.instances).toHaveLength(1)
  })
})

// A page reads its notes, then opens its stream a third of a second later,
// after asking the other tabs: what changed in between never arrived, and a
// table stayed as it was (BUG-168). The first open asks the server for the
// events after the oldest answer the page read.
describe('useSSE, the events a page missed before its stream', () => {
  const since = () => new URL(last().url, 'http://gosidian.test').searchParams.get('since')

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal('BroadcastChannel', FakeChannel)
    FakeEventSource.instances = []
    FakeChannel.all = []
    forgetEventsSeq()
    setActivePinia(createPinia())
    useAuthStore().token = 'tok-1'
  })
  afterEach(() => {
    _resetSSEForTests()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('the first open asks for the events after the oldest answer read', () => {
    for (const seq of ['12', '9', undefined, 'x', '-1', '15']) sawEventsSeq(seq)
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(since()).toBe('9')
  })

  it('no answer read yet: nothing to ask for', () => {
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(since()).toBeNull()
  })

  it('a stream refused before it opened asks again from the same event; one that opened resyncs instead', () => {
    sawEventsSeq('5')
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    refuse(last())
    vi.advanceTimersByTime(2000)
    expect(FakeEventSource.instances).toHaveLength(2)
    expect(since()).toBe('5')
    last().onopen?.()
    sawEventsSeq('7')
    refuse(last())
    vi.advanceTimersByTime(2000)
    expect(FakeEventSource.instances).toHaveLength(3)
    expect(since()).toBeNull()
  })

  it("a new session's stream asks from its own answers", async () => {
    sawEventsSeq('3')
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    last().onopen?.()
    sawEventsSeq('4') // an answer after the open
    useAuthStore().token = ''
    await nextTick()
    sawEventsSeq('20')
    useAuthStore().token = 'tok-2'
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    expect(FakeEventSource.instances).toHaveLength(2)
    expect(since()).toBe('20')
  })

  it("the server's resync, when it no longer holds the events, reaches every listener", () => {
    const seen: string[] = []
    const scope = effectScope()
    scope.run(() => {
      const sse = useSSE()
      sse.on('tree', (p) => seen.push(`tree:${p.action}`))
      sse.on('note', (p) => seen.push(`note:${p.action}`))
    })
    vi.advanceTimersByTime(CLAIM)
    last().onopen?.()
    last().send('resync', '{}')
    expect(seen).toEqual(['tree:resync', 'note:resync'])
    scope.stop()
  })
})

describe('useSSE, a session gone', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal('BroadcastChannel', FakeChannel)
    FakeEventSource.instances = []
    FakeChannel.all = []
    setActivePinia(createPinia())
    useAuthStore().token = 'tok-1'
  })
  afterEach(() => {
    _resetSSEForTests()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('asks the server once when the stream is refused, and stops when the session is gone', async () => {
    api.get.mockImplementationOnce(async () => {
      // As the client does on a 401: the session ends.
      useAuthStore().token = ''
      throw new Error('401')
    })
    useSSE()
    vi.advanceTimersByTime(CLAIM)
    refuse(last())
    await vi.advanceTimersByTimeAsync(0)
    expect(api.get).toHaveBeenCalledWith('/me')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeEventSource.instances).toHaveLength(1)
  })
})

// Each tab held a stream, and a browser opens six connections to an address
// over HTTP/1.1: with five tabs open the sixth stayed blank. The tabs of a
// session now agree on a BroadcastChannel which one holds it (Web Locks
// exist only in a secure context, and the plain-HTTP addresses are where
// the limit is). A tab here is a fresh load of the module and the stores,
// the fakes being the browser.
describe('useSSE, one stream for the tabs of a session', () => {
  const tabs: { close: () => void }[] = []

  async function openTab(token = 'tok-1') {
    vi.resetModules()
    const { createPinia: piniaOf, setActivePinia: activate } = await import('pinia')
    const { effectScope: scopeOf } = await import('vue')
    const pinia = piniaOf()
    activate(pinia)
    const mod = await import('@/composables/useSSE')
    const { useAuthStore: authOf } = await import('@/stores/auth')
    authOf(pinia).token = token
    const seen: string[] = []
    const scope = scopeOf()
    scope.run(() => {
      mod.useSSE().on('note', (p) => seen.push(`note:${p.action ?? p.path}`))
    })
    const tab = {
      seen,
      /** The tab closes: it leaves the stream, saying so. */
      close: () => {
        mod._resetSSEForTests()
        scope.stop()
      },
    }
    tabs.push(tab)
    return tab
  }

  /** Time passes: the claims, the answers on the channel. */
  const wait = (ms = CLAIM) => vi.advanceTimersByTimeAsync(ms)

  // No Web Locks, as on a plain-HTTP address: no secure context.
  let locks: PropertyDescriptor | undefined
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal('BroadcastChannel', FakeChannel)
    locks = Object.getOwnPropertyDescriptor(navigator, 'locks')
    Object.defineProperty(navigator, 'locks', { value: undefined, configurable: true })
    FakeEventSource.instances = []
    FakeChannel.all = []
    api.get.mockClear()
  })
  afterEach(() => {
    for (const t of tabs.splice(0)) t.close()
    if (locks) Object.defineProperty(navigator, 'locks', locks)
    else delete (navigator as unknown as Record<string, unknown>).locks
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('opens one stream for two tabs, and the second gets its events', async () => {
    const a = await openTab()
    await wait()
    const b = await openTab()
    await wait()
    expect(FakeEventSource.instances).toHaveLength(1)
    last().onopen?.()
    last().send('note', JSON.stringify({ path: 'p/a.md' }))
    await wait(0)
    expect(a.seen).toEqual(['note:p/a.md'])
    expect(b.seen).toEqual(['note:p/a.md'])
  })

  // A tab that has just opened learns which tab leads a moment after it
  // asked: the events passed on before were dropped (BUG-168).
  it('a new tab gets the events passed on before it knows which tab leads', async () => {
    const a = await openTab()
    await wait()
    last().onopen?.()
    await wait(0)
    const b = await openTab() // its question is not out yet
    last().send('note', JSON.stringify({ path: 'p/a.md' }))
    await wait(0)
    expect(a.seen).toEqual(['note:p/a.md'])
    expect(b.seen).toEqual(['note:p/a.md'])
  })

  it("the server's resync reaches the other tabs", async () => {
    await openTab()
    await wait()
    const b = await openTab()
    await wait()
    last().onopen?.()
    last().send('resync', '{}')
    await wait(0)
    expect(b.seen).toEqual(['note:resync'])
  })

  it('eight tabs, one stream', async () => {
    for (let i = 0; i < 8; i++) {
      await openTab()
      await wait()
    }
    expect(FakeEventSource.instances).toHaveLength(1)
  })

  it('when the tab with the stream closes, another opens it and every tab reloads', async () => {
    const a = await openTab()
    await wait()
    const b = await openTab()
    const c = await openTab()
    await wait()
    last().onopen?.()
    await wait(0)
    a.close()
    await wait(1000)
    // The tabs left may both have led a moment: one stream stays.
    expect(FakeEventSource.instances[0]!.readyState).toBe(FakeEventSource.CLOSED)
    expect(live()).toHaveLength(1)
    live()[0]!.onopen?.()
    await wait(0)
    expect(b.seen).toEqual(['note:resync'])
    expect(c.seen).toEqual(['note:resync'])
  })

  it('two tabs that lead at once settle on one stream', async () => {
    await openTab()
    await openTab()
    await wait(1000)
    expect(live()).toHaveLength(1)
  })

  it('a visible tab replaces a leader that stopped answering', async () => {
    const a = await openTab()
    await wait()
    const b = await openTab()
    await wait()
    last().onopen?.()
    await wait(0)
    // The leader's tab is gone without a word (killed): its channel and
    // its stream end, nothing said.
    FakeChannel.all[0]!.close()
    FakeEventSource.instances[0]!.close()
    await wait(30_000 + 1000)
    expect(FakeEventSource.instances).toHaveLength(2)
    last().onopen?.()
    await wait(0)
    expect(b.seen).toEqual(['note:resync'])
    void a
  })

  it('tabs of another session open their own', async () => {
    await openTab('tok-1')
    await openTab('tok-2')
    await wait()
    expect(FakeEventSource.instances).toHaveLength(2)
  })

  it('a stream refused: every tab asks the server about its session', async () => {
    await openTab()
    await wait()
    await openTab()
    await wait()
    refuse(last())
    await wait(0)
    expect(api.get).toHaveBeenCalledTimes(2)
  })

  it('without BroadcastChannel each tab opens its own, as before', async () => {
    vi.stubGlobal('BroadcastChannel', undefined)
    await openTab()
    await openTab()
    expect(FakeEventSource.instances).toHaveLength(2)
  })
})
