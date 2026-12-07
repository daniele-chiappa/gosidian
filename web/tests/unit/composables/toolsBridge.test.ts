import { describe, expect, it, vi } from 'vitest'
import { createToolsBridge, frontmatterOf, TOOLS_BRIDGE, type ToolsBridgeDeps } from '@/composables/toolsBridge'

// The window's side of the bridge tools/1 (IMP-256): the page of a plugin's
// app says ready and asks; the window hands it the note's frontmatter, calls
// the plugin's read tools in the note's project and opens its notes.

const ORIGIN = 'https://watch.example.com'
const NOTE = { title: 'Orologio', content: '---\ntype: watch\ndays: 14\nview: sleep\n---\n# Orologio\n', etag: 'E1' }

function setup(over: Partial<ToolsBridgeDeps> = {}) {
  const posted: { msg: Record<string, unknown>; origin: string }[] = []
  const frame = {
    postMessage: (msg: unknown, origin: string) => posted.push({ msg: msg as Record<string, unknown>, origin }),
  }
  const deps: ToolsBridgeDeps = {
    path: 'salute/orologio.md',
    plugin: 'watch',
    origin: ORIGIN,
    frame: () => frame,
    read: vi.fn(async () => NOTE),
    call: vi.fn(async (_plugin: string, tool: string, _project: string, args: Record<string, unknown>) => ({ tool, args })),
    open: vi.fn(),
    theme: () => 'dark',
    lang: () => 'it',
    errorText: (e) => String((e as Error).message),
    ...over,
  }
  const bridge = createToolsBridge(deps)
  const from = (data: Record<string, unknown>, origin = ORIGIN, source: unknown = frame) =>
    bridge.handle({ data: { bridge: TOOLS_BRIDGE, ...data }, origin, source })
  return { bridge, deps, posted, frame, from }
}

describe('the bridge tools/1', () => {
  it('hands the page the note and its frontmatter once it is ready, with the theme and the language', async () => {
    const { bridge, deps, posted, from } = setup()
    await bridge.refresh()
    expect(deps.read).not.toHaveBeenCalled()
    expect(from({ type: 'ready' })).toBe(true)
    await vi.waitFor(() => expect(posted).toHaveLength(1))
    expect(posted[0]).toEqual({
      msg: {
        bridge: TOOLS_BRIDGE,
        type: 'note',
        note: { path: 'salute/orologio.md', project: 'salute', title: 'Orologio', etag: 'E1', frontmatter: { type: 'watch', days: 14, view: 'sleep' } },
        theme: 'dark',
        lang: 'it',
      },
      origin: ORIGIN,
    })
    from({ type: 'refresh' })
    await vi.waitFor(() => expect(posted).toHaveLength(2))
  })

  it('calls a tool of its plugin in the note project, and answers with the id', async () => {
    const { deps, posted, from } = setup()
    from({ type: 'call', id: 'c1', tool: 'get_training_context', arguments: { days: 7 } })
    await vi.waitFor(() => expect(posted).toHaveLength(1))
    expect(deps.call).toHaveBeenCalledWith('watch', 'get_training_context', 'salute', { days: 7 })
    expect(posted[0]!.msg).toEqual({
      bridge: TOOLS_BRIDGE, type: 'result', id: 'c1', ok: true,
      result: { tool: 'get_training_context', args: { days: 7 } },
    })
  })

  it("passes the server's message of a call that failed", async () => {
    const err = Object.assign(new Error('Request failed'), {
      response: { data: { error: { message: 'the library is empty: no sync has run yet' } } },
    })
    const { posted, from } = setup({ call: vi.fn(async () => Promise.reject(err)) })
    from({ type: 'call', id: 7, tool: 'list_workouts' })
    await vi.waitFor(() => expect(posted).toHaveLength(1))
    expect(posted[0]!.msg).toEqual({ bridge: TOOLS_BRIDGE, type: 'result', id: 7, ok: false, error: 'the library is empty: no sync has run yet' })
  })

  it('refuses a call that is not one, and more than four at once', async () => {
    let release: () => void = () => {}
    const pending = new Promise<void>((r) => (release = r))
    const { deps, posted, from } = setup({ call: vi.fn(async () => { await pending; return {} }) })
    from({ type: 'call', id: 'a', tool: 'Bad-Name' })
    from({ type: 'call', id: 'b', tool: 'ok', arguments: [1, 2] })
    from({ type: 'call', id: 'c', tool: 'ok', arguments: { text: 'x'.repeat(20_000) } })
    from({ type: 'call', tool: 'ok' })
    await vi.waitFor(() => expect(posted).toHaveLength(3))
    expect(posted.map((p) => p.msg.error)).toEqual(['invalid call', 'invalid call', 'invalid call'])
    for (const id of ['1', '2', '3', '4', '5']) from({ type: 'call', id, tool: 'ok' })
    await vi.waitFor(() => expect(posted).toHaveLength(4))
    expect(posted[3]!.msg).toEqual({ bridge: TOOLS_BRIDGE, type: 'result', id: '5', ok: false, error: 'busy' })
    expect(deps.call).toHaveBeenCalledTimes(4)
    release()
    await vi.waitFor(() => expect(posted).toHaveLength(8))
  })

  it('takes messages only from its frame, from the app origin, of its bridge', async () => {
    const { bridge, deps, frame } = setup()
    expect(bridge.handle({ data: { bridge: TOOLS_BRIDGE, type: 'call', id: 'x', tool: 'ok' }, origin: 'https://evil.example', source: frame })).toBe(false)
    expect(bridge.handle({ data: { bridge: TOOLS_BRIDGE, type: 'ready' }, origin: ORIGIN, source: {} })).toBe(false)
    expect(bridge.handle({ data: { bridge: 'office/1', type: 'ready' }, origin: ORIGIN, source: frame })).toBe(false)
    expect(bridge.handle({ data: 'ready', origin: ORIGIN, source: frame })).toBe(false)
    await new Promise((r) => setTimeout(r, 0))
    expect(deps.read).not.toHaveBeenCalled()
    expect(deps.call).not.toHaveBeenCalled()
  })

  it('opens only the notes of the note project', () => {
    const { deps, from } = setup()
    from({ type: 'open', path: 'salute/diario/2026-12-04.md' })
    from({ type: 'open', path: 'altro/nota.md' })
    from({ type: 'open', path: 'salute/../altro/nota.md' })
    expect(deps.open).toHaveBeenCalledTimes(1)
    expect(deps.open).toHaveBeenCalledWith('salute/diario/2026-12-04.md')
  })

  it('reads a frontmatter as plain JSON, and none where there is none or it does not read', () => {
    expect(frontmatterOf('---\ndays: 7\nmetrics: [resting_hr, stress]\n---\n')).toEqual({ days: 7, metrics: ['resting_hr', 'stress'] })
    expect(frontmatterOf('# no frontmatter\n')).toEqual({})
    expect(frontmatterOf('---\n: [\n---\n')).toEqual({})
    expect(frontmatterOf('---\n- a list\n---\n')).toEqual({})
  })

  it('reads the frontmatter after a byte order mark, as the server does (IMP-258)', () => {
    expect(frontmatterOf('\uFEFF---\ntitle: T\nn: 2\n---\nbody')).toEqual({ title: 'T', n: 2 })
  })
})
