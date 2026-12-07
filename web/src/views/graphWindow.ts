/**
 * The window a full graph view drives (its filters go to the window's
 * address and title). plancia does not tell a component its window: the
 * view finds it by the props it was opened with, which are the window's.
 * Its key cannot tell: a graph opened from a block is keyed by its source,
 * and guessing `graph` took the sidebar's graph instead.
 */
import { toRaw } from 'vue'

type Win = { id: string; type: string; props: Record<string, unknown> }

// The windows a mounted view drives already: two views never take one.
const driven = new WeakSet<object>()

// False, null and undefined are the same absence: a boolean prop left out
// is false in the component, missing in the window.
const absent = (v: unknown) => v === undefined || v === null || v === false

/** Whether a window's props are the component's. */
export function sameProps(win: Record<string, unknown>, own: Record<string, unknown>): boolean {
  for (const k of new Set([...Object.keys(win), ...Object.keys(own)])) {
    const a = win[k]
    const b = own[k]
    if (absent(a) && absent(b)) continue
    if (JSON.stringify(a) !== JSON.stringify(b)) return false
  }
  return true
}

/** The graph window with these props that no other view drives, the
 *  focused one first (a window opened is focused), and marks it driven. */
export function claimGraphWindow<W extends Win>(windows: W[], focusedId: string | null | undefined, own: Record<string, unknown>): W | null {
  const fits = windows.filter((w) => w.type === 'graph' && !driven.has(toRaw(w)) && sameProps(w.props, own))
  const w = fits.find((x) => x.id === focusedId) ?? fits[fits.length - 1] ?? null
  if (w) driven.add(toRaw(w))
  return w
}

/** The view is gone: another may drive the window. */
export function releaseGraphWindow(w: object | undefined): void {
  if (w) driven.delete(toRaw(w))
}
