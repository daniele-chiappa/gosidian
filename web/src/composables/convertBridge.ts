/**
 * The window's side of the bridge convert/1 (IMP-254, docs/plugins.md): the
 * page of a plugin's app turns a document into markdown in the browser. The
 * window hands it the file once the page says ready and gets the markdown
 * and its pictures back, or why not; nothing is uploaded. The page holds no
 * credentials and asks for nothing: what comes of the document is the
 * window's, after the reader's go-ahead.
 */
import { createFrameBridge, type FrameBridge, type FrameDeps } from '@/composables/frameBridge'

export const CONVERT_BRIDGE = 'convert/1'

/** The documents a page of convert/1 takes. */
export const CONVERT_KINDS = ['pdf', 'docx', 'xlsx', 'pptx']

const FAILURES = ['no_text', 'too_large', 'timeout', 'unsupported', 'locked', 'unreadable'] as const
export type ConvertFailure = (typeof FAILURES)[number]

export interface ConvertedPicture {
  name: string
  mime: string
  data: ArrayBuffer
}

export interface Converted {
  /** The document; a picture is ![caption](its name). */
  markdown: string
  title: string
  /** 0 for a kind without pages. */
  pages: number
  tables: number
  /** The pages of a PDF without text to read: scans, left out. */
  thinPages: number[]
  /** Pictures of a format that could not be kept. */
  missingPictures: number
  pictures: ConvertedPicture[]
  engine: string
}

export interface ConvertBridgeDeps extends FrameDeps {
  file: File
  onProgress: (stage: 'loading' | 'converting') => void
  onConverted: (c: Converted) => void
  /** limit is the page's, bytes or seconds, 0 when it named none. */
  onFailed: (code: ConvertFailure, limit: number, detail: string) => void
}

const PICTURE = /^fig-\d{1,6}\.(?:png|jpg|gif|webp)$/

const count = (v: unknown): number => (typeof v === 'number' && Number.isSafeInteger(v) && v > 0 ? v : 0)
const text = (v: unknown, max: number): string => (typeof v === 'string' ? v.slice(0, max) : '')

/** asConverted is a conversion the page sent, or null when it is not one. */
function asConverted(d: Record<string, unknown>): Converted | null {
  if (typeof d.markdown !== 'string' || !Array.isArray(d.pictures)) return null
  const pictures: ConvertedPicture[] = []
  for (const p of d.pictures as Partial<ConvertedPicture>[]) {
    if (!p || typeof p.name !== 'string' || !PICTURE.test(p.name) || !(p.data instanceof ArrayBuffer)) return null
    pictures.push({ name: p.name, mime: text(p.mime, 100), data: p.data })
  }
  return {
    markdown: d.markdown,
    title: text(d.title, 300),
    pages: count(d.pages),
    tables: count(d.tables),
    thinPages: Array.isArray(d.thin_pages) ? d.thin_pages.map(count).filter(Boolean) : [],
    missingPictures: count(d.missing_pictures),
    pictures,
    engine: text(d.engine, 100),
  }
}

export function createConvertBridge(deps: ConvertBridgeDeps): FrameBridge {
  const { post, handle, refresh, forget } = createFrameBridge(deps, {
    name: CONVERT_BRIDGE,
    // A File goes to another origin as it is: the page reads it here.
    send: () => post({ type: 'convert', id: 1, file: deps.file }),
    hear(d) {
      switch (d.type) {
        case 'progress':
          deps.onProgress(d.stage === 'converting' ? 'converting' : 'loading')
          break
        case 'converted': {
          const c = asConverted(d)
          if (c) deps.onConverted(c)
          else deps.onFailed('unreadable', 0, '')
          break
        }
        case 'failed':
          deps.onFailed(FAILURES.find((f) => f === d.code) ?? 'unreadable', count(d.limit), text(d.detail, 300))
      }
    },
  })
  return { handle, refresh, forget }
}
