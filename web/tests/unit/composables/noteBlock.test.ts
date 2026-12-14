import { describe, expect, it } from 'vitest'
import { findBlock, replaceBlock } from '@/composables/noteBlock'

// A fenced block of a note by its info string (IMP-260): what an app of the
// bridge block/1 reads and saves, the rest of the note left as it is.

const NOTE = [
  '---',
  'type: gesto',
  'title: Squat',
  '---',
  '# Squat',
  '',
  '```yaml',
  'not: ours',
  '```',
  '',
  '```gesto',
  'poses:',
  '  top: {}',
  '```',
  '',
  'After.',
  '',
].join('\n')

describe('findBlock', () => {
  it('finds the first block of the name, past blocks of others', () => {
    const b = findBlock(NOTE, 'gesto')!
    expect(b.content).toBe('poses:\n  top: {}\n')
    expect(NOTE.slice(b.start, b.end)).toBe(b.content)
  })

  it('reads the info string by its first word, tildes and longer fences too', () => {
    expect(findBlock('~~~~gesto title="x"\na: 1\n~~~~\n', 'gesto')!.content).toBe('a: 1\n')
    expect(findBlock('```gestox\na: 1\n```\n', 'gesto')).toBeNull()
    expect(findBlock('````gesto\n```\nstill in\n````\n', 'gesto')!.content).toBe('```\nstill in\n')
  })

  it('takes no fence inside another block, and a block without a close runs to the end', () => {
    expect(findBlock('```md\n```gesto\nno\n```\n', 'gesto')).toBeNull()
    expect(findBlock('# x\n```gesto\na: 1\n', 'gesto')!.content).toBe('a: 1\n')
    expect(findBlock('no block here\n', 'gesto')).toBeNull()
  })

  it('reads notes with CRLF line breaks', () => {
    expect(findBlock('# x\r\n```gesto\r\na: 1\r\n```\r\n', 'gesto')!.content).toBe('a: 1\r\n')
  })
})

describe('replaceBlock', () => {
  it('rewrites the block alone', () => {
    const next = replaceBlock(NOTE, 'gesto', 'poses:\n  top: {effort: 0.3}\n')
    expect(next).toBe(NOTE.replace('  top: {}\n', '  top: {effort: 0.3}\n'))
  })

  it('ends the content with a line break', () => {
    expect(replaceBlock('```gesto\na: 1\n```\n', 'gesto', 'a: 2')).toBe('```gesto\na: 2\n```\n')
    expect(replaceBlock('```gesto\na: 1\n```', 'gesto', 'a: 2')).toBe('```gesto\na: 2\n```')
  })

  it('adds the block at the end of a note without one', () => {
    expect(replaceBlock('# Squat\n', 'gesto', 'a: 1\n')).toBe('# Squat\n\n```gesto\na: 1\n```\n')
    expect(replaceBlock('# Squat', 'gesto', 'a: 1\n')).toBe('# Squat\n\n```gesto\na: 1\n```\n')
    expect(replaceBlock('', 'gesto', 'a: 1\n')).toBe('```gesto\na: 1\n```\n')
  })

  it('lengthens the fences when a line of the content would close them', () => {
    const next = replaceBlock('# x\n```gesto\na: 1\n```\nafter\n', 'gesto', 'note: |\n  ```\n')
    expect(next).toBe('# x\n````gesto\nnote: |\n  ```\n````\nafter\n')
    expect(findBlock(next, 'gesto')!.content).toBe('note: |\n  ```\n')
  })

  it('closes a block that ran to the end', () => {
    expect(replaceBlock('```gesto\na: 1\n', 'gesto', 'a: 2\n')).toBe('```gesto\na: 2\n```\n')
  })

  it('gives back what it found', () => {
    const b = findBlock(NOTE, 'gesto')!
    expect(replaceBlock(NOTE, 'gesto', b.content)).toBe(NOTE)
  })
})
