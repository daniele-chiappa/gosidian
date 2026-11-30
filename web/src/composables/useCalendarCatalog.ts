/// <reference types="vite/client" />
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

// The words of a calendar, its view and its window, are a catalogue of
// their own, calendar.<lang>.json (IMP-240): only a calendar reads them,
// so they stay out of the first load, as a board's and the audit's do.
// The web UI's keeps the window's title, which the address gives at
// start, and the kind of New note.
const catalogues = import.meta.glob<{ default: Record<string, unknown> }>('../../../internal/i18n/catalogs/calendar.*.json')
const byLanguage = new Map(
  Object.entries(catalogues).map(([file, load]) => [file.replace(/^.*\/calendar\.(.+)\.json$/, '$1'), load]),
)

/**
 * Merges the calendar's catalogue into the web UI's messages, for the
 * reader's language and for English, the others' fallback; again when the
 * language changes. `ready` turns true once the first are in.
 */
export function useCalendarCatalog() {
  const { locale, mergeLocaleMessage } = useI18n({ useScope: 'global' })
  const ready = ref(false)
  async function load(lang: string) {
    for (const l of new Set(['en', lang])) {
      const get = byLanguage.get(l)
      if (get) mergeLocaleMessage(l, (await get()).default)
    }
    ready.value = true
  }
  watch(locale, (l) => void load(String(l)), { immediate: true })
  return { ready }
}
