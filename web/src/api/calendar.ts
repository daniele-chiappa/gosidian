import type { CalendarTime } from 'plancia-calendar'
import client from './client'
import type { PatchFrontmatterBody } from './notes'

/** A time of a calendar as POST /api/v1/calendar gives it (IMP-240). */
export interface CalendarTimeData {
  /** The index of the event in its block; none for a row. */
  event?: number
  id?: string
  title: string
  /** A day (YYYY-MM-DD) without hours; RFC 3339 with the calendar's offset otherwise. */
  start: string
  end?: string
  all_day?: boolean
  place?: string
  /** The event's note: a [[note]] or an address. */
  link?: string
  text?: string
  tags?: string[]
  repeats?: boolean
  /** The day the rule gave a time changed or moved. */
  changed_from?: string
  /** A row a source of the calendar brings (F4): its note, its source, the fields of its days. */
  row?: string
  source?: number
  field?: string
  end_field?: string
  /** The reader may change its days; date_value and end_value are then its fields as written. */
  movable?: boolean
  date_value?: string
  end_value?: string
}

/** One calendar with its times in the days asked. */
export interface CalendarBlockTimes {
  line: number
  title?: string
  /** The calendar's zone, the instance's when it says none. */
  timezone: string
  times: CalendarTimeData[]
  truncated?: boolean
  /** What is wrong in it, by line of its YAML; 0 for the calendar as a whole. */
  problems?: { line: number; message: string }[]
}

/**
 * The times of a calendar's YAML, saved or not, from `from` to `to`
 * (YYYY-MM-DD, both included). The server works the rules out: the web UI
 * never does.
 */
export async function calendarTimes(yaml: string, from: string, to: string, path?: string): Promise<CalendarBlockTimes> {
  type Wire = Omit<CalendarBlockTimes, 'problems'> & { problems?: { line?: number; message: string }[] }
  const { data } = await client.post<{ calendars: Wire[] }>('/calendar', { yaml, from, to, ...(path ? { path } : {}) })
  const got = data.calendars[0]
  if (!got) throw new Error('no calendar in the answer')
  // The server leaves out the line of a problem of the whole calendar.
  return { ...got, problems: got.problems?.map((p) => ({ line: p.line ?? 0, message: p.message })) }
}

/** The times as plancia-calendar takes them: a row's event, which it does not read, is -1. */
export function forCalendar(times: CalendarTimeData[]): CalendarTime[] {
  return times.map((t) => ({ ...t, event: t.event ?? -1 }))
}

const DAY = 86_400_000

/** A field's value as written moved by days: its day changes, an hour after it stays. */
function shiftValue(value: string, days: number): string {
  const d = new Date(`${value.slice(0, 10)}T00:00:00Z`)
  return new Date(d.getTime() + days * DAY).toISOString().slice(0, 10) + value.slice(10)
}

/**
 * The frontmatter edit that moves a row to start on day `start`
 * (YYYY-MM-DD): its date field and its end field, when it has one, by the
 * same days, each checked against the value seen. Null when the row does
 * not move.
 */
export function rowMove(t: CalendarTimeData, start: string): PatchFrontmatterBody | null {
  if (!t.row || !t.movable || !t.field || !t.date_value) return null
  const days = Math.round((Date.parse(`${start}T00:00:00Z`) - Date.parse(`${t.start.slice(0, 10)}T00:00:00Z`)) / DAY)
  if (!Number.isFinite(days) || days === 0) return null
  const set: Record<string, string> = { [t.field]: shiftValue(t.date_value, days) }
  const expect: Record<string, string> = { [t.field]: t.date_value }
  if (t.end_field && t.end_value) {
    set[t.end_field] = shiftValue(t.end_value, days)
    expect[t.end_field] = t.end_value
  }
  return { set, expect }
}
