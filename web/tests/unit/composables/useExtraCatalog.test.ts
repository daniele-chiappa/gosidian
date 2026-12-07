import { describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
import { useExtraCatalog } from '@/composables/useExtraCatalog'

describe('useExtraCatalog', () => {
  it("merges a catalogue once a language, however many use it", async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
    const merge = vi.spyOn(i18n.global, 'mergeLocaleMessage')
    const Board = defineComponent({
      setup() {
        const { ready } = useExtraCatalog('board')
        return () => h('div', ready.value ? 'ready' : '')
      },
    })
    const boards = [1, 2, 3].map(() => mount(Board, { global: { plugins: [i18n] } }))
    // The catalogue's chunk loads on its own time.
    await vi.waitFor(() => expect(boards.every((b) => b.text() === 'ready')).toBe(true), { timeout: 5000 })
    await flushPromises()
    expect(merge).toHaveBeenCalledTimes(1)
    expect(merge.mock.calls[0]![0]).toBe('en')
  })
})
