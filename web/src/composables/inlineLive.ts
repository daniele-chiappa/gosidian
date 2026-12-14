/**
 * Which app block drawn inside a note runs (IMP-263): one at a time in the
 * whole web UI, since each may hold a 3D view and the GPU's contexts are
 * few. A block says how much of it is on screen; the one clicked last wins
 * while it shows, else the one running keeps running while it shows, else
 * the most visible starts. A block off screen runs not: its frame goes,
 * and with it what the page held. State of the module: every preview's
 * blocks share it.
 */
import { ref } from 'vue'

interface Entry {
  /** How much of it is on screen, 0 to 1. */
  ratio: number
  /** When it was clicked, 0 for never. */
  picked: number
}

const entries = new Map<number, Entry>()
let ids = 0
let clicks = 0

/** The block that runs, null for none. */
export const liveBlock = ref<number | null>(null)

function choose() {
  const shown = [...entries].filter(([, e]) => e.ratio > 0)
  const cur = liveBlock.value
  const curEntry = cur === null ? undefined : entries.get(cur)
  let best: number | null = null
  let bestPicked = 0
  for (const [id, e] of shown) {
    if (e.picked > bestPicked) {
      best = id
      bestPicked = e.picked
    }
  }
  if (best !== null && (!curEntry || curEntry.ratio === 0 || bestPicked > curEntry.picked)) {
    liveBlock.value = best
    return
  }
  if (curEntry && curEntry.ratio > 0) return
  let most = 0
  best = null
  for (const [id, e] of shown) {
    if (e.ratio > most) {
      best = id
      most = e.ratio
    }
  }
  liveBlock.value = best
}

/** A block in a preview: its id. */
export function registerBlock(): number {
  const id = ++ids
  entries.set(id, { ratio: 0, picked: 0 })
  return id
}

/** How much of a block is on screen now. */
export function blockSeen(id: number, ratio: number): void {
  const e = entries.get(id)
  if (!e) return
  e.ratio = ratio
  choose()
}

/** The reader clicked a block: it runs while it shows. */
export function pickBlock(id: number): void {
  const e = entries.get(id)
  if (!e) return
  e.picked = ++clicks
  // Clicked, so on screen even if the observer has not said so yet.
  if (e.ratio === 0) e.ratio = 0.01
  choose()
}

/** A block left the page. */
export function dropBlock(id: number): void {
  entries.delete(id)
  if (liveBlock.value === id) liveBlock.value = null
  choose()
}

/** Forget every block (tests). */
export function forgetBlocks(): void {
  entries.clear()
  liveBlock.value = null
  ids = 0
  clicks = 0
}
