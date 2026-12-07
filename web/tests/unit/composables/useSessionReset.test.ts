import { describe, expect, it, vi } from 'vitest'

// The stores are not what this test is about: each resets as its own tests say.
vi.mock('@/stores/tree', () => ({ useTreeStore: () => ({ invalidateAll: vi.fn() }) }))
vi.mock('@/stores/access', () => ({ useAccessStore: () => ({ reset: vi.fn() }) }))
vi.mock('@/stores/uploads', () => ({ useUploadsStore: () => ({ reset: vi.fn() }) }))
vi.mock('@/composables/useRecentlyViewed', () => ({ useRecentlyViewed: () => ({ clear: vi.fn() }) }))
vi.mock('@/composables/useConfirm', () => ({ cancelAll: vi.fn() }))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ reset: vi.fn() }),
}))

import { CUT_STORAGE_PREFIX, DRAFT_STORAGE_PREFIX, resetSessionState } from '@/composables/useSessionReset'

const keys = () => Array.from({ length: localStorage.length }, (_, i) => localStorage.key(i)!)

describe('resetSessionState (BUG-116)', () => {
  // The cut view's rules name the projects and the collections the account
  // saw: the next account in this browser must not find them (IMP-170).
  it("drops the window layout and every project's cut rules, and keeps the rest", () => {
    localStorage.setItem('gosidian.plancia', '{"w":[]}')
    localStorage.setItem(`${CUT_STORAGE_PREFIX}alpha`, '{"collection":"vec/docs"}')
    localStorage.setItem(`${CUT_STORAGE_PREFIX}beta`, '{}')
    localStorage.setItem(CUT_STORAGE_PREFIX, '{}')
    localStorage.setItem('gosidian.editorMode', 'split')
    localStorage.setItem('gosidian.lastUser', 'bob')

    resetSessionState()

    expect(localStorage.getItem('gosidian.plancia')).toBeNull()
    expect(keys().filter((k) => k.startsWith(CUT_STORAGE_PREFIX))).toEqual([])
    expect(localStorage.getItem('gosidian.editorMode')).toBe('split')
    expect(localStorage.getItem('gosidian.lastUser')).toBe('bob')
  })

  // The drafts kept in the browser hold the notes' text (BUG-142).
  it('drops the drafts of every account', () => {
    localStorage.setItem(`${DRAFT_STORAGE_PREFIX}u1.p/a.md`, '{"text":"mine","etag":"e","at":1}')
    localStorage.setItem(`${DRAFT_STORAGE_PREFIX}u2.q/b.md`, '{}')
    localStorage.setItem('gosidian.editorMode', 'split')

    resetSessionState()

    expect(keys().filter((k) => k.startsWith(DRAFT_STORAGE_PREFIX))).toEqual([])
    expect(localStorage.getItem('gosidian.editorMode')).toBe('split')
  })

  // The folders open in the tree and the databases folded name what the
  // account could read.
  it('drops the folders open in the tree and the row views folded', () => {
    localStorage.setItem('gosidian.tree.open:secret/clients', '1')
    localStorage.setItem('gosidian.tree.open:secret', '1')
    localStorage.setItem('gosidian.rowViews.folded', '["secret/clients.md"]')

    resetSessionState()

    expect(keys().filter((k) => k.startsWith('gosidian.tree.open:'))).toEqual([])
    expect(localStorage.getItem('gosidian.rowViews.folded')).toBeNull()
  })

  it('does not throw when the storage refuses', () => {
    // The page's storage itself refuses, as with site data blocked: a spy on
    // Storage.prototype could miss the object happy-dom hands out, and pass
    // without a refusal (IMP-235). The calls prove this one happened.
    const refuse = vi.fn((): never => {
      throw new DOMException('The operation is insecure.', 'SecurityError')
    })
    vi.stubGlobal('localStorage', {
      getItem: refuse,
      setItem: refuse,
      removeItem: refuse,
      key: refuse,
      clear: refuse,
      get length() {
        return refuse()
      },
    })
    try {
      expect(() => resetSessionState()).not.toThrow()
      expect(refuse).toHaveBeenCalled()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
