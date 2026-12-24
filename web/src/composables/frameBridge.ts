/**
 * What the window's side of every bridge to an app's frame does the same
 * way (docs/plugins.md): it hears only the page of the app, from its
 * origin and its frame, of its own bridge; it speaks only to that origin;
 * and it hands the page its data once the page says ready, one read at a
 * time. Each bridge adds what its page may ask (officeBridge, toolsBridge,
 * inlineBridge); the layout's is a contract of its own.
 */

export interface FrameMessage {
  data: unknown
  origin: string
  source: unknown
}

export interface FrameTarget {
  postMessage(message: unknown, targetOrigin: string): void
}

/** What every bridge is given by the component that frames the app. */
export interface FrameDeps {
  /** The origin of the app's page: its messages come only from there. */
  readonly origin: string
  frame: () => FrameTarget | null
  theme: () => 'light' | 'dark'
  lang: () => string
}

export interface FrameBridge {
  /** Takes a message of the window: true when it was the page's. */
  handle: (e: FrameMessage) => boolean
  /** Hands the page its data again, once it said ready. */
  refresh: () => Promise<void>
  /** The page reloaded or went: it says ready again. */
  forget: () => void
}

export interface FrameContract {
  /** The bridge's name and version, in every message. */
  name: string
  /** Hands the page its data: the asks that come meanwhile make one more. */
  send: () => Promise<void> | void
  /** Any other message of the page. */
  hear: (d: Record<string, unknown>) => void
}

export function createFrameBridge(
  deps: FrameDeps,
  contract: FrameContract,
): FrameBridge & { post: (msg: Record<string, unknown>) => void } {
  let ready = false
  let reading = false
  let again = false

  const post = (msg: Record<string, unknown>) => {
    const target = deps.frame()
    if (target && deps.origin) target.postMessage({ bridge: contract.name, ...msg }, deps.origin)
  }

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
        // Awaited only when it reads: a bridge that has its data at hand
        // answers at once.
        const read = ready && deps.frame() && deps.origin ? contract.send() : undefined
        if (read) await read
      } while (again)
    } finally {
      reading = false
    }
  }

  function handle(e: FrameMessage): boolean {
    const target = deps.frame()
    if (!deps.origin || e.origin !== deps.origin || !target || e.source !== target) return false
    const d = e.data as Record<string, unknown> | null
    if (!d || typeof d !== 'object' || d.bridge !== contract.name) return false
    if (d.type === 'ready') ready = true
    if (d.type === 'ready' || d.type === 'refresh') void refresh()
    else contract.hear(d)
    return true
  }

  function forget() {
    ready = false
  }

  return { post, handle, refresh, forget }
}

/** openable says whether a page may have the window open path: a note of
 *  the project, by a plain path. */
export function openable(path: unknown, project: string): path is string {
  return (
    typeof path === 'string' &&
    path.length < 1024 &&
    path.startsWith(`${project}/`) &&
    /\.md$/i.test(path) &&
    !path.split('/').some((seg) => seg === '' || seg === '.' || seg === '..')
  )
}
