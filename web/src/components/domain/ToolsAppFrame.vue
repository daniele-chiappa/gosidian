<script setup lang="ts">
/**
 * ToolsAppFrame — the app of a plugin with the bridge tools/1 (IMP-256) or
 * block/1 (IMP-260), docs/plugins.md, framed the way every app is: its page
 * shows what the plugin keeps and asks the window for it. The window calls
 * the plugin's read tools in the note's project, with the rights of
 * whoever is logged in, hands the page the note's frontmatter when it says
 * ready and when the note changes, and opens the notes of the project it
 * names. With block/1 the page also gets the note's block and saves it.
 */
import { computed, inject, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleHelp, FileText, RotateCw } from 'lucide-vue-next'
import { useWindowsStore, type OpenSpec } from 'plancia'
import { getNote, updateNote } from '@/api/notes'
import { callPluginTool } from '@/api/pluginTools'
import type { PluginApp } from '@/api/layouts'
import { errorText } from '@/api/errors'
import { base, planciaKey } from '@/composables/planciaKey'
import { useSSE, type SSEPayload } from '@/composables/useSSE'
import { createToolsBridge } from '@/composables/toolsBridge'
import { useUIStore } from '@/stores/ui'

const props = defineProps<{ app: PluginApp; path: string }>()
const { t, locale } = useI18n()
const store = useWindowsStore()
const ui = useUIStore()
const openWindow = inject<(spec: OpenSpec) => string>('openWindow', (s) => store.open(s))
const sse = useSSE(['note'])

/** Every app is framed the same way: a plugin does not choose these. */
const SANDBOX = 'allow-scripts allow-same-origin allow-downloads allow-popups'
const ALLOW = 'fullscreen; clipboard-read; clipboard-write'
const DARK = new Set(['catppuccin-mocha', 'tokyo-night', 'custom'])

const frame = ref<HTMLIFrameElement | null>(null)
const frameKey = ref(0)
// The language the app opened in, in its address: a change of the web UI's
// language reloaded the frame and lost what the app had not saved. The bridge
// tells it a new language; a reload takes the language of then.
const appLang = ref(String(locale.value))
const src = computed(() => {
  const q = new URLSearchParams({ host: 'gosidian', origin: window.location.origin, lang: appLang.value })
  return `${props.app.url}?${q}`
})

function openNote(path: string) {
  openWindow({ type: 'note', key: planciaKey('note', path), title: base(path), props: { path } })
}

const bridge = createToolsBridge({
  path: props.path,
  plugin: props.app.plugin,
  get origin() {
    return props.app.origin
  },
  frame: () => frame.value?.contentWindow ?? null,
  read: getNote,
  bridge: props.app.bridge,
  block: props.app.block,
  write: (path, body) => updateNote(path, body),
  call: callPluginTool,
  open: openNote,
  theme: () => (DARK.has(ui.preset) ? 'dark' : 'light'),
  lang: () => String(locale.value),
  errorText: (e) => errorText(e, t),
})

function onMessage(e: MessageEvent) {
  bridge.handle({ data: e.data, origin: e.origin, source: e.source })
}

function onNoteEvent(p: SSEPayload) {
  if (p.path === props.path) void bridge.refresh()
}

watch([() => ui.preset, locale], () => void bridge.refresh())

async function reload() {
  bridge.forget()
  appLang.value = String(locale.value)
  frameKey.value++
  await nextTick()
  frame.value?.focus()
}

// The references of the project: a page of the app, in a frame that runs
// nothing.
const about = ref(false)
const aboutEl = ref<HTMLElement | null>(null)
const aboutButton = ref<HTMLElement | null>(null)
const aboutSrc = computed(() => new URL('about', props.app.url).href)

async function showAbout() {
  about.value = true
  await nextTick()
  aboutEl.value?.querySelector<HTMLElement>('[data-about-close]')?.focus()
}

function hideAbout() {
  about.value = false
  aboutButton.value?.focus()
}

let unsubscribe: (() => void) | null = null
onMounted(() => {
  window.addEventListener('message', onMessage)
  unsubscribe = sse.on('note', onNoteEvent)
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  unsubscribe?.()
})
</script>

<template>
  <div
    class="relative flex h-full flex-col"
    data-plugin-app-window
    data-tools-app
  >
    <h1
      class="sr-only"
      tabindex="-1"
      data-window-heading
    >
      {{ t('plugin_app.window_title', { name: base(path) }) }}
    </h1>
    <div
      class="flex items-center gap-2 border-b border-border px-3 py-1 text-xs"
      data-app-bar
    >
      <span class="min-w-0 flex-1 truncate text-text-muted">
        <span class="font-mono">{{ path }}</span> · {{ app.title }}
      </span>
      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          class="rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text"
          :title="t('graph.open_note')"
          :aria-label="t('graph.open_note')"
          data-tools-open-note
          @click="openNote(path)"
        >
          <FileText class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          class="rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text"
          :title="t('diagram.reload')"
          :aria-label="t('diagram.reload')"
          data-tools-reload
          @click="reload"
        >
          <RotateCw class="h-3.5 w-3.5" />
        </button>
        <button
          ref="aboutButton"
          type="button"
          class="rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text"
          :title="t('plugin_app.references')"
          :aria-label="t('plugin_app.references')"
          data-app-references
          @click="showAbout"
        >
          <CircleHelp class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
    <iframe
      :key="frameKey"
      ref="frame"
      :src="src"
      :title="t('plugin_app.frame_title', { app: app.title, name: base(path) })"
      :sandbox="SANDBOX"
      :allow="ALLOW"
      class="min-h-0 w-full flex-1 border-0"
      data-app-frame
    />
    <div
      v-if="about"
      ref="aboutEl"
      class="absolute inset-0 z-10 flex flex-col gap-3 bg-surface p-4"
      role="dialog"
      aria-modal="true"
      :aria-label="t('plugin_app.references')"
      data-app-about
      @keydown.esc.prevent="hideAbout"
    >
      <div class="flex items-center gap-2">
        <h2 class="text-sm font-semibold">
          {{ t('plugin_app.references') }}
        </h2>
        <span class="flex-1" />
        <button
          type="button"
          class="rounded border border-border px-2 py-1 text-sm hover:bg-surface-hover"
          data-about-close
          @click="hideAbout"
        >
          {{ t('common.dismiss') }}
        </button>
      </div>
      <iframe
        :src="aboutSrc"
        :title="t('plugin_app.references')"
        sandbox="allow-popups allow-popups-to-escape-sandbox"
        class="min-h-0 w-full flex-1 border-0"
      />
    </div>
  </div>
</template>
