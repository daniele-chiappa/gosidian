/**
 * The window's side of the bridge office/1 (IMP-233, docs/plugins.md): the
 * office's page in the frame shows a team of agents as a map and asks; the
 * window reads the team with the API, with the rights of whoever is logged
 * in, and opens the notes the page names. The page holds no credentials.
 *
 * Whoever may write the team's project changes it on the map (phase C):
 * the page sends the changes, the window keeps them as a draft, which the
 * server checks at every step, and hands the page the team as the draft
 * makes it. Only the window saves, from its own bar: a page cannot write
 * the team by itself.
 */

import { serverError } from '@/api/errors'
import { createFrameBridge, openable, type FrameDeps } from '@/composables/frameBridge'

export const OFFICE_BRIDGE = 'office/1'

/** maxOps caps a draft, as the server does. */
const MAX_OPS = 200

/** A change of the team's block, as POST /api/v1/fleet/teams/{path} takes
 *  it: the server checks the rest. */
export type OfficeOp = Record<string, unknown> & { op: string }

export interface OfficeEditBody {
  etag: string
  ops: OfficeOp[]
  save: boolean
}

/** The answer of POST /api/v1/fleet/teams/{path}: the team as the draft
 *  makes it. The window hands the page what it shows. */
export interface OfficeEditAnswer {
  view: Record<string, unknown>
  block: string
  line: number
  etag: string
  changed: boolean
  creates: string[]
  problems: unknown[]
  saved: boolean
  palette?: unknown
}

/** What the window's bar shows of the draft. error is a code: conflict
 *  (the note changed since the last check), or the server's message. */
export interface OfficeDraftState {
  ops: number
  saving: boolean
  savedAt: number
  error: string
}

export interface OfficeBridgeDeps extends FrameDeps {
  /** The team's note. */
  path: string
  read: (path: string) => Promise<unknown>
  /** edit checks a draft, or saves it. */
  edit?: (path: string, body: OfficeEditBody) => Promise<OfficeEditAnswer>
  open: (path: string) => void
  errorText: (e: unknown) => string
  /** onDraft hears every change of the draft's state. */
  onDraft?: (s: OfficeDraftState) => void
}

/** asOp is a change the page sent, a plain object with its kind: the
 *  server checks its fields. */
function asOp(v: unknown): OfficeOp | null {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return null
  const op = (v as Record<string, unknown>).op
  if (typeof op !== 'string' || !/^[a-z_]{1,32}$/.test(op)) return null
  try {
    const copy = JSON.parse(JSON.stringify(v)) as OfficeOp
    return JSON.stringify(copy).length <= 16_384 ? copy : null
  } catch {
    return null
  }
}

/** refusedOp is the index of the change the server refused, -1 for none. */
function refusedOp(e: unknown): number {
  const { status, details } = serverError(e)
  const op = details.op
  return status === 422 && typeof op === 'number' && Number.isInteger(op) ? op : -1
}

export function createOfficeBridge(deps: OfficeBridgeDeps) {
  const project = deps.path.split('/')[0] ?? ''
  // The draft (phase C): on while the page edits; its changes, and the
  // version of the note they are checked on.
  let editing = false
  let ops: OfficeOp[] = []
  let etag = ''
  let editable = false
  // The note changed under the draft since it began: the page says so
  // until the draft is saved or thrown away.
  let rebased = false
  const draft: OfficeDraftState = { ops: 0, saving: false, savedAt: 0, error: '' }

  const { post, handle, refresh, forget } = createFrameBridge(deps, { name: OFFICE_BRIDGE, send, hear })

  function tell(over: Partial<OfficeDraftState> = {}) {
    Object.assign(draft, over, { ops: ops.length })
    deps.onDraft?.({ ...draft })
  }

  async function send() {
    const base = { theme: deps.theme(), lang: deps.lang() }
    if (!editing || !deps.edit) {
      try {
        const team = (await deps.read(deps.path)) as { etag?: unknown; editable?: unknown }
        etag = typeof team?.etag === 'string' ? team.etag : ''
        editable = team?.editable === true && !!deps.edit
        post({ type: 'team', team, ...base })
      } catch (e) {
        post({ type: 'error', message: deps.errorText(e) })
      }
      return
    }
    // A change the server refuses leaves the draft, with why; the others
    // are checked again without it.
    for (let tries = 0; tries <= ops.length; tries++) {
      try {
        const asked = etag
        const r = await deps.edit(deps.path, { etag, ops, save: false })
        // Not after a save that came meanwhile: its version is the newer.
        if (etag === asked) {
          if (r.changed) rebased = true
          etag = r.etag
        }
        post({
          type: 'team',
          team: r.view,
          ...base,
          draft: {
            editing: true,
            ops: ops.length,
            rebased,
            block: r.block,
            line: r.line,
            creates: r.creates,
            problems: r.problems,
            palette: r.palette,
          },
        })
        return
      } catch (e) {
        const i = refusedOp(e)
        if (i < 0 || i >= ops.length) {
          post({ type: 'error', message: serverError(e).message || deps.errorText(e) })
          return
        }
        const [op] = ops.splice(i, 1)
        tell()
        post({ type: 'refused', index: i, op, message: serverError(e).message || deps.errorText(e) })
      }
    }
  }

  /** save writes the draft, from the window's bar. */
  async function save(): Promise<boolean> {
    if (!editing || !deps.edit || ops.length === 0 || draft.saving) return false
    tell({ saving: true, error: '' })
    try {
      const sent = [...ops]
      const r = await deps.edit(deps.path, { etag, ops: sent, save: true })
      // What the page changed while the save was on its way stays a draft.
      ops = ops.filter((op) => !sent.includes(op))
      rebased = false
      etag = r.etag
      tell({ saving: false, savedAt: Date.now(), error: '' })
      post({ type: 'saved', ok: true, creates: r.creates })
      void refresh()
      return true
    } catch (e) {
      const { status, message } = serverError(e)
      const error = status === 412 ? 'conflict' : message || deps.errorText(e)
      tell({ saving: false, error })
      post({ type: 'saved', ok: false, error })
      void refresh()
      return false
    }
  }

  function hear(d: Record<string, unknown>) {
    switch (d.type) {
      case 'open':
        if (openable(d.path, project)) deps.open(d.path)
        break
      case 'editing':
        // On only where the reader may write; off only without changes:
        // the page throws them away first.
        if (d.on === true && editable && !editing) {
          editing = true
          rebased = false
          void refresh()
        } else if (d.on === false && editing && ops.length === 0) {
          editing = false
          void refresh()
        }
        break
      case 'edit': {
        const op = asOp(d.op)
        if (editing && op && ops.length < MAX_OPS) {
          ops.push(op)
          tell({ error: '' })
          void refresh()
        }
        break
      }
      case 'undo':
        if (editing && ops.length > 0) {
          ops.pop()
          tell({ error: '' })
          void refresh()
        }
        break
      case 'discard':
        if (editing && ops.length > 0) {
          ops = []
          rebased = false
          tell({ error: '' })
          void refresh()
        }
        break
    }
  }

  return {
    handle,
    refresh,
    save,
    /** A new page comes: the draft stays. */
    forget,
    get editing() {
      return editing
    },
    get draft(): OfficeDraftState {
      return { ...draft, ops: ops.length }
    },
  }
}

export type OfficeBridge = ReturnType<typeof createOfficeBridge>
