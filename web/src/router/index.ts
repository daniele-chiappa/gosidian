import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { openModeKnown, useAuthStore } from '@/stores/auth'

/** Build a `/?w=&f=` redirect that opens a single window for a cold deep-link.
 *  In-app navigation never goes through here — it calls the windows store
 *  directly — so these redirects only fire for address-bar / external links.
 *  A parameter of the route names what the window shows. */
const windowOf = (type: string, param = 'path') => (to: { params: Record<string, string | string[]> }) => {
  const arg = [to.params[param] ?? []].flat().join('/')
  const token = arg ? `${type}:${encodeURIComponent(arg)}` : type
  return { path: '/', query: { w: token, f: token } }
}

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { requiresAuth: false, layout: 'bare' },
  },
  {
    // OAuth consent (IMP-092): reached by a 302 from /oauth/authorize; the
    // guard below routes through /login?next= when there is no session.
    path: '/oauth/consent',
    name: 'oauth-consent',
    component: () => import('@/views/OAuthConsentView.vue'),
    meta: { requiresAuth: true, layout: 'bare' },
  },
  {
    path: '/',
    name: 'home',
    component: () => import('@/components/layout/AppShell.vue'),
    meta: { requiresAuth: true },
  },

  // ── Legacy routes → open the matching window in the plancia ──────────────
  // Order matters: the /edit and /history suffixes must precede the bare note.
  { path: '/notes/:path(.*)/edit', redirect: windowOf('edit') },
  { path: '/notes/:path(.*)/history', redirect: windowOf('history') },
  { path: '/notes/:path(.*)', redirect: windowOf('note') },
  { path: '/search', redirect: windowOf('search') },
  { path: '/query', redirect: windowOf('query') },
  { path: '/projects', redirect: windowOf('projects') },
  { path: '/tags/:tag', redirect: windowOf('tags', 'tag') },
  { path: '/tags', redirect: windowOf('tags') },
  { path: '/graph', redirect: windowOf('graph') },
  { path: '/settings/:section?', redirect: windowOf('settings', 'section') },
  { path: '/trash', redirect: windowOf('trash') },
  { path: '/runs', redirect: windowOf('runs') },
  { path: '/admin/:section(.*)?', redirect: windowOf('admin', 'section') },

  { path: '/:pathMatch(.*)*', redirect: () => ({ path: '/' }) },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to, from) => {
  const auth = useAuthStore()
  const requires = to.matched.some((r) => r.meta.requiresAuth !== false)

  // The first navigation starts before the boot has asked whether the
  // server runs open mode: without a session it waits for the answer, or
  // the guest went to the login page at every load (BUG-018).
  if (requires && !auth.isAuthenticated && !auth.isAnonymous) await openModeKnown
  if (requires && !auth.isAuthenticated && !auth.isAnonymous) {
    return {
      name: 'login',
      query: to.fullPath !== '/' ? { next: to.fullPath } : {},
    }
  }
  // An invite link opens its sign-up form in a browser signed in already,
  // and the sign-in that follows it stays (BUG-099); the plain login page
  // sends a session home.
  if (to.name === 'login' && auth.isAuthenticated && !to.query.invite && from.name !== 'login') {
    return { name: 'home' }
  }
  return true
})
