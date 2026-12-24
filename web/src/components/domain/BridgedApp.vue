<script setup lang="ts">
/**
 * BridgedApp — the window of an app that speaks a bridge of frameBridge:
 * its bar, its frame and its references, and the bridge `connect` makes on
 * them. OfficeAppFrame and ToolsAppFrame say what their page may ask; what
 * a frame may do and hear is the same for every app.
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleHelp, FileText, RotateCw } from 'lucide-vue-next'
import type { PluginApp } from '@/api/layouts'
import { errorText } from '@/api/errors'
import { base, noteWindow, useOpenWindow } from '@/composables/planciaKey'
import type { FrameBridge, FrameDeps } from '@/composables/frameBridge'
import { useUIStore } from '@/stores/ui'
import AppReferences from './AppReferences.vue'
import { APP_ALLOW, APP_SANDBOX, appSrc, appTheme } from './appPage'

/** What the window gives any bridge: the page's side of it, and the user's. */
export interface AppHost extends FrameDeps {
  path: string
  open: (path: string) => void
  errorText: (e: unknown) => string
}

const props = defineProps<{
  app: PluginApp
  path: string
  /** Names the window's own marks: data-<kind>-app, -open-note, -reload. */
  kind: string
  connect: (host: AppHost) => FrameBridge
}>()
const { t, locale } = useI18n()
const ui = useUIStore()
const openWindow = useOpenWindow()

const frame = ref<HTMLIFrameElement | null>(null)
const frameKey = ref(0)
// The language the app opened in, in its address: a change of the web UI's
// language reloaded the frame and lost what the app had not saved. The bridge
// tells it a new language; a reload takes the language of then.
const appLang = ref(String(locale.value))
const src = computed(() => appSrc(props.app.url, appLang.value))

const openNote = (path: string) => openWindow(noteWindow(path))
const mark = (name: string) => ({ [`data-${props.kind}-${name}`]: '' })
const focus = () => frame.value?.focus()

// One app and one note for the life of the window: another is another window.
const bridge = props.connect({
  path: props.path,
  origin: props.app.origin,
  frame: () => frame.value?.contentWindow ?? null,
  open: openNote,
  theme: () => appTheme(ui.preset),
  lang: () => String(locale.value),
  errorText: (e) => errorText(e, t),
})

function onMessage(e: MessageEvent) {
  bridge.handle({ data: e.data, origin: e.origin, source: e.source })
}

watch([() => ui.preset, locale], () => void bridge.refresh())

async function reload() {
  bridge.forget()
  appLang.value = String(locale.value)
  frameKey.value++
  await nextTick()
  focus()
}

const about = ref(false)
const aboutButton = ref<HTMLElement | null>(null)
function hideAbout() {
  about.value = false
  aboutButton.value?.focus()
}

onMounted(() => window.addEventListener('message', onMessage))
onBeforeUnmount(() => window.removeEventListener('message', onMessage))

defineExpose({ focus })
</script>

<template>
  <div
    class="relative flex h-full flex-col"
    data-plugin-app-window
    v-bind="mark('app')"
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
      <slot name="bar" />
      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          class="rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text"
          :title="t('graph.open_note')"
          :aria-label="t('graph.open_note')"
          v-bind="mark('open-note')"
          @click="openNote(path)"
        >
          <FileText class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          class="rounded p-1 text-text-muted hover:bg-surface-hover hover:text-text"
          :title="t('diagram.reload')"
          :aria-label="t('diagram.reload')"
          v-bind="mark('reload')"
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
          @click="about = true"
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
      :sandbox="APP_SANDBOX"
      :allow="APP_ALLOW"
      class="min-h-0 w-full flex-1 border-0"
      data-app-frame
    />
    <AppReferences
      v-if="about"
      :url="app.url"
      @close="hideAbout"
    />
  </div>
</template>
