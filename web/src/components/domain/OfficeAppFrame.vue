<script setup lang="ts">
/**
 * OfficeAppFrame — a team of agents in the office's map (IMP-233): the app
 * of a plugin with the bridge office/1 (docs/plugins.md), framed the way
 * every app is. The window reads the team with the API and hands it to the
 * page when it says ready, when the team's note or a task of its project
 * changes, when a run changes, and every 10 seconds while it is on screen;
 * it opens the notes the page names. The page's changes are a draft the
 * window keeps (phase C); only this bar's Save writes it.
 */
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Save } from 'lucide-vue-next'
import { editFleetTeam, getFleetTeam } from '@/api/fleet'
import type { PluginApp } from '@/api/layouts'
import { useSSE, type SSEPayload } from '@/composables/useSSE'
import { createOfficeBridge, type OfficeBridge, type OfficeDraftState } from '@/composables/officeBridge'
import BridgedApp, { type AppHost } from './BridgedApp.vue'

const props = defineProps<{ app: PluginApp; path: string }>()
const emit = defineEmits<{ dirty: [boolean] }>()
const { t, locale } = useI18n()
const sse = useSSE(['note', 'job'])

/** How often the window hands the page a fresh team while on screen. */
const EVERY_MS = 10_000

const shell = ref<InstanceType<typeof BridgedApp> | null>(null)
const project = computed(() => props.path.split('/')[0] ?? '')

const draft = reactive<OfficeDraftState>({ ops: 0, saving: false, savedAt: 0, error: '' })
const savedTime = computed(() =>
  draft.savedAt
    ? new Date(draft.savedAt).toLocaleTimeString(String(locale.value), { hour: '2-digit', minute: '2-digit' })
    : '',
)

let bridge: OfficeBridge | undefined
const connect = (host: AppHost) =>
  (bridge = createOfficeBridge({
    ...host,
    read: getFleetTeam,
    edit: editFleetTeam,
    onDraft: (s) => Object.assign(draft, s),
  }))

// The window holds unsaved changes while the draft has some: plancia asks
// before it closes.
watch(
  () => draft.ops > 0,
  (d) => emit('dirty', d),
)

async function save() {
  await bridge?.save()
  shell.value?.focus()
}

// A burst of changes, a run's steps say, makes one read.
let soon: ReturnType<typeof setTimeout> | null = null
function refreshSoon() {
  if (soon) return
  soon = setTimeout(() => {
    soon = null
    void bridge?.refresh()
  }, 400)
}

function onNoteEvent(p: SSEPayload) {
  if (p.path === props.path || p.path?.startsWith(`${project.value}/tasks/`)) refreshSoon()
}

function onJobEvent(p: SSEPayload) {
  const pipeline = typeof p.pipeline === 'string' ? p.pipeline : ''
  if (p.project === project.value || pipeline.startsWith(`${project.value}/`)) refreshSoon()
}

/** On screen: the page visible and the window shown, not a tab behind. */
const onScreen = () => document.visibilityState === 'visible' && !!(shell.value?.$el as HTMLElement | undefined)?.getClientRects().length
let timer: ReturnType<typeof setInterval> | null = null

const unsubscribe: (() => void)[] = []
onMounted(() => {
  unsubscribe.push(sse.on('note', onNoteEvent), sse.on('job', onJobEvent))
  timer = setInterval(() => {
    if (onScreen()) void bridge?.refresh()
  }, EVERY_MS)
})

onBeforeUnmount(() => {
  unsubscribe.forEach((u) => u())
  if (timer) clearInterval(timer)
  if (soon) clearTimeout(soon)
})
</script>

<template>
  <BridgedApp
    ref="shell"
    kind="office"
    :app="app"
    :path="path"
    :connect="connect"
  >
    <template #bar>
      <span
        v-if="draft.saving"
        class="shrink-0 text-text-muted"
        role="status"
        data-office-saving
      >{{ t('plugin_app.saving') }}</span>
      <span
        v-else-if="draft.ops > 0"
        class="shrink-0 text-warning"
        role="status"
        data-unsaved
      >{{ t('plugin_app.unsaved') }}</span>
      <span
        v-else-if="savedTime"
        class="shrink-0 text-text-muted"
        role="status"
        data-office-saved
      >{{ t('plugin_app.saved_at', { time: savedTime }) }}</span>
      <button
        v-if="draft.ops > 0"
        type="button"
        class="flex shrink-0 items-center gap-1 rounded border border-border px-2 py-0.5 hover:bg-surface-hover disabled:opacity-50"
        :disabled="draft.saving"
        data-office-save
        @click="save"
      >
        <Save class="h-3.5 w-3.5" />
        {{ t('plugin_app.save') }}
      </button>
    </template>
  </BridgedApp>
</template>
