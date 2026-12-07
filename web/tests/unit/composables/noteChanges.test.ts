import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'

vi.mock('@/api/notes', () => ({ getNote: vi.fn() }))
import { getNote } from '@/api/notes'
import { bareEtag, noteChanges } from '@/composables/noteChanges'

function setup() {
  const state = { etag: 'e1' as string | undefined, saving: false }
  const changed = vi.fn()
  const c = noteChanges({ path: () => 'p/n.md', etag: () => state.etag, saving: () => state.saving, changed })
  return { state, changed, c }
}

describe('noteChanges', () => {
  it("takes its own save for none, another writer's for a change", () => {
    const { changed, c } = setup()
    c.onEvent({ path: 'p/n.md', etag: '"e1"' })
    c.onEvent({ path: 'p/other.md', etag: '"e7"' })
    expect(changed).not.toHaveBeenCalled()
    c.onEvent({ path: 'p/n.md', etag: '"e7"' })
    expect(changed).toHaveBeenCalledTimes(1)
  })

  it('holds what comes during a save until the reply tells its own', () => {
    const { state, changed, c } = setup()
    state.saving = true
    c.onEvent({ path: 'p/n.md', etag: '"e2"' })
    state.saving = false
    state.etag = 'e2'
    c.release()
    expect(changed).not.toHaveBeenCalled()
    state.saving = true
    c.onEvent({ path: 'p/n.md', etag: '"e9"' })
    state.saving = false
    state.etag = 'e3'
    c.release()
    expect(changed).toHaveBeenCalledTimes(1)
  })

  it('reads the note after a resync, and takes it for a change only with another etag', async () => {
    const { state, changed, c } = setup()
    vi.mocked(getNote).mockResolvedValueOnce({ etag: 'e1' } as never)
    c.onEvent({ action: 'resync' })
    await flushPromises()
    expect(changed).not.toHaveBeenCalled()
    vi.mocked(getNote).mockResolvedValueOnce({ etag: 'e5' } as never)
    c.onEvent({ action: 'resync' })
    await flushPromises()
    expect(changed).toHaveBeenCalledTimes(1)
    // Nothing before the note is there.
    state.etag = undefined
    c.onEvent({ action: 'resync' })
    expect(getNote).toHaveBeenCalledTimes(2)
  })

  it('compares etags without their quotes', () => {
    expect(bareEtag('"abc"')).toBe('abc')
    expect(bareEtag(undefined)).toBe('')
  })
})
