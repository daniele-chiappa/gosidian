import client from './client'
import type { PluginInfo } from './pipelines'

/** A field of a plugin's settings (IMP-257), as the plugin's manifest
 *  declares it: its words in English, and in the web UI's other languages
 *  in titles and descriptions; writeOnly marks a secret, which never comes
 *  back. */
export interface PluginSettingsField {
  type: 'string' | 'number' | 'integer' | 'boolean'
  title?: string
  description?: string
  titles?: Record<string, string>
  descriptions?: Record<string, string>
  enum?: string[]
  minimum?: number
  maximum?: number
  writeOnly?: boolean
}

export interface PluginSettings {
  plugin: string
  version: string
  status: PluginInfo['status']
  /** The plugin as the list of the plugins gives it, for its accept command. */
  state: PluginInfo
  exposed_in: string[]
  schema: { type: 'object'; properties: Record<string, PluginSettingsField> }
  values: Record<string, unknown>
  /** For a secret, only whether it is set. */
  secrets: Record<string, { set: boolean; updated?: string }>
  /** The plugin can check the saved settings. */
  test: boolean
}

const base = (plugin: string) => `/plugins/${encodeURIComponent(plugin)}/settings`

export async function getPluginSettings(plugin: string): Promise<PluginSettings> {
  const { data } = await client.get<PluginSettings>(base(plugin))
  return data
}

/** Saves the fields changed alone. */
export async function savePluginSettings(plugin: string, values: Record<string, unknown>): Promise<PluginSettings> {
  const { data } = await client.put<PluginSettings>(base(plugin), { values })
  return data
}

export async function testPluginSettings(plugin: string): Promise<{ ok: boolean; message?: string }> {
  const { data } = await client.post<{ ok: boolean; message?: string }>(`${base(plugin)}/test`, {})
  return data
}
