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
import { createFrameBridge, type FrameBridge, type FrameDeps } from '@/composables/frameBridge'

export const INLINE_BRIDGE = 'block/1'

export interface InlineBridgeDeps extends FrameDeps {
  /** The note the block is written in: '' when an embed's note did not
   *  resolve, and the editor opens nothing. */
  path: () => string
  title: () => string
  /** The block's name, as the manifest gives it. */
  block: string
  /** The block's text, as the note has it now. */
  source: () => string
  /** Opens the app's window on the note. */
  edit: (path: string) => void
}

/** The id of a call or a save, echoed in the refusal: as the window takes one. */
function echoId(id: unknown): string | number | null {
  if (typeof id === 'string' && id.length > 0 && id.length <= 64) return id
  if (typeof id === 'number' && Number.isFinite(id)) return id
  return null
}

export function createInlineBridge(deps: InlineBridgeDeps): FrameBridge {
  const { post, handle, refresh, forget } = createFrameBridge(deps, { name: INLINE_BRIDGE, send, hear })

  function send() {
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

  function hear(d: Record<string, unknown>) {
    switch (d.type) {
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
  }

  return { handle, refresh, forget }
}
