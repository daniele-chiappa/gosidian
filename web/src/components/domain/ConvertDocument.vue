<script setup lang="ts">
/**
 * ConvertDocument — the document of a new note, turned into markdown in the
 * browser by the page of a plugin's app (the bridge convert/1, IMP-254).
 * The page is framed out of sight, and only while a document is being
 * converted: nothing of the converter is loaded before, and to stop it is to
 * drop its frame. Nothing is uploaded until the form asks for the note's
 * text: then the document, if it is kept, and its pictures become
 * attachments, as docling.convert's do.
 */
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { attachFile } from '@/api/attach'
import { formatSize } from '@/api/format'
import type { PluginApp } from '@/api/layouts'
import { CONVERT_KINDS, createConvertBridge, type Converted } from '@/composables/convertBridge'
import type { FrameBridge } from '@/composables/frameBridge'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import { noteFrontmatter } from '@/views/noteFrontmatter'
import { tooLargeToSend } from '@/views/noteSize'
import { useUIStore } from '@/stores/ui'
import { APP_ALLOW, APP_SANDBOX, appSrc, appTheme } from './appPage'

const props = defineProps<{ app: PluginApp }>()
const emit = defineEmits<{
  /** A document was chosen: a name for its note. */
  chosen: [stem: string]
  /** Whether there is a text to make the note of, and the title it has. */
  ready: [on: boolean, title: string]
}>()
const { t, locale } = useI18n()
const ui = useUIStore()

/** What a page that does not load is given before the reader is told. */
const ANSWER_MS = 20_000
/** The text shown: a preview, not the note. */
const PREVIEW = 20_000

const file = shallowRef<File | null>(null)
const stage = ref<'' | 'loading' | 'converting'>('')
const result = shallowRef<Converted | null>(null)
const problem = ref('')
const keep = ref(true)
const hintId = useId()

const frame = ref<HTMLIFrameElement | null>(null)
/** Each document has a frame of its own: one chosen while another is being
 *  converted would wait for a page that said ready already. */
const run = ref(0)
const src = computed(() => appSrc(props.app.url, String(locale.value)))
let bridge: FrameBridge | null = null
let answer: ReturnType<typeof setTimeout> | undefined

/** stop drops the frame, and with it the conversion under way. */
function stop(why = '') {
  clearTimeout(answer)
  bridge = null
  stage.value = ''
  problem.value = why
}

/** The same file chosen again is a change too: it converts again. */
function again(e: Event) {
  ;(e.target as HTMLInputElement).value = ''
}

function choose(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0] ?? null
  if (!f) return
  stop()
  file.value = f
  result.value = null
  uploaded.clear()
  emit('ready', false, '')
  // What a path or a wikilink cannot hold is left out of the note's name.
  emit('chosen', f.name.replace(/\.[^.]*$/, '').replace(/[\\/:*?"<>|#^[\]]+/g, '-'))
  if (!CONVERT_KINDS.some((k) => f.name.toLowerCase().endsWith(`.${k}`))) {
    stop(t('convert.failed.unsupported'))
    return
  }
  run.value++
  stage.value = 'loading'
  answer = setTimeout(() => stop(t('convert.no_answer')), ANSWER_MS)
  bridge = createConvertBridge({
    origin: props.app.origin,
    frame: () => frame.value?.contentWindow ?? null,
    theme: () => appTheme(ui.preset),
    lang: () => String(locale.value),
    file: f,
    onProgress(s) {
      clearTimeout(answer)
      stage.value = s
    },
    onConverted(c) {
      stop(tooLargeToSend(c.markdown) ? t('convert.too_long') : '')
      result.value = c
      if (!problem.value) emit('ready', true, c.title)
    },
    onFailed(code, limit, detail) {
      const says = t(`convert.failed.${code}`, { limit: code === 'too_large' ? formatSize(limit) : limit })
      stop(code === 'unreadable' && detail ? `${says}\n${detail}` : says)
    },
  })
}

const isPdf = computed(() => /\.pdf$/i.test(file.value?.name ?? ''))
const facts = computed(() => {
  const c = result.value
  if (!c) return ''
  const counts = [['pages', c.pages], ['tables', c.tables], ['pictures', c.pictures.length]] as const
  return counts.flatMap(([k, n]) => (n ? [t(`convert.facts.${k}`, { n }, n)] : [])).join(' · ')
})

// What is already an attachment, by project: a note whose name was taken asks
// again, maybe in another project, whose readers may not see the first's.
const uploaded = new Map<string, string>()
async function upload(name: string, f: File, project: string): Promise<string> {
  const key = JSON.stringify([project, name])
  const path = uploaded.get(key) ?? (await attachFile(f, project || undefined)).path
  uploaded.set(key, path)
  return path
}

/** note uploads the document and its pictures and gives the note's text: the
 *  frontmatter of a note a pipeline makes of docling.convert (its source a
 *  link to the document), each picture a link to its attachment. */
async function note(title: string, project: string): Promise<string> {
  const c = result.value
  if (!c || !file.value) throw new Error('no document')
  const fields: [string, string][] = [['title', title]]
  if (keep.value) fields.push(['source', `[[${await upload(file.value.name, file.value, project)}]]`])
  if (c.engine) fields.push(['converter', c.engine])
  const links = new Map<string, string>()
  for (const p of c.pictures) {
    links.set(p.name, `/vault-files/${await upload(`/${p.name}`, new File([p.data], p.name, { type: p.mime }), project)}`)
  }
  return noteFrontmatter(fields) + c.markdown.replace(/\]\((fig-\d+\.\w+)\)/g, (all, name: string) => {
    const link = links.get(name)
    return link ? `](${link})` : all
  })
}
defineExpose({ note })

function onMessage(e: MessageEvent) {
  bridge?.handle({ data: e.data, origin: e.origin, source: e.source })
}
onMounted(() => window.addEventListener('message', onMessage))
onBeforeUnmount(() => {
  emit('ready', false, '')
  window.removeEventListener('message', onMessage)
  clearTimeout(answer)
})
</script>

<template>
  <div class="space-y-3" data-convert>
    <p class="text-sm text-text-muted">{{ t('convert.intro') }}</p>
    <label class="block">
      <span class="text-sm text-text-muted">{{ t('convert.file_label') }}</span>
      <input
        type="file"
        :accept="CONVERT_KINDS.map((k) => `.${k}`).join(',')"
        class="mt-1 block w-full text-sm"
        data-convert-file
        @click="again"
        @change="choose"
      >
    </label>
    <div v-if="stage" class="flex items-center gap-2 text-sm" role="status" data-convert-stage>
      <span class="min-w-0 flex-1 truncate">{{
        stage === 'loading' ? t('convert.loading') : t('convert.converting', { name: file?.name ?? '' })
      }}</span>
      <button
        type="button"
        class="h-control-sm text-xs px-2 rounded border border-border hover:bg-surface-hover"
        data-convert-stop
        @click="stop()"
      >{{ t('convert.stop') }}</button>
      <iframe
        :key="run"
        ref="frame"
        :src="src"
        :title="app.title"
        :sandbox="APP_SANDBOX"
        :allow="APP_ALLOW"
        hidden
        data-convert-frame
      />
    </div>
    <ErrorMessage v-if="problem" :text="problem" class="text-sm" data-convert-problem />
    <template v-if="result">
      <p class="text-sm" data-convert-facts>{{ file?.name }}<template v-if="facts"> · {{ facts }}</template></p>
      <p v-if="isPdf" class="text-sm text-text-muted">{{ t('convert.pdf_hint') }}</p>
      <p v-if="result.thinPages.length" class="text-sm text-warning" data-convert-thin>
        {{ t('convert.thin', { pages: result.thinPages.join(', ') }, result.thinPages.length) }}
      </p>
      <p v-if="result.missingPictures" class="text-sm text-warning" data-convert-missing>
        {{ t('convert.missing', { n: result.missingPictures }, result.missingPictures) }}
      </p>
      <div>
        <p class="text-sm text-text-muted">{{ t('convert.preview') }}</p>
        <pre
          class="mt-1 max-h-64 overflow-auto whitespace-pre-wrap rounded border border-border p-2 text-xs"
          tabindex="0"
          data-convert-preview
        >{{ result.markdown.slice(0, PREVIEW) }}</pre>
        <p v-if="result.markdown.length > PREVIEW" class="text-xs text-text-muted">{{ t('convert.preview_cut') }}</p>
      </div>
      <div>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="keep" type="checkbox" :aria-describedby="hintId" data-convert-keep>
          {{ t('convert.keep') }}
        </label>
        <p v-if="keep" :id="hintId" class="mt-1 text-xs text-text-muted" data-convert-keep-hint>{{ t('convert.keep_hint') }}</p>
      </div>
    </template>
  </div>
</template>
