<script setup lang="ts">
/**
 * GraphBlock — a ```graph block of a note (IMP-183), drawn: the vault's
 * links with the block's filters, or a graph of a plugin exposed in the
 * note's project (the chunks of an archive of vectors and their
 * neighbours). «Open in the Graph» opens the Graph window on the same
 * view, «Code» shows the YAML, «List» the graph as text (IMP-224, F-32).
 * The canvas loads on first use; a block that does not read shows its
 * code and why.
 */
import { computed, defineAsyncComponent, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { fetchGraph, type GraphResponse } from '@/api/graph'
import { errorText } from '@/api/errors'
import { planciaKey, noteWindow, useOpenWindow } from '@/composables/planciaKey'
import { graphQuery, isPluginSource, parseGraphBlock } from '@/components/graph/graphSpec'
import GraphList from '@/components/graph/GraphList.vue'

const props = defineProps<{ source: string; notePath?: string }>()
const { t } = useI18n()

const GraphCanvas = defineAsyncComponent(() => import('@/components/graph/GraphCanvas.vue'))
const Graph3DCanvas = defineAsyncComponent(() => import('@/components/graph/Graph3DCanvas.vue'))

const openWindow = useOpenWindow()

const parsed = computed(() => parseGraphBlock(props.source))
const noteProject = computed(() => props.notePath?.split('/')[0] ?? '')
const data = shallowRef<GraphResponse | null>(null)
const error = ref<string | null>(null)
const loading = ref(false)
const showCode = ref(false)
const showList = ref(false)
const drawingLabel = computed(() =>
  data.value ? t('graph.drawing_label', { nodes: data.value.nodes.length, edges: data.value.edges.length }) : '',
)
const selected = ref<{ label: string; text?: string; link?: string } | null>(null)

// What the block asks, as it is now: the preview keeps a block's component
// when its YAML changes (its key is its place), and a graph read at the
// mount alone kept drawing the old filters under the new code.
const query = computed(() => {
  const spec = parsed.value.spec
  return spec ? graphQuery(spec, noteProject.value) : null
})
let gen = 0
async function load() {
  const q = query.value
  if (!q) return
  const mine = ++gen
  loading.value = true
  error.value = null
  try {
    const g = await fetchGraph(q)
    if (mine === gen) data.value = g
  } catch (e) {
    if (mine === gen) error.value = errorText(e, t, t('graph.load_failed'))
  } finally {
    if (mine === gen) loading.value = false
  }
}
watch(() => JSON.stringify(query.value), () => void load(), { immediate: true })

function openNote(path: string) {
  openWindow(noteWindow(path))
}

function onNode(id: string) {
  const spec = parsed.value.spec
  if (!spec || !isPluginSource(spec.source)) {
    openNote(id)
    return
  }
  const n = data.value?.nodes.find((x) => x.id === id)
  selected.value = n ? { label: n.label, text: n.text, link: n.link } : null
  if (n?.link) openNote(n.link)
}

function openInGraph() {
  const spec = parsed.value.spec
  if (!spec) return
  const q = graphQuery(spec, noteProject.value)
  const props = isPluginSource(spec.source)
    ? { source: spec.source, with: q.with, project: q.project, global: true }
    : { project: q.project, tag: q.tag, focus: q.focus, depth: q.depth, minDegree: q.min_degree, limit: q.limit, global: true }
  openWindow({
    type: 'graph',
    key: planciaKey('graph', `${spec.source}:${q.project ?? ''}:${JSON.stringify(q.with ?? {})}`),
    title: `${t('nav.graph')} · ${spec.source === 'links' ? q.project || '' : spec.source}`,
    props,
  })
}
</script>

<template>
  <div
    class="gosidian-diagram not-prose"
    data-graph-block
  >
    <div class="gosidian-diagram__tools">
      <button
        v-if="parsed.spec"
        type="button"
        class="gosidian-diagram__button"
        data-graph-open
        @click="openInGraph"
      >
        {{ t('graph.open_window') }}
      </button>
      <button
        v-if="parsed.spec"
        type="button"
        class="gosidian-diagram__button"
        :aria-pressed="showCode"
        data-graph-code
        @click="showCode = !showCode"
      >
        {{ showCode ? t('graph.show_drawing') : t('graph.code') }}
      </button>
      <button
        v-if="parsed.spec && !showCode"
        type="button"
        class="gosidian-diagram__button"
        :aria-pressed="showList"
        data-graph-list-toggle
        @click="showList = !showList"
      >
        {{ t('graph.view_list') }}
      </button>
      <span
        v-if="data"
        class="gosidian-diagram__status"
      >{{
        data.stats.truncated
          ? t('graph.truncated_short', { shown: data.stats.node_count, total: data.stats.total ?? data.stats.node_count })
          : data.stats.node_count
      }} · {{ data.stats.edge_count }}</span>
    </div>
    <p
      v-if="parsed.problem"
      class="gosidian-diagram__status"
      role="alert"
    >
      {{ t('graph.block_problem', { problem: parsed.problem }) }}
    </p>
    <pre
      v-if="showCode || parsed.problem"
      class="gosidian-diagram__code"
    ><code>{{ source }}</code></pre>
    <template v-else>
      <p
        v-if="loading"
        class="gosidian-diagram__status"
      >
        {{ t('common.loading') }}
      </p>
      <p
        v-else-if="error"
        class="gosidian-diagram__status"
        role="alert"
      >
        {{ error }}
      </p>
      <div
        v-else-if="data"
        class="relative h-[420px] rounded border border-border overflow-hidden"
      >
        <GraphList
          v-if="showList"
          :nodes="data.nodes"
          :edges="data.edges"
          @select="onNode"
        />
        <Graph3DCanvas
          v-else-if="parsed.spec?.mode === '3d'"
          :nodes="data.nodes"
          :edges="data.edges"
          z-mode="free"
          :label="drawingLabel"
          @select="onNode"
        />
        <GraphCanvas
          v-else
          :nodes="data.nodes"
          :edges="data.edges"
          :label="drawingLabel"
          @select="onNode"
        />
      </div>
      <div
        v-if="selected"
        class="mt-2 text-xs"
        data-graph-selected
      >
        <p class="font-semibold">
          {{ selected.label }}
        </p>
        <p
          v-if="selected.text"
          class="whitespace-pre-wrap max-h-32 overflow-auto"
        >
          {{ selected.text }}
        </p>
      </div>
    </template>
  </div>
</template>

<style scoped src="./block.css"></style>
<style scoped>
.gosidian-diagram__tools {
  align-items: center;
}
</style>
