/**
 * The arithmetic of a view's chart (IMP-171), apart from its drawing: the
 * position of a value along an axis, clean ticks, the runs of a line
 * between its gaps. ViewChart draws with them.
 */

const DAY = 86_400_000

/** A date as the notes write it, "2026-12-05" a local day, as milliseconds. */
export function parseDate(v: string): number | null {
  const d = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v.trim())
  if (d) return new Date(Number(d[1]), Number(d[2]) - 1, Number(d[3])).getTime()
  const t = Date.parse(v.trim().replace(' ', 'T'))
  return Number.isNaN(t) ? null : t
}

/** Where a value of the axis sits: milliseconds, a number, or null for a category. */
export function axisValue(xType: string, v: string): number | null {
  if (xType === 'date') return parseDate(v)
  if (xType === 'number') {
    const n = Number(v)
    return Number.isFinite(n) ? n : null
  }
  return null
}

/** A linear scale from a domain to a range. */
export function linear(d0: number, d1: number, r0: number, r1: number): (v: number) => number {
  const span = d1 - d0 || 1
  return (v) => r0 + ((v - d0) / span) * (r1 - r0)
}

/** A clean step near span / count: 1, 2 or 5 times a power of ten. */
function niceStep(span: number, count: number): number {
  const raw = span / Math.max(1, count)
  const pow = 10 ** Math.floor(Math.log10(raw))
  const f = raw / pow
  return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * pow
}

/**
 * Clean ticks around [min, max], about count of them: the domain widened
 * to whole steps. A flat domain gets a step around its value.
 */
export function niceTicks(min: number, max: number, count = 5): { min: number; max: number; ticks: number[] } {
  if (!Number.isFinite(min) || !Number.isFinite(max)) return { min: 0, max: 1, ticks: [0, 1] }
  if (min === max) {
    const pad = min === 0 ? 1 : Math.abs(min) * 0.1
    min -= pad
    max += pad
  }
  const step = niceStep(max - min, count)
  const lo = Math.floor(min / step) * step
  const hi = Math.ceil(max / step) * step
  const ticks: number[] = []
  // Rounded to the step's decimals: 0.1 + 0.2 is not 0.30000000000000004.
  const decimals = Math.max(0, -Math.floor(Math.log10(step)))
  for (let v = lo; v <= hi + step / 2; v += step) ticks.push(Number(v.toFixed(decimals)))
  return { min: lo, max: hi, ticks }
}

/** The steps of a time axis, the shortest first. */
const timeSteps: { unit: 'day' | 'month' | 'year'; n: number; ms: number }[] = [
  { unit: 'day', n: 1, ms: DAY },
  { unit: 'day', n: 2, ms: 2 * DAY },
  { unit: 'day', n: 7, ms: 7 * DAY },
  { unit: 'day', n: 14, ms: 14 * DAY },
  { unit: 'month', n: 1, ms: 30 * DAY },
  { unit: 'month', n: 3, ms: 91 * DAY },
  { unit: 'month', n: 6, ms: 182 * DAY },
  { unit: 'year', n: 1, ms: 365 * DAY },
]

/**
 * Ticks of a time axis from min to max, at most count: days at midnight
 * (weeks on Mondays), months on their first day, years on January 1st.
 * unit says how to write them.
 */
export function timeTicks(min: number, max: number, count: number): { ticks: number[]; unit: 'day' | 'month' | 'year' } {
  const span = Math.max(max - min, DAY)
  const step = timeSteps.find((s) => span / s.ms <= Math.max(1, count)) ?? {
    unit: 'year' as const,
    n: Math.ceil(span / (365 * DAY) / Math.max(1, count)),
    ms: 0,
  }
  const ticks: number[] = []
  const start = new Date(min)
  let d: Date
  if (step.unit === 'day') {
    d = new Date(start.getFullYear(), start.getMonth(), start.getDate())
    if (step.n === 7 || step.n === 14) d.setDate(d.getDate() + ((8 - d.getDay()) % 7)) // a Monday
    if (d.getTime() < min) d.setDate(d.getDate() + (step.n === 7 || step.n === 14 ? 7 : 1))
  } else if (step.unit === 'month') {
    d = new Date(start.getFullYear(), start.getMonth(), 1)
    if (d.getTime() < min) d.setMonth(d.getMonth() + 1)
    while (d.getMonth() % step.n !== 0) d.setMonth(d.getMonth() + 1)
  } else {
    d = new Date(start.getFullYear(), 0, 1)
    if (d.getTime() < min) d.setFullYear(d.getFullYear() + 1)
  }
  for (let i = 0; d.getTime() <= max && i < 400; i++) {
    ticks.push(d.getTime())
    if (step.unit === 'day') d.setDate(d.getDate() + step.n)
    else if (step.unit === 'month') d.setMonth(d.getMonth() + step.n)
    else d.setFullYear(d.getFullYear() + step.n)
  }
  return { ticks, unit: step.unit }
}

/** The median distance between consecutive positions, or 0. */
export function medianStep(xs: number[]): number {
  const d: number[] = []
  for (let i = 1; i < xs.length; i++) if (xs[i]! > xs[i - 1]!) d.push(xs[i]! - xs[i - 1]!)
  if (!d.length) return 0
  d.sort((a, b) => a - b)
  return d[Math.floor(d.length / 2)]!
}

/**
 * The runs of a line: the indexes of consecutive values, broken where a
 * value is missing and, on a date or number axis, where the distance to
 * the next is more than half again the axis's usual one (days missing).
 * A gap is never drawn as a line through it.
 */
export function runs(values: (number | null | undefined)[], positions: (number | null)[]): number[][] {
  const step = medianStep(positions.filter((p): p is number => p !== null))
  const out: number[][] = []
  let cur: number[] = []
  let last: number | null = null
  values.forEach((v, i) => {
    const p = positions[i] ?? null
    if (v == null) {
      if (cur.length) out.push(cur)
      cur = []
      last = null
      return
    }
    if (cur.length && last !== null && p !== null && step > 0 && p - last > step * 1.5) {
      out.push(cur)
      cur = []
    }
    cur.push(i)
    last = p
  })
  if (cur.length) out.push(cur)
  return out
}

/**
 * A bar's outline from its baseline: square there, the data end rounded
 * by r (less when the bar is shorter). y0 is the baseline, y1 the value's
 * end, either above or below it.
 */
export function barPath(x: number, w: number, y0: number, y1: number, r = 4): string {
  const h = Math.abs(y1 - y0)
  if (h < 0.5 || w <= 0) return ''
  const rr = Math.min(r, h, w / 2)
  const up = y1 < y0
  const s = up ? 1 : -1
  const top = y1
  return [
    `M${x},${y0}`,
    `V${top + s * rr}`,
    `Q${x},${top} ${x + rr},${top}`,
    `H${x + w - rr}`,
    `Q${x + w},${top} ${x + w},${top + s * rr}`,
    `V${y0}`,
    'Z',
  ].join('')
}

/** The index of the value nearest a position, among sorted positions. */
export function nearest(positions: number[], p: number): number {
  let best = -1
  let dist = Infinity
  positions.forEach((q, i) => {
    const d = Math.abs(q - p)
    if (d < dist) {
      dist = d
      best = i
    }
  })
  return best
}
