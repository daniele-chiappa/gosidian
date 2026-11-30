import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { calendarText, isRuleProblem, parseCalendar } from 'plancia-calendar'

// The format's contract (ADR-041): the reader the web UI edits with, from
// plancia-calendar, and the server's Go reader say the same of every
// example of docs/calendars/examples, but for the checks of a rule's days,
// which only the server makes. vitest runs from web/.
const root = '../docs/calendars/examples'
type Want = { problems?: { line?: number; message: string }[]; text?: string }
const expected = JSON.parse(readFileSync(join(root, 'expected.json'), 'utf8')) as Record<string, Want>
const sorted = (ps: { line?: number; message: string }[]) =>
  ps
    .map((p) => ({ line: p.line ?? 0, message: p.message }))
    .sort((a, b) => a.line - b.line || (a.message < b.message ? -1 : a.message > b.message ? 1 : 0))

describe('the calendar format, in the web UI and on the server', () => {
  it('covers every example', () => {
    const files = ['valid', 'invalid'].flatMap((d) =>
      readdirSync(join(root, d))
        .filter((f) => f.endsWith('.yaml'))
        .map((f) => `${d}/${f}`),
    )
    expect(Object.keys(expected).sort()).toEqual(files.sort())
  })

  it.each(Object.entries(expected))('%s', (name, want) => {
    const { calendar, problems } = parseCalendar(readFileSync(join(root, name), 'utf8'))
    expect(sorted(problems)).toEqual(sorted((want.problems ?? []).filter((p) => !isRuleProblem(p.message))))
    expect(calendarText(calendar, 'Europe/Rome')).toBe(want.text ?? '')
  })
})
