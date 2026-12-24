import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/locales'
import MediaPreview from '@/components/domain/MediaPreview.vue'
import TablePreview from '@/components/domain/TablePreview.vue'

// The line under an image or a table: its size as everywhere in the web UI.
const file = (size?: number) => ({ path: 'p/attachments/a', url: '/vault-files/p/attachments/a', mime: 'x/y', size })
const mountOf = (view: typeof MediaPreview | typeof TablePreview, size?: number) =>
  mount(view as typeof MediaPreview, {
    props: { media: file(size), captionHtml: '', notePath: 'p/a.md' },
    global: { plugins: [i18n] },
  })

describe('the metadata line of a media note', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('gives the path, the type and the size', () => {
    expect(mountOf(MediaPreview, 1468006).find('figcaption').text()).toBe('p/attachments/a · x/y · 1.4 MB')
    expect(mountOf(MediaPreview, 12595).find('figcaption').text()).toBe('p/attachments/a · x/y · 12 KB')
    expect(mountOf(MediaPreview).find('figcaption').text()).toBe('p/attachments/a · x/y')
  })

  it('adds the rows of a table', async () => {
    vi.stubGlobal('fetch', async () => new Response('a,b\n1,2\n3,4\n'))
    const w = mountOf(TablePreview, 512)
    await flushPromises()
    expect(w.text()).toContain('p/attachments/a · x/y · 512 B · 2 rows')
  })
})
