import { onScopeDispose, ref, type Ref } from 'vue'

/** How long a button says «copied». */
const SHOWN_MS = 1500

/**
 * A button that copies a text and says so for a moment. copy is false where
 * the browser keeps the clipboard closed (http): the text on screen, or a
 * way of the caller's own, which then calls shown.
 */
export function useCopied(): { copied: Ref<boolean>; copy: (text: string) => Promise<boolean>; shown: () => void } {
  const copied = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  onScopeDispose(() => clearTimeout(timer))

  function shown() {
    copied.value = true
    clearTimeout(timer)
    timer = setTimeout(() => (copied.value = false), SHOWN_MS)
  }
  async function copy(text: string): Promise<boolean> {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      return false
    }
    shown()
    return true
  }
  return { copied, copy, shown }
}
