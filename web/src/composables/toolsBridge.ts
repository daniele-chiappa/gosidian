/**
 * The window's side of the bridges tools/1 (IMP-256) and block/1 (IMP-260),
 * docs/plugins.md: the page of a plugin's app shows what the plugin keeps
 * (a watch's data, say) and asks the window for it; the window calls the
 * plugin's read tools with the API, in the project of the note it opened,
 * with the rights of whoever is logged in, and hands the page the note's
 * frontmatter, which says what to show. With block/1 the page also gets
 * one fenced block of the note (```gesto, say) and saves it: the window
 * rewrites that block alone, on the etag the page read. The page holds no
 * credentials.
 */
import { parse } from 'yaml'
import { openable } from '@/composables/officeBridge'
import { findBlock, replaceBlock } from '@/composables/noteBlock'

export const TOOLS_BRIDGE = 'tools/1'
export const BLOCK_BRIDGE = 'block/1'

/** The most text a saved block may be. */
const MAX_BLOCK = 256 * 1024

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
  /** With block/1: the block's name, its content ('' without one) and
   *  whether the note has one. */
  block?: { name: string; content: string; found: boolean }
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
  /** The contract: tools/1 (the default) or block/1. */
  bridge?: string
  /** With block/1: the block the page edits, as the manifest names it. */
  block?: string
  /** With block/1: writes the note on the etag it was read at. */
  write?: (path: string, body: { content: string; ifMatch: string }) => Promise<{ etag: string }>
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
  response?: { status?: number; data?: { error?: { message?: string } } }
}

function serverMessage(e: unknown, fallback: (e: unknown) => string): string {
  return (e as ErrorLike)?.response?.data?.error?.message || fallback(e)
}

export function createToolsBridge(deps: ToolsBridgeDeps) {
  const project = deps.path.split('/')[0] ?? ''
  const name = deps.bridge === BLOCK_BRIDGE ? BLOCK_BRIDGE : TOOLS_BRIDGE
  /** The block the page edits: only with block/1 and a writer. */
  const block = name === BLOCK_BRIDGE && deps.block && deps.write ? deps.block : ''
  let ready = false
  let reading = false
  let again = false
  let inFlight = 0
  let saving = false

  const post = (msg: Record<string, unknown>) => {
    const target = deps.frame()
    if (target && deps.origin) target.postMessage({ bridge: name, ...msg }, deps.origin)
  }

  async function send() {
    if (!ready || !deps.frame() || !deps.origin) return
    try {
      const n = await deps.read(deps.path)
      const note: ToolsNote = { path: deps.path, project, title: n.title, frontmatter: frontmatterOf(n.content), etag: n.etag }
      if (block) {
        const b = findBlock(n.content, block)
        note.block = { name: block, content: b?.content ?? '', found: !!b }
      }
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

  /** save writes the page's block into the note, on the etag the page
   *  read: a note changed since is a conflict, with its etag now. One save
   *  at a time; one more is answered busy. */
  async function save(id: string | number | undefined, content: string, etag: string) {
    if (saving) {
      post({ type: 'saved', id, ok: false, error: 'busy' })
      return
    }
    saving = true
    try {
      const n = await deps.read(deps.path)
      if (n.etag !== etag) {
        post({ type: 'saved', id, ok: false, conflict: true, etag: n.etag })
        return
      }
      const next = replaceBlock(n.content, block, content)
      if (next === n.content) {
        post({ type: 'saved', id, ok: true, etag: n.etag })
        return
      }
      const w = await deps.write!(deps.path, { content: next, ifMatch: etag })
      post({ type: 'saved', id, ok: true, etag: w.etag })
    } catch (e) {
      if ((e as ErrorLike)?.response?.status === 412) {
        const now = await deps.read(deps.path).then((n) => n.etag, () => '')
        post({ type: 'saved', id, ok: false, conflict: true, etag: now })
      } else {
        post({ type: 'saved', id, ok: false, error: serverMessage(e, deps.errorText) })
      }
    } finally {
      saving = false
    }
  }

  /** handle takes a message of the window: true when it was the page's. */
  function handle(e: ToolsMessage): boolean {
    if (!deps.origin || e.origin !== deps.origin || e.source !== deps.frame()) return false
    const d = e.data as Record<string, unknown> | null
    if (!d || typeof d !== 'object' || d.bridge !== name) return false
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
      case 'save': {
        if (block === '') break
        const id = typeof d.id === 'string' || typeof d.id === 'number' ? d.id : undefined
        if (typeof d.content !== 'string' || d.content.length > MAX_BLOCK || typeof d.etag !== 'string' || !d.etag)
          post({ type: 'saved', id, ok: false, error: 'invalid save' })
        else void save(id, d.content, d.etag)
        break
      }
    }
    return true
  }

  /** forget is a page reloaded: it says ready again. */
  function forget() {
    ready = false
  }

  return { handle, refresh, forget }
}
