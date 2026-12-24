/**
 * The state of a window that edits one fenced block of a note (a diagram,
 * a calendar): the block as the note has it and the draft the editor
 * changes. Saving puts the draft back in place of the block and nothing
 * else, with the note's etag. A note that changed meanwhile is a conflict:
 * load again (the draft goes), or overwrite, which puts the draft in the
 * new version of the note, whose other changes stay. A change from
 * elsewhere reloads a clean window and warns a dirty one; the window's own
 * save is none (noteChanges).
 */
import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getNote, updateNote, type Note } from '@/api/notes'
import { isConcurrencyConflict } from '@/api/client'
import { errorText } from '@/api/errors'
import { useAccessStore } from '@/stores/access'
import { noteChanges, type NoteEvent } from '@/composables/noteChanges'
import { useSSE } from '@/composables/useSSE'

export interface BlockEditorOptions<B extends { source: string }> {
  path: () => string
  /** What finding the block needs, loaded with the note. */
  prepare: () => Promise<unknown>
  /** The block in a note's text, or null when it has none. */
  find: (content: string) => B | null
  /** A note's text with the draft in place of its block. */
  put: (content: string, block: B, draft: string) => string
  /** The note is read: its block, null when it has none. */
  loaded: (content: string, block: B | null) => void
  /** The note is saved, with its block as it is now. */
  written?: (content: string, block: B | null) => void
  /** A change to save that is not in the draft. */
  alsoDirty?: Ref<boolean>
  onDirty: (dirty: boolean) => void
  /** What the error of a save starts with. */
  saveFailed: () => string
  /** Hears a note event first: true when it is not for the editor. */
  onEvent?: (p: NoteEvent) => boolean
}

export function useBlockEditor<B extends { source: string }>(o: BlockEditorOptions<B>) {
  const { t } = useI18n()
  const access = useAccessStore()

  const note = ref<Note | null>(null)
  // The block as the note has it, and the draft the editor changes.
  const saved = ref('')
  const draft = ref('')
  const loading = ref(true)
  const saving = ref(false)
  const error = ref<string | null>(null)
  const missing = ref(false)
  const conflict = ref(false)
  const remoteChanged = ref(false)
  const savedAt = ref<string | null>(null)

  const dirty = computed(() => draft.value !== saved.value || !!o.alsoDirty?.value)
  watch(dirty, o.onDirty)
  const writable = computed(() => access.canWrite(o.path()))

  async function load() {
    loading.value = true
    error.value = null
    missing.value = false
    try {
      const [n] = await Promise.all([getNote(o.path()), o.prepare()])
      note.value = n
      const b = o.find(n.content)
      missing.value = !b
      saved.value = draft.value = b?.source ?? ''
      conflict.value = false
      remoteChanged.value = false
      o.loaded(n.content, b)
    } catch (e) {
      error.value = errorText(e, t, t('note.load_failed'))
    } finally {
      loading.value = false
    }
  }

  /** Writes the draft in place of the block of `into`, a version of the note. */
  async function write(into: Note) {
    const b = o.find(into.content)
    if (!b) {
      missing.value = true
      return
    }
    const sent = draft.value
    const updated = await updateNote(o.path(), { content: o.put(into.content, b, sent), ifMatch: into.etag })
    note.value = updated
    const nb = o.find(updated.content)
    saved.value = nb?.source ?? sent
    // What was typed while the save ran stays a draft.
    if (draft.value === sent) draft.value = saved.value
    o.written?.(updated.content, nb)
    savedAt.value = new Date().toLocaleTimeString()
    conflict.value = false
    remoteChanged.value = false
  }

  async function saveInto(version: () => Note | Promise<Note>) {
    saving.value = true
    error.value = null
    try {
      await write(await version())
    } catch (e) {
      if (isConcurrencyConflict(e)) conflict.value = true
      else error.value = errorText(e, t, o.saveFailed())
    } finally {
      saving.value = false
      changes.release()
    }
  }

  async function save() {
    const n = note.value
    if (!n || !dirty.value || saving.value || !writable.value) return
    await saveInto(() => n)
  }

  /** The draft into the note as it is now: the note's other changes stay. */
  const overwrite = () => saveInto(() => getNote(o.path()))

  const changes = noteChanges({
    path: o.path,
    etag: () => note.value?.etag,
    saving: () => saving.value,
    changed: () => {
      if (dirty.value) remoteChanged.value = true
      else void load()
    },
  })

  /** Ctrl+S, from anywhere in the window. */
  function onKey(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault()
      void save()
    }
  }

  const sse = useSSE(['note'])
  let unsubscribe: (() => void) | null = null
  onMounted(() => {
    void load()
    unsubscribe = sse.on('note', (p: NoteEvent) => {
      if (!o.onEvent?.(p)) changes.onEvent(p)
    })
  })
  onBeforeUnmount(() => unsubscribe?.())

  return { note, saved, draft, loading, saving, error, missing, conflict, remoteChanged, savedAt, dirty, writable, load, save, overwrite, onKey }
}
