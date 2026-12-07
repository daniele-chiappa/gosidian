import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
import itUI from '@catalogs/ui.it.json'

vi.mock('@/api/insights', () => ({ fetchPendingInsights: vi.fn(async () => ({ enabled: true, count: 3, project: 'insights' })) }))
vi.mock('@/composables/useSSE', () => ({ useSSE: () => ({ on: () => () => {} }) }))
const open = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useOpenFocused', () => ({ useOpenFocused: () => open }))

import InsightsBadge from '@/components/layout/InsightsBadge.vue'

describe('InsightsBadge', () => {
  it("names the insights to review in the reader's language, and their window too", async () => {
    const i18n = createI18n({ legacy: false, locale: 'it', fallbackLocale: 'en', messages: { it: itUI, en: enUI } })
    const w = mount(InsightsBadge, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(w.find('button').attributes('title')).toBe('3 nuove osservazioni da vedere')
    await w.find('button').trigger('click')
    expect(open).toHaveBeenCalledWith(expect.objectContaining({ title: 'Osservazioni', props: { path: 'insights/README.md' } }))
  })
})
