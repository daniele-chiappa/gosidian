<script setup lang="ts">
/**
 * CalendarWindow — a calendar of a note in the editor (IMP-240, F2): the
 * index-th ```calendar block of the note at `path`, as findFencedBlocks
 * counts them (the server's FindFenced). The window is opened by «Edit» on
 * a drawn calendar, or made with a calendar note; its address keeps path
 * and index, and the view and day it shows (`state`), so a reload opens
 * it again where it was.
 *
 * plancia-calendar's CalendarView edits the YAML: a click on a day or an
 * hour makes an event, a click on a time opens its form, a time drags to
 * another day. It writes the block in its full form, so comments written
 * by hand in it go: the window says so at the first change. The times
 * come from the server for the YAML as it is now, saved or not. Saving
 * puts the YAML back in place of the block and nothing else, with the
 * note's etag. A note that changed meanwhile gets the conflict banner:
 * reload (the draft goes), or put this calendar in the new version of the
 * note, whose other changes stay. A change from elsewhere reloads a clean
 * window and warns a dirty one. Ctrl+S saves.
 *
 * «Import .ics» adds the events of a file to the draft, as the server reads
 * them, and says what stayed out; Save writes them (IMP-240, F3). «Calendar
 * link», when the instance gives links, makes the account's address of the
 * note's calendars for a calendar app.
 *
 * The rows the calendar's sources bring (F4) come with the times: a click
 * opens a row's note, a drag moves its date fields, by the same days, with
 * a PATCH of its frontmatter that checks the values seen; the draft never
 * changes. A row changed elsewhere reloads the times.
 */
import { computed, defineAsyncComponent, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useWindowsStore, type OpenSpec } from 'plancia'
import type { CalendarLoad, CalendarRange, CalendarState } from 'plancia-calendar'
import type { CalendarTime } from 'plancia-calendar'
import { getNote, patchFrontmatter, updateNote, type Note } from '@/api/notes'
import { calendarTimes, forCalendar, rowMove } from '@/api/calendar'
import { calendarLink, importICS, type CalendarLink, type ImportResult } from '@/api/calendarLinks'
import { renderPreviewData } from '@/api/preview'
import { isConcurrencyConflict } from '@/api/client'
import { errorText } from '@/api/errors'
import { useAccessStore } from '@/stores/access'
import { noteChanges } from '@/composables/noteChanges'
import { useSSE } from '@/composables/useSSE'
import { planciaKey, base } from '@/composables/planciaKey'
import { useCalendarLabels } from '@/components/domain/calendarLabels'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import {
  findFencedBlocks,
  hasComment,
  linkTarget,
  writeFencedBlock,
} from '@/components/domain/calendarBlocks'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import CalendarImportReport from '@/components/domain/CalendarImportReport.vue'
import CalendarLinkPanel from '@/components/domain/CalendarLinkPanel.vue'

type Lib = typeof import('@/components/domain/calendarView')

const props = defineProps<{ path: string; index: number; state?: string }>()
const emit = defineEmits<{ title: [string]; dirty: [boolean]; close: [] }>()

const { t } = useI18n()
const access = useAccessStore()
const store = useWindowsStore()
const openWindow = inject<(spec: OpenSpec) => string>('openWindow', (s) => store.open(s))
const { labels, where } = useCalendarLabels()
// The calendar's words come with it, out of the first load: the window's
// title is the web UI's own.
const { ready } = useExtraCatalog('calendar')

const CalendarView = defineAsyncComponent(() =>
  import('@/components/domain/calendarView').then((m) => m.CalendarView),
)

let lib: Lib | null = null
const root = ref<HTMLElement | null>(null)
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
// The zone the server read the calendar in: its own, or the instance's.
const zone = ref<string | undefined>(undefined)
// The view and the day shown, as the address keeps them.
const shown = ref<Partial<CalendarState>>({})
// An .ics imported into the draft, and what it did (IMP-240, F3).
const fileInput = ref<HTMLInputElement | null>(null)
const importing = ref(false)
const report = ref<ImportResult | null>(null)
// The account's calendar link of the note, when the instance gives links.
const linksOn = ref(false)
const link = ref<CalendarLink | null>(null)
const showLink = ref(false)

const dirty = computed(() => draft.value !== saved.value)
watch(dirty, (d) => emit('dirty', d))
const writable = computed(() => access.canWrite(props.path))
// The comments written by hand that a save would drop: said once the draft changes.
const dropsComments = computed(() => dirty.value && hasComment(saved.value))

function blockOf(content: string) {
  return findFencedBlocks(content, 'calendar')[props.index] ?? null
}

async function load() {
  loading.value = true
  error.value = null
  missing.value = false
  try {
    const [l, n] = await Promise.all([lib ?? import('@/components/domain/calendarView'), getNote(props.path)])
    lib = l
    // The view and day of the address, or the list in a narrow window, the month otherwise.
    if (!shown.value.view) {
      const width = root.value?.clientWidth ?? 0
      shown.value = (props.state && l.decodeCalendarState(props.state)) || {
        view: width > 0 && width < 600 ? 'list' : 'month',
      }
    }
    note.value = n
    const b = blockOf(n.content)
    if (!b) {
      missing.value = true
      saved.value = draft.value = ''
    } else {
      saved.value = draft.value = b.source
    }
    conflict.value = false
    remoteChanged.value = false
    emit('title', t('calendar.window_title', { name: base(props.path) }))
    void loadLink()
  } catch (e) {
    error.value = errorText(e, t, t('note.load_failed'))
  } finally {
    loading.value = false
  }
}

/** Writes the draft in place of the block of `into`, a version of the note. */
async function write(into: Note, ifMatch: string) {
  const b = blockOf(into.content)
  if (!b) {
    missing.value = true
    return
  }
  const sent = draft.value
  const updated = await updateNote(props.path, { content: writeFencedBlock(into.content, b, sent), ifMatch })
  note.value = updated
  saved.value = blockOf(updated.content)?.source ?? sent
  // What was changed while the save ran stays a draft.
  if (draft.value === sent) draft.value = saved.value
  savedAt.value = new Date().toLocaleTimeString()
  conflict.value = false
  remoteChanged.value = false
}

async function save() {
  if (!note.value || !dirty.value || saving.value || !writable.value) return
  saving.value = true
  error.value = null
  try {
    await write(note.value, note.value.etag)
  } catch (e) {
    if (isConcurrencyConflict(e)) conflict.value = true
    else error.value = errorText(e, t, t('calendar.save_failed'))
  } finally {
    saving.value = false
    changes.release()
  }
}

/** The draft into the note as it is now: the note's other changes stay. */
async function overwrite() {
  saving.value = true
  error.value = null
  try {
    const fresh = await getNote(props.path)
    await write(fresh, fresh.etag)
  } catch (e) {
    if (isConcurrencyConflict(e)) conflict.value = true
    else error.value = errorText(e, t, t('calendar.save_failed'))
  } finally {
    saving.value = false
    changes.release()
  }
}

/** Whether the instance gives links, and the account's link of the note. */
async function loadLink() {
  try {
    const got = await calendarLink(props.path)
    linksOn.value = got.enabled
    // A link just made keeps its address on screen.
    if (!link.value?.url || got.feed?.id !== link.value.id) link.value = got.feed
  } catch {
    linksOn.value = false
  }
}

/** An .ics file, its events added to the draft: Save writes them. */
async function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = null
  if (file.size > 10 * 1024 * 1024) {
    error.value = t('calendar.import_too_large')
    return
  }
  importing.value = true
  try {
    const got = await importICS(await file.text(), draft.value)
    draft.value = got.yaml
    report.value = got
  } catch (err) {
    error.value = errorText(err, t, t('calendar.import_failed'))
  } finally {
    importing.value = false
  }
}

// The notes of the rows shown: one changed elsewhere reloads the times.
let rowPaths = new Set<string>()
const calendarView = ref<{ reload: () => void } | null>(null)

/** The times of the draft in the days shown: the server works the rules out. */
async function loadTimes(range: CalendarRange): Promise<CalendarLoad> {
  const got = await calendarTimes(draft.value, range.from, range.to, props.path)
  zone.value = got.timezone || undefined
  rowPaths = new Set(got.times.flatMap((x) => (x.row ? [x.row] : [])))
  return { times: forCalendar(got.times), problems: got.problems, truncated: got.truncated }
}

function openRow(time: CalendarTime) {
  if (time.row) openNote(time.row, null)
}

/** A row dragged to other days: its fields change in its note, then the times reload. */
async function moveRow(time: CalendarTime, start: string) {
  const body = rowMove(time, start)
  if (!time.row || !body) return
  error.value = null
  try {
    await patchFrontmatter(time.row, body)
  } catch (e) {
    error.value = errorText(e, t, t('calendar.row_move_failed'))
  }
  calendarView.value?.reload()
}

/** Today in the calendar's zone, YYYY-MM-DD (en-CA writes it so). */
function today(): string {
  const opts = { year: 'numeric', month: '2-digit', day: '2-digit' } as const
  try {
    return new Intl.DateTimeFormat('en-CA', { ...opts, timeZone: zone.value }).format(new Date())
  } catch {
    return new Intl.DateTimeFormat('en-CA', opts).format(new Date())
  }
}

// The view and the day go in the window's address as they change.
const key = computed(() => planciaKey('calendar', `${props.path}#${props.index}`))
function remember(next: Partial<CalendarState>) {
  shown.value = { ...shown.value, ...next }
  const view = shown.value.view
  const w = store.windows?.find((x) => x.type === 'calendar' && x.key === key.value)
  if (!w || !view || !lib) return
  const state = lib.encodeCalendarState({ view, date: shown.value.date ?? today() })
  if (state !== props.state) store.identify(w.id, w.key, { path: props.path, index: props.index, state })
}

function openNote(path: string, anchor: string | null) {
  const k = planciaKey('note', path)
  const p = anchor ? { path, anchor, anchorAt: Date.now() } : { path }
  const id = openWindow({ type: 'note', key: k, title: base(path), props: p })
  if (anchor && id) store.identify(id, k, p)
}

/**
 * Opens an event's note: an address in a tab, a [[note]] as the server
 * resolves it for the reader, as the links of a note's calendars are.
 */
async function openLink(link: string) {
  if (/^https?:\/\//i.test(link)) {
    window.open(link, '_blank', 'noopener,noreferrer')
    return
  }
  const target = linkTarget(link)
  if (!target) return
  try {
    const { diagramLinks } = await renderPreviewData(`\`\`\`calendar\n${draft.value}\`\`\`\n`, props.path)
    const path = diagramLinks[target]
    if (!path) return
    const i = target.indexOf('#')
    openNote(path, i >= 0 ? target.slice(i + 1) || null : null)
  } catch (e) {
    error.value = errorText(e, t, t('note.load_failed'))
  }
}

function openTheNote() {
  openWindow({ type: 'note', key: planciaKey('note', props.path), title: base(props.path), props: { path: props.path } })
}

const sse = useSSE(['note'])
const changes = noteChanges({
  path: () => props.path,
  etag: () => note.value?.etag,
  saving: () => saving.value,
  changed: () => {
    if (dirty.value) remoteChanged.value = true
    else void load()
  },
})
function onNoteEvent(p: { path?: string; etag?: string; action?: string }) {
  if (p.path && p.path !== props.path && rowPaths.has(p.path)) {
    calendarView.value?.reload()
    return
  }
  // The stream was down: a row's note may have changed, its event lost. The
  // times are read again; the calendar's own note only if its etag moved.
  if (p.action === 'resync') calendarView.value?.reload()
  changes.onEvent(p)
}

function onKey(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    void save()
  }
}

let unsubscribe: (() => void) | null = null
onMounted(() => {
  void load()
  unsubscribe = sse.on('note', onNoteEvent)
})
onBeforeUnmount(() => unsubscribe?.())
</script>

<template>
  <div ref="root" class="flex h-full flex-col gap-2 overflow-auto p-4" data-calendar-window @keydown="onKey">
    <h1 class="sr-only" tabindex="-1" data-window-heading>
      {{ t('calendar.window_title', { name: base(path) }) }}
    </h1>
    <template v-if="ready">
      <div class="flex flex-wrap items-center gap-2 text-sm">
        <span class="font-mono text-xs text-text-muted">{{ path }}</span>
        <span class="flex-1" />
        <span v-if="dirty" class="text-xs text-warning" data-unsaved>{{ t('calendar.unsaved') }}</span>
        <span v-else-if="savedAt" class="text-xs text-text-muted">{{
          t('calendar.saved_at', { time: savedAt })
        }}</span>
        <button
          type="button"
          class="rounded border border-border px-2 py-1 hover:bg-surface-hover"
          @click="openTheNote"
        >
          {{ t('calendar.open_note') }}
        </button>
        <template v-if="note && !missing">
          <button
            v-if="writable"
            type="button"
            class="rounded border border-border px-2 py-1 hover:bg-surface-hover disabled:opacity-50"
            :disabled="importing"
            data-calendar-import
            @click="fileInput?.click()"
          >
            {{ importing ? t('calendar.importing') : t('calendar.import') }}
          </button>
          <input
            ref="fileInput"
            type="file"
            accept=".ics,text/calendar"
            class="hidden"
            tabindex="-1"
            aria-hidden="true"
            data-calendar-import-file
            @change="onFile"
          />
          <button
            v-if="linksOn"
            type="button"
            class="rounded border border-border px-2 py-1 hover:bg-surface-hover"
            :class="{ 'bg-surface-hover': showLink }"
            :aria-expanded="showLink"
            data-calendar-link
            @click="showLink = !showLink"
          >
            {{ t('calendar.link') }}
          </button>
        </template>
        <button
          v-if="writable"
          type="button"
          class="rounded bg-accent px-3 py-1 text-accent-fg disabled:opacity-50"
          :disabled="!dirty || saving"
          data-calendar-save
          @click="save"
        >
          {{ saving ? t('calendar.saving') : t('calendar.save') }}
        </button>
      </div>

      <div
        v-if="conflict"
        class="flex flex-wrap items-center gap-2 rounded border border-warning p-2 text-sm"
        role="alert"
        data-calendar-conflict
      >
        <span class="text-warning">{{ t('calendar.conflict') }}</span>
        <button type="button" class="rounded border border-border px-2 py-0.5" @click="load">
          {{ t('calendar.conflict_reload') }}
        </button>
        <button
          type="button"
          class="rounded border border-border px-2 py-0.5"
          data-calendar-overwrite
          @click="overwrite"
        >
          {{ t('calendar.conflict_overwrite') }}
        </button>
      </div>
      <div
        v-else-if="remoteChanged"
        class="flex flex-wrap items-center gap-2 rounded border border-border p-2 text-sm"
        role="status"
      >
        <span>{{ t('calendar.remote_changed') }}</span>
        <button type="button" class="rounded border border-border px-2 py-0.5" @click="load">
          {{ t('calendar.reload') }}
        </button>
      </div>
      <p
        v-if="dropsComments"
        class="rounded border border-border p-2 text-xs text-text-muted"
        role="status"
        data-calendar-comments
      >
        {{ t('calendar.comments') }}
      </p>

      <CalendarLinkPanel v-if="showLink && linksOn" :path="path" :link="link" @change="(l) => (link = l)" />
      <CalendarImportReport v-if="report" :report="report" @close="report = null" />
      <ErrorMessage v-if="error" :text="error" class="text-sm" />
      <p v-if="loading" class="text-sm text-text-muted">{{ t('calendar.opening') }}</p>
      <p v-else-if="missing" class="text-sm text-text-muted" data-calendar-missing>
        {{ t('calendar.not_found') }}
      </p>
      <template v-else-if="note">
        <p v-if="!writable" class="text-sm text-text-muted">{{ t('calendar.read_only_note') }}</p>
        <CalendarView
          ref="calendarView"
          v-model="draft"
          :load="loadTimes"
          :readonly="!writable"
          :view="shown.view"
          :date="shown.date"
          :labels="labels"
          :locale="where.locale"
          :first-day="where.firstDay"
          :hour12="where.hour12"
          :timezone="zone"
          @update:view="(view) => remember({ view })"
          @update:date="(date) => remember({ date })"
          @link="(l) => openLink(l.target)"
          @open-row="(r) => openRow(r.time)"
          @move-row="(r) => moveRow(r.time, r.start)"
        />
      </template>
    </template>
  </div>
</template>
