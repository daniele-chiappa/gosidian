import client from './client'

// The .ics import into a calendar being edited, and the calendar links of a
// note (IMP-240, F3). Apart from api/calendar.ts: only the calendar's window
// and the admin's list ask for them, out of the first load.

/** One kind of thing an import left out or took in otherwise. */
export interface ImportNote {
  /** Names it for the words of calendar.import_note.<code>. */
  code: string
  /** Its particular: a rule's part, a zone's name. */
  detail?: string
  /** What it says in English. */
  message: string
  /** How many events had it, and the titles of the first ones. */
  count: number
  events?: string[]
}

export interface ImportResult {
  /** The calendar with the events added, not saved. */
  yaml: string
  added: number
  already?: number
  /** How many events the calendar has now. */
  events: number
  left_out?: ImportNote[]
  changed?: ImportNote[]
}

/** The events of an .ics added to the calendar `yaml` as the editor holds it. */
export async function importICS(ics: string, yaml: string): Promise<ImportResult> {
  const { data } = await client.post<ImportResult>('/calendar/import', { ics, yaml })
  return data
}

export interface CalendarLink {
  id: string
  created: string
  /** The path of the link, /cal/<secret>.ics: only when it is made. */
  url?: string
}

/** The account's link of a note, and whether the instance gives links. */
export async function calendarLink(path: string): Promise<{ enabled: boolean; feed: CalendarLink | null }> {
  const { data } = await client.get<{ enabled: boolean; feed: CalendarLink | null }>('/calendar/feeds', { params: { path } })
  return data
}

/** A new link of a note for the account, in place of the one it had. */
export async function makeCalendarLink(path: string): Promise<CalendarLink> {
  const { data } = await client.post<CalendarLink>('/calendar/feeds', { path })
  return data
}

/** A link revoked: the account's own, or any for the admin. */
export async function revokeCalendarLink(id: string): Promise<void> {
  await client.delete('/calendar/feeds', { params: { id } })
}

export interface AdminCalendarLink {
  id: string
  path: string
  user_id: string
  username?: string
  created: string
}

/** The links of the instance, for the admin. */
export async function adminCalendarLinks(): Promise<{ enabled: boolean; feeds: AdminCalendarLink[] }> {
  const { data } = await client.get<{ enabled: boolean; feeds: AdminCalendarLink[] }>('/admin/calendar-feeds')
  return data
}

/** The address a calendar app subscribes to: https, and webcal for the apps that open it. */
export function linkAddresses(path: string, origin = window.location.origin): { https: string; webcal: string } {
  const https = new URL(path, origin).toString()
  return { https, webcal: https.replace(/^https?:/, 'webcal:') }
}
