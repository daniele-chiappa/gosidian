import { describe, expect, it, vi } from 'vitest'
import { createInlineBridge, INLINE_BRIDGE, type InlineBridgeDeps } from '@/composables/inlineBridge'

// The note's side of an app's block drawn inside the note (IMP-263): the
// frame says ready and gets the block's text; it may ask for the editor;
// it calls nothing and saves nothing.

const ORIGIN = 'https://gesto.example.com'

function setup(over: Partial<InlineBridgeDeps> = {}) {
  const posted: { msg: Record<string, unknown>; origin: string }[] = []
  const frame = {
    postMessage: (msg: unknown, origin: string) => posted.push({ msg: msg as Record<string, unknown>, origin }),
  }
  let source = 'reps: 10\n'
  const deps: InlineBridgeDeps = {
    origin: ORIGIN,
    frame: () => frame,
    path: () => 'salute/esercizi/squat.md',
    title: () => 'squat',
    block: 'gesto',
    source: () => source,
    theme: () => 'dark',
    lang: () => 'it',
    edit: vi.fn(),
    ...over,
  }
  const bridge = createInlineBridge(deps)
  const from = (data: Record<string, unknown>, origin = ORIGIN, src: unknown = frame) =>
    bridge.handle({ data: { bridge: INLINE_BRIDGE, ...data }, origin, source: src })
  return { bridge, deps, posted, frame, from, setSource: (s: string) => (source = s) }
}

describe('a block drawn inside the note', () => {
  it('hands the frame the block once it is ready, and again when it changes', () => {
    const { bridge, posted, from, setSource } = setup()
    bridge.refresh()
    expect(posted).toHaveLength(0)
    expect(from({ type: 'ready' })).toBe(true)
    expect(posted).toEqual([
      {
        origin: ORIGIN,
        msg: {
          bridge: 'block/1',
          type: 'note',
          inline: true,
          note: {
            path: 'salute/esercizi/squat.md',
            project: 'salute',
            title: 'squat',
            frontmatter: {},
            etag: '',
            block: { name: 'gesto', content: 'reps: 10\n', found: true },
          },
          theme: 'dark',
          lang: 'it',
        },
      },
    ])
    setSource('reps: 12\n')
    bridge.refresh()
    expect((posted[1]!.msg.note as { block: { content: string } }).block.content).toBe('reps: 12\n')
    // A frame that reloads says ready again before it gets more.
    bridge.forget()
    bridge.refresh()
    expect(posted).toHaveLength(2)
  })

  it('opens the editor on the note the block is written in, none for an embed that did not resolve', () => {
    const { deps, from } = setup()
    from({ type: 'edit' })
    expect(deps.edit).toHaveBeenCalledWith('salute/esercizi/squat.md')
    const lost = setup({ path: () => '' })
    lost.from({ type: 'edit' })
    expect(lost.deps.edit).not.toHaveBeenCalled()
  })

  it('refuses a call and a save: it reads only', () => {
    const { posted, from } = setup()
    from({ type: 'call', id: 'c1', tool: 'catalog', arguments: {} })
    from({ type: 'save', id: 2, content: 'x', etag: '' })
    from({ type: 'save', id: { not: 'an id' } })
    expect(posted.map((p) => p.msg)).toEqual([
      { bridge: 'block/1', type: 'result', id: 'c1', ok: false, error: 'read-only' },
      { bridge: 'block/1', type: 'saved', id: 2, ok: false, error: 'read-only' },
      { bridge: 'block/1', type: 'saved', id: null, ok: false, error: 'read-only' },
    ])
  })

  it('takes messages only from its frame, from the app\'s origin, of its bridge', () => {
    const { posted, from, bridge, frame } = setup()
    expect(from({ type: 'ready' }, 'https://evil.example.com')).toBe(false)
    expect(from({ type: 'ready' }, ORIGIN, {})).toBe(false)
    expect(bridge.handle({ data: { bridge: 'tools/1', type: 'ready' }, origin: ORIGIN, source: frame })).toBe(false)
    expect(bridge.handle({ data: 'ready', origin: ORIGIN, source: frame })).toBe(false)
    expect(posted).toHaveLength(0)
  })
})
