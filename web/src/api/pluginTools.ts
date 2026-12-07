import client from './client'

/** POST /api/v1/plugins/{plugin}/tools/{tool} — a read tool of the plugin
 *  of an app of the bridge tools/1, in a project it is exposed in, with the
 *  rights of whoever is logged in (IMP-256): the tool's result. */
export async function callPluginTool(
  plugin: string,
  tool: string,
  project: string,
  args: Record<string, unknown>,
): Promise<unknown> {
  const { data } = await client.post<{ result: unknown }>(
    `/plugins/${encodeURIComponent(plugin)}/tools/${encodeURIComponent(tool)}`,
    { project, arguments: args },
  )
  return data.result
}
