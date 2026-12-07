import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { useSSE, _resetSSEForTests } from '@/composables/useSSE'
import { useAuthStore } from '@/stores/auth'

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
  constructor(public url: string) {
    FakeEventSource.instances.push(this)
  }
  addEventListener() {}
  close() {
    this.readyState = FakeEventSource.CLOSED
  }
}

const last = () => FakeEventSource.instances[FakeEventSource.instances.length - 1]!

/** What a browser does on a non-200 answer: close for good, fire error. */
function refuse(es: FakeEventSource) {
  es.readyState = FakeEventSource.CLOSED
  es.onerror?.()
}

describe('useSSE reconnect', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    FakeEventSource.instances = []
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
    expect(last().url).toMatch(/^\/api\/v1\/events\?topics=/)
    expect(last().url).not.toContain('tok-1')
    expect(last().url).not.toContain('token=')
  })

  it('leaves a network error to the browser', () => {
    useSSE()
    expect(FakeEventSource.instances).toHaveLength(1)
    last().onerror?.() // still CONNECTING: the browser retries by itself
    vi.advanceTimersByTime(60_000)
    expect(FakeEventSource.instances).toHaveLength(1)
  })

  it('reopens a connection the browser closed, with a growing delay', () => {
    useSSE()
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
    const es = last()
    useAuthStore().token = ''
    await nextTick()
    expect(es.readyState).toBe(FakeEventSource.CLOSED)
    // A new session opens a new stream, which is no reconnect.
    useAuthStore().token = 'tok-2'
    useSSE()
    expect(FakeEventSource.instances).toHaveLength(2)
  })
})

describe('useSSE, a session gone', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', FakeEventSource)
    FakeEventSource.instances = []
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
    refuse(last())
    await vi.advanceTimersByTimeAsync(0)
    expect(api.get).toHaveBeenCalledWith('/me')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeEventSource.instances).toHaveLength(1)
  })
})
