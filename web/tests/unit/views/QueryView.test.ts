import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'

vi.mock('@/api/query', async (orig) => ({
  ...(await orig<typeof import('@/api/query')>()),
  runQuery: vi.fn(async () => ({ notes: [], total: 0, truncated: false })),
}))
vi.mock('@/api/projects', () => ({ listProjects: vi.fn(async () => []) }))
const { store } = vi.hoisted(() => {
  const store = {
    windows: [] as { id: string; type: string; key: string; title: string; props: Record<string, unknown> }[],
    open: vi.fn(),
    // As plancia's, identify merges the props it is given into the window's.
    identify: vi.fn((id: string, _key: string, props: Record<string, unknown>) => {
      const win = store.windows.find((w) => w.id === id)
      if (win) Object.assign(win.props, props)
    }),
  }
  return { store }
})
vi.mock('plancia', async (orig) => ({ ...(await orig<typeof import('plancia')>()), useWindowsStore: () => store }))

import type { WindowInstance } from 'plancia'
import type { QueryCondition } from '@/api/query'
import { codec } from '@/composables/planciaKey'
import QueryView from '@/views/QueryView.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
/** A query window's token in the address. */
/** The order's select, after the operators' ones. */
const order = (w: ReturnType<typeof mount>) => w.findAll('select').at(-1)!
const addressOf = (props: Record<string, unknown>) =>
  decodeURIComponent(codec.encode({ type: 'query', props } as unknown as WindowInstance) ?? '')

describe('QueryView, its query in the address (BUG-158)', () => {
  afterEach(() => {
    store.windows = []
  })

  it('takes the project, the sort and the fields out of the address when they are cleared', async () => {
    const where: QueryCondition[] = [{ field: 'type', op: 'exists' }]
    const win = { id: 'q1', type: 'query', key: 'query', title: '', props: { where, project: 'agenti' } as Record<string, unknown> }
    store.windows = [win]
    const w = mount(QueryView, { props: { where, project: 'agenti' }, global: { plugins: [i18n()] } })
    await flushPromises()
    await w.find('[data-test="query-sort-field"]').setValue('title')
    await order(w).setValue('desc')
    await w.find('[data-test="query-fields"]').setValue('status')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addressOf(win.props)).toBe(
      addressOf({ where, project: 'agenti', sort: 'title', order: 'desc', fields: ['status'] }),
    )

    await w.find('[data-test="query-project"]').setValue('')
    await w.find('[data-test="query-sort-field"]').setValue('')
    await order(w).setValue('')
    await w.find('[data-test="query-fields"]').setValue('')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addressOf(win.props)).toBe(addressOf({ where }))
  })
})

// A note beside the window has ids of its own, one a heading: "## Query
// fields" gave query-fields, the id of the fields' suggestions, and the
// inputs' lists and the labels went to the heading in the strip.
describe('QueryView, the ids of its form', () => {
  it('are its own: each window has others, and its inputs and labels name them', async () => {
    // Two windows of one app, as in the strip: useId counts within an app.
    const two = defineComponent({ render: () => h('div', [h(QueryView, { where: [] }), h(QueryView, { where: [] })]) })
    const page = mount(two, { global: { plugins: [i18n()] } })
    await flushPromises()
    const [a, b] = page.findAllComponents(QueryView) as [ReturnType<typeof mount>, ReturnType<typeof mount>]
    const lists = (w: ReturnType<typeof mount>) => w.findAll('input[list]').map((i) => i.attributes('list'))
    const named = (w: ReturnType<typeof mount>) => [
      ...lists(w),
      ...w.findAll('label[for]').map((l) => l.attributes('for')),
    ]
    for (const w of [a, b]) {
      for (const id of named(w)) expect(w.find(`[id="${id}"]`).exists(), id).toBe(true)
    }
    expect(lists(a).some((id) => lists(b).includes(id))).toBe(false)
    expect(named(a)).not.toContain('query-fields')
  })
})
