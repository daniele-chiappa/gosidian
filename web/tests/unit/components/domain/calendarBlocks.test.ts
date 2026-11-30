import { describe, expect, it } from 'vitest'
import { findFencedBlocks, hasComment, linkTarget, writeFencedBlock } from '@/components/domain/calendarBlocks'

// The blocks the window edits are those the server reads (parser.FindFenced).
describe('the calendar blocks of a note (IMP-240, F2)', () => {
  it('finds them as the server does: fences of backticks or tildes, closed, not inside another', () => {
    const note = [
      '---', 'title: N', '---', '', // 1-4
      '```calendar', 'calendar: 1', '```', // 5-7
      '````markdown', '```calendar', 'inside: another fence', '```', '````', // 8-12
      '  ~~~calendar', 'title: Tilde', '~~~~', // 13-15
      '```calendar', 'never: closed', '',
    ].join('\n')
    const blocks = findFencedBlocks(note)
    expect(blocks.map((b) => [b.line, b.source])).toEqual([
      [5, 'calendar: 1\n'],
      [13, 'title: Tilde\n'],
    ])
    expect(note.slice(blocks[0]!.start, blocks[0]!.end)).toBe('```calendar\ncalendar: 1\n```\n')
    expect(findFencedBlocks('```diagram\nkind: flow\n```\n')).toEqual([])
    expect(findFencedBlocks('```diagram\nkind: flow\n```\n', 'diagram')).toHaveLength(1)
  })

  it('writes one block in its place, its fences and the rest as they were', () => {
    const note = 'a\n```calendar\nold: 1\n```\nb\n  ~~~calendar\nkeep: 2\n~~~\n'
    const [first, second] = findFencedBlocks(note)
    expect(writeFencedBlock(note, first!, 'calendar: 1\nevents: []')).toBe(
      'a\n```calendar\ncalendar: 1\nevents: []\n```\nb\n  ~~~calendar\nkeep: 2\n~~~\n',
    )
    expect(writeFencedBlock(note, second!, 'new: 3\n')).toBe('a\n```calendar\nold: 1\n```\nb\n  ~~~calendar\nnew: 3\n~~~\n')
  })

  it('sees the comments the full form drops, not a # in a string or a text', () => {
    expect(hasComment('# mine\ncalendar: 1\n')).toBe(true)
    expect(hasComment('place: Sala #3\n')).toBe(true)
    expect(hasComment('place: "Sala #3"\nnote: https://x.org/#a\ntext: |\n  #tag\n')).toBe(false)
  })

  it('names the note of a link as the server keys it', () => {
    expect(linkTarget('[[p/plan#Steps|the plan]]')).toBe('p/plan#Steps')
    expect(linkTarget('[[ a \\| b ]]')).toBe('a')
    expect(linkTarget('https://x.org')).toBeNull()
    expect(linkTarget('[[]]')).toBeNull()
  })
})
