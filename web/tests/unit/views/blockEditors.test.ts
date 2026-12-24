import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '@/locales'
import { HttpError } from '@/api/httpError'

// What the windows that edit one fenced block of a note do the same way,
// the diagram's and the calendar's: which change is a draft, which is
// someone else's, and what a save that finds the note changed does.

vi.mock('@/components/domain/diagramView', async () => ({
  ...(await import('plancia-diagrams')),
  DiagramEditor: defineComponent({
    props: { source: String },
    emits: ['update:source'],
    setup: (p) => () => h('pre', { class: 'editor' }, p.source),
  }),
}))
vi.mock('@/components/domain/calendarView', () => ({
  encodeCalendarState: () => '',
  decodeCalendarState: () => null,
  CalendarView: defineComponent({
    props: { modelValue: String },
    emits: ['update:modelValue'],
    setup(p, { expose }) {
      expose({ reload: () => {} })
      return () => h('pre', { class: 'editor' }, p.modelValue)
    },
  }),
}))
const api = vi.hoisted(() => ({
  note: { content: '', etag: 'e1' },
  reads: 0,
  writes: [] as { content: string; ifMatch?: string }[],
  /** What the next write waits for, or fails with. */
  gate: null as Promise<void> | null,
  fail: null as unknown,
}))
vi.mock('@/api/notes', () => ({
  getNote: async (path: string) => {
    api.reads++
    return { path, title: 'N', size: 0, mod_time: '', ...api.note }
  },
  updateNote: async (path: string, body: { content: string; ifMatch?: string }) => {
    await api.gate
    if (api.fail) {
      const e = api.fail
      api.fail = null
      throw e
    }
    api.writes.push(body)
    api.note = { content: body.content, etag: `e${api.writes.length + 1}` }
    return { path, title: 'N', size: 0, mod_time: '', ...api.note }
  },
}))
vi.mock('@/api/calendarLinks', async (orig) => ({
  ...(await orig<typeof import('@/api/calendarLinks')>()),
  calendarLink: async () => ({ enabled: false, feed: null }),
}))
const access = vi.hoisted(() => ({ write: true }))
vi.mock('@/stores/access', () => ({ useAccessStore: () => ({ canWrite: () => access.write }) }))
const sse = vi.hoisted(() => ({ note: (_p: object) => {}, off: vi.fn() }))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({
    on: (_topic: string, fn: typeof sse.note) => {
      sse.note = fn
      return sse.off
    },
  }),
}))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: vi.fn(), identify: vi.fn(), windows: [] }),
}))

import CalendarWindow from '@/views/CalendarWindow.vue'
import DiagramWindow from '@/views/DiagramWindow.vue'

const WINDOWS = [
  { kind: 'diagram', view: DiagramWindow, model: 'source', block: (x: string) => `kind: tree\nroot: ${x}\n` },
  { kind: 'calendar', view: CalendarWindow, model: 'modelValue', block: (x: string) => `calendar: 1\nevents:\n  - {title: ${x}, date: 2026-11-23}\n` },
] as const

async function settle() {
  for (let i = 0; i < 5; i++) {
    await flushPromises()
    await new Promise((r) => setTimeout(r, 0))
  }
}

describe.each(WINDOWS)('a $kind of a note in its editor', ({ kind, view, model, block }) => {
  const noteWith = (x: string, around = 'text') => `# N\n\n${around}\n\n\`\`\`${kind}\n${block(x)}\`\`\`\n`
  let w: VueWrapper
  const shown = () => w.find('.editor').text()
  const type = async (x: string) => {
    (w.findComponent('.editor') as VueWrapper).vm.$emit(`update:${model}`, block(x))
    await flushPromises()
  }
  const button = (name: string) => w.find(`[data-${kind}-${name}]`)
  const unsaved = () => w.find('[data-unsaved]').exists()

  beforeEach(async () => {
    Object.assign(api, { note: { content: noteWith('one'), etag: 'e1' }, reads: 0, writes: [], gate: null, fail: null })
    access.write = true
    sse.off.mockClear()
    i18n.global.locale.value = 'en'
    w = mount(view as typeof DiagramWindow, {
      props: { path: 'p/n.md', index: 0 },
      global: { plugins: [i18n], provide: { openWindow: vi.fn() } },
    })
    await vi.waitFor(() => expect(w.find('.editor').exists()).toBe(true), { timeout: 10000 })
  })

  it('reloads a clean window at a change made elsewhere, and warns one with a draft', async () => {
    api.note = { content: noteWith('two'), etag: 'e9' }
    sse.note({ path: 'p/other.md', etag: '"x"' })
    await settle()
    expect(api.reads).toBe(1)
    sse.note({ path: 'p/n.md', etag: '"e9"' })
    await settle()
    expect(shown()).toContain('two')
    await type('mine')
    api.note = { content: noteWith('three'), etag: 'e10' }
    sse.note({ path: 'p/n.md', etag: '"e10"' })
    await settle()
    expect(shown()).toContain('mine')
    expect(w.find('[role="status"] button').exists()).toBe(true)
    await w.find('[role="status"] button').trigger('click')
    await settle()
    expect(shown()).toContain('three')
    expect(unsaved()).toBe(false)
  })

  it('keeps what was typed while a save ran, and takes its own event for none', async () => {
    let release = () => {}
    api.gate = new Promise((r) => (release = r))
    await type('sent')
    await button('save').trigger('click')
    expect(button('save').attributes('disabled')).toBeDefined()
    await type('later')
    sse.note({ path: 'p/n.md', etag: '"e2"' })
    release()
    await settle()
    expect(api.writes).toEqual([{ content: noteWith('sent'), ifMatch: 'e1' }])
    expect(shown()).toContain('later')
    expect(unsaved()).toBe(true)
    expect(api.reads).toBe(1)
    api.gate = null
    await button('save').trigger('click')
    await settle()
    expect(api.writes.at(-1)).toEqual({ content: noteWith('later'), ifMatch: 'e2' })
    expect(unsaved()).toBe(false)
  })

  it('says why a save failed, keeps the draft, and drops it on «Reload» of a conflict', async () => {
    await type('mine')
    api.fail = new HttpError('500', { status: 500, data: {}, headers: {} })
    await button('save').trigger('click')
    await settle()
    expect(w.text()).toContain('not saved')
    expect(shown()).toContain('mine')
    expect(button('conflict').exists()).toBe(false)
    api.fail = new HttpError('412', { status: 412, data: { error: { code: 'concurrency.etag_mismatch' } }, headers: {} })
    await button('save').trigger('click')
    await settle()
    expect(button('conflict').exists()).toBe(true)
    await button('conflict').find('button').trigger('click')
    await settle()
    expect(button('conflict').exists()).toBe(false)
    expect(shown()).toContain('one')
  })

  it('says the block is gone when the note it is put in has none', async () => {
    await type('mine')
    api.note = { content: '# N\n', etag: 'e9' }
    api.fail = new HttpError('412', { status: 412, data: { error: { code: 'concurrency.etag_mismatch' } }, headers: {} })
    await button('save').trigger('click')
    await settle()
    await button('overwrite').trigger('click')
    await settle()
    expect(api.writes).toEqual([])
    expect(button('missing').exists()).toBe(true)
  })

  it('saves with Ctrl+S, only where the reader may write', async () => {
    await type('mine')
    await w.trigger('keydown', { key: 's', ctrlKey: true })
    await settle()
    expect(api.writes).toHaveLength(1)
    w.unmount()
    expect(sse.off).toHaveBeenCalled()
    access.write = false
    w = mount(view as typeof DiagramWindow, {
      props: { path: 'p/n.md', index: 0 },
      global: { plugins: [i18n], provide: { openWindow: vi.fn() }, stubs: { DiagramView: true } },
    })
    await settle()
    expect(button('save').exists()).toBe(false)
    await w.trigger('keydown', { key: 's', ctrlKey: true })
    await settle()
    expect(api.writes).toHaveLength(1)
  })
})
