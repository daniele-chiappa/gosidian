import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { useDebounced } from '@/composables/useDebounced'

/** A window that debounces fn, and what asks for it. */
function mountWith(fn: (...args: string[]) => void, options?: { maxWait: number }) {
  let run!: (...args: string[]) => unknown
  const w = mount({ setup: () => ((run = useDebounced(fn, 200, options)), () => null) })
  return { w, run }
}

describe('useDebounced', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('runs once after the pause, with the last arguments', async () => {
    const fn = vi.fn()
    const { run } = mountWith(fn)
    void run('a')
    void run('b')
    await vi.advanceTimersByTimeAsync(199)
    expect(fn).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(fn.mock.calls).toEqual([['b']])
  })

  it('runs within maxWait while the calls keep coming', async () => {
    const fn = vi.fn()
    const { run } = mountWith(fn, { maxWait: 500 })
    for (let i = 0; i < 6; i++) {
      void run()
      await vi.advanceTimersByTimeAsync(100)
    }
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('drops what waits when the window closes', async () => {
    const fn = vi.fn()
    const { w, run } = mountWith(fn, { maxWait: 500 })
    void run()
    w.unmount()
    await vi.advanceTimersByTimeAsync(1000)
    expect(fn).not.toHaveBeenCalled()
  })
})
