<script setup lang="ts">
/**
 * DiagramWindow — a diagram of a note in the editor (IMP-169, F2): the
 * index-th ```diagram block of the note at `path`, as findDiagramBlocks
 * counts them in its text (the server's FindFenced, fences inside fences
 * left out). The window is opened by «Edit» on a drawn diagram, and its
 * address keeps path and index, so a reload opens it again.
 *
 * plancia-diagrams' DiagramEditor edits the YAML; saving puts it back in
 * place of the block and nothing else, with the note's etag. A note that
 * changed meanwhile gets the conflict banner: reload (the draft goes), or
 * put this diagram in the new version of the note, whose other changes
 * stay. A change from elsewhere reloads a clean window and warns a dirty
 * one. Ctrl+S saves.
 *
 * «Mermaid twin for Obsidian» keeps a ```mermaid block under the diagram,
 * which Obsidian draws (gosidian hides it): written at every save while it
 * is on, taken away when it is turned off. «Export» saves the drawing, the
 * Mermaid or a flow's Obsidian canvas. `notes` are what a conversion that
 * made this diagram left out, said until the first save.
 */
import { computed, defineAsyncComponent, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { search } from '@/api/search'
import { useBlockEditor } from '@/composables/useBlockEditor'
import { base, noteWindow, useOpenWindow } from '@/composables/planciaKey'
import { useDiagramLabels } from '@/components/domain/diagramLabels'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import DiagramExportMenu from '@/components/domain/DiagramExportMenu.vue'

type Lib = typeof import('@/components/domain/diagramView')

const props = defineProps<{ path: string; index: number; notes?: string[] }>()
const emit = defineEmits<{ title: [string]; dirty: [boolean]; close: [] }>()

const { t } = useI18n()
const openWindow = useOpenWindow()
const labels = useDiagramLabels()

const DiagramEditor = defineAsyncComponent(() =>
  import('@/components/domain/diagramView').then((m) => m.DiagramEditor),
)
const DiagramView = defineAsyncComponent(() =>
  import('@/components/domain/diagramView').then((m) => m.DiagramView),
)

let lib: Lib | null = null
// The twin: whether the note has one under the block, and whether it should.
const twinSaved = ref(false)
const twin = ref(false)
let twinSent = false
const notes = ref<string[]>(props.notes ?? [])

const { note, draft, loading, saving, error, missing, conflict, remoteChanged, savedAt, dirty, writable, load, save, overwrite, onKey } =
  useBlockEditor({
    path: () => props.path,
    prepare: async () => (lib ??= await import('@/components/domain/diagramView')),
    find: (content) => lib?.findDiagramBlocks(content)[props.index] ?? null,
    put: (content, block, yaml) => {
      twinSent = twin.value
      return lib!.writeDiagramBlock(content, block, yaml, twinOf(yaml, twinSent))
    },
    loaded: (content, block) => {
      twin.value = twinSaved.value = !!block && !!lib!.findTwin(content, block)
      emit('title', t('diagram.window_title', { name: base(props.path) }))
    },
    written: (content, block) => {
      twinSaved.value = !!block && !!lib!.findTwin(content, block)
      // Chosen while the save ran, it stays to save.
      if (twin.value === twinSent) twin.value = twinSaved.value
      notes.value = []
    },
    alsoDirty: computed(() => twin.value !== twinSaved.value),
    onDirty: (d) => emit('dirty', d),
    saveFailed: () => t('diagram.save_failed'),
  })

/**
 * The twin to write with the YAML: its Mermaid when it is on (for any
 * Mermaid 11, which Obsidian has), null to take it away; undefined keeps
 * the one there when the YAML does not read.
 */
function twinOf(yaml: string, on: boolean): string | null | undefined {
  if (!on || !lib) return null
  const d = lib.parseDiagram(yaml).diagram
  const mermaid = d ? lib.toMermaid(d, { portable: true }) : ''
  return mermaid ? lib.twinText(yaml, mermaid) : undefined
}

// The SVG of the drawing: the editor's (or, read only, the view's).
const viewRef = ref<{ exportSVG: () => string | null } | null>(null)
const editorRef = ref<{ exportSVG: () => Promise<string | null> } | null>(null)
async function svgOf(): Promise<string | null> {
  return (await editorRef.value?.exportSVG()) ?? viewRef.value?.exportSVG() ?? null
}

async function linkSuggest(q: string) {
  const hits = await search({ q, limit: 8 })
  return hits.map((h) => ({
    label: h.title || base(h.path),
    link: `[[${h.path.replace(/\.md$/i, '')}]]`,
  }))
}

function openNote() {
  openWindow(noteWindow(props.path))
}
</script>

<template>
  <div class="flex h-full flex-col gap-2 overflow-auto p-4" data-diagram-window @keydown="onKey">
    <h1
      class="sr-only"
      tabindex="-1"
      data-window-heading
    >
      {{ t('diagram.window_title', { name: base(path) }) }}
    </h1>
    <div class="flex flex-wrap items-center gap-2 text-sm">
      <span class="font-mono text-xs text-text-muted">{{ path }}</span>
      <span class="flex-1" />
      <span v-if="dirty" class="text-xs text-warning" data-unsaved>{{ t('diagram.unsaved') }}</span>
      <span v-else-if="savedAt" class="text-xs text-text-muted">{{
        t('diagram.saved_at', { time: savedAt })
      }}</span>
      <label
        v-if="writable && note && !missing"
        class="flex items-center gap-1 text-xs text-text-muted"
        :title="t('diagram.twin_hint')"
      >
        <input v-model="twin" type="checkbox" data-diagram-twin />
        {{ t('diagram.twin') }}
      </label>
      <DiagramExportMenu v-if="note && !missing" :source="draft" drawable :svg="svgOf" />
      <button
        type="button"
        class="rounded border border-border px-2 py-1 hover:bg-surface-hover"
        @click="openNote"
      >
        {{ t('diagram.open_note') }}
      </button>
      <button
        v-if="writable"
        type="button"
        class="rounded bg-accent px-3 py-1 text-accent-fg disabled:opacity-50"
        :disabled="!dirty || saving"
        data-diagram-save
        @click="save"
      >
        {{ saving ? t('diagram.saving') : t('diagram.save') }}
      </button>
    </div>

    <div
      v-if="conflict"
      class="flex flex-wrap items-center gap-2 rounded border border-warning p-2 text-sm"
      role="alert"
      data-diagram-conflict
    >
      <span class="text-warning">{{ t('diagram.conflict') }}</span>
      <button type="button" class="rounded border border-border px-2 py-0.5" @click="load">
        {{ t('diagram.conflict_reload') }}
      </button>
      <button
        type="button"
        class="rounded border border-border px-2 py-0.5"
        data-diagram-overwrite
        @click="overwrite"
      >
        {{ t('diagram.conflict_overwrite') }}
      </button>
    </div>
    <div
      v-else-if="remoteChanged"
      class="flex flex-wrap items-center gap-2 rounded border border-border p-2 text-sm"
      role="status"
    >
      <span>{{ t('diagram.remote_changed') }}</span>
      <button type="button" class="rounded border border-border px-2 py-0.5" @click="load">
        {{ t('diagram.reload') }}
      </button>
    </div>

    <ErrorMessage v-if="error" :text="error" class="text-sm" />
    <div
      v-if="notes.length"
      class="rounded border border-border p-2 text-xs text-text-muted"
      role="status"
      data-diagram-notes
    >
      {{ t('diagram.converted_notes') }}
      <ul class="ml-4 list-disc">
        <li v-for="(n, i) in notes" :key="i">{{ n }}</li>
      </ul>
    </div>
    <p v-if="loading" class="text-sm text-text-muted">{{ t('diagram.loading') }}</p>
    <p v-else-if="missing" class="text-sm text-text-muted" data-diagram-missing>
      {{ t('diagram.not_found') }}
    </p>
    <template v-else-if="note">
      <DiagramEditor
        v-if="writable"
        ref="editorRef"
        v-model:source="draft"
        :labels="labels.editor.value"
        :link-suggest="linkSuggest"
        :height="460"
      />
      <template v-else>
        <p class="text-sm text-text-muted">{{ t('diagram.read_only') }}</p>
        <DiagramView ref="viewRef" :source="draft" :labels="labels.view.value" />
      </template>
    </template>
  </div>
</template>
