import { describe, expect, it } from 'vitest'
import { calendarLocale } from '@/components/domain/calendarLabels'

// The days and hours as the reader's country writes them (IMP-240, F2).
describe('the locale of a calendar', () => {
  it('is the browser’s own for the app’s language', () => {
    expect(calendarLocale('en', ['en-US', 'it-IT'])).toMatchObject({ locale: 'en-US', firstDay: 'sun', hour12: true })
    expect(calendarLocale('en', ['it-IT', 'en-GB'])).toMatchObject({ locale: 'en-GB', firstDay: 'mon', hour12: false })
  })

  it('takes the region of the browser when none of its languages is the app’s', () => {
    expect(calendarLocale('en', ['it-IT'])).toMatchObject({ locale: 'en-IT', firstDay: 'mon', hour12: false })
    expect(calendarLocale('it', ['de'])).toMatchObject({ locale: 'it-DE', firstDay: 'mon', hour12: false })
  })

  it('is the language alone without a browser’s language', () => {
    expect(calendarLocale('it', [])).toMatchObject({ locale: 'it', firstDay: 'mon', hour12: false })
  })
})
