import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

// A block a plugin's app draws inside the note (IMP-263): the preview asks
// the apps when the note has code of a language it does not draw, frames
// the app of an inline block while it is on screen, one at a time, and
// opens the app's window from «Open in the editor».

const store = { open: vi.fn(), identify: vi.fn() }
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => store,
}))

const apps = vi.fn(async () => [
  {
    plugin: 'gesto',
    name: 'gesto',
    title: 'Gesto',
    url: 'https://gesto.example.com/app/',
    origin: 'https://gesto.example.com',
    note_type: 'gesto',
    bridge: 'block/1',
    block: 'gesto',
    inline: true,
    status: 'ok',
  },
])
vi.mock('@/composables/pluginApps', () => ({ pluginApps: () => apps() }))

import MarkdownPreview from '@/components/domain/MarkdownPreview.vue'
import { forgetBlocks } from '@/composables/inlineLive'
import { i18n } from '@/locales'

// The observer of each block, which the test drives.
const observers: { cb: IntersectionObserverCallback; el?: Element }[] = []
class FakeObserver {
  cb: IntersectionObserverCallback
  constructor(cb: IntersectionObserverCallback) {
    this.cb = cb
    observers.push(this)
  }
  observe(el: Element) {
    ;(this as { el?: Element }).el = el
  }
  disconnect() {}
}

function show(i: number, ratio: number) {
  const o = observers[i]!
  o.cb([{ isIntersecting: ratio > 0, intersectionRatio: ratio } as IntersectionObserverEntry], o as never)
}

const block = (y: string) => `<pre><code class="language-gesto">${y}</code></pre>`

describe('a block an app draws inside the note (IMP-263)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    forgetBlocks()
    observers.length = 0
    vi.stubGlobal('IntersectionObserver', FakeObserver)
    apps.mockClear()
  })
  afterEach(() => vi.unstubAllGlobals())

  it('frames the app while the block is on screen, one at a time, and opens the editor', async () => {
    const openWindow = vi.fn(() => 'w1')
    const w = mount(MarkdownPreview, {
      props: {
        html: '<p>Prima</p>' + block('reps: 10\n') + '<pre><code class="language-yaml">a: 1\n</code></pre>' + block('reps: 8\n'),
        notePath: 'salute/esercizi/squat.md',
      },
      global: { plugins: [i18n], provide: { openWindow } },
    })
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(apps).toHaveBeenCalled()
    expect(w.findAll('[data-app-block]')).toHaveLength(2)
    // The YAML of another language stays code.
    expect(w.find('code.language-yaml').exists()).toBe(true)
    // Nothing on screen yet: no frame.
    expect(w.find('[data-app-block-frame]').exists()).toBe(false)

    show(0, 1)
    show(1, 0.5)
    await flushPromises()
    const frames = w.findAll('[data-app-block-frame]')
    expect(frames).toHaveLength(1)
    const src = new URL(frames[0]!.attributes('src')!)
    expect(src.origin + src.pathname).toBe('https://gesto.example.com/app/')
    expect(src.searchParams.get('view')).toBe('inline')
    expect(src.searchParams.get('host')).toBe('gosidian')
    expect(frames[0]!.attributes('sandbox')).toBe('allow-scripts allow-same-origin allow-downloads allow-popups')

    // The second starts on a click, and the first stops.
    const blocks = w.findAll('[data-app-block]')
    await blocks[1]!.find('[data-app-block-start]').trigger('click')
    expect(blocks[0]!.find('[data-app-block-frame]').exists()).toBe(false)
    expect(blocks[1]!.find('[data-app-block-frame]').exists()).toBe(true)

    await blocks[0]!.find('[data-app-block-edit]').trigger('click')
    expect(openWindow).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'app', props: { path: 'salute/esercizi/squat.md' } }),
    )
    await blocks[0]!.find('[data-app-block-code]').trigger('click')
    expect(blocks[0]!.find('.gosidian-app-block__code code.language-gesto').text()).toBe('reps: 10')
  })

  it('leaves the block its code without an inline app, and asks nothing for the languages it draws', async () => {
    apps.mockResolvedValueOnce([])
    const w = mount(MarkdownPreview, {
      props: { html: block('reps: 10\n'), notePath: 'p/n.md' },
      global: { plugins: [i18n], provide: { openWindow: vi.fn() } },
    })
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(w.find('[data-app-block]').exists()).toBe(false)
    expect(w.find('code.language-gesto').exists()).toBe(true)
    apps.mockClear()
    mount(MarkdownPreview, {
      props: { html: '<pre><code class="language-mermaid">graph TD\n</code></pre><p>x</p>', notePath: 'p/n.md' },
      global: { plugins: [i18n], provide: { openWindow: vi.fn() } },
    })
    await flushPromises()
    expect(apps).not.toHaveBeenCalled()
  })
})
