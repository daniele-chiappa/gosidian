/**
 * Recently viewed notes — client-side stack persisted in
 * localStorage. The sidebar lists them, and the command palette puts
 * them first in its ranking.
 *
 * Kept separate from the tree store because the entry never lives
 * server-side: it's purely a UX affordance keyed to the device.
 */
import { ref } from 'vue'

export interface RecentEntry {
  path: string
  title: string
  ts: number
}

const STORAGE_KEY = 'gosidian.recent'
const MAX_ENTRIES = 10

function load(): RecentEntry[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as RecentEntry[]
    return Array.isArray(parsed) ? parsed.filter((e) => e && typeof e.path === 'string') : []
  } catch {
    return []
  }
}

const entries = ref<RecentEntry[]>(load())

// Written at each change. A watcher made by the first caller lived in that
// component: once the sidebar was unmounted (a sign-out, the password or
// TOTP gate), the notes opened after it were never kept.
function set(list: RecentEntry[]) {
  entries.value = list
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(list))
  } catch {
    // Quota exceeded or storage disabled — silently drop. The
    // feature is best-effort UX, not load-bearing.
  }
}

export function useRecentlyViewed() {
  function record(path: string, title: string) {
    const filtered = entries.value.filter((e) => e.path !== path)
    filtered.unshift({ path, title, ts: Date.now() })
    set(filtered.slice(0, MAX_ENTRIES))
  }

  function remove(path: string) {
    set(entries.value.filter((e) => e.path !== path))
  }

  function clear() {
    set([])
  }

  return {
    entries,
    record,
    remove,
    clear,
  }
}
