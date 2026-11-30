import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { defineComponent, h } from 'vue'
import enUI from '@catalogs/ui.en.json'

// The drawing is plancia-calendar's (its tests draw with it): a stand-in
// that shows what it is given, asks for the times and opens a link.
vi.mock('@/components/domain/calendarView', () => ({
  CalendarView: defineComponent({
    props: { modelValue: String, load: Function, readonly: Boolean },
    emits: ['link', 'open-row'],
    setup:
      (p, { emit }) =>
      () =>
        h('div', { class: 'stand-in', 'data-readonly': String(p.readonly) }, [
          h('pre', p.modelValue),
          h('button', { class: 'times', onClick: () => p.load?.({ from: '2026-11-01', to: '2026-11-30' }) }),
          h('button', { class: 'note', onClick: () => emit('link', { target: '[[p/plan#Steps|the plan]]' }) }),
          h('button', { class: 'site', onClick: () => emit('link', { target: 'https://example.com/a' }) }),
          h('button', { class: 'row', onClick: () => emit('open-row', { time: { event: -1, title: 'A', start: '2026-11-24', row: 'p/plans/a.md' } }) }),
        ]),
  }),
}))
const asked = vi.hoisted(() => ({ times: [] as unknown[][] }))
vi.mock('@/api/calendar', () => ({
  calendarTimes: async (...args: unknown[]) => {
    asked.times.push(args)
    return { line: 0, timezone: 'Europe/Rome', times: [] }
  },
  forCalendar: (times: unknown[]) => times,
}))
const NOTE = '# N\n\n```calendar\ncalendar: 1\nevents: []\n```\n\n```calendar\ncalendar: 1\nevents: []\n```\n'
vi.mock('@/api/notes', () => ({
  getNote: async (path: string) => ({ path, title: 'N', size: 0, mod_time: '', content: NOTE, etag: 'e1' }),
  updateNote: vi.fn(),
}))
vi.mock('@/stores/access', () => ({ useAccessStore: () => ({ canWrite: () => true }) }))
const store = { open: vi.fn(), identify: vi.fn() }
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => store,
}))

import MarkdownPreview from '@/components/domain/MarkdownPreview.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
const block = '<pre><code class="language-calendar">calendar: 1\nevents: []\n</code></pre>'

async function mountNote(more: Record<string, unknown> = {}) {
  const openWindow = vi.fn(() => 'w1')
  const w = mount(MarkdownPreview, {
    props: {
      html: `<h1>N</h1>${block}${block}`,
      notePath: 'p/n.md',
      diagramsEditable: true,
      diagramLinks: { 'p/plan#Steps': 'p/plan.md' },
      ...more,
    },
    global: { plugins: [i18n()], provide: { openWindow } },
  })
  await vi.waitFor(() => expect(w.findAll('.stand-in')).toHaveLength(2), { timeout: 4000 })
  return { w, openWindow }
}

describe('a calendar in a note (IMP-240, F2)', () => {
  beforeEach(() => {
    asked.times.length = 0
  })

  it('is drawn read only, its times asked of the server for its YAML', async () => {
    const { w } = await mountNote()
    expect(w.find('.stand-in').attributes('data-readonly')).toBe('true')
    await w.find('.times').trigger('click')
    await flushPromises()
    // The note's path: this to the calendar's sources.
    expect(asked.times).toEqual([['calendar: 1\nevents: []\n', '2026-11-01', '2026-11-30', 'p/n.md']])
  })

  it('opens the note of a row its sources bring (F4)', async () => {
    const { w, openWindow } = await mountNote()
    await w.find('.row').trigger('click')
    expect(openWindow).toHaveBeenCalledWith(expect.objectContaining({ type: 'note', props: { path: 'p/plans/a.md' } }))
  })

  it('shows its code, and opens the second block in the calendar window', async () => {
    const { w, openWindow } = await mountNote()
    const second = w.findAll('[data-calendar]')[1]!
    await second.find('[data-calendar-code]').trigger('click')
    expect(second.find('code').text()).toBe('calendar: 1\nevents: []')
    expect(second.find('.stand-in').exists()).toBe(false)
    await second.find('[data-calendar-edit]').trigger('click')
    await vi.waitFor(() => expect(openWindow).toHaveBeenCalled())
    expect(openWindow).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'calendar', key: 'calendar:p/n.md#1', props: { path: 'p/n.md', index: 1 } }),
    )
  })

  it('has no «Edit» for who may not change the note', async () => {
    const { w } = await mountNote({ diagramsEditable: false })
    expect(w.find('[data-calendar-edit]').exists()).toBe(false)
  })

  it('opens the note of an event at its heading, and an address in a tab', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const { w, openWindow } = await mountNote()
    await w.find('.note').trigger('click')
    expect(openWindow).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'note', props: expect.objectContaining({ path: 'p/plan.md', anchor: 'Steps' }) }),
    )
    await w.find('.site').trigger('click')
    expect(open).toHaveBeenCalledWith('https://example.com/a', '_blank', 'noopener,noreferrer')
    open.mockRestore()
  })
})
