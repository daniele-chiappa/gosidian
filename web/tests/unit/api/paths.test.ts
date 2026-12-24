import { describe, expect, it } from 'vitest'
import { encodePath, noteHref, vaultFileHref } from '@/api/paths'

describe('the addresses of a vault path', () => {
  it('escapes each segment and keeps the slashes', () => {
    expect(encodePath('p/a b/c#d?.md')).toBe('p/a%20b/c%23d%3F.md')
    expect(encodePath('')).toBe('')
  })

  it('links a note and a file of the vault', () => {
    expect(noteHref('p/a b/c#d.md')).toBe('/notes/p/a%20b/c%23d.md')
    expect(vaultFileHref('p/attachments/é 1.png')).toBe('/vault-files/p/attachments/%C3%A9%201.png')
  })
})
