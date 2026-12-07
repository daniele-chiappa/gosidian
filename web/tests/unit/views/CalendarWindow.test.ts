import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { AxiosError, AxiosHeaders } from 'axios'
import { defineComponent, h } from 'vue'
import enUI from '@catalogs/ui.en.json'

// The calendar is plancia-calendar's (its own tests edit with it): here a
// stand-in that changes the YAML, shows the view and day it is given and
// asks for others, and opens a link, to test what the window does.
vi.mock('@/components/domain/calendarView', async () => {
  const lib = await import('plancia-calendar')
  return {
    encodeCalendarState: lib.encodeCalendarState,
    decodeCalendarState: lib.decodeCalendarState,
    CalendarView: defineComponent({
      props: { modelValue: String, load: Function, readonly: Boolean, view: String, date: String },
      emits: ['update:modelValue', 'update:view', 'update:date', 'link', 'open-row', 'move-row'],
      setup(p, { emit, expose }) {
        expose({ reload: () => asked.reloads++ })
        return () =>
          h('div', { class: 'stand-in', 'data-view': p.view ?? '', 'data-date': p.date ?? '' }, [
            h('pre', p.modelValue),
            h('button', { class: 'edit', onClick: () => emit('update:modelValue', 'calendar: 1\nevents: []\n') }),
            h('button', { class: 'next', onClick: () => emit('update:date', '2026-11-30') }),
            h('button', { class: 'month', onClick: () => emit('update:view', 'month') }),
            h('button', { class: 'link', onClick: () => emit('link', { target: '[[p/plan#Steps|the plan]]' }) }),
            h('button', { class: 'times', onClick: () => p.load?.({ from: '2026-11-23', to: '2026-11-29' }) }),
            h('button', { class: 'open-row', onClick: () => emit('open-row', { time: ROW }) }),
            h('button', { class: 'move-row', onClick: () => emit('move-row', { time: ROW, start: '2026-11-27', end: '2026-11-29' }) }),
          ])
      },
    }),
  }
})

// A row of a source, as forCalendar hands it to plancia-calendar.
const ROW = {
  event: -1, title: 'Plan A', start: '2026-11-24', end: '2026-11-26', all_day: true, row: 'p/plans/a.md', source: 0,
  field: 'due', end_field: 'until', movable: true, date_value: '2026-11-24', end_value: '2026-11-26 18:00',
}
const NOTE =
  '---\ntitle: N\ntype: calendar\n---\n\n```calendar\n# by hand\ncalendar: 1\nevents:\n  - {title: First, date: 2026-11-23}\n```\n\ntext\n\n```calendar\ncalendar: 1\nevents:\n  - {title: Second, date: 2026-11-24}\n```\n'
let remote = { content: NOTE, etag: 'e1' }
const updates: { content: string; ifMatch?: string }[] = []
let refuse = false
const patches = vi.hoisted(() => [] as { path: string; body: unknown }[])
vi.mock('@/api/notes', () => ({
  getNote: async (path: string) => ({ path, title: 'N', size: 0, mod_time: '', ...remote }),
  patchFrontmatter: async (path: string, body: unknown) => {
    patches.push({ path, body })
    return { path, title: 'A', size: 0, mod_time: '', content: '', etag: 'r2' }
  },
  updateNote: async (path: string, body: { content: string; ifMatch?: string }) => {
    if (refuse) {
      refuse = false
      throw new AxiosError('412', '412', undefined, undefined, {
        status: 412,
        statusText: 'Precondition Failed',
        data: { error: { code: 'concurrency.etag_mismatch' } },
        headers: {},
        config: { headers: new AxiosHeaders() },
      })
    }
    updates.push(body)
    remote = { content: body.content, etag: `e${updates.length + 1}` }
    return { path, title: 'N', size: 0, mod_time: '', ...remote }
  },
}))
const asked = vi.hoisted(() => ({
  times: [] as { yaml: string; from: string; to: string; path?: string }[],
  previews: [] as string[],
  reloads: 0,
}))
vi.mock('@/api/calendar', async (orig) => ({
  ...(await orig<typeof import('@/api/calendar')>()),
  calendarTimes: async (yaml: string, from: string, to: string, path?: string) => {
    asked.times.push({ yaml, from, to, path })
    return { line: 0, timezone: 'Europe/Rome', times: [] }
  },
}))
vi.mock('@/api/preview', () => ({
  renderPreviewData: async (markdown: string) => {
    asked.previews.push(markdown)
    return { html: '', views: [], diagramLinks: { 'p/plan#Steps': 'p/plan.md' } }
  },
}))
const links = vi.hoisted(() => ({
  enabled: false,
  imported: [] as { ics: string; yaml: string }[],
  made: [] as string[],
}))
vi.mock('@/api/calendarLinks', async (orig) => ({
  ...(await orig<typeof import('@/api/calendarLinks')>()),
  importICS: async (ics: string, yaml: string) => {
    links.imported.push({ ics, yaml })
    return {
      yaml: 'calendar: 1\nevents:\n  - {title: Imported, date: 2026-12-01}\n',
      added: 2,
      already: 1,
      events: 3,
      left_out: [{ code: 'alarm_kind', detail: 'ACTION:EMAIL', message: 'reminders an app does not show or sound (ACTION:EMAIL)', count: 1, events: ['Lesson'] }],
      changed: [{ code: 'zone_unknown', detail: 'Mars/Base', message: 'hours in the zone Mars/Base', count: 2 }],
    }
  },
  calendarLink: async () => ({ enabled: links.enabled, feed: null }),
  makeCalendarLink: async (path: string) => {
    links.made.push(path)
    return { id: 'abc', created: '2026-11-22T10:00:00Z', url: '/cal/s3cret.ics' }
  },
}))
vi.mock('@/stores/access', () => ({ useAccessStore: () => ({ canWrite: () => true }) }))
// The window's note events, for a test to fire.
const sse = vi.hoisted(() => ({ note: (_p: { path?: string; action?: string }) => {} }))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({
    on: (_topic: string, fn: typeof sse.note) => {
      sse.note = fn
      return () => {}
    },
  }),
}))
const windows = vi.hoisted(() => ({
  list: [] as { id: string; type: string; key: string }[],
  identify: vi.fn(),
  open: vi.fn(() => 'w-note'),
}))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ open: windows.open, identify: windows.identify, windows: windows.list }),
}))

import CalendarWindow from '@/views/CalendarWindow.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
const mountAt = async (index: number, state?: string) => {
  const openWindow = vi.fn(() => 'w-note')
  const w = mount(CalendarWindow, {
    props: { path: 'p/n.md', index, state },
    global: { plugins: [i18n()], provide: { openWindow } },
  })
  await vi.waitFor(() => expect(w.find('.stand-in, [data-calendar-missing]').exists()).toBe(true), {
    timeout: 10000,
  })
  return { w, openWindow }
}

/** Lets the lazy modules and the awaited calls settle: a few rounds, without counting on time. */
async function settle() {
  for (let i = 0; i < 5; i++) {
    await flushPromises()
    await new Promise((r) => setTimeout(r, 0))
  }
}

describe('CalendarWindow (IMP-240, F2)', () => {
  beforeEach(() => {
    remote = { content: NOTE, etag: 'e1' }
    updates.length = 0
    refuse = false
    asked.times.length = 0
    asked.previews.length = 0
    windows.list.splice(0, windows.list.length, { id: 'w1', type: 'calendar', key: 'calendar:p/n.md#1' })
    windows.identify.mockReset()
    links.enabled = false
    links.imported.length = 0
    links.made.length = 0
  })

  it('names itself in its heading', async () => {
    const { w } = await mountAt(0)
    expect(w.find('h1[data-window-heading]').text()).toBe('Calendar · n')
  })

  it('edits the index-th block and saves it in place, with the etag', async () => {
    const { w } = await mountAt(1)
    expect(w.find('.stand-in pre').text()).toContain('title: Second')
    await w.find('.edit').trigger('click')
    expect(w.emitted('dirty')?.at(-1)).toEqual([true])
    // The second block had no comment: nothing to say about them.
    expect(w.find('[data-calendar-comments]').exists()).toBe(false)
    await w.find('[data-calendar-save]').trigger('click')
    await settle()
    expect(updates).toEqual([
      {
        content: NOTE.replace(
          'calendar: 1\nevents:\n  - {title: Second, date: 2026-11-24}\n',
          'calendar: 1\nevents: []\n',
        ),
        ifMatch: 'e1',
      },
    ])
    expect(w.emitted('dirty')?.at(-1)).toEqual([false])
  })

  it('says, at the first change, that the comments written by hand go', async () => {
    const { w } = await mountAt(0)
    expect(w.find('[data-calendar-comments]').exists()).toBe(false)
    await w.find('.edit').trigger('click')
    expect(w.find('[data-calendar-comments]').text()).toContain('comments written by hand')
  })

  it('puts the calendar in the new version of a note that changed meanwhile', async () => {
    const { w } = await mountAt(1)
    await w.find('.edit').trigger('click')
    remote = { content: NOTE.replace('text', 'other text'), etag: 'e9' }
    refuse = true
    await w.find('[data-calendar-save]').trigger('click')
    await settle()
    expect(w.find('[data-calendar-conflict]').exists()).toBe(true)
    await w.find('[data-calendar-overwrite]').trigger('click')
    await settle()
    expect(updates.at(-1)).toEqual({
      content: NOTE.replace('text', 'other text').replace(
        'calendar: 1\nevents:\n  - {title: Second, date: 2026-11-24}\n',
        'calendar: 1\nevents: []\n',
      ),
      ifMatch: 'e9',
    })
    expect(w.find('[data-calendar-conflict]').exists()).toBe(false)
  })

  it('says when the block is no longer there', async () => {
    const { w } = await mountAt(5)
    expect(w.find('[data-calendar-missing]').exists()).toBe(true)
  })

  it('asks the server the times of the YAML as it is now, saved or not', async () => {
    const { w } = await mountAt(1)
    await w.find('.edit').trigger('click')
    await w.find('.times').trigger('click')
    await settle()
    // With the note's path: this to the calendar's sources (F4).
    expect(asked.times.at(-1)).toEqual({ yaml: 'calendar: 1\nevents: []\n', from: '2026-11-23', to: '2026-11-29', path: 'p/n.md' })
  })

  it('opens on the view and day of its address, and writes them back as they change', async () => {
    const { w } = await mountAt(1, 'week.2026-11-23')
    expect(w.find('.stand-in').attributes()).toMatchObject({ 'data-view': 'week', 'data-date': '2026-11-23' })
    await w.find('.next').trigger('click')
    expect(windows.identify).toHaveBeenLastCalledWith('w1', 'calendar:p/n.md#1', {
      path: 'p/n.md',
      index: 1,
      state: 'week.2026-11-30',
    })
    await w.find('.month').trigger('click')
    expect(windows.identify).toHaveBeenLastCalledWith('w1', 'calendar:p/n.md#1', {
      path: 'p/n.md',
      index: 1,
      state: 'month.2026-11-30',
    })
    expect(w.find('.stand-in').attributes()).toMatchObject({ 'data-view': 'month', 'data-date': '2026-11-30' })
  })

  it('opens the note of an event as the server resolves it, at its heading', async () => {
    const { w, openWindow } = await mountAt(1)
    await w.find('.link').trigger('click')
    await settle()
    expect(asked.previews.at(-1)).toBe('```calendar\ncalendar: 1\nevents:\n  - {title: Second, date: 2026-11-24}\n```\n')
    expect(openWindow).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'note', key: 'note:p/plan.md', props: expect.objectContaining({ path: 'p/plan.md', anchor: 'Steps' }) }),
    )
  })

  it('opens the note of a row, and moves its fields by the same days (F4)', async () => {
    const { w, openWindow } = await mountAt(1)
    await w.find('.open-row').trigger('click')
    expect(openWindow).toHaveBeenCalledWith(expect.objectContaining({ type: 'note', props: { path: 'p/plans/a.md' } }))
    patches.length = 0
    const reloads = asked.reloads
    await w.find('.move-row').trigger('click')
    await settle()
    // The hour of the end stays; each field is checked against the value seen.
    expect(patches).toEqual([
      { path: 'p/plans/a.md', body: { set: { due: '2026-11-27', until: '2026-11-29 18:00' }, expect: { due: '2026-11-24', until: '2026-11-26 18:00' } } },
    ])
    expect(asked.reloads).toBe(reloads + 1)
    expect(updates).toHaveLength(0)
  })

  it('reads the times again after the event stream came back', async () => {
    await mountAt(1)
    const reloads = asked.reloads
    sse.note({ action: 'resync' })
    await settle()
    expect(asked.reloads).toBe(reloads + 1)
  })

  it('adds the events of an .ics to the draft, and says what stayed out (F3)', async () => {
    const { w } = await mountAt(1)
    const input = w.find('[data-calendar-import-file]')
    Object.defineProperty(input.element, 'files', { value: [new File(['BEGIN:VCALENDAR'], 'x.ics')] })
    await input.trigger('change')
    await settle()
    expect(links.imported).toEqual([{ ics: 'BEGIN:VCALENDAR', yaml: 'calendar: 1\nevents:\n  - {title: Second, date: 2026-11-24}\n' }])
    expect(w.find('.stand-in pre').text()).toContain('title: Imported')
    expect(w.emitted('dirty')?.at(-1)).toEqual([true])
    const report = w.find('[data-calendar-import-report]')
    expect(report.find('[data-import-added]').text()).toBe('2 events added')
    expect(report.find('[data-import-already]').text()).toBe('1 was there already')
    expect(report.find('[data-import-note="alarm_kind"]').text()).toBe('reminders an app does not show or sound (ACTION:EMAIL) — 1 event: Lesson')
    expect(report.find('[data-import-note="zone_unknown"]').text()).toContain("the zone Mars/Base, which is not known: read as the calendar's hours — 2 events")
    // Nothing is saved until Save.
    expect(updates).toEqual([])
  })

  it('offers the calendar link only where the instance gives links, and makes one (F3)', async () => {
    let { w } = await mountAt(1)
    await settle()
    expect(w.find('[data-calendar-link]').exists()).toBe(false)
    w.unmount()
    links.enabled = true
    ;({ w } = await mountAt(1))
    await settle()
    await w.find('[data-calendar-link]').trigger('click')
    expect(w.find('[data-calendar-link-panel]').text()).toContain('read only')
    await w.find('[data-calendar-link-create]').trigger('click')
    await settle()
    expect(links.made).toEqual(['p/n.md'])
    const url = (w.find('[data-calendar-link-url]').element as HTMLInputElement).value
    expect(url).toBe(new URL('/cal/s3cret.ics', window.location.origin).toString())
    expect(w.find('[data-calendar-link-webcal]').attributes('href')).toBe(url.replace(/^https?:/, 'webcal:'))
    expect(w.find('[data-calendar-link-create]').text()).toBe('Make a new link')
  })
})
