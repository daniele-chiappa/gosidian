<script setup lang="ts">
/**
 * INWindow — a project's IN folder (IMP-172): the files to work on, under
 * their own names and in their own tree, which the pipelines take in. A
 * folder at a time: its subfolders with what they hold, then its files,
 * each with its status and the run that took it. A search looks under the
 * folder. Who writes in the project moves, deletes (into the trash), sets
 * a file aside or back as new, and starts a pipeline on the files chosen.
 * A scan, a move or the end of a run updates it live.
 *
 * A folder at its root may be a plugin's source (IMP-172 phase 2): its
 * files stay in the source, are read from there, and are neither deleted
 * nor moved out of it; they move inside it when the binding lets them.
 *
 * Files, a folder or zips upload into the folder shown, chosen or dropped
 * on the window (IMP-172 phase 5): the uploads store sends them, and goes
 * on when the window closes. An upload a reload cut short shows here, and
 * resumes when the same files are chosen again.
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounced } from '@/composables/useDebounced'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { ChevronRight, Cloud, Download, FileArchive, FileText, Folder, FolderUp, Inbox, Play, RefreshCw, RotateCcw, Search, Trash2, EyeOff, FolderInput, Upload } from 'lucide-vue-next'
import {
  deleteIN,
  IN_STATUSES,
  listIN,
  moveIN,
  runIN,
  scanIN,
  setINStatus,
  sourceOf,
  type INCounts,
  type INFile,
  type INFolder,
  type INSource,
  type INStatus,
} from '@/api/in'
import { vaultFileHref } from '@/api/paths'
import { exportFolder } from '@/api/folders'
import { listPipelines, type PipelineInfo } from '@/api/pipelines'
import { errorText } from '@/api/errors'
import { formatDateTime, formatSize } from '@/api/format'
import { confirmAction } from '@/composables/useConfirm'
import { useSSE } from '@/composables/useSSE'
import { planciaKey, useOpenWindow } from '@/composables/planciaKey'
import { useAccessStore } from '@/stores/access'
import { useUIStore } from '@/stores/ui'
import { projectOfPath, useTreeStore } from '@/stores/tree'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import UploadJobCard from '@/components/domain/UploadJobCard.vue'
import { cancelUpload, listUploads, type UploadInfo } from '@/api/inUpload'
import { useUploadsStore } from '@/stores/uploads'
import { entriesOfDrop, pickedFromDrop, pickedFromInput, zipAdvised, type Picked, type PickMode } from '@/composables/useUploadPick'

const props = defineProps<{ project: string }>()
const emit = defineEmits<{ title: [string] }>()

const { t } = useI18n()
const unreadWords = useExtraCatalog('in')
const access = useAccessStore()
const ui = useUIStore()
const treeStore = useTreeStore()
const openWindow = useOpenWindow()
const sse = useSSE()

const root = computed(() => `${props.project}/IN`)
const canWrite = computed(() => access.canWrite(root.value))

const dir = ref('')
const search = ref('')
const status = ref<INStatus | ''>('')
const counts = ref<INCounts | null>(null)
const folders = ref<INFolder[]>([])
const files = ref<INFile[]>([])
const next = ref('')
const loading = ref(false)
const error = ref<string | null>(null)
const message = ref<string | null>(null)
const selected = ref<Set<string>>(new Set())
const moveTo = ref('')
const pipelines = ref<PipelineInfo[]>([])
const pipeline = ref('')
const sources = ref<INSource[]>([])

/** The source of the folder shown, when it is one's. */
const here = computed(() => sourceOf(sources.value, dir.value))
/** A folder at the root of the IN folder that is a source's. */
const sourceFolder = (path: string) => (path.includes('/') ? undefined : sourceOf(sources.value, path))

const chosenFiles = computed(() => files.value.filter((f) => selected.value.has(f.path)))
/** The source of the files chosen: undefined for files of the disk, null
 *  for files of more than one place. */
const chosenSource = computed<INSource | undefined | null>(() => {
  const places = new Set(chosenFiles.value.map((f) => (f.source === 'local' ? '' : f.dir.split('/')[0])))
  if (places.size > 1) return null
  const [place] = [...places]
  return place ? sourceOf(sources.value, place) ?? null : undefined
})
const canMoveChosen = computed(() => {
  const src = chosenSource.value
  return src === undefined || (src !== null && src.write && src.move)
})
const canDeleteChosen = computed(() => chosenSource.value === undefined)
const moveBlocked = computed(() => {
  if (chosenSource.value === null) return t('in.source.mixed')
  return canMoveChosen.value ? '' : t('in.source.no_move')
})

/** A search or a status looks under the folder, without its subfolders shown. */
const filtering = computed(() => search.value.trim() !== '' || status.value !== '')

const crumbs = computed(() => {
  const out = [{ label: 'IN', path: '' }]
  let acc = ''
  for (const seg of dir.value.split('/').filter(Boolean)) {
    acc = acc ? `${acc}/${seg}` : seg
    out.push({ label: seg, path: acc })
  }
  return out
})

const allSelected = computed(() => files.value.length > 0 && files.value.every((f) => selected.value.has(f.path)))

function query(cursor = '', limit?: number) {
  const text = search.value.trim()
  return {
    dir: dir.value,
    recursive: filtering.value,
    match: text ? `*${text.replace(/[*?[\]]/g, '')}*` : '',
    status: status.value,
    cursor,
    limit,
  }
}

// The server's page and its largest (infolder.DefaultLimit, MaxLimit).
const PAGE = 500
const MAX_PAGE = 5000
/** The limit that asks n files at once: none (the server's page) up to it. */
const limitFor = (n: number) => (n > PAGE ? Math.min(n, MAX_PAGE) : undefined)

let loadSeq = 0
// What the list was last asked for: a filter set back to what it was asks
// nothing (opening a folder empties the search and the status, and each
// asked the list again after the folder's own load).
let askedKey = ''
const queryKey = () => JSON.stringify([dir.value, search.value, status.value])
function loadIfChanged() {
  if (queryKey() !== askedKey) void load()
}
/** Loads the list from its start: its first page, or as many files as
 *  `want`, page after page, so a reload keeps the pages More had added. */
async function load(want = 0) {
  askedKey = queryKey()
  const mine = ++loadSeq
  // This load's query, the same for each of its pages: a search typed
  // meanwhile is the next load's, not a page of this one.
  const q = query('', limitFor(want))
  moreAsked = 0
  loading.value = true
  error.value = null
  try {
    const res = await listIN(props.project, q)
    if (mine !== loadSeq) return
    let got = res.files
    let after = res.next
    while (got.length < want && after) {
      const page = await listIN(props.project, { ...q, cursor: after, limit: limitFor(want - got.length) })
      if (mine !== loadSeq) return
      got = [...got, ...page.files]
      after = page.next
    }
    counts.value = res.counts
    sources.value = res.sources ?? []
    folders.value = q.recursive ? [] : res.folders
    files.value = got
    next.value = after
    const shown = new Set(got.map((f) => f.path))
    selected.value = new Set([...selected.value].filter((p) => shown.has(p)))
  } catch (e) {
    if (mine === loadSeq) error.value = errorText(e, t, t('in.load_failed'))
  } finally {
    if (mine === loadSeq) loading.value = false
  }
}

// The files a More on its way asks: a reload meanwhile takes its place and
// asks them too, where its answer dropped More's page and the click.
let moreAsked = 0
/** As many files as the list shows, and those a More on its way adds. */
const shownAndAsked = () => files.value.length + moreAsked

async function more() {
  // A load on its way: the list's next page is not known yet, and a page
  // after the old cursor would leave out the files added before it.
  if (!next.value || loading.value) return
  // A search typed and not asked yet: the list shown is the one of before,
  // and its next page with the new words is neither. The new list now.
  if (queryKey() !== askedKey) {
    void load()
    return
  }
  // The list it continues: another folder, a search or a reload since, and
  // its page belongs to none of them.
  const mine = loadSeq
  moreAsked = PAGE
  try {
    const res = await listIN(props.project, query(next.value))
    if (mine !== loadSeq) return
    files.value = [...files.value, ...res.files]
    next.value = res.next
  } catch (e) {
    if (mine === loadSeq) error.value = errorText(e, t, t('in.load_failed'))
  } finally {
    if (mine === loadSeq) moreAsked = 0
  }
}

function go(path: string) {
  dir.value = path
  search.value = ''
  status.value = ''
  selected.value = new Set()
  void load()
}

function toggle(path: string) {
  const s = new Set(selected.value)
  if (s.has(path)) s.delete(path)
  else s.add(path)
  selected.value = s
}

function toggleAll() {
  selected.value = allSelected.value ? new Set() : new Set(files.value.map((f) => f.path))
}

const chosen = () => [...selected.value]

async function act(fn: () => Promise<string | void>) {
  error.value = null
  message.value = null
  try {
    const msg = await fn()
    if (msg) message.value = msg
    // In place, as after an event: the files acted on may be pages down.
    await load(shownAndAsked())
    treeStore.refresh(props.project)
  } catch (e) {
    error.value = errorText(e, t, t('in.action_failed'))
  }
}

function move() {
  const to = moveTo.value.trim()
  if (!to || !selected.value.size || !canMoveChosen.value) return
  // A source's files move inside it: the server reads done/ as its done/.
  const target = to.endsWith('/') ? to : to + '/'
  void act(async () => {
    for (const p of chosen()) await moveIN(props.project, p, target)
    moveTo.value = ''
    return t('in.moved', { count: selected.value.size, to: target }, selected.value.size)
  })
}

function mark(s: INStatus) {
  if (!selected.value.size) return
  void act(async () => {
    await setINStatus(props.project, chosen(), s)
  })
}

async function remove(paths: string[], what: string) {
  if (!paths.length) return
  const msg = access.trash === false ? t('in.confirm_delete_forever', { what }) : t('in.confirm_delete', { what })
  if (!(await confirmAction(msg, { confirmLabel: t('common.delete'), danger: true }))) return
  void act(async () => {
    const res = await deleteIN(props.project, paths)
    return res.trash ? t('in.deleted_trash', { count: res.removed.length }, res.removed.length) : t('in.deleted', { count: res.removed.length }, res.removed.length)
  })
}

function removeSelected() {
  if (!canDeleteChosen.value) return
  void remove(chosen(), t('in.files_count', { count: selected.value.size }, selected.value.size))
}

/** Asks the server to check a source now; the window hears when it ends. */
function refresh(folder: string) {
  void act(async () => {
    await scanIN(props.project, folder)
    return t('in.source.refreshing')
  })
}

function removeFolder(f: INFolder) {
  void remove([f.path], f.path)
}

function startRun() {
  if (!pipeline.value || !selected.value.size) return
  void act(async () => {
    const res = await runIN(props.project, pipeline.value, chosen())
    const parts = [
      res.runs.length
        ? t('in.runs_started', { count: res.runs.length, id: res.runs[0]!.id }, res.runs.length)
        : t('in.no_run'),
    ]
    for (const s of res.skipped) {
      parts.push(t(`in.skipped_${s.reason}`, { name: s.path.split('/').pop(), value: s.value }))
    }
    return parts.join(' ')
  })
}

// The uploads (IMP-172 phase 5).
const uploads = useUploadsStore()
/** Uploads go into the folder shown, but a source's. */
const canUpload = computed(() => canWrite.value && !here.value)
const jobs = computed(() => uploads.jobs.filter((j) => j.project === props.project))
const interrupted = ref<UploadInfo[]>([])
/** The upload the next files chosen resume. */
const resuming = ref<UploadInfo | null>(null)
const inputs = { files: ref<HTMLInputElement | null>(null), folder: ref<HTMLInputElement | null>(null), zip: ref<HTMLInputElement | null>(null) }
const fileInput = inputs.files
const folderInput = inputs.folder
const zipInput = inputs.zip
const dragging = ref(0)

function pick(mode: PickMode) {
  resuming.value = null
  inputs[mode].value?.click()
}

function onPicked(e: Event, mode: PickMode) {
  const input = e.target as HTMLInputElement
  const picked = pickedFromInput(input.files ?? [], mode)
  input.value = ''
  void start(picked)
}

async function start(p: Picked) {
  error.value = null
  const notes: string[] = []
  if (p.hidden) notes.push(t('in.upload.hidden_left', { count: p.hidden }, p.hidden))
  if (p.refused.length) notes.push(t('in.upload.refused_left', { count: p.refused.length, names: p.refused.slice(0, 3).join(', ') }, p.refused.length))
  if (!p.files.length) {
    error.value = [t('in.upload.nothing'), ...notes].join(' ')
    return
  }
  if (zipAdvised(p.files)) notes.push(t('in.upload.zip_advised'))
  message.value = notes.join(' ') || null
  const u = resuming.value
  resuming.value = null
  try {
    if (u) await uploads.resumeWith(props.project, u.id, p.files)
    else await uploads.add(props.project, dir.value, p.files)
  } catch (e) {
    error.value = errorText(e, t, t('in.upload.failed'))
  }
  void loadInterrupted()
}

function onDragEnter(e: DragEvent) {
  if (canUpload.value && e.dataTransfer?.types.includes('Files')) dragging.value++
}
function onDragOver(e: DragEvent) {
  if (!canUpload.value || !e.dataTransfer?.types.includes('Files')) return
  e.preventDefault()
  e.dataTransfer.dropEffect = 'copy'
}
function onDragLeave() {
  dragging.value = Math.max(0, dragging.value - 1)
}
function onDrop(e: DragEvent) {
  dragging.value = 0
  if (!canUpload.value || !e.dataTransfer) return
  e.preventDefault()
  // The entries now: the drop's items go once this handler returns.
  const taken = entriesOfDrop(e.dataTransfer)
  resuming.value = null
  void pickedFromDrop(taken).then(start, (err) => (error.value = errorText(err, t, t('in.upload.failed'))))
}

/** The uploads of the account on the server that this tab does not send:
 *  a reload, another tab, another browser cut them short. */
async function loadInterrupted() {
  if (!canWrite.value) return
  try {
    const mine = new Set(uploads.jobs.map((j) => j.id))
    interrupted.value = (await listUploads(props.project)).filter((u) => u.state === 'open' && !mine.has(u.id))
  } catch {
    interrupted.value = []
  }
}

function resumeUpload(u: UploadInfo) {
  resuming.value = u
  inputs[u.zips ? 'zip' : u.folders ? 'folder' : 'files'].value?.click()
}

async function dropInterrupted(u: UploadInfo) {
  if (!(await confirmAction(t('uploads.confirm_cancel', { where: `${props.project}/IN${u.dir ? '/' + u.dir : ''}` }), { confirmLabel: t('uploads.cancel'), danger: true }))) return
  try {
    await cancelUpload(props.project, u.id)
  } catch (e) {
    error.value = errorText(e, t, t('in.action_failed'))
  }
  void loadInterrupted()
}

function openUploads() {
  openWindow({ type: 'uploads', key: planciaKey('uploads'), title: t('uploads.window_title'), props: {} })
}

function openRuns() {
  openWindow({ type: 'runs', key: planciaKey('runs'), title: t('nav.runs'), props: {} })
}

function downloadFolder(path: string) {
  void exportFolder(path ? `${root.value}/${path}` : root.value).catch((e) => {
    error.value = errorText(e, t, t('tree.menu.download_failed'))
  })
}

const sourceClass: Record<INSource['status'], string> = {
  ok: 'bg-success/10 text-success',
  checking: 'bg-info/10 text-info',
  error: 'bg-danger/10 text-danger',
  off: 'bg-surface-hover text-text-muted',
}

const statusClass: Record<INStatus, string> = {
  new: 'bg-info/10 text-info',
  working: 'bg-warning/10 text-warning',
  done: 'bg-success/10 text-success',
  error: 'bg-danger/10 text-danger',
  ignored: 'bg-surface-hover text-text-muted',
}

// infolder.folderError, and the reasons said in the reader's language: any
// other stays in the system's words.
const FOLDER = 'folder: '
const isFolder = (f: INFile) => !!f.error?.startsWith(FOLDER)
const reasons: Record<string, string> = { 'permission denied': 'denied', 'input/output error': 'disk' }
/** Why a file, or a folder, cannot be read. */
function whyUnread(f: INFile): string {
  const folder = isFolder(f)
  const why = folder ? f.error!.slice(FOLDER.length) : f.error!
  const known = reasons[why]
  return t(folder ? 'in.unread.folder' : 'in.unread.file', { reason: known ? t(`in.unread.${known}`) : why })
}

async function loadPipelines() {
  if (!ui.pipelinesEnabled || !canWrite.value) return
  try {
    pipelines.value = (await listPipelines(props.project)).filter((p) => !p.problem)
  } catch {
    pipelines.value = []
  }
}

// After a pause in the events, and every 2 s while they keep coming: events
// closer than the pause, as a long upload sends, held it back (BUG-146). With
// as many files as the list shows: it went back to its first page at every
// upload or run, and a folder scrolled past More lost its place.
const reload = useDebounced(() => load(shownAndAsked()), 200, { maxWait: 2000 })
sse.on('tree', (p) => {
  if (p.action !== 'in' || p.project !== props.project) return
  void reload()
})

// The search after a pause in the typing, as the search window does: each
// key asked the whole list again.
const searchSoon = useDebounced(loadIfChanged, 300)
watch(search, () => void searchSoon())
watch(status, loadIfChanged)
// The access of a member arrives after a reload opens the window: what
// needs write access loads when it does.
watch(canWrite, (w) => {
  if (!w) return
  void loadPipelines()
  void loadInterrupted()
}, { immediate: true })

onMounted(() => {
  emit('title', t('in.window_title', { name: props.project }))
  void load()
})
</script>

<template>
  <div
    class="relative p-6 max-w-5xl mx-auto text-sm min-h-full"
    data-in-window
    @dragenter="onDragEnter"
    @dragover="onDragOver"
    @dragleave="onDragLeave"
    @drop="onDrop"
  >
    <h1
      class="sr-only"
      tabindex="-1"
      data-window-heading
    >
      {{ t('in.window_title', { name: project }) }}
    </h1>
    <div
      v-if="dragging"
      class="pointer-events-none absolute inset-2 z-20 flex items-center justify-center rounded-lg border-2 border-dashed border-accent bg-accent/10 text-accent font-medium"
      data-in-drop-zone
    >{{ t('in.upload.drop_here', { where: dir ? `IN/${dir}` : 'IN' }) }}</div>

    <div class="flex flex-wrap items-center gap-3 mb-4">
      <Inbox class="w-5 h-5 text-text-muted" aria-hidden="true" />
      <nav class="flex items-center gap-1 font-mono" :aria-label="t('in.path')">
        <template v-for="(c, i) in crumbs" :key="c.path">
          <ChevronRight v-if="i" class="w-3 h-3 opacity-50" aria-hidden="true" />
          <button
            type="button"
            class="rounded px-1 hover:bg-surface-hover"
            :class="{ 'font-semibold': i === crumbs.length - 1 }"
            :data-in-crumb="c.path"
            @click="go(c.path)"
          >{{ c.label }}</button>
        </template>
      </nav>
      <span v-if="counts" class="text-xs text-text-muted" data-in-counts>
        {{ t('in.counts', { files: counts.files, size: formatSize(counts.bytes) }, counts.files) }}
        <span v-if="counts.new" class="text-info"> · {{ t('in.count_new', { count: counts.new }) }}</span>
        <span v-if="counts.working" class="text-warning"> · {{ t('in.count_working', { count: counts.working }) }}</span>
        <span v-if="counts.errors" class="text-danger"> · {{ t('in.count_errors', { count: counts.errors }) }}</span>
      </span>
      <span class="flex-1" />
      <template v-if="canUpload">
        <button
          type="button"
          class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :title="t('in.upload.files_help')"
          data-in-upload="files"
          @click="pick('files')"
        ><Upload class="w-3 h-3" /> {{ t('in.upload.files') }}</button>
        <button
          type="button"
          class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :title="t('in.upload.folder_help')"
          data-in-upload="folder"
          @click="pick('folder')"
        ><FolderUp class="w-3 h-3" /> {{ t('in.upload.folder') }}</button>
        <button
          type="button"
          class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :title="t('in.upload.zip_help')"
          data-in-upload="zip"
          @click="pick('zip')"
        ><FileArchive class="w-3 h-3" /> {{ t('in.upload.zip') }}</button>
        <input ref="fileInput" type="file" multiple class="hidden" data-in-upload-input="files" @change="onPicked($event, 'files')" />
        <input ref="folderInput" type="file" multiple webkitdirectory class="hidden" data-in-upload-input="folder" @change="onPicked($event, 'folder')" />
        <input ref="zipInput" type="file" multiple accept=".zip,application/zip" class="hidden" data-in-upload-input="zip" @change="onPicked($event, 'zip')" />
      </template>
      <button
        v-if="!here"
        type="button"
        class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
        :title="t('in.download_folder')"
        @click="downloadFolder(dir)"
      ><Download class="w-3 h-3" /> {{ t('tree.menu.download_zip') }}</button>
    </div>

    <div v-if="jobs.length || interrupted.length" class="mb-4 space-y-2" data-in-uploads>
      <div class="flex items-center gap-2 text-xs text-text-muted">
        <span>{{ t('uploads.window_title') }} ·</span>
        <button type="button" class="hover:underline" data-in-open-uploads @click="openUploads">{{ t('in.upload.open_window') }}</button>
      </div>
      <UploadJobCard v-for="job in jobs" :key="job.key" :job="job" compact />
      <div
        v-for="u in interrupted"
        :key="u.id"
        class="flex flex-wrap items-center gap-2 rounded border border-warning/40 bg-warning/5 px-3 py-2 text-xs"
        :data-in-interrupted="u.id"
      >
        <span class="flex-1 min-w-0">{{ t('in.upload.interrupted', {
          where: u.dir ? `IN/${u.dir}` : 'IN',
          files: u.file_count,
          sent: formatSize(u.received),
          total: formatSize(u.bytes),
        }, u.file_count) }}</span>
        <button
          v-if="canUpload"
          type="button"
          class="h-control-sm px-2 rounded border border-border hover:bg-surface-hover"
          :title="t('in.upload.resume_help')"
          data-in-resume
          @click="resumeUpload(u)"
        >{{ t('in.upload.resume') }}</button>
        <button type="button" class="h-control-sm px-2 rounded text-danger hover:bg-surface-hover" data-in-drop-upload @click="dropInterrupted(u)">{{ t('uploads.cancel') }}</button>
      </div>
    </div>

    <ul v-if="!dir && sources.length && !filtering" class="mb-4 space-y-1" data-in-sources>
      <li
        v-for="src in sources"
        :key="src.folder"
        class="flex items-start gap-2 rounded border border-border px-3 py-2 text-xs"
        :data-in-source="src.folder"
      >
        <Cloud class="w-3.5 h-3.5 mt-0.5 shrink-0 text-text-muted" aria-hidden="true" />
        <div class="flex-1 min-w-0 space-y-1">
          <p class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <button type="button" class="font-mono hover:underline" :data-in-source-open="src.folder" @click="go(src.folder)">IN/{{ src.folder }}</button>
            <span class="text-text-muted">{{ t('in.source.from', { source: `${src.plugin}/${src.source}` }) }}<template v-if="src.kind"> · {{ src.kind }}</template></span>
            <span class="rounded px-1.5 py-0.5" :class="sourceClass[src.status]" data-in-source-status>{{ t(`in.source.status.${src.status}`) }}</span>
          </p>
          <p v-if="src.checked" class="text-text-muted">{{ t('in.source.checked', { when: formatDateTime(src.checked) }) }}</p>
          <p v-if="src.status === 'error' && src.error" class="text-danger break-words" data-in-source-error>{{ src.error }}</p>
          <p v-else-if="src.status === 'off'" class="text-text-muted">{{ t('in.source.off') }}</p>
        </div>
        <button
          v-if="canWrite && src.status !== 'off'"
          type="button"
          class="h-control-sm shrink-0 px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :data-in-refresh="src.folder"
          @click="refresh(src.folder)"
        ><RefreshCw class="w-3 h-3" /> {{ t('in.source.refresh') }}</button>
      </li>
    </ul>

    <div v-if="here" class="mb-4 flex items-start gap-2 rounded border border-border px-3 py-2 text-xs" data-in-source-banner>
      <Cloud class="w-3.5 h-3.5 mt-0.5 shrink-0 text-text-muted" aria-hidden="true" />
      <div class="flex-1 min-w-0 space-y-1">
        <p>
          {{ t('in.source.banner', { source: `${here.plugin}/${here.source}` }) }}
          <span class="ml-1 rounded px-1.5 py-0.5 whitespace-nowrap" :class="sourceClass[here.status]">{{ t(`in.source.status.${here.status}`) }}</span>
        </p>
        <p class="text-text-muted">{{ here.write && here.move ? t('in.source.can_move') : t('in.source.read_only') }}</p>
        <p v-if="here.status === 'error' && here.error" class="text-danger break-words">{{ here.error }}</p>
      </div>
      <button
        v-if="canWrite && here.status !== 'off'"
        type="button"
        class="h-control-sm shrink-0 px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
        :data-in-refresh="here.folder"
        @click="refresh(here.folder)"
      ><RefreshCw class="w-3 h-3" /> {{ t('in.source.refresh') }}</button>
    </div>

    <div class="flex flex-wrap items-center gap-2 mb-3">
      <label class="relative">
        <span class="sr-only">{{ t('in.search') }}</span>
        <Search class="w-3.5 h-3.5 absolute left-2 top-1/2 -translate-y-1/2 text-text-muted" aria-hidden="true" />
        <input
          v-model.trim="search"
          type="search"
          class="h-control-sm text-xs pl-7 pr-2 rounded border border-border-input bg-surface w-56"
          :placeholder="t('in.search_placeholder')"
          data-in-search
        />
      </label>
      <select
        v-model="status"
        :aria-label="t('in.status_label')"
        class="h-control-sm text-xs rounded border border-border-input bg-surface"
        data-in-status-filter
      >
        <option value="">{{ t('in.any_status') }}</option>
        <option v-for="s in IN_STATUSES" :key="s" :value="s">{{ t(`in.status.${s}`) }}</option>
      </select>
      <p class="text-xs text-text-muted">{{ t('in.intro') }}</p>
    </div>

    <ErrorMessage v-if="error" :text="error" />
    <p v-if="message" class="text-success text-xs mb-2" data-in-message>{{ message }}</p>

    <div
      v-if="canWrite && selected.size"
      class="sticky top-0 z-10 flex flex-wrap items-center gap-2 mb-2 rounded border border-border bg-surface px-3 py-2"
      data-in-actions
    >
      <span class="text-xs">{{ t('in.selected', { count: selected.size }, selected.size) }}</span>
      <label class="inline-flex items-center gap-1">
        <span class="sr-only">{{ t('in.move_to') }}</span>
        <input
          v-model="moveTo"
          type="text"
          class="h-control-sm text-xs px-2 rounded border border-border-input bg-surface w-40 font-mono"
          :placeholder="t('in.move_placeholder')"
          data-in-move-target
          @keydown.enter="move"
        />
        <button
          type="button"
          class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :disabled="!moveTo.trim() || !canMoveChosen"
          :title="moveBlocked || undefined"
          data-in-action="move"
          @click="move"
        ><FolderInput class="w-3 h-3" /> {{ t('in.move') }}</button>
      </label>
      <button
        type="button"
        class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
        data-in-action="new"
        @click="mark('new')"
      ><RotateCcw class="w-3 h-3" /> {{ t('in.mark_new') }}</button>
      <button
        type="button"
        class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
        data-in-action="ignore"
        @click="mark('ignored')"
      ><EyeOff class="w-3 h-3" /> {{ t('in.mark_ignored') }}</button>
      <template v-if="pipelines.length">
        <select
          v-model="pipeline"
          :aria-label="t('in.pipeline_label')"
          class="h-control-sm text-xs rounded border border-border-input bg-surface max-w-56"
          data-in-pipeline
        >
          <option value="">{{ t('in.choose_pipeline') }}</option>
          <option v-for="p in pipelines" :key="p.path" :value="p.path">{{ p.title || p.path }}</option>
        </select>
        <button
          type="button"
          class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover inline-flex items-center gap-1"
          :disabled="!pipeline"
          data-in-action="run"
          @click="startRun"
        ><Play class="w-3 h-3" /> {{ t('in.run') }}</button>
      </template>
      <button
        v-if="canDeleteChosen"
        type="button"
        class="h-control-sm text-xs px-2 rounded text-danger hover:bg-surface-hover inline-flex items-center gap-1"
        data-in-action="delete"
        @click="removeSelected"
      ><Trash2 class="w-3 h-3" /> {{ t('common.delete') }}</button>
      <span v-else class="text-xs text-text-muted" data-in-no-delete>{{ chosenSource === null ? t('in.source.mixed') : t('in.source.no_delete') }}</span>
    </div>

    <p v-if="loading && !files.length && !folders.length" class="text-text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="!loading && !files.length && !folders.length" class="text-text-muted" data-in-empty>
      {{ filtering ? t('in.nothing_found') : t('in.empty') }}
    </p>

    <table v-if="files.length || folders.length" class="w-full text-xs border-collapse">
      <thead class="text-text-muted text-left">
        <tr class="border-b border-border">
          <th class="w-6 py-1">
            <input
              v-if="canWrite && files.length"
              type="checkbox"
              :checked="allSelected"
              :aria-label="t('in.select_all')"
              @change="toggleAll"
            />
          </th>
          <th class="py-1 font-normal">{{ t('in.name') }}</th>
          <th class="py-1 font-normal text-right">{{ t('in.size') }}</th>
          <th class="py-1 font-normal">{{ t('in.modified') }}</th>
          <th class="py-1 font-normal">{{ t('in.status_label') }}</th>
          <th class="w-16 py-1" />
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="f in folders"
          :key="'d:' + f.path"
          class="border-b border-border/50 hover:bg-surface-hover"
          :data-in-folder="f.path"
        >
          <td />
          <td class="py-1">
            <button type="button" class="inline-flex items-center gap-1.5 hover:underline" data-in-open @click="go(f.path)">
              <Cloud v-if="sourceFolder(f.path)" class="w-3.5 h-3.5 text-text-muted" :aria-label="t('in.source.label')" data-in-cloud />
              <Folder v-else class="w-3.5 h-3.5 text-text-muted" aria-hidden="true" />
              <span class="font-mono">{{ f.path.split('/').pop() }}</span>
            </button>
          </td>
          <td class="py-1 text-right text-text-muted">{{ formatSize(f.bytes) }}</td>
          <td class="py-1 text-text-muted">{{ t('in.files_count', { count: f.files }, f.files) }}</td>
          <td class="py-1">
            <span v-if="f.new" class="rounded px-1.5 py-0.5 bg-info/10 text-info">{{ t('in.count_new', { count: f.new }) }}</span>
          </td>
          <td class="py-1 text-right whitespace-nowrap">
            <button
              v-if="!here && !sourceFolder(f.path)"
              type="button"
              class="rounded p-0.5 text-text-muted hover:text-text"
              :title="t('tree.menu.download_zip')"
              :aria-label="t('tree.menu.download_zip')"
              @click="downloadFolder(f.path)"
            ><Download class="w-3.5 h-3.5" /></button>
            <button
              v-if="canWrite && !here && !sourceFolder(f.path)"
              type="button"
              class="rounded p-0.5 text-text-muted hover:text-danger"
              :title="t('common.delete')"
              :aria-label="t('common.delete')"
              :data-in-delete-folder="f.path"
              @click="removeFolder(f)"
            ><Trash2 class="w-3.5 h-3.5" /></button>
          </td>
        </tr>
        <template v-for="f in files" :key="f.path">
          <tr
            class="hover:bg-surface-hover"
            :class="f.error ? '' : 'border-b border-border/50'"
            :data-in-file="f.path"
          >
            <td class="py-1">
              <input
                v-if="canWrite"
                type="checkbox"
                :checked="selected.has(f.path)"
                :aria-label="t('in.select', { name: f.name })"
                data-in-select
                @change="toggle(f.path)"
              />
            </td>
            <td class="py-1">
              <span class="inline-flex items-center gap-1.5">
                <component :is="isFolder(f) ? Folder : FileText" class="w-3.5 h-3.5 text-text-muted" aria-hidden="true" />
                <span class="font-mono">{{ filtering && f.dir !== dir ? f.path.slice(root.length + 1) : f.name }}</span>
              </span>
            </td>
            <td class="py-1 text-right text-text-muted whitespace-nowrap">{{ formatSize(f.size) }}</td>
            <td class="py-1 text-text-muted whitespace-nowrap">{{ formatDateTime(f.modified) }}</td>
            <td class="py-1 whitespace-nowrap">
              <span class="rounded px-1.5 py-0.5" :class="statusClass[f.status]" :data-in-status="f.status">{{ t(`in.status.${f.status}`) }}</span>
              <button
                v-if="f.run"
                type="button"
                class="ml-1 text-text-muted hover:underline font-mono"
                :title="t('in.open_runs')"
                @click="openRuns"
              >{{ f.run.slice(0, 8) }}</button>
            </td>
            <td class="py-1 text-right">
              <a
                v-if="!f.error"
                :href="vaultFileHref(f.path)"
                class="inline-flex rounded p-0.5 text-text-muted hover:text-text"
                :title="t('tree.menu.download')"
                :aria-label="t('tree.menu.download')"
                download
              ><Download class="w-3.5 h-3.5" /></a>
            </td>
          </tr>
          <tr v-if="f.error" class="border-b border-border/50">
            <td />
            <td colspan="5" class="py-1 text-danger" :data-in-unread="f.path">{{ unreadWords.ready.value ? whyUnread(f) : f.error }}</td>
          </tr>
        </template>
      </tbody>
    </table>
    <button
      v-if="next"
      type="button"
      class="mt-3 h-control-sm text-xs px-3 rounded border border-border hover:bg-surface-hover disabled:opacity-50"
      :disabled="loading"
      data-in-more
      @click="more"
    >{{ t('in.more') }}</button>
  </div>
</template>
