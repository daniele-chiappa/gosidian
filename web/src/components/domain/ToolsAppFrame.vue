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
import { onBeforeUnmount, onMounted } from 'vue'
import { getNote, updateNote } from '@/api/notes'
import { callPluginTool } from '@/api/pluginTools'
import type { PluginApp } from '@/api/layouts'
import type { FrameBridge } from '@/composables/frameBridge'
import { useSSE } from '@/composables/useSSE'
import { createToolsBridge } from '@/composables/toolsBridge'
import BridgedApp, { type AppHost } from './BridgedApp.vue'

const props = defineProps<{ app: PluginApp; path: string }>()
const sse = useSSE(['note'])

let bridge: FrameBridge | undefined
const connect = (host: AppHost) =>
  (bridge = createToolsBridge({
    ...host,
    plugin: props.app.plugin,
    read: getNote,
    bridge: props.app.bridge,
    block: props.app.block,
    write: (path, body) => updateNote(path, body),
    call: callPluginTool,
  }))

let unsubscribe: (() => void) | null = null
onMounted(() => {
  unsubscribe = sse.on('note', (p) => {
    if (p.path === props.path) void bridge?.refresh()
  })
})
onBeforeUnmount(() => unsubscribe?.())
</script>

<template>
  <BridgedApp
    kind="tools"
    :app="app"
    :path="path"
    :connect="connect"
  />
</template>
