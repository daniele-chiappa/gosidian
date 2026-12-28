import { describe, expect, it, vi } from 'vitest'
import { createConvertBridge } from '@/composables/convertBridge'

const ORIGIN = 'https://app.example.com'
const picture = (name: string) => ({ name, mime: 'image/png', data: new ArrayBuffer(3) })

function setup() {
  const page = { postMessage: vi.fn() }
  const heard = { onProgress: vi.fn(), onConverted: vi.fn(), onFailed: vi.fn() }
  const file = new File(['x'], 'report.pdf')
  const bridge = createConvertBridge({ origin: ORIGIN, frame: () => page, theme: () => 'dark', lang: () => 'it', file, ...heard })
  const from = (msg: object, origin = ORIGIN, source: unknown = page) =>
    bridge.handle({ data: { bridge: 'convert/1', ...msg }, origin, source })
  return { page, heard, file, from }
}

describe('the bridge convert/1', () => {
  it('hands the document to the page of the app alone, once it says ready', () => {
    const s = setup()
    expect(s.from({ type: 'ready' }, 'https://evil.example.net')).toBe(false)
    expect(s.from({ type: 'ready' }, ORIGIN, {})).toBe(false)
    expect(s.from({ type: 'ready', bridge: 'tools/1' })).toBe(false)
    expect(s.page.postMessage).not.toHaveBeenCalled()
    s.from({ type: 'ready' })
    expect(s.page.postMessage.mock.calls).toEqual([[{ bridge: 'convert/1', type: 'convert', id: 1, file: s.file }, ORIGIN]])
  })

  it('gives what came of the document, each field checked', () => {
    const s = setup()
    s.from({ type: 'progress', stage: 'converting' })
    expect(s.heard.onProgress).toHaveBeenCalledWith('converting')
    s.from({
      type: 'converted',
      markdown: '# A',
      title: 'A',
      pages: 3,
      tables: -1,
      thin_pages: [2, 'x'],
      missing_pictures: 1,
      pictures: [picture('fig-1.png')],
      engine: 'e 1',
    })
    expect(s.heard.onConverted.mock.calls[0]![0]).toMatchObject({
      markdown: '# A',
      title: 'A',
      pages: 3,
      tables: 0,
      thinPages: [2],
      missingPictures: 1,
      pictures: [{ name: 'fig-1.png', mime: 'image/png' }],
      engine: 'e 1',
    })
  })

  it.each([
    ['no markdown', { pictures: [] }],
    ['no pictures', { markdown: 'a' }],
    ['a picture with a path', { markdown: 'a', pictures: [picture('../fig-1.png')] }],
    ['a picture of another kind', { markdown: 'a', pictures: [picture('fig-1.svg')] }],
    ['a picture without its bytes', { markdown: 'a', pictures: [{ name: 'fig-1.png', data: 'x' }] }],
  ])('takes no conversion with %s', (_, msg) => {
    const s = setup()
    s.from({ type: 'converted', ...msg })
    expect(s.heard.onConverted).not.toHaveBeenCalled()
    expect(s.heard.onFailed).toHaveBeenCalledWith('unreadable', 0, '')
  })

  it('says why a document was not converted, an unknown reason as unreadable', () => {
    const s = setup()
    s.from({ type: 'failed', code: 'too_large', limit: 10 })
    s.from({ type: 'failed', code: 'toString', detail: 'odd' })
    expect(s.heard.onFailed.mock.calls).toEqual([
      ['too_large', 10, ''],
      ['unreadable', 0, 'odd'],
    ])
  })
})
