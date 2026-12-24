import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useCopied } from '@/composables/useCopied'

const clipboard = (writeText: (t: string) => Promise<void>) =>
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

describe('useCopied', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('copies, and says so for a moment from the last copy', async () => {
    const writeText = vi.fn(async () => {})
    clipboard(writeText)
    const { copied, copy } = effectScope().run(() => useCopied())!
    expect(await copy('a')).toBe(true)
    expect(writeText).toHaveBeenLastCalledWith('a')
    expect(copied.value).toBe(true)
    vi.advanceTimersByTime(1000)
    await copy('b')
    vi.advanceTimersByTime(1000)
    expect(copied.value).toBe(true)
    vi.advanceTimersByTime(500)
    expect(copied.value).toBe(false)
  })

  it('tells a clipboard kept closed, and shows only what the caller copied its own way', async () => {
    clipboard(async () => {
      throw new Error('NotAllowedError')
    })
    const { copied, copy, shown } = effectScope().run(() => useCopied())!
    expect(await copy('a')).toBe(false)
    expect(copied.value).toBe(false)
    shown()
    expect(copied.value).toBe(true)
  })
})
