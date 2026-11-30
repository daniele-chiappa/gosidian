import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CalendarLabels } from 'plancia-calendar'

// The words plancia-calendar shows, in the language of the app (IMP-240),
// and the days and hours as the reader's locale writes them.

type Weekday = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'
const WEEKDAYS: readonly Weekday[] = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun']

// plancia-calendar names a week of the month in English: 1st … 5th, last.
const NTH: Record<string, string> = {
  '1st': 'first',
  '2nd': 'second',
  '3rd': 'third',
  '4th': 'fourth',
  '5th': 'fifth',
  last: 'last',
}

/** The long name of Sunday in locale, as plancia-calendar writes a weekday. */
function sundayName(locale: string): string {
  try {
    return new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'UTC' }).format(new Date('2026-11-29T00:00:00Z'))
  } catch {
    return ''
  }
}

/**
 * The locale the days and hours are written in: the browser's own for the
 * app's language (en-GB for English in Britain); else the app's language
 * with the region of the browser's first language (en-IT for English in an
 * Italian browser), so the week and the hours are the reader's country's;
 * else the language alone. Its week starts on the day it says, Monday when
 * it says none, and its hours are of 12 or 24 as it writes them.
 */
export function calendarLocale(lang: string, preferred: readonly string[] = navigator.languages ?? []) {
  const same = preferred.find((l) => l.split('-')[0]!.toLowerCase() === lang)
  let region: string | undefined
  try {
    region = preferred[0] ? new Intl.Locale(preferred[0]).maximize().region : undefined
  } catch {
    region = undefined
  }
  const tag = same ?? (region ? `${lang}-${region}` : lang)
  let locale = lang
  let firstDay: Weekday = 'mon'
  let hour12 = false
  try {
    const l = new Intl.Locale(tag) as Intl.Locale & {
      getWeekInfo?: () => { firstDay: number }
      weekInfo?: { firstDay: number }
      getHourCycles?: () => string[]
      hourCycles?: string[]
    }
    locale = l.toString()
    const info = l.getWeekInfo?.() ?? l.weekInfo
    if (info && info.firstDay >= 1 && info.firstDay <= 7) firstDay = WEEKDAYS[info.firstDay - 1]!
    const cycles = l.getHourCycles?.() ?? l.hourCycles
    hour12 = cycles?.length
      ? cycles[0] === 'h12' || cycles[0] === 'h11'
      : new Intl.DateTimeFormat(locale, { hour: 'numeric' }).resolvedOptions().hour12 === true
  } catch {
    // An unknown tag: the language, Monday and 24 hours.
  }
  return { locale, firstDay, hour12 }
}

export function useCalendarLabels() {
  const { t, locale } = useI18n()
  const where = computed(() => calendarLocale(locale.value))
  const labels = computed<Partial<CalendarLabels>>(() => {
    const sunday = sundayName(where.value.locale)
    return {
      views: {
        month: t('calendar.view_month'),
        week: t('calendar.view_week'),
        day: t('calendar.view_day'),
        list: t('calendar.view_list'),
      },
      viewsName: t('calendar.views_name'),
      previous: t('calendar.previous'),
      next: t('calendar.next'),
      today: t('calendar.today'),
      newEvent: t('calendar.new_event'),
      grid: t('calendar.grid'),
      allDay: t('calendar.all_day'),
      more: (n) => t('calendar.more', { n }),
      dayName: (day, count) => t('calendar.day_name', { day, n: count }, count),
      noTimes: t('calendar.no_times'),
      loading: t('calendar.loading'),
      failed: t('calendar.failed'),
      truncated: t('calendar.truncated'),
      problems: t('calendar.problems'),
      line: t('calendar.line'),
      repeats: t('calendar.repeats'),
      changed: t('calendar.changed'),
      row: t('calendar.row'),
      editEvent: t('calendar.edit_event'),
      oneTime: t('calendar.one_time'),
      title: t('calendar.title'),
      date: t('calendar.date'),
      start: t('calendar.start'),
      end: t('calendar.end'),
      startTime: t('calendar.start_time'),
      endTime: t('calendar.end_time'),
      repeat: t('calendar.repeat'),
      repeatNone: t('calendar.repeat_none'),
      units: {
        day: t('calendar.unit_day'),
        week: t('calendar.unit_week'),
        month: t('calendar.unit_month'),
        year: t('calendar.unit_year'),
      },
      every: t('calendar.every'),
      on: t('calendar.on'),
      monthDay: (day) => t('calendar.month_day', { day }),
      monthNth: (nth, weekday) => {
        const which = NTH[nth] ?? 'first'
        // Sunday has a gender of its own in some languages (la prima domenica).
        const group = weekday === sunday ? 'month_nth_sunday' : 'month_nth'
        return t(`calendar.${group}.${which}`, { weekday })
      },
      monthLast: t('calendar.month_last'),
      monthAsWritten: t('calendar.month_as_written'),
      ends: t('calendar.ends'),
      endsNever: t('calendar.ends_never'),
      endsOn: t('calendar.ends_on'),
      endsAfter: t('calendar.ends_after'),
      times: t('calendar.times'),
      cycle: t('calendar.cycle'),
      cycleNone: t('calendar.cycle_none'),
      cycleOn: t('calendar.cycle_on'),
      cycleOff: t('calendar.cycle_off'),
      cycleAsWritten: t('calendar.cycle_as_written'),
      skip: t('calendar.skip'),
      pause: t('calendar.pause'),
      add: t('calendar.add'),
      remove: t('calendar.remove'),
      from: t('calendar.from'),
      to: t('calendar.to'),
      remind: t('calendar.remind'),
      remindCalendar: (leads) =>
        leads.length === 0
          ? t('calendar.remind_calendar_none')
          : t('calendar.remind_calendar', { leads: leads.map((l) => (l === '0' ? t('calendar.remind_at_start') : l)).join(', ') }),
      remindNone: t('calendar.remind_none'),
      remindOwn: t('calendar.remind_own'),
      remindHelp: (allDay, at) => (allDay ? t('calendar.remind_help_all_day', { at }) : t('calendar.remind_help')),
      place: t('calendar.place'),
      note: t('calendar.note'),
      noteHelp: t('calendar.note_help'),
      tags: t('calendar.tags'),
      tagsHelp: t('calendar.tags_help'),
      text: t('calendar.text'),
      save: t('calendar.save'),
      cancel: t('calendar.cancel'),
      delete: t('calendar.delete'),
      close: t('calendar.close'),
      needTitle: t('calendar.need_title'),
      needDate: t('calendar.need_date'),
      needTime: t('calendar.need_time'),
      needTimes: t('calendar.need_times'),
      endBeforeStart: t('calendar.end_before_start'),
      badNote: t('calendar.bad_note'),
      badRemind: t('calendar.bad_remind'),
      remindInDays: t('calendar.remind_in_days'),
      tooManyReminders: t('calendar.too_many_reminders'),
      scopeSave: t('calendar.scope_save'),
      scopeDelete: t('calendar.scope_delete'),
      scopeMove: t('calendar.scope_move'),
      scopes: {
        this: t('calendar.scope_this'),
        following: t('calendar.scope_following'),
        all: t('calendar.scope_all'),
      },
      scopeNoThis: t('calendar.scope_no_this'),
      scopeNoFollowing: t('calendar.scope_no_following'),
      scopeNoAll: t('calendar.scope_no_all'),
      ok: t('calendar.ok'),
      readOnly: t('calendar.read_only'),
    }
  })
  return { labels, where }
}
