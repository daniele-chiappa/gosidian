<script setup lang="ts">
/**
 * AppBlock — a fenced block drawn inside the note by its plugin's app
 * (IMP-263, docs/plugins.md): an app of the bridge block/1 whose manifest
 * says `inline` (Gesto's ```gesto, an exercise played in 3D). The app's
 * page is framed read-only, the way the app's window frames it, with
 * `view=inline` in its address; it gets the block's text by the bridge
 * (inlineBridge) and may ask for the editor, which opens the app's window
 * on the note the block is written in (an embed's own).
 *
 * The frame is there only while the block runs: on screen, and one at a
 * time in the whole web UI (inlineLive), since each may hold a 3D view.
 * Another shows a button that starts it. «Block text» shows the YAML, as
 * the note keeps it.
 */
import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useWindowsStore, type OpenSpec } from 'plancia'
import type { PluginApp } from '@/api/layouts'
import { base, planciaKey } from '@/composables/planciaKey'
import { createInlineBridge } from '@/composables/inlineBridge'
import { blockSeen, dropBlock, liveBlock, pickBlock, registerBlock } from '@/composables/inlineLive'
import { useUIStore } from '@/stores/ui'

const props = defineProps<{
  app: PluginApp
  /** The block's text. */
  source: string
  /** The block's HTML as the note renders it: its code. */
  code: string
  /** The note it is written in: '' when an embed's note did not resolve. */
  path: string
}>()

const { t, locale } = useI18n()
const store = useWindowsStore()
const ui = useUIStore()
const openWindow = inject<(spec: OpenSpec) => string>('openWindow', (s) => store.open(s))

/** Framed as the app's window frames it: a plugin does not choose these. */
const SANDBOX = 'allow-scripts allow-same-origin allow-downloads allow-popups'
const ALLOW = 'fullscreen; clipboard-read; clipboard-write'
const DARK = new Set(['catppuccin-mocha', 'tokyo-night', 'custom'])

const root = ref<HTMLElement | null>(null)
const frame = ref<HTMLIFrameElement | null>(null)
const showCode = ref(false)
const id = registerBlock()
const live = computed(() => liveBlock.value === id)

// The language the frame opened in: a change reaches it by the bridge, not
// by a new address that would reload it.
const appLang = ref(String(locale.value))
const src = computed(() => {
  const q = new URLSearchParams({
    host: 'gosidian',
    origin: window.location.origin,
    lang: appLang.value,
    view: 'inline',
  })
  return `${props.app.url}?${q}`
})

function edit(path: string) {
  openWindow({
    type: 'app',
    key: planciaKey('app', path),
    title: t('plugin_app.window_title', { name: base(path) }),
    props: { path },
  })
}

const bridge = createInlineBridge({
  get origin() {
    return props.app.origin
  },
  frame: () => frame.value?.contentWindow ?? null,
  path: () => props.path,
  title: () => (props.path ? base(props.path) : ''),
  block: props.app.block ?? '',
  source: () => props.source,
  theme: () => (DARK.has(ui.preset) ? 'dark' : 'light'),
  lang: () => String(locale.value),
  edit,
})

function onMessage(e: MessageEvent) {
  bridge.handle({ data: e.data, origin: e.origin, source: e.source })
}

watch([() => props.source, () => ui.preset, locale], () => bridge.refresh())
watch(live, (on) => {
  if (on) appLang.value = String(locale.value)
  else bridge.forget()
})

let observer: IntersectionObserver | null = null
onMounted(() => {
  window.addEventListener('message', onMessage)
  if (!root.value) return
  if (typeof IntersectionObserver === 'undefined') {
    blockSeen(id, 1)
    return
  }
  observer = new IntersectionObserver(
    (seen) => {
      for (const s of seen) blockSeen(id, s.isIntersecting ? s.intersectionRatio || 0.01 : 0)
    },
    { threshold: [0, 0.25, 0.5, 0.75, 1] },
  )
  observer.observe(root.value)
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  observer?.disconnect()
  dropBlock(id)
})
</script>

<template>
  <figure ref="root" class="gosidian-app-block not-prose" data-app-block :data-block="app.block">
    <div class="gosidian-app-block__stage">
      <iframe
        v-if="live"
        ref="frame"
        :src="src"
        :title="t('plugin_app.inline_title', { app: app.title })"
        :sandbox="SANDBOX"
        :allow="ALLOW"
        class="gosidian-app-block__frame"
        data-app-block-frame
      />
      <button
        v-else
        type="button"
        class="gosidian-app-block__start"
        data-app-block-start
        @click="pickBlock(id)"
      >
        <span aria-hidden="true" class="gosidian-app-block__play">▶</span>
        {{ t('plugin_app.inline_start', { app: app.title }) }}
      </button>
    </div>
    <figcaption class="gosidian-app-block__tools">
      <span class="gosidian-app-block__name">{{ app.title }}</span>
      <button
        v-if="path"
        type="button"
        class="gosidian-app-block__button"
        data-app-block-edit
        @click="edit(path)"
      >
        {{ t('plugin_app.open_in_editor') }}
      </button>
      <button
        type="button"
        class="gosidian-app-block__button"
        :aria-pressed="showCode"
        data-app-block-code
        @click="showCode = !showCode"
      >
        {{ t('plugin_app.inline_code') }}
      </button>
    </figcaption>
    <div v-if="showCode" class="gosidian-app-block__code" v-html="code" />
  </figure>
</template>

<style scoped>
.gosidian-app-block {
  margin: 1.25em 0;
}
.gosidian-app-block__stage {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  max-height: 26rem;
  overflow: hidden;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.375rem;
  background: rgb(var(--color-bg-elevated));
}
.gosidian-app-block__frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
.gosidian-app-block__start {
  display: flex;
  width: 100%;
  height: 100%;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  color: rgb(var(--color-text-muted));
  font-size: 0.875rem;
}
.gosidian-app-block__start:hover,
.gosidian-app-block__start:focus-visible {
  color: rgb(var(--color-text));
}
.gosidian-app-block__play {
  font-size: 1.25rem;
}
.gosidian-app-block__tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.25rem;
  margin-top: 0.25rem;
  font-size: 0.75rem;
  color: rgb(var(--color-text-muted));
}
.gosidian-app-block__name {
  margin-right: auto;
}
.gosidian-app-block__button {
  height: 26px;
  padding: 0 0.5rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
  background: rgb(var(--color-surface));
  color: rgb(var(--color-text-muted));
  font-size: 0.75rem;
  line-height: 1;
}
.gosidian-app-block__button:hover,
.gosidian-app-block__button:focus-visible {
  color: rgb(var(--color-text));
  border-color: rgb(var(--color-accent));
}
.gosidian-app-block__code :deep(pre) {
  margin: 0.25rem 0 0;
  padding: 0.75rem;
  overflow: auto;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.375rem;
  background: rgb(var(--color-bg-elevated));
  font-family: ui-monospace, monospace;
  font-size: 0.8125rem;
}
</style>
