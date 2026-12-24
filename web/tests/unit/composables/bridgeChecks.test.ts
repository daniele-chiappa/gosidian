import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createOfficeBridge } from '@/composables/officeBridge'
import { createToolsBridge } from '@/composables/toolsBridge'
import { createInlineBridge } from '@/composables/inlineBridge'

// What every bridge to an app's frame checks before it hears a message or
// says a word, whichever code they share: one table, a row per bridge.

const ORIGIN = 'https://app.example.com'
const NOTE = { title: 'N', content: '---\ntype: x\n---\n\n```gesto\na: 1\n```\n', etag: 'e1' }

function setup(kind: string, origin = ORIGIN) {
  const page = { postMessage: vi.fn() }
  let frame: typeof page | null = page
  const heard = { read: vi.fn(), open: vi.fn(), call: vi.fn(async () => 'r'), edit: vi.fn(), write: vi.fn(async () => ({ etag: 'e2' })) }
  const common = {
    path: 'p/n.md',
    origin,
    frame: () => frame,
    open: heard.open,
    theme: () => 'dark' as const,
    lang: () => 'it',
    errorText: () => 'fallback',
  }
  const bridge =
    kind === 'office/1'
      ? createOfficeBridge({ ...common, read: async (p) => (heard.read(p), { roles: [] }), edit: heard.edit })
      : kind === 'inline'
        ? createInlineBridge({
            ...common,
            path: () => 'p/n.md',
            title: () => 'n',
            block: 'gesto',
            source: () => (heard.read(), 'a: 1'),
            edit: heard.open,
          })
        : createToolsBridge({
            ...common,
            plugin: 'zepp',
            read: async (p) => (heard.read(p), NOTE),
            bridge: kind,
            block: 'gesto',
            write: heard.write,
            call: heard.call,
          })
  const name = kind === 'inline' ? 'block/1' : kind
  return {
    bridge,
    page,
    heard,
    name,
    drop: () => (frame = null),
    from: (data: unknown, o: string = ORIGIN, source: unknown = page) => bridge.handle({ data, origin: o, source }),
  }
}
const settle = () => new Promise((r) => setTimeout(r))
const nothing = (s: ReturnType<typeof setup>) => {
  expect(s.page.postMessage).not.toHaveBeenCalled()
  for (const f of Object.values(s.heard)) expect(f).not.toHaveBeenCalled()
}

describe.each(['office/1', 'tools/1', 'block/1', 'inline'])('the checks of the bridge %s', (kind) => {
  let s: ReturnType<typeof setup>
  beforeEach(() => {
    s = setup(kind)
  })

  it('hears no message of another origin, of another window, of another bridge or of no shape', async () => {
    const ready = { bridge: s.name, type: 'ready' }
    expect(s.from(ready, 'https://evil.example.net')).toBe(false)
    expect(s.from(ready, 'null')).toBe(false)
    expect(s.from(ready, '')).toBe(false)
    expect(s.from(ready, ORIGIN, { postMessage: vi.fn() })).toBe(false)
    expect(s.from(ready, ORIGIN, null)).toBe(false)
    for (const d of [null, undefined, 'ready', 1, {}, { type: 'ready' }, { ...ready, bridge: 'layout/2' }, { ...ready, bridge: 'other/1' }])
      expect(s.from(d)).toBe(false)
    await settle()
    nothing(s)
  })

  it('hears and says nothing without the origin of the page, or without the page', async () => {
    const open = setup(kind, '')
    expect(open.from({ bridge: open.name, type: 'ready' }, '')).toBe(false)
    await settle()
    nothing(open)
    s.drop()
    expect(s.from({ bridge: s.name, type: 'ready' })).toBe(false)
    await settle()
    nothing(s)
  })

  it('speaks once the page is ready, to its origin alone, and is still again when it reloads', async () => {
    void s.bridge.refresh()
    await settle()
    nothing(s)
    expect(s.from({ bridge: s.name, type: 'ready' })).toBe(true)
    await settle()
    expect(s.page.postMessage).toHaveBeenCalledTimes(1)
    for (const [msg, to] of s.page.postMessage.mock.calls) {
      expect(to).toBe(ORIGIN)
      expect(msg).toMatchObject({ bridge: s.name, theme: 'dark', lang: 'it' })
    }
    s.bridge.forget()
    void s.bridge.refresh()
    s.from({ bridge: s.name, type: 'refresh' })
    await settle()
    expect(s.page.postMessage).toHaveBeenCalledTimes(1)
  })
})

describe.each(['office/1', 'tools/1', 'block/1'])('the notes %s opens', (kind) => {
  it('are those of the project, by a plain path', () => {
    const s = setup(kind)
    const open = (path: unknown) => s.from({ bridge: s.name, type: 'open', path })
    for (const path of ['q/n.md', 'p/../q/n.md', 'p//n.md', './p/n.md', 'p/n.html', 'p/' + 'x'.repeat(1100) + '.md', 'https://evil.example.net/n.md', 1, null, ['p/n.md']])
      expect(open(path)).toBe(true)
    expect(s.heard.open).not.toHaveBeenCalled()
    open('p/tasks/t.md')
    expect(s.heard.open).toHaveBeenCalledExactlyOnceWith('p/tasks/t.md')
  })
})

describe('what one bridge does and another refuses', () => {
  it('a page with tools/1 or an office saves nothing, and a block in the note calls and saves nothing', async () => {
    for (const kind of ['office/1', 'tools/1', 'inline']) {
      const s = setup(kind)
      s.from({ bridge: s.name, type: 'ready' })
      s.from({ bridge: s.name, type: 'save', id: 1, content: 'a: 2', etag: 'e1' })
      if (kind !== 'tools/1') s.from({ bridge: s.name, type: 'call', id: 2, tool: 'days', arguments: {} })
      await settle()
      expect(s.heard.write).not.toHaveBeenCalled()
      expect(s.heard.call).not.toHaveBeenCalled()
      expect(s.heard.edit).not.toHaveBeenCalled()
    }
  })

  it('a page calls the tools of its own plugin alone, whatever it names', async () => {
    const s = setup('tools/1')
    s.from({ bridge: s.name, type: 'call', id: 1, tool: 'days', plugin: 'database', project: 'q', arguments: { plugin: 'x' } })
    await settle()
    expect(s.heard.call).toHaveBeenCalledExactlyOnceWith('zepp', 'days', 'p', { plugin: 'x' })
  })
})
