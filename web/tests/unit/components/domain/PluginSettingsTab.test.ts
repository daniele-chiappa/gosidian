import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
import itUI from '@catalogs/ui.it.json'
import type { PluginSettings } from '@/api/pluginSettings'

vi.mock('@/api/pluginSettings', () => ({
  getPluginSettings: vi.fn(),
  savePluginSettings: vi.fn(),
  testPluginSettings: vi.fn(),
}))

import { getPluginSettings, savePluginSettings, testPluginSettings } from '@/api/pluginSettings'
import PluginSettingsTab from '@/components/domain/PluginSettingsTab.vue'

const settings = (change: Partial<PluginSettings> = {}): PluginSettings => ({
  plugin: 'zepp',
  version: '0.4.0',
  status: 'ok',
  state: { name: 'zepp', status: 'ok', nodes: [], sha: 'abcdef123456' },
  exposed_in: ['health'],
  schema: {
    type: 'object',
    properties: {
      app_token: { type: 'string', writeOnly: true, title: 'App Token', description: 'From the Zepp app.' },
      user_id: { type: 'string', title: 'User ID', titles: { it: 'ID utente' } },
      region_host: { type: 'string', enum: ['', 'https://api-mifit-de2.huami.com'], title: 'Region' },
      days: { type: 'integer', minimum: 1, maximum: 90, title: 'Days' },
      routes: { type: 'boolean', title: 'GPS routes' },
    },
  },
  values: { user_id: 'u1', region_host: '', days: 7, routes: false },
  secrets: { app_token: { set: true } },
  test: true,
  ...change,
})

function mountTab(locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en: enUI, it: itUI } })
  return mount(PluginSettingsTab, { props: { plugin: 'zepp' }, global: { plugins: [i18n] } })
}
const field = (w: ReturnType<typeof mountTab>, name: string) => w.find(`[data-field="${name}"]`)

describe('PluginSettingsTab (IMP-257)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(getPluginSettings).mockResolvedValue(settings())
    vi.mocked(savePluginSettings).mockImplementation(async (_p, values) =>
      settings({ values: { ...settings().values, ...Object.fromEntries(Object.entries(values).filter(([k]) => k !== 'app_token')) } }),
    )
  })

  it('shows the plugin read only, and a form of its fields with a secret never shown', async () => {
    const w = mountTab()
    await flushPromises()
    expect(getPluginSettings).toHaveBeenCalledWith('zepp')
    const state = w.find('[data-plugin-state]').text()
    expect(state).toContain('zepp 0.4.0')
    expect(state).toContain('running')
    expect(state).toContain('health')
    expect(state).not.toContain('gosidian plugin accept')
    expect(w.text()).toContain('App Token')
    expect(w.text()).toContain('From the Zepp app.')
    expect((field(w, 'app_token').element as HTMLInputElement).type).toBe('password')
    expect((field(w, 'app_token').element as HTMLInputElement).value).toBe('')
    expect(w.find('[data-secret="app_token"]').text()).toBe('Saved; it is never shown again.')
    expect((field(w, 'user_id').element as HTMLInputElement).value).toBe('u1')
    expect((field(w, 'routes').element as HTMLInputElement).checked).toBe(false)
    expect(field(w, 'region_host').findAll('option')).toHaveLength(2)
  })

  it('names the fields in the reader language when the plugin gives it', async () => {
    const w = mountTab('it')
    await flushPromises()
    expect(w.text()).toContain('ID utente')
    expect(w.text()).toContain('App Token')
  })

  it('saves the changed fields alone, a secret only when typed', async () => {
    const w = mountTab()
    await flushPromises()
    const save = w.find('[data-plugin-form] button[type="submit"]')
    expect((save.element as HTMLButtonElement).disabled).toBe(true)
    await field(w, 'days').setValue('30')
    await field(w, 'routes').setValue(true)
    await w.find('[data-plugin-form]').trigger('submit')
    await flushPromises()
    expect(savePluginSettings).toHaveBeenCalledWith('zepp', { days: 30, routes: true })
    expect(w.text()).toContain('Saved.')
    await field(w, 'app_token').setValue('tok-123')
    await w.find('[data-plugin-form]').trigger('submit')
    await flushPromises()
    expect(vi.mocked(savePluginSettings).mock.calls[1]).toEqual(['zepp', { app_token: 'tok-123' }])
    // The secret leaves the field once saved.
    expect((field(w, 'app_token').element as HTMLInputElement).value).toBe('')
  })

  it('checks the saved settings with the plugin, and says why it refused', async () => {
    vi.mocked(testPluginSettings).mockResolvedValue({ ok: false, message: 'Zepp refused the token' })
    const w = mountTab()
    await flushPromises()
    await w.find('[data-plugin-test]').trigger('click')
    await flushPromises()
    expect(w.find('[data-plugin-test-result]').text()).toBe('The plugin refused the saved settings: Zepp refused the token')
  })

  it('gives the accept command while the manifest waits for it, and no test the plugin lacks', async () => {
    vi.mocked(getPluginSettings).mockResolvedValue(settings({ status: 'changed', test: false }))
    const w = mountTab()
    await flushPromises()
    expect(w.find('[data-plugin-state]').text()).toContain('gosidian plugin accept zepp abcdef123456')
    expect(w.find('[data-plugin-test]').exists()).toBe(false)
  })
})
