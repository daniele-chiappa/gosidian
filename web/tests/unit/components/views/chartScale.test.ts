import { describe, expect, it } from 'vitest'
import { axisValue, barPath, medianStep, nearest, niceTicks, parseDate, runs, timeTicks } from '@/components/views/chartScale'

describe('chartScale (IMP-171)', () => {
  it('reads a day as the local midnight, and a time as written', () => {
    expect(parseDate('2026-12-05')).toBe(new Date(2026, 11, 5).getTime())
    expect(parseDate('2026-12-05T08:30:00Z')).toBe(Date.UTC(2026, 11, 5, 8, 30))
    expect(parseDate('nope')).toBeNull()
    expect(axisValue('number', '12.5')).toBe(12.5)
    expect(axisValue('category', 'low')).toBeNull()
  })

  it('gives clean ticks around the values', () => {
    expect(niceTicks(83, 97, 5)).toEqual({ min: 80, max: 100, ticks: [80, 85, 90, 95, 100] })
    expect(niceTicks(0, 0.3, 3).ticks).toEqual([0, 0.1, 0.2, 0.3])
    // A flat line still gets an axis.
    expect(niceTicks(50, 50).ticks.length).toBeGreaterThan(1)
  })

  it('puts the ticks of weeks on Mondays and those of months on the first', () => {
    const from = new Date(2026, 9, 1).getTime() // Thursday 1 October
    const weeks = timeTicks(from, new Date(2026, 11, 5).getTime(), 10)
    expect(weeks.unit).toBe('day')
    for (const t of weeks.ticks) expect(new Date(t).getDay()).toBe(1)
    const months = timeTicks(from, new Date(2027, 5, 1).getTime(), 6)
    expect(months.unit).toBe('month')
    for (const t of months.ticks) expect(new Date(t).getDate()).toBe(1)
  })

  it('breaks a line at a missing value and where days are missing, never across', () => {
    const day = 86_400_000
    const pos = [0, 1, 2, 4, 5].map((d) => d * day)
    expect(medianStep(pos)).toBe(day)
    expect(runs([1, 2, 3, 4, 5], pos)).toEqual([[0, 1, 2], [3, 4]])
    expect(runs([1, null, 3, 4, 5], pos)).toEqual([[0], [2], [3, 4]])
    // Categories have no distance: only the missing values break.
    expect(runs([1, 2, null, 4], [null, null, null, null])).toEqual([[0, 1], [3]])
  })

  it('rounds a bar at its data end only, and finds the nearest x', () => {
    expect(barPath(10, 20, 100, 40)).toBe('M10,100V44Q10,40 14,40H26Q30,40 30,44V100Z')
    expect(barPath(10, 20, 100, 100)).toBe('')
    expect(nearest([10, 50, 90], 62)).toBe(1)
  })
})
