/**
 * The note's side of an app's block drawn inside the note (IMP-263),
 * docs/plugins.md: an app of the bridge block/1 whose manifest says
 * `inline` is framed in place of each of its blocks (```gesto, say) in a
 * note the web UI shows, embeds included, read-only. The frame gets the
 * block's text with the theme and the language, as the app's window would
 * hand it a note; it may ask for the editor (`edit`), which opens the app's
 * window on the note the block is written in. It calls no tool and saves
 * nothing, so the frame needs no project's rights: a `call` or a `save` is
 * answered as refused. Kept apart from toolsBridge, which carries a YAML
 * parser this needs not.
 */

export const INLINE_BRIDGE = 'block/1'

export interface InlineMessage {
  data: unknown
  origin: string
  source: unknown
}

export interface InlineTarget {
  postMessage(message: unknown, targetOrigin: string): void
}

export interface InlineBridgeDeps {
  /** The origin of the app's page: its messages come only from there. */
  readonly origin: string
  frame: () => InlineTarget | null
  /** The note the block is written in: '' when an embed's note did not
   *  resolve, and the editor opens nothing. */
  path: () => string
  title: () => string
  /** The block's name, as the manifest gives it. */
  block: string
  /** The block's text, as the note has it now. */
  source: () => string
  theme: () => 'light' | 'dark'
  lang: () => string
  /** Opens the app's window on the note. */
  edit: (path: string) => void
}

/** The id of a call or a save, echoed in the refusal: as the window takes one. */
function echoId(id: unknown): string | number | null {
  if (typeof id === 'string' && id.length > 0 && id.length <= 64) return id
  if (typeof id === 'number' && Number.isFinite(id)) return id
  return null
}

export function createInlineBridge(deps: InlineBridgeDeps) {
  let ready = false

  function post(msg: Record<string, unknown>) {
    const target = deps.frame()
    if (target && deps.origin) target.postMessage({ bridge: INLINE_BRIDGE, ...msg }, deps.origin)
  }

  function note() {
    const path = deps.path()
    post({
      type: 'note',
      inline: true,
      note: {
        path,
        project: path.split('/')[0] ?? '',
        title: deps.title(),
        frontmatter: {},
        etag: '',
        block: { name: deps.block, content: deps.source(), found: true },
      },
      theme: deps.theme(),
      lang: deps.lang(),
    })
  }

  /** Takes a message of the frame; false for any other, which is not ours. */
  function handle(e: InlineMessage): boolean {
    const target = deps.frame()
    if (!target || e.source !== target || e.origin !== deps.origin) return false
    const d = e.data as Record<string, unknown> | null
    if (!d || typeof d !== 'object' || d.bridge !== INLINE_BRIDGE) return false
    switch (d.type) {
      case 'ready':
        ready = true
        note()
        break
      case 'refresh':
        if (ready) note()
        break
      case 'edit': {
        const path = deps.path()
        if (path) deps.edit(path)
        break
      }
      case 'call':
        post({ type: 'result', id: echoId(d.id), ok: false, error: 'read-only' })
        break
      case 'save':
        post({ type: 'saved', id: echoId(d.id), ok: false, error: 'read-only' })
        break
    }
    return true
  }

  /** Hands the frame the block again, once it said ready: its text, the
   *  theme or the language changed. */
  function refresh() {
    if (ready) note()
  }

  /** The frame reloaded or went: it says ready again. */
  function forget() {
    ready = false
  }

  return { handle, refresh, forget }
}
