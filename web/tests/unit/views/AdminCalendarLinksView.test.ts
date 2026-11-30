import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'

const api = vi.hoisted(() => ({
  enabled: true,
  feeds: [] as { id: string; path: string; user_id: string; username?: string; created: string }[],
  revoked: [] as string[],
}))
vi.mock('@/api/calendarLinks', () => ({
  adminCalendarLinks: async () => ({ enabled: api.enabled, feeds: api.feeds }),
  revokeCalendarLink: async (id: string) => {
    api.revoked.push(id)
    api.feeds = api.feeds.filter((f) => f.id !== id)
  },
}))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))
const opened = vi.hoisted(() => [] as unknown[])
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: (s: unknown) => opened.push(s) }),
}))

import AdminCalendarLinksView from '@/views/admin/AdminCalendarLinksView.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
const mountView = async () => {
  const w = mount(AdminCalendarLinksView, { global: { plugins: [i18n()] } })
  await vi.waitFor(() => expect(w.text()).not.toBe(''), { timeout: 10000 })
  await flushPromises()
  return w
}

describe('AdminCalendarLinksView (IMP-240, F3)', () => {
  beforeEach(() => {
    api.enabled = true
    api.revoked.length = 0
    opened.length = 0
    api.feeds = [
      { id: 'a1', path: 'team/turni.md', user_id: 'u1', username: 'bob', created: '2026-11-22T10:00:00Z' },
      { id: 'b2', path: 'team/ferie.md', user_id: 'u2', created: '2026-11-21T10:00:00Z' },
    ]
  })

  it('lists the links with their note and account, opens a note, revokes a link', async () => {
    const w = await mountView()
    const rows = w.findAll('[data-calendar-links] tbody tr')
    expect(rows.map((r) => r.findAll('td').slice(0, 2).map((td) => td.text()))).toEqual([
      ['team/turni.md', 'bob'],
      ['team/ferie.md', 'u2'],
    ])
    await rows[0]!.find('td button').trigger('click')
    expect(opened).toEqual([expect.objectContaining({ type: 'note', props: { path: 'team/turni.md' } })])
    await w.find('[data-calendar-link-revoke="a1"]').trigger('click')
    await flushPromises()
    expect(api.revoked).toEqual(['a1'])
    expect(w.findAll('[data-calendar-links] tbody tr')).toHaveLength(1)
  })

  it('says how the links come on when they are off', async () => {
    api.enabled = false
    api.feeds = []
    const w = await mountView()
    expect(w.find('[data-calendar-links-off]').text()).toContain('GOSIDIAN_CALENDAR_FEEDS=true')
    expect(w.text()).toContain('No links.')
  })
})
