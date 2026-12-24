<script setup lang="ts">
/**
 * DiagramBlock — a ```diagram block of a note, drawn (IMP-169, ADR-036).
 * plancia-diagrams reads its YAML, lists what is wrong in it, and draws it;
 * a link of the drawing comes back as `link`, which MarkdownPreview opens
 * as a note window or a tab. «Edit» (for who may change the note) opens
 * the diagram window, «Code» shows the YAML as written, and «Export»
 * saves the drawing with the page's colours, the Mermaid, or a flow as an
 * Obsidian canvas: they sit in the head of the diagram, beside its zoom
 * buttons. The drawing loads on first use; when it cannot load, the block
 * shows its code.
 */
import { defineAsyncComponent, h, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDiagramLabels } from './diagramLabels'
import DiagramExportMenu from './DiagramExportMenu.vue'

// editable: the reader may change the note the block is written in.
defineProps<{ source: string; editable?: boolean }>()
const emit = defineEmits<{
  link: [link: { target: string; kind: 'note' | 'url'; label: string }]
  edit: []
}>()
const { t } = useI18n()

const showCode = ref(false)
const failed = ref(false)
const view = ref<{ exportSVG: () => string | null } | null>(null)

const DiagramView = defineAsyncComponent({
  loader: () => import('./diagramView').then((m) => m.DiagramView),
  loadingComponent: {
    render: () => h('p', { class: 'gosidian-diagram__status' }, t('diagram.loading')),
  },
  delay: 150,
  onError(_err, _retry, fail) {
    failed.value = true
    fail()
  },
})

const labels = useDiagramLabels().view
const svg = () => view.value?.exportSVG() ?? null
</script>

<template>
  <div class="gosidian-diagram not-prose" data-diagram>
    <template v-if="showCode || failed">
      <div class="gosidian-diagram__tools">
        <button
          v-if="!failed"
          type="button"
          class="gosidian-diagram__button"
          aria-pressed="true"
          data-diagram-code
          @click="showCode = false"
        >
          {{ t('diagram.show_drawing') }}
        </button>
      </div>
      <pre class="gosidian-diagram__code"><code>{{ source }}</code></pre>
      <p v-if="failed" class="gosidian-diagram__status" role="alert">
        {{ t('diagram.load_failed') }}
      </p>
    </template>
    <DiagramView v-else ref="view" :source="source" :labels="labels" @link="(l) => emit('link', l)">
      <template #actions="{ drawable }">
        <button
          v-if="editable"
          type="button"
          class="gosidian-diagram__button"
          data-diagram-edit
          @click="emit('edit')"
        >
          {{ t('diagram.edit') }}
        </button>
        <button
          type="button"
          class="gosidian-diagram__button"
          aria-pressed="false"
          data-diagram-code
          @click="showCode = true"
        >
          {{ t('diagram.show_code') }}
        </button>
        <DiagramExportMenu v-if="drawable" :source="source" :svg="svg" drawable />
      </template>
    </DiagramView>
  </div>
</template>

<style scoped src="./block.css"></style>
