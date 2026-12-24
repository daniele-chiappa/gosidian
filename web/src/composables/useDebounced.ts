import { onBeforeUnmount } from 'vue'
import { useDebounceFn } from '@vueuse/core'

/**
 * useDebounceFn that drops what still waits when its window closes: vueuse's
 * timer goes on, and asked the server for an answer nobody shows.
 */
export function useDebounced<A extends unknown[]>(
  fn: (...args: A) => unknown,
  ms: number,
  options?: { maxWait?: number },
) {
  let closed = false
  onBeforeUnmount(() => (closed = true))
  return useDebounceFn((...args: A) => (closed ? undefined : fn(...args)), ms, options)
}
