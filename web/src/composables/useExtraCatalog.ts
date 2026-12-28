/// <reference types="vite/client" />
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

/**
 * The catalogues of a part of the web UI that the first load leaves out,
 * each a chunk fetched once: the audit's phrases (IMP-220), the words of a
 * board's head and of its stale cards (IMP-216 phase 2; the server reads
 * the same for the review it writes in an iteration's note), those of a
 * calendar, its view and its window (IMP-240; the web UI's keeps the
 * window's title, which the address gives at start, and the kind of New
 * note), those of a chart (IMP-171), those of a document converted in the
 * browser (IMP-254), those of a discussion (IMP-265), those of a pipeline's
 * choices and skipped steps (IMP-187), and why a file of an IN folder cannot
 * be read (the others of its window are the web UI's).
 */
export type ExtraCatalog = 'audit' | 'board' | 'calendar' | 'chart' | 'convert' | 'discussion' | 'in' | 'pipeline'

type Messages = { default: Record<string, unknown> }
const files = import.meta.glob<Messages>('../../../internal/i18n/catalogs/{audit,board,calendar,chart,convert,discussion,in,pipeline}.*.json')
const byKey = new Map<string, () => Promise<Messages>>()
for (const [file, load] of Object.entries(files)) {
  const m = /\/(audit|board|calendar|chart|convert|discussion|in|pipeline)\.(.+)\.json$/.exec(file)
  if (m) byKey.set(`${m[1]}.${m[2]}`, load)
}

// Merged once a language: merged again at every mount (a note with five
// boards merged ten times), each merge drew again every text shown.
const merged = new Map<string, Promise<void>>()

/**
 * Merges a catalogue into the web UI's messages, for the reader's language
 * and for English, the others' fallback; again when the language changes.
 * `ready` turns true once they are in.
 */
export function useExtraCatalog(name: ExtraCatalog) {
  const { locale, mergeLocaleMessage } = useI18n({ useScope: 'global' })
  const ready = ref(false)
  function mergeOnce(lang: string): Promise<void> {
    const key = `${name}.${lang}`
    let done = merged.get(key)
    if (!done) {
      const get = byKey.get(key)
      done = get ? get().then((m) => mergeLocaleMessage(lang, m.default)) : Promise.resolve()
      // A chunk that did not load is asked again by the next one.
      done.catch(() => merged.delete(key))
      merged.set(key, done)
    }
    return done
  }
  async function load(lang: string) {
    for (const l of new Set(['en', lang])) await mergeOnce(l)
    ready.value = true
  }
  watch(locale, (l) => void load(String(l)), { immediate: true })
  return { ready }
}
