/**
 * The apps of the plugins (IMP-226), for the notes whose type one opens:
 * asked once a minute at most, none when the server said its pipelines are
 * off. A version that did not answer says nothing: the apps are asked.
 */
import { listPluginApps, type PluginApp } from '@/api/layouts'
import { useUIStore, versionRead } from '@/stores/ui'

const TTL = 60_000
let cached: { at: number; apps: Promise<PluginApp[]> } | null = null

export function pluginApps(): Promise<PluginApp[]> {
  if (!cached || Date.now() - cached.at > TTL) {
    // With the pipelines off the server answers 404: asked all the same, at
    // every note opened once a minute. A failure is not kept: a note opened
    // after it would wait a minute for its app.
    const apps: Promise<PluginApp[]> = versionRead
      .then(() => {
        const ui = useUIStore()
        return ui.versionAnswered && !ui.pipelinesEnabled ? [] : listPluginApps()
      })
      .catch(() => {
        if (cached?.apps === apps) cached = null
        return []
      })
    cached = { at: Date.now(), apps }
  }
  return cached.apps
}

/** The app that opens the notes of a type, when its plugin serves the
 *  manifest the owner accepted. */
export async function appForType(type: string): Promise<PluginApp | null> {
  if (!type) return null
  return (await pluginApps()).find((a) => a.note_type === type && a.status === 'ok') ?? null
}

/** The app that speaks a bridge, whatever it opens (convert/1 opens no
 *  notes), when its plugin serves the manifest the owner accepted. */
export async function appForBridge(bridge: string): Promise<PluginApp | null> {
  return (await pluginApps()).find((a) => a.bridge === bridge && a.status === 'ok') ?? null
}

/** Forget the apps: the next ask goes to the server (tests). */
export function forgetPluginApps(): void {
  cached = null
}
