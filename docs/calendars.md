# Calendars

A calendar is a block of YAML in a note: its events, the days and hours
of each, and the rules that repeat them (IMP-240, ADR-041). The YAML is
the source of truth: an agent reads and writes it as text, the server
checks it and computes the days of the repeated events, and the web UI
draws them. No one else works a rule out, so the agents, the web UI and
the exports always see the same days.

````markdown
# Courses

```calendar
calendar: 1
timezone: Europe/Rome
events:
  - title: Lesson
    date: 2026-11-23
    time: 18:00-19:30
    repeat: {every: 2 weeks, on: [mon, thu], until: 2027-06-30}
    skip: [2026-12-24]
    place: Main hall
    note: "[[courses/programme]]"
```
````

**Where calendars go**:
- in a ```` ```calendar ```` block inside any note;
- or in a note with `type: calendar` in its frontmatter that holds one such block. Without a `type` key, the tag `type:calendar` makes it one too, as for `memory_query`. `memory_calendar` reads these notes by itself; a block in another note is read when the note is named.

**What the server does with them**:
- it checks every block, both when a note is written (the call's notes say the problems) and in the lint rule `calendar-invalid`;
- it counts the `[[links]]` of the events (`note:`) as links of the note, so they show as backlinks;
- it says each calendar in words to the agents, with its next ten times (`memory_get`, field `calendars`);
- it gives the times between two days: to the agents with `memory_calendar`, to the web UI with `POST /api/v1/calendar`.

## The calendar

| Field | |
|---|---|
| `calendar` | The format, `1`. Optional. |
| `title`, `description` | Optional. |
| `timezone` | The zone of the hours, an IANA name (`Europe/Rome`). Without it, the instance's (`[automations] timezone`, else `TZ`). |
| `remind` | The [reminders](#reminders) of the events that write none: a lead or a list. |
| `remind_at` | The hour of an all-day event's reminders, `HH:MM`; `09:00` without it. |
| `events` | The list of the events. |

An empty block is an empty calendar.

## An event

| Field | |
|---|---|
| `title` | Required. |
| `date` | A day, `YYYY-MM-DD`. With `time`, its hours. |
| `time` | `HH:MM-HH:MM`, or `HH:MM` for a moment. An end before the start ends the day after (`22:00-02:00`); `24:00` ends at midnight. |
| `from`, `to` | Instead of `date`: days (`2026-12-03` to `2026-12-06`, both included), or days with hours (`2026-11-27 22:00` to `2026-11-28 06:00`; `to` may be an hour alone, of the same day or the day after). |
| `repeat` | The rule, below. |
| `skip` | The days of the rule left out: a day or a list. |
| `pause` | The periods of the rule left out: `[{from, to}]`, both included. |
| `changes` | Single times changed, below. |
| `remind` | Its own [reminders](#reminders), in place of the calendar's; `[]` for none. |
| `id` | Letters, digits, `-` and `_`, unique in the calendar. The web UI's editor writes one; the `.ics` feed and the reminders need it. |
| `place`, `text` | Free text. |
| `note` | A `[[note]]`, or an `http(s)` address. |
| `tags` | A tag or a list. |

## Repeats

`repeat` is a mapping, or `every` alone (`repeat: 2 weeks`).

| Field | |
|---|---|
| `every` | `day`, `week`, `month` or `year`, with a number before for more: `2 weeks`, `3 months`. |
| `on` | For weeks, the weekdays: `[mon, thu]`. For months, the days (`15`, `-1` for the last, `-3` for the third from the end), the weekdays (`tue`: every Tuesday of the month), or one of the weeks of a weekday (`2nd tue`, `last fri`; `1st` to `5th`). Without `on`, the first date's weekday or day. Days and years take no `on`. |
| `until` | The last day a time may start on. |
| `times` | How many times. The days skipped count too, as in iCalendar. |
| `cycle` | Periods on and off, counted from the first date's: `{on: 3, off: 1}` (3 weeks yes, 1 no), or a list, `[1, 1, 0, 1]`. With `every` of one period. |

The rules mean what iCalendar's do (RFC 5545), with weeks from Monday:
- `every` is `FREQ` and `INTERVAL`, `on` is `BYDAY` or `BYMONTHDAY`, `until` and `times` are `UNTIL` and `COUNT`, `skip` is `EXDATE`, `changes` are the times with a `RECURRENCE-ID`;
- a day a month or a year lacks is not a time: `every: month` from the 31st skips the months of 30 days, from 29 February the years that are not leap years;
- the first date is a time when the rule gives it, and the lint says when it does not;
- `pause` and `cycle` have no iCalendar equivalent: an export says a pause as days skipped, and a cycle as one rule for each period on.

**Hours** are those of the calendar's zone: a lesson at 18:00 stays at 18:00 when the clocks change. An hour that does not exist that day (02:30 when the clocks go forward) is the hour after (03:30); one that comes twice is its first time.

## Changes

A time of a repeated event changed by itself, named by the day the rule gives it:

```yaml
changes:
  - {date: 2027-01-18, time: 19:00-20:30}          # other hours
  - {date: 2027-01-21, move: 2027-01-22}           # another day
  - {date: 2027-02-01, cancel: true}               # cancelled
  - {date: 2027-02-04, title: Exam, place: Room 2} # another title, place, note or text
```

A change of a day the rule does not give is a problem. The times of a change keep the event's days, and a cancelled one changes nothing else.

## Reminders

```yaml
remind: 30m          # each event that writes none
remind_at: "08:00"   # the hour of an all-day event's
events:
  - {title: Meeting, id: meeting, date: 2026-11-24, time: 10:00-11:30, remind: [1d, 15m]}
  - {title: Catalogue due, id: catalogue, date: 2026-12-03, remind: [1w, 0]}
  - {title: Coffee break, id: coffee, date: 2026-11-25, time: "16:00", remind: []}
```

- A lead is how long before each time a reminder goes: `0` at the start, or a number with `m`, `h`, `d` or `w` (`15m`, `2h`, `1d`, `1w`). At most 4 for an event and 4 weeks before; the same one twice (`60m` and `1h`) counts once.
- For an event with hours, `m` and `h` are the minutes and hours before its start, `d` and `w` the days before at its hour: `1d` before a time at 10:00 is 10:00 the day before, when the clocks change too.
- An all-day event takes days only, at `remind_at`: `0` is the day itself, `1d` the day before. The calendar's leads in minutes or hours are not for its all-day events.
- Each time of a rule has its reminders: a time moved has them before its new day and hour, one cancelled or skipped has none.
- An event with reminders needs an `id`, and the lint asks for it. Without `remind` there are none: there is no default.
- The server works out when they go, as it does the times: `memory_calendar` and `POST /api/v1/calendar` give each time its `reminders` (RFC 3339, the first first).
- The [calendar links](#calendar-links) give them as `VALARM`s, for the apps that keep them, and an `.ics` [imported](#importing-an-ics-file) brings its own.
- A [pipeline `on: calendar`](pipelines.md#on-a-calendars-reminders) sends them, in their minute: the calendar says when, the pipeline to whom and how, most often with a plugin's `notify.send`. Who writes an event, an agent too, does not choose who is told. Without such a pipeline, or with the pipelines off, nobody is told, and `memory_get` and the writes of the note say so.

## Dates from the databases

`sources` brings the rows of a database to a calendar, on the days of one of their date fields: a plan's deadline, the day a bug was found. The rows stay in their notes; the calendar holds only where to find them.

```yaml
calendar: 1
events: []
sources:
  - from: p/plans
    date: due
    end: due_end
    title: name
    where: ["status in [draft, in-progress]"]
  - from: p/docs/bugs
    date: found
```

- `from` is a folder, as a [view](vault/views.md)'s: its notes, and those of a database only its rows (`rows:` of its schema). `date` names the field of a row's first day, `end` (optional) that of its last, included, and `title` (optional) the field of its title, else the note's.
- `where` are the view's conditions, each written as a text, `"field op value"`; `this` is the note of the calendar.
- A row is a day, or days, without hours: a database's dates are days (`YYYY-MM-DD`). It shows when its days touch those asked, and an `end` before `date` is one day.
- The rows are read with the reader's scope, as the views: a reader sees only the rows of the notes they may read. A rollup is not a date: its value is computed when the rows are read.
- At most 10 sources in a calendar and 500 rows of each for a request.

In the web UI a row is drawn in outline, apart from the events, and marked as a database row. A click opens its note; in the calendar window, for who may change the row, a drag to another day moves its fields: `date`, and `end` by the same days, an hour written after the day kept. The frontmatter changes with the values seen checked, so a row changed meanwhile is not overwritten. From the keyboard, the row's note opens and its date changes in its properties. The editor never changes a row, and writes the sources back as they are.

In a calendar link (below) each row is an all-day event, read with the scope of the link's account: the rows of the past year and of the years to come.

## In the web UI

A ```` ```calendar ```` block is drawn where it stands in its note, and so
is the block of a calendar note embedded with `![[ ]]`, by
[plancia-calendar](https://github.com/daniele-chiappa/plancia/tree/main/calendar):
- **Month**, **Week**, **Day** and **List** views. An event of several days is a bar across them, and the times a day of the month has no room for are a **+N** that opens the day. Below 600 px the calendar starts with the list.
- An event's `note` opens its note, at the heading it names, or its address in a tab.
- **Code** shows the YAML as written. What is wrong in it is listed above the calendar, line by line.
- The times come from `POST /api/v1/calendar`: the web UI never works a rule out.

**Edit**, for who may change the note, opens the calendar window:
- a click on a day or an hour makes an event, a click on a time opens its form, and a time can be dragged to another day or hour;
- the form's **Reminders** are the calendar's (it lists them), none, or the event's own; they are the event's, so a change of them is for all its times, or for those from one on;
- for a repeated event it asks which times a change is for: this one (a `changes` entry), this one and the following (the rule ends the day before and a new event goes on, its cycle in phase), or all of them;
- the times shown are those of the YAML as it is being edited, saved or not;
- **Save** writes the block back in its note, and nothing else. The editor writes it in its full form, with an `id` for each event: comments written by hand in the block go, and the window says so at the first change;
- a note changed meanwhile is not overwritten: the window offers to reload it, or to put this calendar in the new version;
- the window's address keeps the view and the day it shows.

The **+** of a folder makes a calendar note, `type: calendar` with an empty block, and opens its window.

## Importing an .ics file

**Import .ics** in the calendar window adds the events of a file (exported from Google Calendar, Outlook, Apple Calendar, Thunderbird) to the calendar being edited, and says what came in. Nothing is saved until **Save**. For an agent, `memory_ingest` of an `.ics` does the same on a note: a new note (`type: calendar`), or a note that exists, whose first calendar gets the events (a note without one gets a calendar at its end); `dry_run: true` shows the result without writing, `as: attachment` keeps the file as it is.

What comes in:
- `VEVENT`: `SUMMARY` is the title, `LOCATION` the place, `DESCRIPTION` the text, `CATEGORIES` the tags, an `http(s)` `URL` the note; each event gets an `id` from its title, as the editor makes them;
- `DTSTART`, `DTEND` or `DURATION`: days, or hours in the calendar's zone. A new calendar takes the file's zone (`X-WR-TIMEZONE`, or the zone most events say) and its name (`X-WR-CALNAME`). The zones of Outlook (`W. Europe Standard Time`) are read as their IANA zone, from [CLDR](https://cldr.unicode.org)'s table. Hours in another zone are said in the calendar's;
- `RRULE` with `FREQ` `DAILY`, `WEEKLY`, `MONTHLY` or `YEARLY`, `INTERVAL`, `COUNT` or `UNTIL`, `BYDAY` (`2TU`, `-1FR` in a month), `BYMONTHDAY`, `BYSETPOS` with one weekday, `WKST`; a daily rule on some weekdays is a weekly one on them;
- `EXDATE` is `skip`; a `VEVENT` with `RECURRENCE-ID` is a `changes` entry, moved, at other hours, renamed, or cancelled (`STATUS:CANCELLED`). A time changed in a way a change does not say (other days, or no hours) is cancelled, and comes in as an event of its own; so do the times of `RDATE`;
- a `DTSTART` that is not a date of its rule is a time of its own (iCalendar counts it as the first), and the rule starts from its next date;
- a `VALARM` an app shows or sounds (`ACTION:DISPLAY` or `AUDIO`), before the start, is a [reminder](#reminders) of its event: `-PT15M` is `15m`, `-PT2H` is `2h`, `-P1D` is `1d` (the day before at the same hour), `-PT24H` is `24h`. An all-day event's are at the hour of the calendar's all-day reminders: `-PT15H` is `1d` at 09:00. A new calendar, or one whose all-day events have no reminders, takes the hour of the file's first as its `remind_at`. At most 4 for an event, and 4 weeks before.

What stays out, and the import lists it with the events it was in: to-dos and journal entries, the reminders the format does not say (an e-mail, at a date of their own, from the end, repeated, after the start, more than 4 weeks before, more than 4, an all-day one at another hour), participants, attachments, the rules the format does not say (`FREQ=HOURLY`, `BYWEEKNO`, `BYYEARDAY`, `-2MO`, a yearly rule on a weekday), `RANGE=THISANDFUTURE`, and the events cancelled. An event with the title, first day and hours of one the calendar has is not added again: importing a file twice adds nothing the second time. An import is not a subscription: a file changed later is imported again.

## Calendar links

A **calendar link** gives the calendars of a note, read only, to a calendar app that subscribes to it: the phone's, Outlook, Google Calendar. The links are off until the admin turns them on (`[calendar] feeds = true`, `GOSIDIAN_CALENDAR_FEEDS=true`, [configuration](configuration.md)).

- **Calendar link**, in the calendar window, makes the account's link of the note: an address `https://<server>/cal/<secret>.ics`, and the same as `webcal://` for the apps that open it. It shows once: the server keeps only a hash of the secret. A new link takes the place of the one before, which stops working; **Revoke** closes it.
- Each account that reads the note has its own link. At each read the server checks again that the account is there, enabled, and reads the note: a link of an account disabled, or of one whose access went, answers 404. A note renamed or moved keeps its links, a note deleted closes them.
- The admin sees the links of the instance in **Admin → Calendar links**, with their note and account, and revokes any.
- A link is read at most 60 times an hour (`[calendar] feed_requests_per_hour`); each read is in the audit, as are the links made, revoked and refused.
- In the file each event is a `VEVENT` with its rule: `pause` becomes dates skipped (`EXDATE`), `cycle` a rule for each period on, the times changed a `VEVENT` with `RECURRENCE-ID`. The zone's changes of hour are in a `VTIMEZONE`. An event's [reminders](#reminders) are `VALARM`s to show (`TRIGGER:-PT15M`, `-P1D` the day before at the same hour, an all-day event's from its midnight at `remind_at`, `-PT15H` the day before at 09:00), in each time changed too: the apps that keep them remind by themselves, without a pipeline. Many drop them from the calendars they subscribe to, Google Calendar for one: there a [pipeline `on: calendar`](pipelines.md#on-a-calendars-reminders) is what tells. The UID of an event is its `id` with the link's: so the apps follow an event from one read to the next, and a note with a link gets a lint warning for each event without an `id` (the editor writes one). An event's `[[note]]` does not go out; an address does, as `URL`.

## Reading the times

`memory_calendar(from, to, project?, notes?, limit?)` and `POST /api/v1/calendar` give each time with:
- `start` and `end`: a day for an event without hours, `end` its last day (absent for one day); otherwise RFC 3339 with the offset of the calendar's zone (`end` absent for a moment);
- `all_day`, `title`, `id`, `place`, `link` (the event's `note`), `text`, `tags`;
- `repeats`, and `changed_from`, the day the rule gave a time changed or moved;
- `event`, the event's index in its block (REST), and `note` and `line`, the note and the block's line (`memory_calendar`);
- for a row of a source, no `event` but `row` (its note), `source` (the source's index) and `field` and `end_field`, the fields of its days; for the web UI `movable`, and then `date_value` and `end_value`, the fields as written. `POST /api/v1/calendar` takes `path` with `yaml`, the note the calendar is of, for `this`.

A request spans at most ten years, and gives at most 5000 times for each calendar (`memory_calendar`: 200 by default, 2000 at most); `truncated` says there were more.

## Limits

A calendar has at most 2000 events, 10 sources and 256 KiB of YAML. A cycle has at most 104 periods.

The examples in [`calendars/examples`](calendars/examples) are read by the server's tests, with what it makes of each in `expected.json`: its problems, its text and its times from 2026-11-01 to 2027-03-31.
