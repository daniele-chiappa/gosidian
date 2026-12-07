import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/api/layouts', () => ({ listPluginApps: vi.fn() }))
const ui = vi.hoisted(() => ({ pipelinesEnabled: true, versionAnswered: true }))
vi.mock('@/stores/ui', () => ({ useUIStore: () => ui, versionRead: Promise.resolve() }))

import { listPluginApps } from '@/api/layouts'
import { appForType, forgetPluginApps } from '@/composables/pluginApps'

const app = { note_type: 'layout', status: 'ok' } as never

describe('pluginApps', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    forgetPluginApps()
    vi.mocked(listPluginApps).mockReset()
  })

  it('asks nothing with the pipelines off', async () => {
    ui.pipelinesEnabled = false
    expect(await appForType('layout')).toBeNull()
    expect(listPluginApps).not.toHaveBeenCalled()
    ui.pipelinesEnabled = true
  })

  it('asks all the same when the version did not answer', async () => {
    ui.pipelinesEnabled = false
    ui.versionAnswered = false
    vi.mocked(listPluginApps).mockResolvedValue([app])
    expect(await appForType('layout')).toEqual(app)
    ui.pipelinesEnabled = true
    ui.versionAnswered = true
  })

  it('asks once a minute, and again after a failure', async () => {
    vi.mocked(listPluginApps).mockRejectedValueOnce(new Error('502')).mockResolvedValue([app])
    expect(await appForType('layout')).toBeNull()
    expect(await appForType('layout')).toEqual(app)
    expect(await appForType('layout')).toEqual(app)
    expect(listPluginApps).toHaveBeenCalledTimes(2)
  })
})
