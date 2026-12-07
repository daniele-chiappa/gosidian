/**
 * The note events of a window that edits a note (a diagram, a pipeline, a
 * calendar): which change is someone else's. Its own save is not; one that
 * comes while a save is on its way waits for the reply, which tells its
 * etag (BUG-144, as NoteView); and a resync, after the event stream was
 * down, is a change only when the note's etag is no longer the window's.
 * Taken as a change, a resync gave a dirty window a false banner, and a
 * clean one a reload for nothing.
 */
import { getNote } from '@/api/notes'

/** The etag without its quotes: events quote it, notes do not. */
export const bareEtag = (e?: string) => (e ?? '').replace(/"/g, '')

export interface NoteEvent {
  path?: string
  etag?: string
  action?: string
}

export function noteChanges(o: {
  path: () => string
  /** The etag of the note the window holds; undefined before it loads. */
  etag: () => string | undefined
  saving: () => boolean
  /** Someone else changed the note: reload, or say so to a dirty window. */
  changed: () => void
}) {
  let held: string[] = []

  async function check() {
    const at = o.path()
    try {
      const fresh = await getNote(at)
      const mine = o.etag()
      if (at === o.path() && mine !== undefined && bareEtag(fresh.etag) !== bareEtag(mine)) o.changed()
    } catch {
      /* the next event, or a reload, tells */
    }
  }

  function onEvent(p: NoteEvent) {
    const mine = o.etag()
    if (mine === undefined) return
    if (p.action === 'resync') {
      void check()
      return
    }
    if (p.path !== o.path()) return
    if (p.etag && bareEtag(p.etag) === bareEtag(mine)) return // our own save
    if (o.saving()) {
      held.push(bareEtag(p.etag))
      return
    }
    o.changed()
  }

  /** After a save: an event held meanwhile that was not its own is a change. */
  function release() {
    const mine = bareEtag(o.etag())
    const others = held.some((e) => e !== mine)
    held = []
    if (others) o.changed()
  }

  return { onEvent, release }
}
