import { describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { CalendarView, type CalendarLoad, type CalendarRange } from 'plancia-calendar'
import lab from './lab.json'

// The package draws what gosidian's server gives: lab.json holds the lab's
// demo calendar and its times from POST /api/v1/calendar, as taken on
// 2026-11-21 (IMP-240, F1).
const ranges = lab.ranges as Record<string, CalendarLoad>
const asked: CalendarRange[] = []
const load = (range: CalendarRange): CalendarLoad => {
  asked.push(range)
  const got = ranges[`${range.from}..${range.to}`]
  if (!got) throw new Error(`no times for ${range.from}..${range.to}`)
  return got
}

describe('plancia-calendar on the times of the server', () => {
  it('draws the week the server gives, and the cycle\'s week off without the shift', async () => {
    const w = mount(CalendarView, {
      props: { modelValue: lab.yaml, load, view: 'week', date: '2026-11-23', today: '2026-11-21', locale: 'it' },
    })
    await flushPromises()
    expect(asked.at(-1)).toEqual({ from: '2026-11-23', to: '2026-11-29' })
    const timed = w.findAll('.plancia-calendar__column .plancia-calendar__event').map((e) => e.attributes('aria-label'))
    expect(timed).toEqual([
      'Riunione di redazione, 10:00–11:00',
      'Lezione di fotografia, 18:00–19:30, Sala grande',
      'Lezione di fotografia, 18:00–19:30, Sala grande',
    ])
    const bars = w.findAll('.plancia-calendar__allday .plancia-calendar__event').map((e) => e.text())
    expect(bars).toEqual(['Consegna del catalogo', 'Mercatino'])
    expect(w.findAll('.plancia-calendar__event').some((e) => e.text().includes('Turno'))).toBe(false)
    w.unmount()
  })

  it('draws the month, the shifts of the weeks on', async () => {
    const w = mount(CalendarView, {
      props: { modelValue: lab.yaml, load, view: 'month', date: '2026-11-23', today: '2026-11-21', locale: 'it' },
    })
    await flushPromises()
    expect(asked.at(-1)).toEqual({ from: '2026-10-26', to: '2026-12-06' })
    const turni = w.findAll('.plancia-calendar__event').filter((e) => e.text().includes('Turno'))
    expect(turni.map((e) => e.element.closest('[data-day]')?.getAttribute('data-day'))).toEqual([
      '2026-11-02', '2026-11-04', '2026-11-09', '2026-11-11', '2026-11-16', '2026-11-18', '2026-11-30', '2026-12-02',
    ])
    expect(w.find('.plancia-calendar__title').text()).toBe('novembre 2026')
    w.unmount()
  })
})
