import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
import type { Settings } from '@/api/settings'

vi.mock('@/api/settings', () => ({ getSettings: vi.fn(), updateSettings: vi.fn() }))
vi.mock('@/api/pipelines', () => ({ listPlugins: vi.fn(async () => []) }))
// A plugin's tab asks its plugin: here it waits.
vi.mock('@/api/pluginSettings', () => ({ getPluginSettings: vi.fn(() => new Promise(() => {})) }))
vi.mock('@/api/totp', () => ({ disenrollTOTP: vi.fn(), regenerateRecoveryCodes: vi.fn() }))
const auth = vi.hoisted(() => ({ isOwner: true }))
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get isOwner() {
      return auth.isOwner
    },
    isAnonymous: false,
    user: { username: 'owner', totp_enrolled: false, auth_source: 'local' },
    setEnrolled: vi.fn(),
    setRecoveryCodesRemaining: vi.fn(),
  }),
}))
// The settings' window, whose address and title follow the tab.
const win = vi.hoisted(() => ({ identify: vi.fn(), setTitle: vi.fn() }))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({
    windows: [{ id: 'w1', type: 'settings', key: 'settings' }],
    identify: win.identify,
    setTitle: win.setTitle,
  }),
}))
vi.mock('@/stores/ui', () => ({
  useUIStore: () => ({
    preset: 'catppuccin-mocha',
    locale: 'en',
    enabledLocales: ['en', 'it'],
    setPreset: vi.fn(),
    setLocale: vi.fn(),
    refreshLocales: vi.fn(),
  }),
}))

import { getSettings, updateSettings } from '@/api/settings'
import { listPlugins } from '@/api/pipelines'
import { getPluginSettings } from '@/api/pluginSettings'
import SettingsView from '@/views/SettingsView.vue'

const settings: Settings = {
  git: { enabled: true, remote: 'https://git.example/vault.git', branch: 'main', author_name: '', author_email: '', debounce_ms: 30000, max_wait_ms: 0, push: true, token_env: '' },
  trash: { enabled: true, retention_ms: 0 },
  i18n: { default_lang: 'en', enabled_langs: ['en', 'it'] },
  mcp: { write_per_minute: 300, max_note_bytes: 1 << 20 },
  totp_mode: 'optional',
  default_visibility: 'private',
  personal_projects: true,
  anchors_enabled: false,
  globals_enabled: false,
}

function mountView(props: { section?: string } = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })
  return mount(SettingsView, {
    props,
    global: {
      plugins: [i18n],
      stubs: { PasswordChange: true, TotpEnroll: true, MyTokens: true, RecoveryCodes: true },
    },
  })
}

const policy = (w: ReturnType<typeof mountView>) =>
  w.findAll('select').find((s) => s.find('option[value="required"]').exists())
const tab = (w: ReturnType<typeof mountView>, key: string) =>
  w.find(`[data-settings-tabs] [data-section="${key}"]`).trigger('click')
const remote = (w: ReturnType<typeof mountView>) =>
  w.findAll('label').find((l) => l.text().includes('Remote'))!.find('input')

describe('SettingsView tabs (IMP-257)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    auth.isOwner = true
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
  })

  it('opens on Account, and shows one tab at a time', async () => {
    const w = mountView()
    await flushPromises()
    const keys = w.findAll('[data-settings-tabs] [data-section]').map((b) => b.attributes('data-section'))
    expect(keys).toEqual(['account', 'appearance', 'projects', 'server'])
    expect(w.find('[data-settings-tabs] [aria-current="page"]').attributes('data-section')).toBe('account')
    expect(w.find('[data-password-section]').exists()).toBe(true)
    expect(w.find('form').exists()).toBe(false)
    await tab(w, 'server')
    expect(w.find('form').exists()).toBe(true)
    expect(w.find('[data-password-section]').exists()).toBe(false)
    expect(w.find('h2').text()).toBe('Server')
  })

  it('opens on the tab of its address, and gives the address and the title the tab chosen', async () => {
    const w = mountView({ section: 'appearance' })
    await flushPromises()
    expect(w.findAll('select').some((s) => s.find('option[value="tokyo-night"]').exists())).toBe(true)
    expect(win.identify).not.toHaveBeenCalled()
    await tab(w, 'projects')
    expect(win.identify).toHaveBeenCalledWith('w1', 'settings', { section: 'projects' })
    expect(win.setTitle).toHaveBeenCalledWith('w1', 'Settings · Projects')
    expect(w.text()).toContain('Visibility of new projects')
  })

  it("gives the owner a tab for each plugin with settings, named after it (IMP-257)", async () => {
    vi.mocked(listPlugins).mockResolvedValue([
      { name: 'zepp', status: 'ok', nodes: [], settings: true },
      { name: 'ocr', status: 'ok', nodes: [] },
    ])
    const w = mountView({ section: 'plugin:zepp' })
    await vi.waitFor(() => expect(w.find('[data-plugin-settings]').exists()).toBe(true), { timeout: 10_000 })
    expect(getPluginSettings).toHaveBeenCalledWith('zepp')
    const keys = w.findAll('[data-settings-tabs] [data-section]').map((b) => b.attributes('data-section'))
    expect(keys).toEqual(['account', 'appearance', 'projects', 'server', 'plugin:zepp'])
    expect(w.find('[data-settings-tabs] [data-section="plugin:zepp"]').text()).toBe('zepp')
    await tab(w, 'server')
    await tab(w, 'plugin:zepp')
    expect(win.setTitle).toHaveBeenLastCalledWith('w1', 'Settings · zepp')
  })

  it('shows a member no Projects tab, and an address naming it opens Account', async () => {
    auth.isOwner = false
    const w = mountView({ section: 'projects' })
    await flushPromises()
    const keys = w.findAll('[data-settings-tabs] [data-section]').map((b) => b.attributes('data-section'))
    expect(keys).toEqual(['account', 'appearance', 'server'])
    expect(w.find('[data-password-section]').exists()).toBe(true)
    expect(listPlugins).not.toHaveBeenCalled()
  })
})

describe('SettingsView owner controls (BUG-109)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    auth.isOwner = true
    vi.mocked(updateSettings).mockImplementation(async (body) => ({ ...settings, ...body }) as Settings)
  })

  it('shows no control that saves before the settings have loaded', async () => {
    vi.mocked(getSettings).mockRejectedValue(new Error('down'))
    const w = mountView()
    await flushPromises()
    for (const key of ['account', 'appearance', 'projects', 'server']) {
      await tab(w, key)
      expect(policy(w)).toBeUndefined()
      expect(w.find('input[type="checkbox"]').exists()).toBe(false)
    }
    expect(updateSettings).not.toHaveBeenCalled()
  })

  it('saves the changed field alone, and keeps what is typed in the form', async () => {
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
    const w = mountView({ section: 'server' })
    await flushPromises()
    await remote(w).setValue('https://half.typed')
    await tab(w, 'account')
    await policy(w)!.setValue('required')
    await flushPromises()
    expect(updateSettings).toHaveBeenCalledTimes(1)
    expect(vi.mocked(updateSettings).mock.calls[0]![0]).toEqual({ totp_mode: 'required' })
    await tab(w, 'server')
    expect((remote(w).element as HTMLInputElement).value).toBe('https://half.typed')
  })

  it('disables the toggles while a save is on its way', async () => {
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
    let reply: (s: Settings) => void = () => {}
    vi.mocked(updateSettings).mockReturnValue(new Promise((r) => (reply = r)))
    const w = mountView()
    await flushPromises()
    await policy(w)!.setValue('required')
    expect((policy(w)!.element as HTMLSelectElement).disabled).toBe(true)
    reply({ ...settings, totp_mode: 'required' })
    await flushPromises()
    expect((policy(w)!.element as HTMLSelectElement).disabled).toBe(false)
  })

  it('shows and saves the longest wait of a commit (BUG-151)', async () => {
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
    const w = mountView({ section: 'server' })
    await flushPromises()
    const label = w.findAll('label').find((l) => l.text().includes('Longest wait'))!
    expect((label.find('input').element as HTMLInputElement).value).toBe('0')
    await label.find('input').setValue('300000')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(vi.mocked(updateSettings).mock.calls[0]![0].git).toMatchObject({ max_wait_ms: 300000 })
  })

  it('shows the saved value again when a toggle is refused', async () => {
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
    vi.mocked(updateSettings).mockRejectedValue(new Error('refused'))
    const w = mountView()
    await flushPromises()
    await policy(w)!.setValue('required')
    await flushPromises()
    expect((policy(w)!.element as HTMLSelectElement).value).toBe('optional')
    expect(w.text()).toContain('refused')
    await tab(w, 'server')
    expect(w.find('form').exists()).toBe(true)
  })

  it('keeps the form, with what is typed, when a save is refused', async () => {
    vi.mocked(getSettings).mockResolvedValue(structuredClone(settings))
    vi.mocked(updateSettings).mockReset().mockRejectedValue(new Error('max wait refused'))
    const w = mountView({ section: 'server' })
    await flushPromises()
    const label = w.findAll('label').find((l) => l.text().includes('Longest wait'))!
    await label.find('input').setValue('12')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('form').exists()).toBe(true)
    expect((w.findAll('label').find((l) => l.text().includes('Longest wait'))!.find('input').element as HTMLInputElement).value).toBe('12')
    expect(w.text()).toContain('max wait refused')
  })
})
