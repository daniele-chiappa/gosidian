import { beforeEach, describe, expect, it, vi } from 'vitest'

// The views are lazy; none is rendered here.
vi.mock('@/views/LoginView.vue', () => ({ default: {} }))
vi.mock('@/components/layout/AppShell.vue', () => ({ default: {} }))
vi.mock('@/views/OAuthConsentView.vue', () => ({ default: {} }))

// The router's first navigation starts with app.use(router), before the boot
// has asked /version whether the server runs open mode (main.ts): the guest
// went to the login page at every load (BUG-018). Each test loads the router
// and the store anew, its navigation being the first one.
async function fresh() {
  vi.resetModules()
  const { createPinia, setActivePinia } = await import('pinia')
  setActivePinia(createPinia())
  const { router } = await import('@/router')
  const auth = await import('@/stores/auth')
  return { router, ...auth, store: auth.useAuthStore() }
}

describe('the first navigation and the open mode (BUG-018)', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('lets the guest in once the boot finds the open mode', async () => {
    const { router, store, settleOpenMode } = await fresh()
    const nav = router.push('/?w=note:p%2Fa.md')
    await new Promise((r) => setTimeout(r, 0))
    store.setAnonymous()
    settleOpenMode()
    await nav
    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.query.w).toBe('note:p/a.md')
  })

  it('sends to the login page when the server has no open mode', async () => {
    const { router, settleOpenMode } = await fresh()
    const nav = router.push('/?w=note:p%2Fa.md')
    settleOpenMode()
    await nav
    expect(router.currentRoute.value.name).toBe('login')
    expect(router.currentRoute.value.query.next).toBe('/?w=note:p%2Fa.md')
  })

  it('does not wait with a session', async () => {
    const { router, store } = await fresh()
    store.token = 'tok'
    store.user = { id: 'owner', username: 'owner', role: 'owner' }
    await router.push('/')
    expect(router.currentRoute.value.name).toBe('home')
  })
})
