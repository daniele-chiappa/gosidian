import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'

const api = vi.hoisted(() => ({ fetch: vi.fn(), post: vi.fn(), status: vi.fn(), seen: vi.fn() }))
vi.mock('@/api/discussions', () => ({
  fetchDiscussion: api.fetch,
  postDiscussion: api.post,
  setDiscussionStatus: api.status,
  markDiscussionSeen: api.seen,
}))
const sse = vi.hoisted(() => ({ listeners: new Map<string, (p: unknown) => void>() }))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({ on: (topic: string, fn: (p: unknown) => void) => sse.listeners.set(topic, fn) }),
}))
// A spy around the real sanitizer: happy-dom does not run DOMPurify
// faithfully (tests/e2e/sanitize.local.spec.ts checks it in a browser).
vi.mock('@/components/domain/sanitizePreview', async (orig) => {
  const real = await orig<typeof import('@/components/domain/sanitizePreview')>()
  return { ...real, sanitizePreviewHtml: vi.fn(real.sanitizePreviewHtml) }
})
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: vi.fn(), identify: vi.fn() }),
}))

import MarkdownPreview from '@/components/domain/MarkdownPreview.vue'
import { sanitizePreviewHtml } from '@/components/domain/sanitizePreview'
import { hasDiscussion, splitViews } from '@/components/views/segments'

const html =
  '<p>Il RAG.</p><pre><code class="language-discussion">team: squadra\ntopic: Il RAG in due\n</code></pre>'
const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })

function page(over: Record<string, unknown> = {}) {
  return {
    path: 'p/rag.md',
    team: 'p/squadra.md',
    folder: 'p/rag',
    topic: 'Il RAG in due',
    status: 'open',
    chair: 'capo',
    roles: { capo: 75, dev: 50, reviewer: 0 },
    approvers: ['alice'],
    wake: 'mention',
    messages: [
      {
        id: '20261218-104205.123-a1b2',
        at: '2026-12-18T10:42:05Z',
        author: 'dev',
        by: 'cli@x',
        level: 50,
        to: ['capo'],
        text: 'Due archivi, @capo?',
      },
    ],
    next: '20261218-104205.123-a1b2',
    you: { name: 'alice', person: true, level: 100 },
    ...over,
  }
}

// Every block mounted, unmounted after its test: a block left mounted
// would keep its signal of presence going.
const mounted: VueWrapper[] = []

async function mountDiscussion() {
  const w = mount(MarkdownPreview, {
    props: { html, notePath: 'p/rag.md' },
    global: { plugins: [i18n()], provide: { openWindow: vi.fn() } },
  })
  await vi.waitFor(() =>
    expect(w.find('[data-discussion-status], [role="alert"]').exists()).toBe(true),
  )
  await flushPromises()
  mounted.push(w)
  return w
}

describe('DiscussionBlock (IMP-265)', () => {
  beforeEach(() => {
    api.fetch.mockReset()
    api.post.mockReset()
    api.status.mockReset()
    api.seen.mockReset()
    api.seen.mockResolvedValue(undefined)
    sse.listeners.clear()
  })
  afterEach(() => {
    for (const w of mounted.splice(0)) if (!w.vm.$.isUnmounted) w.unmount()
  })

  it('cuts a ```discussion block out of the note', () => {
    expect(hasDiscussion(html)).toBe(true)
    const s = splitViews(html)
    expect(s.map((x) => x.kind)).toEqual(['html', 'discussion'])
    expect(s[1]).toMatchObject({
      kind: 'discussion',
      index: 0,
      source: 'team: squadra\ntopic: Il RAG in due\n',
    })
  })

  it('shows the discussion, writes a message with its priority and reads on when the server writes', async () => {
    api.fetch.mockResolvedValue(page())
    const w = await mountDiscussion()
    expect(api.fetch).toHaveBeenCalledWith('p/rag.md', undefined, 50)
    expect(w.find('[data-discussion-status]').text()).toBe('Open')
    expect(w.find('[data-discussion-roles]').text()).toContain('capo chair')
    expect(w.find('[data-discussion-roles]').text()).toContain('reviewer observer')
    expect(w.findAll('[data-discussion-messages] li')).toHaveLength(1)
    expect(w.find('[data-discussion-messages]').text()).toContain('Due archivi, @capo?')
    // The mentions offered are the roles that write and the approvers.
    expect(
      w.findAll('[data-discussion-mention]').map((b) => b.attributes('data-discussion-mention')),
    ).toEqual(['capo', 'dev', 'alice'])
    await w.find('[data-discussion-mention="dev"]').trigger('click')
    await w.find('[data-discussion-text]').setValue('@dev scrivi il piano')
    await w.find('[data-discussion-priority]').setValue('high')
    api.post.mockResolvedValue({
      wake: { woke: ['dev'] },
      message: {
        id: '20261218-104300.000-c3d4',
        at: '2026-12-18T10:43:00Z',
        author: 'alice',
        person: true,
        level: 100,
        text: '@dev scrivi il piano',
      },
    })
    await w.find('[data-discussion-form]').trigger('submit')
    await flushPromises()
    expect(w.find('[data-discussion-wake]').text()).toBe('Woken: dev.')
    expect(api.post).toHaveBeenCalledWith('p/rag.md', '@dev scrivi il piano', {
      replyTo: undefined,
      priority: 'high',
    })
    expect(w.findAll('[data-discussion-messages] li')).toHaveLength(2)
    // A message of an agent, in the note of the day: read on from the last
    // one read, not from one's own.
    api.fetch.mockResolvedValue(
      page({
        messages: [
          {
            id: '20261218-104400.000-e5f6',
            at: '2026-12-18T10:44:00Z',
            author: 'dev',
            level: 50,
            text: 'Fatto.',
          },
        ],
      }),
    )
    sse.listeners.get('note')!({ path: 'p/rag/2026-12-18.md' })
    await flushPromises()
    expect(api.fetch).toHaveBeenLastCalledWith('p/rag.md', '20261218-104205.123-a1b2', 200)
    expect(w.findAll('[data-discussion-messages] li')).toHaveLength(3)
  })

  it('reads a message written just before its own', async () => {
    api.fetch.mockResolvedValue(page())
    const w = await mountDiscussion()
    const message = (id: string, author: string) => ({ id, at: '2026-12-18T10:43:00Z', author, level: 50, text: `From ${author}` })
    // An agent's message comes a moment before the person's: the answer to
    // the person's arrives first, then the event of the note of the day.
    const before = message('20261218-104259.900-aaaa', 'capo')
    const own = message('20261218-104300.000-c3d4', 'alice')
    api.post.mockResolvedValue({ message: own })
    await w.find('[data-discussion-text]').setValue('Eccomi')
    await w.find('[data-discussion-form]').trigger('submit')
    await flushPromises()
    api.fetch.mockImplementation(async (_p: string, since = '') =>
      page({ messages: [before, own].filter((m) => m.id > since), next: own.id }),
    )
    sse.listeners.get('note')!({ path: 'p/rag/2026-12-18.md' })
    await flushPromises()
    expect(w.findAll('[data-discussion-messages] li').map((li) => li.attributes('data-id')).slice(1)).toEqual([before.id, own.id])
  })

  it('does not put the messages of the discussion shown before in the next one', async () => {
    api.fetch.mockResolvedValue(page())
    const w = await mountDiscussion()
    let late: (p: unknown) => void = () => {}
    api.fetch.mockReturnValueOnce(new Promise((r) => (late = r)))
    sse.listeners.get('note')!({ path: 'p/rag/2026-12-18.md' })
    const next = { ...page().messages[0]!, id: '20261218-110000.000-bbbb', text: 'Altro' }
    api.fetch.mockResolvedValue(page({ path: 'p/altra.md', folder: 'p/altra', messages: [next], next: next.id }))
    await w.setProps({ notePath: 'p/altra.md' })
    await flushPromises()
    late(page({ messages: [{ ...page().messages[0]!, id: '20261218-120000.000-cccc' }], next: '20261218-120000.000-cccc' }))
    await flushPromises()
    expect(w.findAll('[data-discussion-messages] li').map((li) => li.attributes('data-id'))).toEqual([next.id])
  })

  it('pauses for the chair level, and a closed discussion takes no message', async () => {
    api.fetch.mockResolvedValue(page())
    const w = await mountDiscussion()
    api.status.mockResolvedValue(undefined)
    api.fetch.mockResolvedValue(page({ status: 'closed' }))
    await w.find('[data-discussion-close]').trigger('click')
    await flushPromises()
    expect(api.status).toHaveBeenCalledWith('p/rag.md', 'closed')
    expect(w.find('[data-discussion-form]').exists()).toBe(false)
    expect(w.find('[data-discussion-readonly]').text()).toBe('The discussion is closed.')
    expect(w.find('[data-discussion-open]').exists()).toBe(true)
  })

  it('says whether a resident role listens, and draws the message of the server', async () => {
    const now = new Date().toISOString()
    api.fetch.mockResolvedValue(
      page({
        resident: ['dev', 'capo'],
        listening: { dev: now },
        messages: [
          {
            id: '20261218-104205.123-a1b2',
            at: now,
            author: 'gosidian',
            system: true,
            level: 100,
            priority: 'high',
            text: 'Paused at max_turns.',
          },
        ],
      }),
    )
    const w = await mountDiscussion()
    expect(w.find('[data-discussion-resident="dev"]').text()).toBe('listening')
    expect(w.find('[data-discussion-resident="capo"]').text()).toBe('not listening')
    expect(w.find('[data-discussion-messages] li').classes()).toContain('is-system')
    expect(w.find('[data-discussion-messages] li').text()).toContain('gosidian')
  })

  it('a participant sees no status buttons, and in a pause a person still writes', async () => {
    api.fetch.mockResolvedValue(
      page({ status: 'paused', you: { name: 'bob', person: true, level: 50 } }),
    )
    const w = await mountDiscussion()
    expect(
      w.find('[data-discussion-pause], [data-discussion-open], [data-discussion-close]').exists(),
    ).toBe(false)
    expect(w.find('[data-discussion-form]').exists()).toBe(true)
  })

  it('says while in sight that the discussion is open, offers the members of the project and says whom a mention told', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const visibility = Object.getOwnPropertyDescriptor(Document.prototype, 'visibilityState')
    let state = 'visible'
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state })
    try {
      api.fetch.mockResolvedValue(page({ members: ['alice', 'bob', 'carol'] }))
      const w = await mountDiscussion()
      expect(api.seen).toHaveBeenCalledWith('p/rag.md')
      expect(api.seen).toHaveBeenCalledTimes(1)
      vi.advanceTimersByTime(60_000)
      expect(api.seen).toHaveBeenCalledTimes(2)
      // Out of sight, no signal; back in sight, one at once.
      state = 'hidden'
      vi.advanceTimersByTime(60_000)
      document.dispatchEvent(new Event('visibilitychange'))
      expect(api.seen).toHaveBeenCalledTimes(2)
      state = 'visible'
      document.dispatchEvent(new Event('visibilitychange'))
      expect(api.seen).toHaveBeenCalledTimes(3)
      // The members of the project may be mentioned, but the person.
      expect(
        w.findAll('[data-discussion-mention]').map((b) => b.attributes('data-discussion-mention')),
      ).toEqual(['capo', 'dev', 'alice', 'bob', 'carol'])
      await w.find('[data-discussion-text]').setValue('@carol guarda qui')
      api.post.mockResolvedValue({
        wake: { told: ['carol'] },
        message: {
          id: '20261218-104300.000-c3d4',
          at: '2026-12-18T10:43:00Z',
          author: 'alice',
          person: true,
          level: 100,
          to: ['carol'],
          text: '@carol guarda qui',
        },
      })
      await w.find('[data-discussion-form]').trigger('submit')
      await flushPromises()
      expect(w.find('[data-discussion-wake]').text()).toBe('Notice for: carol.')
      w.unmount()
      vi.advanceTimersByTime(120_000)
      document.dispatchEvent(new Event('visibilitychange'))
      expect(api.seen).toHaveBeenCalledTimes(3)
    } finally {
      vi.useRealTimers()
      if (visibility) Object.defineProperty(document, 'visibilityState', visibility)
      else delete (document as unknown as Record<string, unknown>).visibilityState
    }
  })

  it("shows a message's Markdown as the server made it HTML, sanitized; without it, the text", async () => {
    api.fetch.mockResolvedValue(
      page({
        messages: [
          {
            id: '20261218-104205.123-a1b2',
            at: '2026-12-18T10:42:05Z',
            author: 'dev',
            level: 50,
            text: '**Due** archivi in [[piano]]',
          },
          {
            id: '20261218-104300.000-c3d4',
            at: '2026-12-18T10:43:00Z',
            author: 'capo',
            level: 75,
            text: '*testo* semplice',
          },
        ],
        html: {
          '20261218-104205.123-a1b2':
            '<p><strong>Due</strong> archivi in <a class="wikilink" data-preview-path="p/piano.md" href="/notes/p/piano.md">piano</a></p>',
        },
      }),
    )
    const w = await mountDiscussion()
    const [first, second] = w.findAll('[data-discussion-messages] li')
    const md = first!.find('.gosidian-discussion__text.is-markdown')
    expect(md.find('strong').text()).toBe('Due')
    expect(md.find('a[data-preview-path="p/piano.md"]').exists()).toBe(true)
    expect(sanitizePreviewHtml).toHaveBeenCalledWith(
      expect.stringContaining('<strong>Due</strong>'),
    )
    expect(second!.find('.is-markdown').exists()).toBe(false)
    expect(second!.find('.gosidian-discussion__text').text()).toBe('*testo* semplice')
    await w.find('[data-discussion-text]').setValue('- uno')
    api.post.mockResolvedValue({
      message: {
        id: '20261218-104400.000-e5f6',
        at: '2026-12-18T10:44:00Z',
        author: 'alice',
        person: true,
        level: 100,
        text: '- uno',
      },
      html: { '20261218-104400.000-e5f6': '<ul><li>uno</li></ul>' },
    })
    await w.find('[data-discussion-form]').trigger('submit')
    await flushPromises()
    expect(w.findAll('[data-discussion-messages] li')[2]!.find('.is-markdown li').text()).toBe(
      'uno',
    )
  })
})
