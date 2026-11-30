// plancia-calendar and its CSS load the first time a note shows a
// calendar, or a calendar is edited: a chunk of their own, out of the
// app's first load (IMP-240).
import 'plancia-calendar/style.css'

export {
  CalendarView,
  parseCalendar,
  writeCalendar,
  encodeCalendarState,
  decodeCalendarState,
  CALENDAR_VIEWS,
} from 'plancia-calendar'
