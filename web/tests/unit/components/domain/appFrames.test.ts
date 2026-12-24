import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import type { PluginApp } from '@/api/layouts'
import { i18n } from '@/locales'

// The two windows that frame an app and speak a bridge to it, the office's
// map and a plugin's tools: what the bar, the frame and the references do is
// the same for both, and so is what the frame may not do.

const ui = reactive({ preset: 'catppuccin-latte' })
vi.mock('@/stores/ui', () => ({ useUIStore: () => ui }))
const events: Record<string, (p: object) => void> = {}
const unsubscribed = vi.fn()
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({
    on: (topic: string, fn: (p: object) => void) => {
      events[topic] = fn
      return unsubscribed
    },
  }),
}))
const read = vi.hoisted(() => ({ team: vi.fn(async () => ({ roles: {} })), note: vi.fn(async () => ({ title: 'N', content: '', etag: 'e' })) }))
vi.mock('@/api/fleet', () => ({ getFleetTeam: read.team, editFleetTeam: vi.fn() }))
vi.mock('@/api/notes', () => ({ getNote: read.note, updateNote: vi.fn() }))
vi.mock('@/api/pluginTools', () => ({ callPluginTool: vi.fn() }))

import OfficeAppFrame from '@/components/domain/OfficeAppFrame.vue'
import ToolsAppFrame from '@/components/domain/ToolsAppFrame.vue'

const app = (bridge: string): PluginApp => ({
  plugin: 'demo',
  name: 'demo',
  title: 'Demo',
  url: 'https://demo.example.com/app/',
  origin: 'https://demo.example.com',
  note_type: 'demo',
  bridge,
  status: 'ok',
})
const FRAMES = [
  { kind: 'office', bridge: 'office/1', view: OfficeAppFrame, reads: read.team },
  { kind: 'tools', bridge: 'tools/1', view: ToolsAppFrame, reads: read.note },
] as const

describe.each(FRAMES)('the window of an app with the bridge $bridge', ({ kind, bridge, view, reads }) => {
  const openWindow = vi.fn(() => 'w1')
  let w: ReturnType<typeof open>
  function open() {
    return mount(view as typeof ToolsAppFrame, {
      props: { app: app(bridge), path: 'p/a.md' },
      global: { plugins: [i18n], provide: { openWindow } },
      attachTo: document.body,
    })
  }
  // happy-dom loads no page in an iframe: the frame's window is the test's.
  function page() {
    const win = { postMessage: vi.fn() }
    Object.defineProperty(w.find('iframe[data-app-frame]').element, 'contentWindow', { value: win, configurable: true })
    return win
  }
  const say = (win: object, data: object, origin = 'https://demo.example.com') =>
    window.dispatchEvent(new MessageEvent('message', { data: { bridge, ...data }, origin, source: win as Window }))

  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    setActivePinia(createPinia())
    ui.preset = 'catppuccin-latte'
    i18n.global.locale.value = 'en'
    w = open()
  })
  afterEach(() => {
    w.unmount()
    vi.useRealTimers()
    i18n.global.locale.value = 'en'
  })

  it('frames the app with what every app gets, and the title and the bar of the note', () => {
    const frame = w.find('iframe[data-app-frame]')
    expect(frame.attributes('sandbox')).toBe('allow-scripts allow-same-origin allow-downloads allow-popups')
    expect(frame.attributes('allow')).toBe('fullscreen; clipboard-read; clipboard-write')
    const src = new URL(frame.attributes('src')!)
    expect(src.origin + src.pathname).toBe('https://demo.example.com/app/')
    expect(Object.fromEntries(src.searchParams)).toEqual({ host: 'gosidian', origin: window.location.origin, lang: 'en' })
    expect(w.find('[data-plugin-app-window]').attributes(`data-${kind}-app`)).toBeDefined()
    expect(w.find('h1[data-window-heading]').text()).toContain('a')
    expect(w.find('[data-app-bar]').text()).toBe('p/a.md · Demo')
  })

  it("opens its note from the bar, and the project's notes the page names", async () => {
    await w.find(`[data-${kind}-open-note]`).trigger('click')
    const win = page()
    say(win, { type: 'open', path: 'p/b.md' })
    say(win, { type: 'open', path: 'q/b.md' })
    expect(openWindow.mock.calls).toEqual([
      [{ type: 'note', key: 'note:p/a.md', title: 'a', props: { path: 'p/a.md' } }],
      [{ type: 'note', key: 'note:p/b.md', title: 'b', props: { path: 'p/b.md' } }],
    ])
  })

  it('answers the page of its frame alone, again when the note, the theme or the language changes', async () => {
    const win = page()
    say(win, { type: 'ready' }, 'https://evil.example.net')
    say({}, { type: 'ready' })
    await flushPromises()
    expect(win.postMessage).not.toHaveBeenCalled()
    say(win, { type: 'ready' })
    await flushPromises()
    expect(win.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ bridge, theme: 'light', lang: 'en' }), 'https://demo.example.com')
    ui.preset = 'tokyo-night'
    await flushPromises()
    expect(win.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ theme: 'dark' }), 'https://demo.example.com')
    i18n.global.locale.value = 'it'
    await flushPromises()
    expect(win.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ lang: 'it' }), 'https://demo.example.com')
    // The address keeps the language it opened in: a new one would reload it.
    expect(new URL(w.find('iframe').attributes('src')!).searchParams.get('lang')).toBe('en')
    const before = reads.mock.calls.length
    events.note!({ path: 'q/other.md' })
    await vi.advanceTimersByTimeAsync(500)
    expect(reads).toHaveBeenCalledTimes(before)
    events.note!({ path: 'p/a.md' })
    await vi.advanceTimersByTimeAsync(500)
    expect(reads).toHaveBeenCalledTimes(before + 1)
  })

  it('reloads in a new frame, in the language of then, and says nothing until the page is ready again', async () => {
    say(page(), { type: 'ready' })
    await flushPromises()
    i18n.global.locale.value = 'it'
    await flushPromises()
    const old = w.find('iframe').element
    await w.find(`[data-${kind}-reload]`).trigger('click')
    await flushPromises()
    const frame = w.find('iframe[data-app-frame]')
    expect(frame.element).not.toBe(old)
    expect(new URL(frame.attributes('src')!).searchParams.get('lang')).toBe('it')
    expect(document.activeElement).toBe(frame.element)
    const win = page()
    events.note!({ path: 'p/a.md' })
    await vi.advanceTimersByTimeAsync(500)
    expect(win.postMessage).not.toHaveBeenCalled()
    say(win, { type: 'ready' })
    await flushPromises()
    expect(win.postMessage).toHaveBeenCalled()
  })

  it('shows the references of the project in a frame that runs nothing, and goes back', async () => {
    await w.find('[data-app-references]').trigger('click')
    await flushPromises()
    const about = w.find('[data-app-about]')
    expect(about.attributes('aria-modal')).toBe('true')
    expect(about.find('iframe').attributes('src')).toBe('https://demo.example.com/app/about')
    expect(about.find('iframe').attributes('sandbox')).toBe('allow-popups allow-popups-to-escape-sandbox')
    expect(document.activeElement).toBe(w.find('[data-about-close]').element)
    await about.trigger('keydown', { key: 'Escape' })
    expect(w.find('[data-app-about]').exists()).toBe(false)
    expect(document.activeElement).toBe(w.find('[data-app-references]').element)
  })

  it('hears nothing once closed', async () => {
    const win = page()
    say(win, { type: 'ready' })
    await flushPromises()
    const said = win.postMessage.mock.calls.length
    w.unmount()
    say(win, { type: 'refresh' })
    await vi.advanceTimersByTimeAsync(20_000)
    expect(win.postMessage).toHaveBeenCalledTimes(said)
    expect(unsubscribed).toHaveBeenCalled()
  })
})

describe("the office's map", () => {
  const openWindow = vi.fn(() => 'w1')
  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    setActivePinia(createPinia())
  })
  afterEach(() => vi.useRealTimers())

  it("reads the team again on a task of the project and a run, a burst in one, and every ten seconds on screen", async () => {
    const w = mount(OfficeAppFrame, {
      props: { app: app('office/1'), path: 'p/a.md' },
      global: { plugins: [i18n], provide: { openWindow } },
      attachTo: document.body,
    })
    const win = { postMessage: vi.fn() }
    Object.defineProperty(w.find('iframe').element, 'contentWindow', { value: win })
    window.dispatchEvent(new MessageEvent('message', { data: { bridge: 'office/1', type: 'ready' }, origin: 'https://demo.example.com', source: win as unknown as Window }))
    await vi.advanceTimersByTimeAsync(0)
    expect(read.team).toHaveBeenCalledTimes(1)
    events.note!({ path: 'p/tasks/t.md' })
    events.job!({ project: 'p' })
    events.job!({ pipeline: 'p/run.md' })
    events.job!({ project: 'q', pipeline: 'q/run.md' })
    await vi.advanceTimersByTimeAsync(400)
    expect(read.team).toHaveBeenCalledTimes(2)
    events.job!({ project: 'q', pipeline: 'q/run.md' })
    await vi.advanceTimersByTimeAsync(400)
    expect(read.team).toHaveBeenCalledTimes(2)
    // Behind another tab the window has no rectangle: it asks nothing.
    const root = w.find('[data-office-app]').element as HTMLElement
    const rects = vi.spyOn(root, 'getClientRects').mockReturnValue([] as unknown as DOMRectList)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(read.team).toHaveBeenCalledTimes(2)
    rects.mockReturnValue([{}] as unknown as DOMRectList)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(read.team).toHaveBeenCalledTimes(3)
    w.unmount()
  })
})
