/**
 * The oldest X-Events-Seq of the API's answers: the number of the server's
 * last event when the oldest answer the page holds was made. The event
 * stream's first open asks for the events after it, so what changed between
 * the page's first reads and its stream reaches the page (BUG-168).
 */
let oldest: number | undefined

/** An answer's X-Events-Seq; anything but a number is left out. */
export function sawEventsSeq(raw: string | undefined) {
  if (!raw || !/^\d+$/.test(raw)) return
  const n = Number(raw)
  if (Number.isSafeInteger(n) && (oldest === undefined || n < oldest)) oldest = n
}

export function oldestEventsSeq(): number | undefined {
  return oldest
}

/** The stream opened from it: the next count starts afresh. */
export function forgetEventsSeq() {
  oldest = undefined
}
