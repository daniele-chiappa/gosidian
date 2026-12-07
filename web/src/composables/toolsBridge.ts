/**
 * The window's side of the bridge tools/1 (IMP-256, docs/plugins.md): the
 * page of a plugin's app shows what the plugin keeps (a watch's data, say)
 * and asks the window for it; the window calls the plugin's read tools with
 * the API, in the project of the note it opened, with the rights of whoever
 * is logged in, and hands the page the note's frontmatter, which says what
 * to show. The page holds no credentials and writes nothing.
 */
import { parse } from 'yaml'
import { openable } from '@/composables/officeBridge'

export const TOOLS_BRIDGE = 'tools/1'

/** The calls a page may have under way at once; one more is refused. */
const MAX_IN_FLIGHT = 4
/** The most JSON a call's arguments may be. */
const MAX_ARGS = 16_384

export interface ToolsMessage {
  data: unknown
  origin: string
  source: unknown
}

export interface ToolsTarget {
  postMessage(message: unknown, targetOrigin: string): void
}

/** The note the app opened, as the page gets it. */
export interface ToolsNote {
  path: string
  project: string
  title: string
  frontmatter: Record<string, unknown>
  etag: string
}

export interface ToolsBridgeDeps {
  /** The note the window opened. */
  path: string
  /** The plugin of the app: the only one whose tools the page reaches. */
  plugin: string
  /** The origin of the app's page: its messages come only from there. */
  readonly origin: string
  frame: () => ToolsTarget | null
  read: (path: string) => Promise<{ title: string; content: string; etag: string }>
  call: (plugin: string, tool: string, project: string, args: Record<string, unknown>) => Promise<unknown>
  open: (path: string) => void
  theme: () => 'light' | 'dark'
  lang: () => string
  errorText: (e: unknown) => string
}

/** frontmatterOf reads a note's frontmatter as plain JSON: {} for a note
 *  without one, or one that does not read. A byte order mark may come
 *  first, as the server reads it (IMP-258). */
export function frontmatterOf(content: string): Record<string, unknown> {
  const m = /^\uFEFF?---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/.exec(content)
  if (!m) return {}
  try {
    const v = parse(m[1] ?? '') as unknown
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {}
    return JSON.parse(JSON.stringify(v)) as Record<string, unknown>
  } catch {
    return {}
  }
}

/** asCall is a call the page sent, or null: an id, a tool's name, its
 *  arguments as a plain object of JSON. */
function asCall(d: Record<string, unknown>): { id: string | number; tool: string; args: Record<string, unknown> } | null {
  const id = d.id
  if (!((typeof id === 'string' && id.length > 0 && id.length <= 64) || (typeof id === 'number' && Number.isFinite(id))))
    return null
  if (typeof d.tool !== 'string' || !/^[a-z][a-z0-9_]{0,63}$/.test(d.tool)) return null
  const raw = d.arguments ?? {}
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  try {
    const json = JSON.stringify(raw)
    if (json.length > MAX_ARGS) return null
    return { id, tool: d.tool, args: JSON.parse(json) as Record<string, unknown> }
  } catch {
    return null
  }
}

interface ErrorLike {
  response?: { data?: { error?: { message?: string } } }
}

function serverMessage(e: unknown, fallback: (e: unknown) => string): string {
  return (e as ErrorLike)?.response?.data?.error?.message || fallback(e)
}

export function createToolsBridge(deps: ToolsBridgeDeps) {
  const project = deps.path.split('/')[0] ?? ''
  let ready = false
  let reading = false
  let again = false
  let inFlight = 0

  const post = (msg: Record<string, unknown>) => {
    const target = deps.frame()
    if (target && deps.origin) target.postMessage({ bridge: TOOLS_BRIDGE, ...msg }, deps.origin)
  }

  async function send() {
    if (!ready || !deps.frame() || !deps.origin) return
    try {
      const n = await deps.read(deps.path)
      const note: ToolsNote = { path: deps.path, project, title: n.title, frontmatter: frontmatterOf(n.content), etag: n.etag }
      post({ type: 'note', note, theme: deps.theme(), lang: deps.lang() })
    } catch (e) {
      post({ type: 'error', message: deps.errorText(e) })
    }
  }

  /** refresh hands the page the note; one read at a time, and the asks that
   *  come during it make one more. */
  async function refresh() {
    if (!ready) return
    if (reading) {
      again = true
      return
    }
    reading = true
    try {
      do {
        again = false
        await send()
      } while (again)
    } finally {
      reading = false
    }
  }

  async function call(c: { id: string | number; tool: string; args: Record<string, unknown> }) {
    if (inFlight >= MAX_IN_FLIGHT) {
      post({ type: 'result', id: c.id, ok: false, error: 'busy' })
      return
    }
    inFlight++
    try {
      const result = await deps.call(deps.plugin, c.tool, project, c.args)
      post({ type: 'result', id: c.id, ok: true, result })
    } catch (e) {
      post({ type: 'result', id: c.id, ok: false, error: serverMessage(e, deps.errorText) })
    } finally {
      inFlight--
    }
  }

  /** handle takes a message of the window: true when it was the page's. */
  function handle(e: ToolsMessage): boolean {
    if (!deps.origin || e.origin !== deps.origin || e.source !== deps.frame()) return false
    const d = e.data as Record<string, unknown> | null
    if (!d || typeof d !== 'object' || d.bridge !== TOOLS_BRIDGE) return false
    switch (d.type) {
      case 'ready':
        ready = true
        void refresh()
        break
      case 'refresh':
        void refresh()
        break
      case 'call': {
        const c = asCall(d)
        if (c) void call(c)
        else if (typeof d.id === 'string' || typeof d.id === 'number')
          post({ type: 'result', id: d.id, ok: false, error: 'invalid call' })
        break
      }
      case 'open':
        if (openable(d.path, project)) deps.open(d.path)
        break
    }
    return true
  }

  /** forget is a page reloaded: it says ready again. */
  function forget() {
    ready = false
  }

  return { handle, refresh, forget }
}
