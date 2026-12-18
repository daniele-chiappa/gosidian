import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'

const api = vi.hoisted(() => ({ fetch: vi.fn(), post: vi.fn(), status: vi.fn() }))
vi.mock('@/api/discussions', () => ({
  fetchDiscussion: api.fetch,
  postDiscussion: api.post,
  setDiscussionStatus: api.status,
}))
const sse = vi.hoisted(() => ({ listeners: new Map<string, (p: unknown) => void>() }))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({ on: (topic: string, fn: (p: unknown) => void) => sse.listeners.set(topic, fn) }),
}))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: vi.fn(), identify: vi.fn() }),
}))

import MarkdownPreview from '@/components/domain/MarkdownPreview.vue'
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

async function mountDiscussion() {
  const w = mount(MarkdownPreview, {
    props: { html, notePath: 'p/rag.md' },
    global: { plugins: [i18n()], provide: { openWindow: vi.fn() } },
  })
  await vi.waitFor(() =>
    expect(w.find('[data-discussion-status], [role="alert"]').exists()).toBe(true),
  )
  await flushPromises()
  return w
}

describe('DiscussionBlock (IMP-265)', () => {
  beforeEach(() => {
    api.fetch.mockReset()
    api.post.mockReset()
    api.status.mockReset()
    sse.listeners.clear()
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
    // A message of an agent, in the note of the day: read on from the last.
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
    expect(api.fetch).toHaveBeenLastCalledWith('p/rag.md', '20261218-104300.000-c3d4', 200)
    expect(w.findAll('[data-discussion-messages] li')).toHaveLength(3)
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
})
