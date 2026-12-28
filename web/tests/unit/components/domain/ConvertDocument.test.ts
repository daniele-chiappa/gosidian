import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import enConvert from '@catalogs/convert.en.json'
import type { PluginApp } from '@/api/layouts'

const api = vi.hoisted(() => ({
  attach: vi.fn(async (f: File, project?: string) => ({ path: `${project}/attachments/${f.name}`, filename: f.name, markdown: '' })),
}))
vi.mock('@/api/attach', () => ({ attachFile: api.attach }))

import ConvertDocument from '@/components/domain/ConvertDocument.vue'

const ORIGIN = 'https://convert.example.com'
const app: PluginApp = { plugin: 'demo', name: 'browser', title: 'Demo', url: ORIGIN + '/browser/', origin: ORIGIN, note_type: '', bridge: 'convert/1', status: 'ok' }
const picture = (name: string) => ({ name, mime: 'image/png', data: new ArrayBuffer(3) })

describe('ConvertDocument (IMP-254)', () => {
  let w: ReturnType<typeof open>
  function open() {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: enConvert } })
    return mount(ConvertDocument, { props: { app }, global: { plugins: [i18n] }, attachTo: document.body })
  }
  async function choose(name: string) {
    const input = w.find('[data-convert-file]')
    Object.defineProperty(input.element, 'files', { value: [new File(['the document'], name)], configurable: true })
    await input.trigger('change')
  }
  // happy-dom loads no page in an iframe: the frame's window is the test's.
  function page() {
    const win = { postMessage: vi.fn() }
    Object.defineProperty(w.find('[data-convert-frame]').element, 'contentWindow', { value: win, configurable: true })
    const say = async (msg: object) => {
      window.dispatchEvent(new MessageEvent('message', { data: { bridge: 'convert/1', ...msg }, origin: ORIGIN, source: win as unknown as Window }))
      await w.vm.$nextTick()
    }
    return { win, say }
  }
  const done = { type: 'converted', markdown: '# Minutes\n\n![a](fig-1.png)\n', title: 'Minutes', pages: 0, tables: 2, pictures: [picture('fig-1.png')], engine: 'demo 1' }

  beforeEach(() => {
    vi.useFakeTimers()
    api.attach.mockClear()
    setActivePinia(createPinia())
    w = open()
  })
  afterEach(() => {
    w.unmount()
    vi.useRealTimers()
  })

  it('frames the page only while a document is converted, and uploads nothing meanwhile', async () => {
    expect(w.find('iframe').exists()).toBe(false)
    await choose('minutes.docx')
    const frame = w.find('[data-convert-frame]')
    expect(frame.attributes('src')).toContain(ORIGIN + '/browser/?')
    expect(frame.attributes('sandbox')).toBe('allow-scripts allow-same-origin allow-downloads allow-popups')
    const { win, say } = page()
    await say({ type: 'ready' })
    expect(win.postMessage.mock.calls[0]![0].file.name).toBe('minutes.docx')
    await say(done)
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.find('[data-convert-preview]').text()).toContain('# Minutes')
    expect(w.find('[data-convert-facts]').text()).toBe('minutes.docx · 2 tables · 1 picture')
    expect(w.emitted('chosen')).toEqual([['minutes']])
    expect(w.emitted('ready')!.at(-1)).toEqual([true, 'Minutes'])
    expect(api.attach).not.toHaveBeenCalled()
  })

  it('makes the text of the note, the document and its pictures attached once', async () => {
    await choose('minutes.docx')
    await page().say(done)
    const text = await w.vm.note('The "minutes"', 'p')
    expect(text).toContain('source: "[[p/attachments/minutes.docx]]"')
    expect(text).toContain('converter: demo 1')
    expect(text).toContain('![a](/vault-files/p/attachments/fig-1.png)')
    // The note's name was taken: the form asks again.
    await w.vm.note('Minutes', 'p')
    expect(api.attach.mock.calls.map(([f, p]) => [f.name, p])).toEqual([
      ['minutes.docx', 'p'],
      ['fig-1.png', 'p'],
    ])
  })

  it('attaches again in another project, whose readers may not see the first', async () => {
    await choose('minutes.docx')
    await page().say(done)
    await w.vm.note('Minutes', 'p')
    const text = await w.vm.note('Minutes', 'q')
    expect(text).toContain('[[q/attachments/minutes.docx]]')
    expect(text).toContain('![a](/vault-files/q/attachments/fig-1.png)')
    expect(text).not.toContain('p/attachments')
  })

  it('leaves the document out when it is not to be kept', async () => {
    await choose('minutes.docx')
    await page().say({ ...done, markdown: 'text', pictures: [] })
    await w.find('[data-convert-keep]').setValue(false)
    expect(await w.vm.note('Minutes', 'p')).not.toContain('source')
    expect(api.attach).not.toHaveBeenCalled()
  })

  it('converts a document chosen while another is, in a frame of its own', async () => {
    await choose('long.pdf')
    const first = w.find('iframe').element
    const old = page()
    await old.say({ type: 'ready' })
    await choose('minutes.docx')
    expect(w.find('iframe').element).not.toBe(first)
    const next = page()
    await old.say({ ...done, title: 'Long' })
    expect(w.find('[data-convert-preview]').exists()).toBe(false)
    await next.say({ type: 'ready' })
    expect(next.win.postMessage.mock.calls[0]![0].file.name).toBe('minutes.docx')
    await next.say(done)
    expect(w.emitted('ready')!.at(-1)).toEqual([true, 'Minutes'])
  })

  it('keeps a presentation too, and says a pipeline may make another note of what is kept', async () => {
    await choose('slides.pptx')
    await page().say(done)
    expect(w.find('[data-convert-keep-hint]').text()).toContain('another note')
    expect(await w.vm.note('Slides', 'p')).toContain('source: "[[p/attachments/slides.pptx]]"')
    expect(api.attach.mock.calls.map(([f]) => f.name)).toEqual(['slides.pptx', 'fig-1.png'])
    await w.find('[data-convert-keep]').setValue(false)
    expect(w.find('[data-convert-keep-hint]').exists()).toBe(false)
  })

  it.each([
    [{ code: 'no_text' }, 'convert it on the server, which reads the text in pictures'],
    [{ code: 'too_large', limit: 50 * 1024 * 1024 }, 'larger than the 50 MB'],
    [{ code: 'timeout', limit: 120 }, 'more than 120 seconds'],
    [{ code: 'unreadable', detail: 'bad zip' }, 'bad zip'],
  ])('says why it was not converted: %o', async (msg, says) => {
    await choose('scan.pdf')
    await page().say({ type: 'failed', ...msg })
    expect(w.find('[data-convert-problem]').text()).toContain(says)
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.emitted('ready')!.at(-1)).toEqual([false, ''])
  })

  it('stops when asked, and when the page does not answer', async () => {
    await choose('a.pdf')
    await w.find('[data-convert-stop]').trigger('click')
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.find('[data-convert-problem]').exists()).toBe(false)
    await choose('a.pdf')
    await vi.advanceTimersByTimeAsync(20_000)
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.find('[data-convert-problem]').text()).toContain('does not answer')
  })

  it('takes no other kind of file, and no text longer than a note the web UI writes', async () => {
    await choose('a.txt')
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.find('[data-convert-problem]').text()).toContain('Only PDF')
    await choose('a.xlsx')
    await page().say({ ...done, markdown: 'x'.repeat(1 << 20) })
    expect(w.find('[data-convert-problem]').text()).toContain('1 MiB')
    expect(w.emitted('ready')!.at(-1)).toEqual([false, ''])
  })
})
