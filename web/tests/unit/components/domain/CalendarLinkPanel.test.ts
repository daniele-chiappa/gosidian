import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enCalendar from '@catalogs/calendar.en.json'
import enUI from '@catalogs/ui.en.json'

const api = vi.hoisted(() => ({ revoked: [] as string[], confirm: true }))
vi.mock('@/api/calendarLinks', async (orig) => ({
  ...(await orig<typeof import('@/api/calendarLinks')>()),
  makeCalendarLink: async () => ({ id: 'new', created: '2026-11-22T11:00:00Z', url: '/cal/s.ics' }),
  revokeCalendarLink: async (id: string) => {
    api.revoked.push(id)
  },
}))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => api.confirm) }))

import CalendarLinkPanel from '@/components/domain/CalendarLinkPanel.vue'
import CalendarImportReport from '@/components/domain/CalendarImportReport.vue'
import { linkAddresses } from '@/api/calendarLinks'

const i18n = () =>
  createI18n({ legacy: false, locale: 'en', messages: { en: { ...enUI, ...enCalendar, calendar: { ...enUI.calendar, ...enCalendar.calendar } } } })

describe('CalendarLinkPanel (IMP-240, F3)', () => {
  beforeEach(() => {
    api.revoked.length = 0
    api.confirm = true
  })

  it('says a link exists without its address, and revokes it once confirmed', async () => {
    const link = { id: 'old', created: '2026-11-20T09:00:00Z' }
    const w = mount(CalendarLinkPanel, { props: { path: 'p/n.md', link }, global: { plugins: [i18n()] } })
    expect(w.text()).toContain('You have a link, made on')
    expect(w.find('[data-calendar-link-url]').exists()).toBe(false)
    api.confirm = false
    await w.find('[data-calendar-link-revoke]').trigger('click')
    await flushPromises()
    expect(api.revoked).toEqual([])
    api.confirm = true
    await w.find('[data-calendar-link-revoke]').trigger('click')
    await flushPromises()
    expect(api.revoked).toEqual(['old'])
    expect(w.emitted('change')?.at(-1)).toEqual([null])
    expect(w.text()).toContain('The link is revoked.')
  })

  it('makes a link and passes it up', async () => {
    const w = mount(CalendarLinkPanel, { props: { path: 'p/n.md', link: null }, global: { plugins: [i18n()] } })
    expect(w.find('[data-calendar-link-create]').text()).toBe('Make the link')
    expect(w.find('[data-calendar-link-revoke]').exists()).toBe(false)
    await w.find('[data-calendar-link-create]').trigger('click')
    await flushPromises()
    expect(w.emitted('change')?.at(-1)).toEqual([{ id: 'new', created: '2026-11-22T11:00:00Z', url: '/cal/s.ics' }])
  })

  it('copies the address, or selects it where the clipboard is closed', async () => {
    const link = { id: 'new', created: '2026-11-22T11:00:00Z', url: '/cal/s.ics' }
    const w = mount(CalendarLinkPanel, { props: { path: 'p/n.md', link }, global: { plugins: [i18n()] }, attachTo: document.body })
    const input = w.find<HTMLInputElement>('[data-calendar-link-url]')
    const select = vi.spyOn(input.element, 'select')
    const writeText = vi.fn(async () => {})
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const button = w.findAll('button').find((b) => b.text() === 'Copy')!
    await button.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(input.element.value)
    expect(button.text()).toBe('Copied')
    expect(select).not.toHaveBeenCalled()
    writeText.mockRejectedValue(new Error('NotAllowedError'))
    await button.trigger('click')
    await flushPromises()
    expect(select).toHaveBeenCalled()
    w.unmount()
  })

  it('writes the address for https and for webcal', () => {
    expect(linkAddresses('/cal/s.ics', 'https://notes.example.org')).toEqual({
      https: 'https://notes.example.org/cal/s.ics',
      webcal: 'webcal://notes.example.org/cal/s.ics',
    })
  })
})

describe('CalendarImportReport (IMP-240, F3)', () => {
  it("says a code it has no words for in the server's English", () => {
    const report = { yaml: '', added: 0, events: 0, left_out: [{ code: 'future', message: 'something new', count: 1 }] }
    const w = mount(CalendarImportReport, { props: { report }, global: { plugins: [i18n()] } })
    expect(w.find('[data-import-note="future"]').text()).toBe('something new — 1 event')
    expect(w.find('[data-import-added]').text()).toBe('0 events added')
    // Nothing added: nothing to save.
    expect(w.text()).not.toContain('not saved yet')
  })
})
