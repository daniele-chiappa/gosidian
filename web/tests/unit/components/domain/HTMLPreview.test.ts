import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'

vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: vi.fn() }),
}))

import HTMLPreview from '@/components/domain/HTMLPreview.vue'

describe('HTMLPreview (BUG-117, S7-12)', () => {
  it('loads the page once per change, with the images it already has in it', async () => {
    const fetch = vi.fn(async () => new Response('data:image/png;base64,BBBB'))
    vi.stubGlobal('fetch', fetch)
    const img = '<img src="/vault-files/p/attachments/b.png">'
    const w = mount(HTMLPreview, {
      props: { html: `<p>v1</p>${img}`, path: 'p/n.html' },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })], provide: { openWindow: vi.fn() } },
    })
    // The text at once, the image when it comes.
    const page = () => w.find('iframe').attributes('srcdoc') ?? ''
    expect(page()).toContain('v1')
    expect(page()).not.toContain('BBBB')
    await flushPromises()
    expect(page()).toContain('BBBB')
    const loads: string[] = []
    const observer = new MutationObserver((l) => loads.push(...l.map(() => page())))
    observer.observe(w.find('iframe').element, { attributes: true, attributeFilter: ['srcdoc'] })
    await w.setProps({ html: `<p>v2</p>${img}` })
    await flushPromises()
    await new Promise((r) => setTimeout(r))
    observer.disconnect()
    expect(loads).toHaveLength(1)
    expect(loads[0]).toContain('v2')
    expect(loads[0]).toContain('BBBB')
    expect(fetch).toHaveBeenCalledTimes(1)
    vi.unstubAllGlobals()
  })

  it('keeps the newest version when an older rebuild finishes last', async () => {
    let release: (v: Response) => void = () => {}
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => (release = r))))
    const w = mount(HTMLPreview, {
      props: { html: '<p>v1</p><img src="/vault-files/p/attachments/a.png">', path: 'p/n.html' },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })], provide: { openWindow: vi.fn() } },
    })
    await flushPromises()
    await w.setProps({ html: '<p>v2</p>' })
    await flushPromises()
    release(new Response('data:image/png;base64,AAAA'))
    await flushPromises()
    const srcdoc = w.find('iframe').attributes('srcdoc') ?? ''
    expect(srcdoc).toContain('v2')
    expect(srcdoc).not.toContain('v1')
    vi.unstubAllGlobals()
  })
})
