<script setup lang="ts">
/**
 * NoteCreateView — the "new note" creation form, opened as a plancia window
 * from the `+` on a tree folder row (the target folder is passed as `path`).
 * One form for every kind of note, chosen with a toggle:
 *   - Markdown: a normal .md note (frontmatter title), opened in edit mode.
 *   - Image:    a media note (ADR-013) — upload an image, then create a .md
 *               with `type: image` + `media:` + the caption as body.
 *   - Diagram:  a note `type: diagram` (IMP-169) holding an empty template
 *               of the kind chosen or a ready one (an Eisenhower, a SWOT, a
 *               project…), opened in the diagram window.
 *   - Layout:   a note `type: layout` (IMP-226), opened in the app a plugin
 *               offers for it: the kind shows only when there is one.
 *   - Calendar: a note with a ```calendar block (IMP-240).
 *   - Document: a PDF or an office document turned into markdown in the
 *               browser by the app a plugin offers for it (IMP-254): the
 *               kind shows only when there is one.
 *
 * Restores manual note creation, which the v2.0 HTMX→Vue migration never
 * ported (IMP-058); the backend (POST /notes, POST /attach) was already there.
 */
import { ref, computed, defineAsyncComponent, nextTick, onMounted, shallowRef, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { createNote } from '@/api/notes'
import { runQuery } from '@/api/query'
import { attachFile } from '@/api/attach'
import { projectOfPath, useTreeStore } from '@/stores/tree'
import { base, planciaKey, useOpenWindow } from '@/composables/planciaKey'
import { appForBridge, appForType } from '@/composables/pluginApps'
import type { PluginApp } from '@/api/layouts'
import { noteFrontmatter } from './noteFrontmatter'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { useAuthStore } from '@/stores/auth'
import { errorText, serverError } from '@/api/errors'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import { DIAGRAM_KINDS, READY_IDS, useDiagramLabels } from '@/components/domain/diagramLabels'

// name: the note's name to start from (a missing note's "create it here").
// startKind: the kind to start on (the palette's new page layout).
const props = defineProps<{ path?: string; name?: string; startKind?: 'layout' }>()
const emit = defineEmits<{ close: [] }>()

const { t } = useI18n()
const treeStore = useTreeStore()
const openWindow = useOpenWindow()

type Kind = 'markdown' | 'image' | 'diagram' | 'calendar' | 'layout' | 'discussion' | 'document'
const kind = ref<Kind>('markdown')
const canLayout = ref(false)
// A document converted in the browser: what the form knows of it is whether
// its text is ready, and the title it has.
const ConvertDocument = defineAsyncComponent(() => import('@/components/domain/ConvertDocument.vue'))
const convertWords = useExtraCatalog('convert')
const converter = shallowRef<PluginApp | null>(null)
const documentEl = ref<{ note: (title: string, project: string) => Promise<string> } | null>(null)
const documentReady = ref(false)
const documentTitle = ref('')
function onDocument(ready: boolean, title: string) {
  documentReady.value = ready
  documentTitle.value = title
}

onMounted(async () => {
  void appForBridge('convert/1').then((a) => (converter.value = a))
  canLayout.value = (await appForType('layout')) !== null
  if (canLayout.value && props.startKind) kind.value = props.startKind
})

// A discussion (IMP-265): its title is its topic; a team of the project
// lets its roles take part, none makes it a discussion of people; who
// creates it moderates it. Its words come with its catalogue.
const discussionWords = useExtraCatalog('discussion')
const auth = useAuthStore()
const discussionTeam = ref('')
const teamNotes = ref<{ path: string; title: string }[]>([])
let teamsAsked = false
watch(kind, async (k) => {
  if (k !== 'discussion' || teamsAsked) return
  teamsAsked = true
  const found = await runQuery({
    project: project.value || undefined,
    where: [{ field: 'type', op: 'eq', value: 'team' }],
    sort: 'path',
    limit: 200,
  }).catch(() => null)
  teamNotes.value = (found?.notes ?? []).map((n) => ({ path: n.path, title: n.title || n.path }))
})
function discussionBlock(): string {
  const lines = ['```discussion']
  if (discussionTeam.value) lines.push(`team: "[[${discussionTeam.value.replace(/\.md$/, '')}]]"`)
  if (auth.username) lines.push(`moderators: [${JSON.stringify(auth.username)}]`)
  lines.push('```')
  return `${lines.join('\n')}\n`
}

// What a new page layout starts from (IMP-232): a page of the editor's, or a
// size in millimetres, or another page layout's styles, parents and page.
const LAYOUT_PAGES = ['A4', 'A5', 'A6', 'B5', 'Letter', 'Letter - Half'] as const
const layoutPage = ref<string>('A4')
const pageWidth = ref(148)
const pageHeight = ref(210)
const layoutTemplate = ref('')
const layoutNotes = ref<{ path: string; title: string }[]>([])
let layoutsAsked = false
watch(
  kind,
  async (k) => {
    if (k !== 'layout' || layoutsAsked) return
    layoutsAsked = true
    const found = await runQuery({ where: [{ field: 'type', op: 'eq', value: 'layout' }], sort: 'path', limit: 500 }).catch(
      () => null,
    )
    layoutNotes.value = (found?.notes ?? []).map((n) => ({ path: n.path, title: n.title || n.path }))
  },
)
function layoutStart(): [string, string][] {
  if (layoutTemplate.value) return [['layout_template', layoutTemplate.value]]
  const custom = layoutPage.value === 'custom'
  return [['layout_page', custom ? `${pageWidth.value}x${pageHeight.value}mm` : layoutPage.value]]
}
// A kind (its empty template) or `tpl:<id>`, a ready template.
const diagramKind = ref<(typeof DIAGRAM_KINDS)[number] | `tpl:${(typeof READY_IDS)[number]}`>('flow')
const diagramWords = useDiagramLabels()

// Target folder (no trailing slash). Empty means the vault root.
const folder = computed(() => (props.path ?? '').replace(/\/+$/, ''))
const project = computed(() => folder.value.split('/')[0] || '')

const name = ref(props.name ?? '')
const title = ref('')
const caption = ref('')
const file = ref<File | null>(null)
const creating = ref(false)
const error = ref<string | null>(null)
// The field to fix takes the focus, with the reason tied to it (IMP-217,
// F-04): the image not chosen, or the name the server refused.
const errorAt = ref<'name' | 'image' | null>(null)
const errorId = `create-error-${useId()}`
const nameEl = ref<HTMLInputElement | null>(null)
const fileEl = ref<HTMLInputElement | null>(null)
function fail(text: string, at: 'name' | 'image') {
  error.value = text
  errorAt.value = at
  void nextTick(() => (at === 'image' ? fileEl : nameEl).value?.focus())
}

const slug = computed(() =>
  name.value
    .trim()
    .replace(/\.md$/i, '')
    .replace(/^\/+|\/+$/g, ''),
)
const notePath = computed(() => (folder.value ? `${folder.value}/${slug.value}.md` : `${slug.value}.md`))

function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  file.value = input.files?.[0] ?? null
}

function frontmatter(extra: [string, string | string[]][] = []): string {
  return noteFrontmatter([['title', title.value.trim() || slug.value], ...extra])
}

async function submit() {
  if (!slug.value || creating.value) return
  if (kind.value === 'image' && !file.value) {
    fail(t('note_create.err_choose_image'), 'image')
    return
  }
  creating.value = true
  error.value = null
  errorAt.value = null
  try {
    let content: string
    let mode: 'edit' | undefined
    if (kind.value === 'image') {
      const res = await attachFile(file.value as File, project.value || undefined)
      content =
        frontmatter([
          ['type', 'image'],
          ['media', res.path],
          ['tags', [project.value, 'type:image']],
        ]) + `${caption.value.trim()}\n`
    } else if (kind.value === 'diagram') {
      const { diagramTemplate, readyTemplates } = await import('@/components/domain/diagramView')
      const choice = diagramKind.value
      const yaml = choice.startsWith('tpl:')
        ? (readyTemplates(diagramWords.ready.value, diagramWords.template.value).find(
            (r) => `tpl:${r.id}` === choice,
          )?.source ?? '')
        : diagramTemplate(choice as (typeof DIAGRAM_KINDS)[number], diagramWords.template.value)
      content = frontmatter([['type', 'diagram']]) + '```diagram\n' + yaml + '```\n'
    } else if (kind.value === 'calendar') {
      // An empty calendar (IMP-240): its events are added in its window.
      content = frontmatter([['type', 'calendar']]) + '```calendar\ncalendar: 1\nevents: []\n```\n'
    } else if (kind.value === 'layout') {
      content = frontmatter([['type', 'layout'], ...layoutStart()])
    } else if (kind.value === 'discussion') {
      content = frontmatter([['type', 'discussion']]) + `# ${title.value.trim() || slug.value}\n\n` + discussionBlock()
    } else if (kind.value === 'document') {
      content = await documentEl.value!.note(title.value.trim() || documentTitle.value || slug.value, project.value)
    } else {
      content = frontmatter()
      mode = 'edit'
    }
    let created: Awaited<ReturnType<typeof createNote>>
    try {
      created = await createNote(notePath.value, content)
    } catch (e) {
      // The name is taken (IMP-220, F-24): which file, not the server's English.
      if (serverError(e).status === 409) {
        fail(t('note_create.err_exists', { path: notePath.value }), 'name')
        return
      }
      throw e
    }
    treeStore.refresh(projectOfPath(notePath.value))
    // This window closes first, then the new one opens: with one window on
    // screen, plancia closes the focused window, which would be the new one.
    emit('close')
    if (kind.value === 'diagram') {
      // Its one block, at index 0, straight into the editor.
      openWindow({
        type: 'diagram',
        key: planciaKey('diagram', `${created.path}#0`),
        title: t('diagram.window_title', { name: created.title || created.path }),
        props: { path: created.path, index: 0 },
      })
      return
    }
    if (kind.value === 'calendar') {
      openWindow({
        type: 'calendar',
        key: planciaKey('calendar', `${created.path}#0`),
        title: t('calendar.window_title', { name: base(created.path) }),
        props: { path: created.path, index: 0 },
      })
      return
    }
    if (kind.value === 'layout') {
      openWindow({
        type: 'app',
        key: planciaKey('app', created.path),
        title: t('plugin_app.window_title', { name: base(created.path) }),
        props: { path: created.path },
      })
      return
    }
    openWindow({
      type: 'note',
      key: planciaKey('note', created.path),
      title: created.title || created.path,
      // A note to write goes on in its editor, with the focus there (IMP-217, F-04).
      props: { path: created.path, ...(mode ? { mode, editorFocus: true } : {}) },
    })
  } catch (e) {
    fail(errorText(e, t, t('note_create.err_failed')), 'name')
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <div class="p-6 max-w-xl mx-auto">
    <!-- The window's title bar names it: the heading is for screen readers. -->
    <h1
      class="sr-only"
      tabindex="-1"
      data-window-heading
    >
      {{ t('note_create.title') }}
    </h1>
    <p class="text-sm text-text-muted mb-5">
      {{ t('note_create.location_prefix') }} <span class="font-mono">{{ folder || t('note_create.root') }}/</span>
    </p>

    <!-- Kind toggle: on more lines where the kinds do not fit one -->
    <div class="inline-flex flex-wrap rounded border border-border overflow-hidden text-sm mb-4 [&>button]:h-control [&>button]:whitespace-nowrap">
      <button
        type="button"
        class="px-3"
        :class="kind === 'markdown' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'markdown'"
      >{{ t('note_create.kind_markdown') }}</button>
      <button
        type="button"
        class="px-3"
        :class="kind === 'image' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'image'"
      >{{ t('note_create.kind_image') }}</button>
      <button
        type="button"
        class="px-3"
        data-kind-diagram
        :class="kind === 'diagram' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'diagram'"
      >{{ t('note_create.kind_diagram') }}</button>
      <button
        type="button"
        class="px-3"
        data-kind-calendar
        :class="kind === 'calendar' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'calendar'"
      >{{ t('note_create.kind_calendar') }}</button>
      <button
        v-if="discussionWords.ready.value"
        type="button"
        class="px-3"
        data-kind-discussion
        :class="kind === 'discussion' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'discussion'"
      >{{ t('discussion.create.kind') }}</button>
      <button
        v-if="canLayout"
        type="button"
        class="px-3"
        data-kind-layout
        :class="kind === 'layout' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'layout'"
      >{{ t('note_create.kind_layout') }}</button>
      <button
        v-if="converter && convertWords.ready.value"
        type="button"
        class="px-3"
        data-kind-document
        :class="kind === 'document' ? 'bg-accent text-accent-fg' : 'hover:bg-surface-hover'"
        @click="kind = 'document'"
      >{{ t('convert.kind') }}</button>
    </div>

    <form
      class="space-y-4"
      @submit.prevent="submit"
    >
      <ConvertDocument
        v-if="kind === 'document' && converter"
        ref="documentEl"
        :app="converter"
        @chosen="(stem) => (name = stem)"
        @ready="onDocument"
      />
      <label class="block">
        <span class="text-sm text-text-muted">{{ t('note_create.name_label') }}</span>
        <input
          ref="nameEl"
          v-model="name"
          type="text"
          :aria-invalid="errorAt === 'name' || undefined"
          :aria-describedby="errorAt === 'name' ? errorId : undefined"
          :placeholder="t('note_create.name_placeholder')"
          class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
        >
        <span
          v-if="slug"
          class="mt-1 block text-xs text-text-muted font-mono"
        >{{ notePath }}</span>
      </label>
      <!-- The reason the name is refused, under its field (IMP-220, F-24). -->
      <ErrorMessage
        v-if="error && errorAt === 'name'"
        :id="errorId"
        :text="error"
        class="text-sm"
      />

      <label class="block">
        <span class="text-sm text-text-muted">{{ t('note_create.title_label') }} <span class="text-xs">{{ t('note_create.optional') }}</span></span>
        <input
          v-model="title"
          type="text"
          :placeholder="(kind === 'document' && documentTitle) || slug || t('note_create.title_placeholder')"
          class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
        >
      </label>

      <label v-if="kind === 'diagram'" class="block">
        <span class="text-sm text-text-muted">{{ t('note_create.diagram_kind') }}</span>
        <select
          v-model="diagramKind"
          data-diagram-kind
          class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
        >
          <optgroup :label="t('diagram.template_empty')">
            <option v-for="k in DIAGRAM_KINDS" :key="k" :value="k">{{ diagramWords.kinds.value[k] }}</option>
          </optgroup>
          <optgroup :label="t('diagram.template_ready')">
            <option v-for="id in READY_IDS" :key="id" :value="`tpl:${id}`">
              {{ diagramWords.readyNames.value[id] }}
            </option>
          </optgroup>
        </select>
      </label>

      <label v-if="kind === 'discussion'" class="block">
        <span class="text-sm text-text-muted">{{ t('discussion.create.team') }}</span>
        <select
          v-model="discussionTeam"
          data-discussion-team
          class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
        >
          <option value="">{{ t('discussion.create.team_none') }}</option>
          <option v-for="n in teamNotes" :key="n.path" :value="n.path">{{ n.title }} — {{ n.path }}</option>
        </select>
        <span class="mt-1 block text-xs text-text-muted">{{ t('discussion.create.hint') }}</span>
      </label>
      <template v-if="kind === 'layout'">
        <label class="block">
          <span class="text-sm text-text-muted">{{ t('note_create.layout_template') }}</span>
          <select
            v-model="layoutTemplate"
            data-layout-template
            class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
          >
            <option value="">{{ t('note_create.layout_template_none') }}</option>
            <option v-for="n in layoutNotes" :key="n.path" :value="n.path">{{ n.title }} — {{ n.path }}</option>
          </select>
          <span
            v-if="layoutTemplate"
            class="mt-1 block text-xs text-text-muted"
          >{{ t('note_create.layout_template_hint') }}</span>
        </label>
        <label v-if="!layoutTemplate" class="block">
          <span class="text-sm text-text-muted">{{ t('note_create.layout_page') }}</span>
          <select
            v-model="layoutPage"
            data-layout-page
            class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
          >
            <option v-for="p in LAYOUT_PAGES" :key="p" :value="p">{{ p }}</option>
            <option value="custom">{{ t('note_create.layout_page_custom') }}</option>
          </select>
        </label>
        <div v-if="!layoutTemplate && layoutPage === 'custom'" class="flex gap-3">
          <label class="block flex-1">
            <span class="text-sm text-text-muted">{{ t('note_create.layout_width_mm') }}</span>
            <input
              v-model.number="pageWidth"
              type="number"
              min="10"
              max="5000"
              step="1"
              required
              data-layout-width
              class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
            >
          </label>
          <label class="block flex-1">
            <span class="text-sm text-text-muted">{{ t('note_create.layout_height_mm') }}</span>
            <input
              v-model.number="pageHeight"
              type="number"
              min="10"
              max="5000"
              step="1"
              required
              data-layout-height
              class="mt-1 h-control py-0 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
            >
          </label>
        </div>
      </template>

      <template v-if="kind === 'image'">
        <label class="block">
          <span class="text-sm text-text-muted">{{ t('note_create.image_label') }}</span>
          <input
            ref="fileEl"
            type="file"
            accept="image/*"
            :aria-invalid="errorAt === 'image' || undefined"
            :aria-describedby="errorAt === 'image' ? errorId : undefined"
            class="mt-1 w-full text-sm file:mr-3 file:rounded file:border-0 file:bg-accent file:text-accent-fg file:px-3 file:py-1.5 file:cursor-pointer"
            @change="onFile"
          >
        </label>
        <label class="block">
          <span class="text-sm text-text-muted">{{ t('note_create.caption_label') }} <span class="text-xs">{{ t('note_create.caption_hint') }}</span></span>
          <textarea
            v-model="caption"
            rows="3"
            :placeholder="t('note_create.caption_placeholder')"
            class="mt-1 w-full rounded bg-bg-elevated border border-border-input px-3 py-2 focus:outline-none focus:ring-2 focus:ring-focus"
          />
        </label>
      </template>

      <ErrorMessage
        v-if="error && errorAt !== 'name'"
        :id="errorId"
        :text="error"
        class="text-sm"
      />

      <div class="flex gap-2 pt-1">
        <button
          type="submit"
          class="h-control px-3 rounded bg-accent text-accent-fg hover:bg-accent-hover disabled:opacity-50"
          :disabled="!slug || creating || (kind === 'document' && !documentReady)"
        >{{ creating ? t('note_create.submitting') : t('note_create.submit') }}</button>
        <button
          type="button"
          class="h-control px-3 rounded border border-border hover:bg-surface-hover"
          @click="emit('close')"
        >{{ t('note_create.cancel') }}</button>
      </div>
    </form>
  </div>
</template>
