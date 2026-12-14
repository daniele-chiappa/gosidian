import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import client, {
  isCanceled,
  isConcurrencyConflict,
  isHttpError,
  onApiEvent,
  onSessionExpired,
} from '@/api/client'
import { describeError } from '@/api/errors'
import { forgetEventsSeq, oldestEventsSeq } from '@/api/eventsSeq'
import { useAuthStore } from '@/stores/auth'

// The 401 handler imports the router lazily; a stub records where it goes.
const routerPush = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/router', () => ({ router: { push: routerPush } }))

interface Sent {
  url: string
  method: string
  headers: Record<string, string>
  body: unknown
}

// fetch answering as a server would: what it was sent is recorded, each test
// says the answer.
let sent: Sent[] = []
function req(i: number): Sent {
  const r = sent[i]
  if (!r) throw new Error(`no request ${i}`)
  return r
}
function answer(make: (req: Sent) => Response | Promise<Response>) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const one: Sent = {
        url,
        method: init.method ?? 'GET',
        headers: { ...(init.headers as Record<string, string>) },
        body: init.body,
      }
      sent.push(one)
      if (init.signal?.aborted) throw new DOMException('aborted', 'AbortError')
      return make(one)
    }),
  )
}

const json = (status: number, body: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })

describe('api/client', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    sent = []
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('attaches Authorization: Bearer when auth.token is set', async () => {
    const auth = useAuthStore()
    auth.token = 'gsp_test'
    auth.user = { id: 'u', username: 'owner', role: 'owner' }
    answer(() => json(200, {}))
    await client.get('/me')
    expect(req(0).headers.Authorization).toBe('Bearer gsp_test')
    expect(req(0).headers.Accept).toBe('application/json, text/plain, */*')
  })

  it('omits Authorization header when no token', async () => {
    answer(() => json(200, {}))
    await client.get('/health')
    expect(req(0).headers.Authorization).toBeUndefined()
  })

  it('puts the address under /api/v1 and the params in the query, without the empty ones', async () => {
    answer(() => json(200, { ok: true }))
    const res = await client.get('/notes/a%2Fb.md', {
      params: { project: 'p q', files: false, limit: 5, none: undefined, nil: null },
    })
    expect(req(0).url).toBe('/api/v1/notes/a%2Fb.md?project=p+q&files=false&limit=5')
    expect(res.data).toEqual({ ok: true })
    await client.get('/x?a=1', { params: { b: 2 } })
    expect(req(1).url).toBe('/api/v1/x?a=1&b=2')
    await client.get('/y', { params: {} })
    expect(req(2).url).toBe('/api/v1/y')
  })

  it('sends an object as JSON, and bytes, files and forms as they are', async () => {
    answer(() => json(200, {}))
    await client.post('/notes', { path: 'p/a.md' })
    expect(req(0).method).toBe('POST')
    expect(req(0).headers['Content-Type']).toBe('application/json')
    expect(req(0).body).toBe('{"path":"p/a.md"}')

    const form = new FormData()
    form.append('file', new Blob(['x']), 'a.txt')
    await client.post('/attach', form)
    expect(req(1).body).toBe(form)
    expect(req(1).headers['Content-Type']).toBeUndefined()

    const bytes = new ArrayBuffer(3)
    await client.put('/layouts/p/a.md', bytes, {
      headers: { 'Content-Type': 'application/zip', 'If-Match': '"e"' },
    })
    expect(req(2).body).toBe(bytes)
    expect(req(2).headers['Content-Type']).toBe('application/zip')
    expect(req(2).headers['If-Match']).toBe('"e"')

    await client.delete('/totp', { data: { password: 'pw' } })
    expect(req(3).method).toBe('DELETE')
    expect(req(3).body).toBe('{"password":"pw"}')

    await client.post('/logout')
    expect(req(4).body).toBeUndefined()
    expect(req(4).headers['Content-Type']).toBeUndefined()
  })

  // A form's type is the browser's, with the boundary only it knows: the
  // multipart/form-data a caller names went without it, and the server
  // refused every attachment (400, no multipart boundary).
  it('leaves a form its browser type, whatever type the caller names', async () => {
    answer(() => json(200, {}))
    const form = new FormData()
    form.append('file', new Blob(['png']), 'a.png')
    await client.post('/attach', form, { headers: { 'content-type': 'multipart/form-data' } })
    expect(req(0).body).toBe(form)
    expect(Object.keys(req(0).headers).map((k) => k.toLowerCase())).not.toContain('content-type')
  })

  // A run resumed with "approved" sends the JSON string, as axios did: the
  // bare word is no JSON, and the server refused it.
  it('sends a string as a JSON value, unless the caller names its type', async () => {
    answer(() => json(200, {}))
    await client.post('/runs/r1/resume', 'approved')
    expect(req(0).body).toBe('"approved"')
    expect(req(0).headers['Content-Type']).toBe('application/json')
    await client.put('/x', 'plain words', { headers: { 'Content-Type': 'text/plain' } })
    expect(req(1).body).toBe('plain words')
    expect(req(1).headers['Content-Type']).toBe('text/plain')
    await client.post('/runs/r1/resume', 42)
    expect(req(2).body).toBe('42')
  })

  it('reads an answer as JSON when it parses, else as text, and the headers by lowercase name', async () => {
    answer((r) =>
      r.url.endsWith('/text')
        ? new Response('plain words', { status: 200, headers: { 'Content-Type': 'text/plain' } })
        : r.url.endsWith('/empty')
          ? new Response(null, { status: 204 })
          : json(200, { a: 1 }, { ETag: '"t1"' }),
    )
    const j = await client.get('/tree')
    expect(j.data).toEqual({ a: 1 })
    expect(j.headers['etag']).toBe('"t1"')
    expect((await client.get('/text')).data).toBe('plain words')
    const empty = await client.delete('/empty')
    expect(empty.status).toBe(204)
    expect(empty.data).toBe('')
  })

  it('reads bytes when asked, and a failed answer as the server error still', async () => {
    answer((r) =>
      r.url.endsWith('/bad')
        ? json(404, { error: { code: 'not_found', message: 'no such layout' } })
        : new Response(new Uint8Array([1, 2, 3]), { status: 200 }),
    )
    const bin = await client.get<ArrayBuffer>('/fonts/f1', { responseType: 'arraybuffer' })
    expect(new Uint8Array(bin.data)).toEqual(new Uint8Array([1, 2, 3]))
    const blob = await client.get<Blob>('/download', { responseType: 'blob' })
    expect(blob.data.size).toBe(3)

    const err = await client.get('/bad', { responseType: 'arraybuffer' }).catch((e: unknown) => e)
    expect(isHttpError(err)).toBe(true)
    const t = (k: string) => k
    expect(describeError(err, t)).toEqual({
      summary: 'request_error.not_found',
      detail: 'no such layout',
    })
  })

  it('resolves the statuses validateStatus accepts', async () => {
    answer(() => new Response(null, { status: 304 }))
    const res = await client.get('/tree', {
      headers: { 'If-None-Match': '"t1"' },
      validateStatus: (s) => s === 304,
    })
    expect(res.status).toBe(304)
    expect(req(0).headers['If-None-Match']).toBe('"t1"')
    const err = await client.get('/tree').catch((e: unknown) => e)
    expect(isHttpError(err) && err.response?.status).toBe(304)
  })

  // The event stream's first open asks for the events after the oldest
  // answer the page read (BUG-168).
  it('keeps the oldest X-Events-Seq of the answers, failed ones too', async () => {
    forgetEventsSeq()
    const seqs = ['8', '5', '', '3']
    answer(() => {
      const seq = seqs.shift()!
      return json(seq === '3' ? 404 : 200, {}, seq ? { 'X-Events-Seq': seq } : {})
    })
    await client.get('/me')
    await client.get('/tree')
    expect(oldestEventsSeq()).toBe(5)
    await client.get('/me/access')
    await client.get('/notes/p%2Fgone.md').catch(() => undefined)
    expect(oldestEventsSeq()).toBe(3)
    forgetEventsSeq()
  })

  it('rejects a failed status with its answer, a network failure and a cancel without one', async () => {
    answer(() => json(409, { error: { code: 'conflict' } }))
    const conflict = await client.post('/notes', {}).catch((e: unknown) => e)
    expect(isHttpError(conflict) && conflict.response?.status).toBe(409)
    expect(isHttpError(conflict) && conflict.code).toBe('ERR_BAD_REQUEST')

    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Promise.reject(new TypeError('Failed to fetch'))),
    )
    const down = await client.get('/me').catch((e: unknown) => e)
    expect(isHttpError(down) && down.code).toBe('ERR_NETWORK')
    expect(isHttpError(down) && down.response).toBeUndefined()
    expect(describeError(down, (k) => k).summary).toBe('request_error.network')

    answer(() => json(200, {}))
    const ctl = new AbortController()
    ctl.abort()
    const canceled = await client.get('/me', { signal: ctl.signal }).catch((e: unknown) => e)
    expect(isCanceled(canceled)).toBe(true)
  })

  it('sends a body with onUploadProgress by XMLHttpRequest, and tells the bytes sent', async () => {
    const auth = useAuthStore()
    auth.token = 'gsp_test'
    auth.user = { id: 'u', username: 'owner', role: 'owner' }
    const opened: {
      method: string
      url: string
      headers: Record<string, string>
      body: unknown
    }[] = []
    class FakeXHR {
      status = 0
      responseText = ''
      upload: { onprogress: ((e: { loaded: number; total: number }) => void) | null } = {
        onprogress: null,
      }
      onload: (() => void) | null = null
      onerror: (() => void) | null = null
      onabort: (() => void) | null = null
      private req = {
        method: '',
        url: '',
        headers: {} as Record<string, string>,
        body: null as unknown,
      }
      open(method: string, url: string) {
        this.req.method = method
        this.req.url = url
      }
      setRequestHeader(k: string, v: string) {
        this.req.headers[k] = v
      }
      getAllResponseHeaders() {
        return 'content-type: application/json\r\nX-Received: 4\r\n'
      }
      send(body: unknown) {
        this.req.body = body
        opened.push(this.req)
        this.upload.onprogress?.({ loaded: 2, total: 4 })
        this.upload.onprogress?.({ loaded: 4, total: 4 })
        this.status = 200
        this.responseText = '{"received":4}'
        this.onload?.()
      }
      abort() {
        this.onabort?.()
      }
    }
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const loaded: number[] = []
    const piece = new Blob(['abcd'])
    const res = await client.put('/in/p/uploads/u1/files/0', piece, {
      params: { offset: 0 },
      headers: { 'Content-Type': 'application/octet-stream' },
      onUploadProgress: (e) => loaded.push(e.loaded),
    })
    expect(res.data).toEqual({ received: 4 })
    expect(res.headers['x-received']).toBe('4')
    expect(loaded).toEqual([2, 4])
    expect(opened[0]).toMatchObject({
      method: 'PUT',
      url: '/api/v1/in/p/uploads/u1/files/0?offset=0',
      body: piece,
    })
    expect(opened[0]?.headers.Authorization).toBe('Bearer gsp_test')
  })

  it('emits note.concurrency-conflict on 412 with details', async () => {
    answer(() =>
      json(412, {
        error: {
          code: 'concurrency.etag_mismatch',
          details: {
            current_etag: '"new-etag"',
            current_size: 42,
            current_content_excerpt: 'updated by another tab',
          },
        },
      }),
    )

    const handler = vi.fn()
    const off = onApiEvent('note.concurrency-conflict', handler)
    // Same URL shape as api/notes.ts: relative to /api/v1, path encoded.
    const err = await client
      .put(`/notes/${encodeURIComponent('p/a b.md')}`, { content: 'x' })
      .catch((e: unknown) => e)
    expect(isConcurrencyConflict(err)).toBe(true)
    expect(isConcurrencyConflict(new Error('boom'))).toBe(false)
    expect(handler).toHaveBeenCalledTimes(1)
    expect(handler).toHaveBeenCalledWith(
      expect.objectContaining({
        path: 'p/a b.md',
        current_etag: '"new-etag"',
        current_size: 42,
        current_content_excerpt: 'updated by another tab',
      }),
    )
    off()
  })

  it('raises the password-change and enrolment gates on their 403s', async () => {
    const auth = useAuthStore()
    const change = vi.spyOn(auth, 'requirePasswordChange')
    const enrol = vi.spyOn(auth, 'requireEnrollment')
    answer((r) =>
      json(403, {
        error: {
          code: r.url.endsWith('/a') ? 'auth.password_change_required' : 'auth.enrollment_required',
        },
      }),
    )
    await client.get('/a').catch(() => undefined)
    await client.get('/b').catch(() => undefined)
    expect(change).toHaveBeenCalledTimes(1)
    expect(enrol).toHaveBeenCalledTimes(1)
  })

  // S6-11: the requests that fail together when a session ends send the
  // browser to the login page once, and the page's own requests do not wrap
  // its address in a new next=.
  it('sends a 401 to the login page with the deep link, and only once', async () => {
    answer(() => json(401, {}))
    routerPush.mockClear()
    window.history.replaceState({}, '', '/notes/p/x?w=1')
    await client.get('/me').catch(() => undefined)
    expect(routerPush).toHaveBeenCalledWith(`/login?next=${encodeURIComponent('/notes/p/x?w=1')}`)

    routerPush.mockClear()
    window.history.replaceState({}, '', `/login?next=${encodeURIComponent('/notes/p/x?w=1')}`)
    await client.get('/auth-config').catch(() => undefined)
    expect(routerPush).not.toHaveBeenCalled()
    window.history.replaceState({}, '', '/')
  })

  // BUG-142: a session that ended says so on the login page, and the editors
  // keep their drafts in the browser while they still know the account.
  it('marks a session that ended, once, after the editors kept their drafts', async () => {
    const auth = useAuthStore()
    auth.token = 'gsp_test'
    auth.user = { id: 'u1', username: 'owner', role: 'owner' }
    answer(() => json(401, {}))
    routerPush.mockClear()
    const seen: (string | undefined)[] = []
    const off = onSessionExpired(() => seen.push(auth.user?.id))
    window.history.replaceState({}, '', '/notes/p/x')
    await Promise.all([
      client.get('/a').catch(() => undefined),
      client.get('/b').catch(() => undefined),
    ])
    expect(seen).toEqual(['u1'])
    expect(auth.token).toBe('')
    expect(routerPush).toHaveBeenCalledTimes(1)
    expect(routerPush).toHaveBeenCalledWith(`/login?next=${encodeURIComponent('/notes/p/x')}`)
    expect(auth.sessionEnded).toBe(true)
    off()
    window.history.replaceState({}, '', '/')
  })

  // BUG-018: the open mode's guest asked for what needs an account; it goes
  // to sign in and is still a guest on the way back.
  it('sends the guest of the open mode to sign in, still a guest', async () => {
    const auth = useAuthStore()
    auth.setAnonymous()
    answer(() => json(401, {}))
    routerPush.mockClear()
    window.history.replaceState({}, '', '/oauth/consent?req=r1')
    await client.get('/oauth/requests/r1').catch(() => undefined)
    expect(routerPush).toHaveBeenCalledWith(`/login?next=${encodeURIComponent('/oauth/consent?req=r1')}`)
    expect(auth.isAnonymous).toBe(true)
    window.history.replaceState({}, '', '/')
  })

  it('drops the guest when the server no longer runs open mode', async () => {
    const auth = useAuthStore()
    auth.setAnonymous()
    answer((r) => (r.url.endsWith('/version') ? json(200, { version: 'x', api: 'v1', open_mode: false }) : json(401, {})))
    routerPush.mockClear()
    window.history.replaceState({}, '', '/notes/p/a')
    await client.get('/notes/p/a.md').catch(() => undefined)
    expect(auth.isAnonymous).toBe(false)
    expect(auth.user).toBeNull()
    expect(routerPush).toHaveBeenCalledWith(`/login?next=${encodeURIComponent('/notes/p/a')}`)
    window.history.replaceState({}, '', '/')
  })
})
