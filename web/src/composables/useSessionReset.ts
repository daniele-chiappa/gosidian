/**
 * Per-account client state must not survive a change of account in the same
 * browser tab: the tree, the effective-access map, the uploads into IN on
 * their way, the recently-viewed notes,
 * the persisted window layout and the cut view's rules (which name projects
 * and collections), the folders open in the tree and the folded row views
 * (which name folders and databases), and the drafts kept in the browser
 * (BUG-142) all belong
 * to whoever was signed in, and showing them — even for the few hundred milliseconds it takes the new
 * account's requests to land — leaks project and note names across accounts.
 *
 * resetSessionState() drops all of it; call it on sign-out. noteSignedIn()
 * records the account that just signed in and resets when it differs from
 * the last one seen in this browser (a session that expired and was resumed
 * by another account never went through sign-out).
 */
import { useWindowsStore } from 'plancia'
import { useTreeStore } from '@/stores/tree'
import { useAccessStore } from '@/stores/access'
import { useUploadsStore } from '@/stores/uploads'
import { useRecentlyViewed } from '@/composables/useRecentlyViewed'
import { cancelAll } from '@/composables/useConfirm'

const LAST_USER_KEY = 'gosidian.lastUser'
/** Must match the storageKey passed to usePlanciaSync in AppShell. */
const PLANCIA_STORAGE_KEY = 'gosidian.plancia'
/** The cut view's rules, one key per project (NoteView). */
export const CUT_STORAGE_PREFIX = 'gosidian.cut.'
/** The drafts kept in the browser, one key per account and note (noteDraft). */
export const DRAFT_STORAGE_PREFIX = 'gosidian.draft.'
/** The folders open in the tree, one key per folder (TreeNode). */
export const TREE_OPEN_PREFIX = 'gosidian.tree.open:'
/** The databases whose row views are folded (RowViews). */
export const ROW_VIEWS_FOLDED_KEY = 'gosidian.rowViews.folded'

export function resetSessionState(): void {
  useTreeStore().invalidateAll()
  useAccessStore().reset()
  useUploadsStore().reset()
  useRecentlyViewed().clear()
  useWindowsStore().reset()
  cancelAll()
  try {
    localStorage.removeItem(PLANCIA_STORAGE_KEY)
    localStorage.removeItem(ROW_VIEWS_FOLDED_KEY)
    // Collected first: removing a key while walking them shifts the indexes.
    const gone: string[] = []
    const prefixes = [CUT_STORAGE_PREFIX, DRAFT_STORAGE_PREFIX, TREE_OPEN_PREFIX]
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i)
      if (k && prefixes.some((p) => k.startsWith(p))) gone.push(k)
    }
    for (const k of gone) localStorage.removeItem(k)
  } catch {
    /* storage disabled: nothing persisted to drop */
  }
}

/** Records the account that signed in, dropping the state of another one
 *  seen last in this browser. True only when it is that same account: an
 *  unknown last one (storage blocked or cleared) is not taken for it. */
export function noteSignedIn(userId: string): boolean {
  let last = ''
  try {
    last = localStorage.getItem(LAST_USER_KEY) ?? ''
  } catch {
    /* ignore */
  }
  if (last && last !== userId) resetSessionState()
  try {
    localStorage.setItem(LAST_USER_KEY, userId)
  } catch {
    /* ignore */
  }
  return last === userId
}

/**
 * withoutWorkspace drops the plancia's windows (`w`, `f`) from a `next=`
 * target. The 401 handler copies the whole address, which carries the
 * windows of the account whose session ran out: after another account
 * signs in they reopened under it, paths and titles included (BUG-116,
 * S6-5). The rest of the target (a consent request, a route) stays.
 */
export function withoutWorkspace(next: string): string {
  const q = next.indexOf('?')
  if (q < 0) return next
  const h = next.indexOf('#', q)
  const params = new URLSearchParams(h >= 0 ? next.slice(q + 1, h) : next.slice(q + 1))
  params.delete('w')
  params.delete('f')
  const rest = params.toString()
  return next.slice(0, q) + (rest ? `?${rest}` : '') + (h >= 0 ? next.slice(h) : '')
}
