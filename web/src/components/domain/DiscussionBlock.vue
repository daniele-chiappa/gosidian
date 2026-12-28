<script setup lang="ts">
/**
 * DiscussionBlock — the ```discussion block of a discussion's note
 * (IMP-265): its topic, status and who takes part, with their levels; its
 * messages, kept up to date as the server writes them; a field to write
 * with a priority and a reply; the buttons that pause, open and close it
 * for the chair's level. The server writes the messages, a note per day,
 * and gives each one's Markdown as HTML, shown as a note's once sanitized.
 * While the page is in sight it tells the server, every minute, that the
 * discussion is open: a mention then does not reach the person's phone.
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  fetchDiscussion,
  markDiscussionSeen,
  postDiscussion,
  setDiscussionStatus,
  type DiscussionMessage,
  type DiscussionPage,
  type DiscussionWake,
} from '@/api/discussions'
import { errorText } from '@/api/errors'
import { sanitizePreviewHtml } from './sanitizePreview'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { useSSE } from '@/composables/useSSE'

const props = defineProps<{ source: string; notePath?: string }>()
const { t } = useI18n()
const { ready } = useExtraCatalog('discussion')

const page = ref<DiscussionPage | null>(null)
const messages = ref<DiscussionMessage[]>([])
const error = ref<string | null>(null)
const text = ref('')
const priority = ref('')
const replyTo = ref<DiscussionMessage | null>(null)
const busy = ref(false)
const limit = ref(50)
const woke = ref<DiscussionWake | null>(null)
// The messages' HTML, sanitized, by their ids.
const html = ref<Record<string, string>>({})
function keepHtml(more?: Record<string, string>) {
  if (!more) return
  const next = { ...html.value }
  for (const [id, h] of Object.entries(more)) next[id] = sanitizePreviewHtml(h)
  html.value = next
}

// A resident role listens while its last wait is younger than a wait's
// longest (55 s) and a margin.
const LISTEN_MS = 70_000
function listens(role: string): boolean {
  const at = page.value?.listening?.[role]
  return !!at && Date.now() - new Date(at).getTime() < LISTEN_MS
}
const wakeNote = computed(() => {
  const w = woke.value
  if (!w) return ''
  const parts: string[] = []
  if (w.woke?.length) parts.push(t('discussion.woke', { roles: w.woke.join(', ') }))
  for (const [role, why] of Object.entries(w.held ?? {}))
    parts.push(t('discussion.held', { role, why }))
  if (w.told?.length) parts.push(t('discussion.told', { people: w.told.join(', ') }))
  if (w.paused) parts.push(t('discussion.paused_at', { limit: w.paused }))
  if (w.command?.error) parts.push(t('discussion.command_failed', { error: w.command.error }))
  else if (w.command?.task) parts.push(t('discussion.task_created', { task: w.command.task }))
  return parts.join(' ')
})

const LEVEL_CHAIR = 75
const LEVEL_MEMBER = 50

const you = computed(() => page.value?.you)
const canWrite = computed(() => {
  const p = page.value
  if (!p || !you.value || p.status === 'closed' || you.value.level < LEVEL_MEMBER) return false
  return p.status === 'open' || !!you.value.person
})
const canStatus = computed(() => (you.value?.level ?? 0) >= LEVEL_CHAIR)
const roles = computed(() =>
  Object.entries(page.value?.roles ?? {}).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
)
const mentionable = computed(() => [
  ...new Set([
    ...roles.value.filter(([, l]) => l >= LEVEL_MEMBER).map(([n]) => n),
    ...(page.value?.approvers ?? []),
    ...(page.value?.moderators ?? []),
    ...(page.value?.people ?? []),
    ...(page.value?.members ?? []).filter((n) => n !== you.value?.name),
  ]),
])

function levelName(level: number): string {
  if (level >= 100) return t('discussion.level.owner')
  if (level >= LEVEL_CHAIR) return t('discussion.level.chair')
  if (level >= LEVEL_MEMBER) return t('discussion.level.member')
  return t('discussion.level.observer')
}

function when(at: string): string {
  const d = new Date(at)
  const time = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString()} ${time}`
}

function byId(id?: string): DiscussionMessage | undefined {
  return id ? messages.value.find((m) => m.id === id) : undefined
}

// The list shows its end, the newest messages: at the first read, and when
// one comes while the reader is at the end (not while they read back).
const list = ref<HTMLOListElement | null>(null)
let atEnd = true
function onScroll() {
  const el = list.value
  if (el) atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 40
}
watch(
  () => messages.value.length,
  async () => {
    if (!atEnd) return
    await nextTick()
    const el = list.value
    if (el) el.scrollTop = el.scrollHeight
  },
)

function merge(more: DiscussionMessage[]) {
  const seen = new Set(messages.value.map((m) => m.id))
  const add = more.filter((m) => !seen.has(m.id))
  if (add.length)
    messages.value = [...messages.value, ...add].sort((a, b) => a.id.localeCompare(b.id))
}

// Where to read on from: the last message the server gave a read, not one's
// own, which another written just before it may still be missing.
let cursor: string | undefined
let gen = 0
async function load() {
  if (!props.notePath) return
  const mine = ++gen
  error.value = null
  try {
    const p = await fetchDiscussion(props.notePath, undefined, limit.value)
    if (mine !== gen) return
    page.value = p
    messages.value = p.messages ?? []
    cursor = p.next
    keepHtml(p.html)
  } catch (e) {
    if (mine === gen) error.value = errorText(e, t, t('discussion.load_failed'))
  }
}

// The messages after the last one read: what a new note of the day, or a
// message added to it, brought.
async function readOn() {
  if (!props.notePath || !page.value) return
  const mine = gen
  try {
    const next = await fetchDiscussion(props.notePath, cursor, 200)
    // Read from the start meanwhile, or another discussion's.
    if (mine !== gen) return
    cursor = next.next
    keepHtml(next.html)
    merge(next.messages ?? [])
  } catch (e) {
    if (mine === gen) error.value = errorText(e, t, t('discussion.load_failed'))
  }
}

watch(
  () => [props.notePath, props.source],
  () => void load(),
  { immediate: true },
)

// The server counts the person as looking for 2 minutes after a signal:
// one a minute while the page is in sight, and one when it comes back.
const SEEN_MS = 60_000
let seenTimer: ReturnType<typeof setInterval> | undefined
function markSeen() {
  if (!props.notePath || document.visibilityState !== 'visible') return
  markDiscussionSeen(props.notePath).catch(() => {
    // a missed signal costs at most one notice
  })
}
function onVisibility() {
  if (document.visibilityState === 'visible') markSeen()
}
onMounted(() => {
  markSeen()
  seenTimer = setInterval(markSeen, SEEN_MS)
  document.addEventListener('visibilitychange', onVisibility)
})
onBeforeUnmount(() => {
  if (seenTimer) clearInterval(seenTimer)
  document.removeEventListener('visibilitychange', onVisibility)
})

const sse = useSSE()
sse.on('note', (payload) => {
  const p = payload as { path?: string; source?: string }
  if (!p.path || !page.value) return
  if (p.path === props.notePath) void load()
  else if (p.path.startsWith(`${page.value.folder}/`)) void readOn()
})

async function send() {
  const body = text.value.trim()
  if (!props.notePath || !body || busy.value) return
  busy.value = true
  error.value = null
  try {
    const {
      message: m,
      wake,
      html: shown,
    } = await postDiscussion(props.notePath, body, {
      replyTo: replyTo.value?.id,
      priority: priority.value,
    })
    keepHtml(shown)
    merge([m])
    woke.value = wake ?? null
    text.value = ''
    replyTo.value = null
    priority.value = ''
  } catch (e) {
    error.value = errorText(e, t, t('discussion.send_failed'))
  } finally {
    busy.value = false
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    void send()
  }
}

function mention(name: string) {
  const sep = text.value && !/\s$/.test(text.value) ? ' ' : ''
  text.value = `${text.value}${sep}@${name} `
}

async function changeStatus(status: DiscussionPage['status']) {
  if (!props.notePath) return
  busy.value = true
  error.value = null
  try {
    await setDiscussionStatus(props.notePath, status)
    await load()
  } catch (e) {
    error.value = errorText(e, t, t('discussion.status_failed'))
  } finally {
    busy.value = false
  }
}

function showMore() {
  limit.value = 200
  void load()
}
</script>

<template>
  <section
    v-if="ready"
    class="gosidian-discussion not-prose"
    :aria-label="t('discussion.label')"
    data-discussion
  >
    <header class="gosidian-discussion__head">
      <div class="gosidian-discussion__title">
        <strong>{{ page?.topic || t('discussion.label') }}</strong>
        <span
          v-if="page"
          class="gosidian-discussion__status"
          :data-status="page.status"
          data-discussion-status
        >
          {{ t(`discussion.status.${page.status}`) }}
        </span>
      </div>
      <div v-if="page && canStatus" class="gosidian-discussion__tools">
        <button
          v-if="page.status === 'open'"
          type="button"
          class="gosidian-discussion__button"
          :disabled="busy"
          data-discussion-pause
          @click="changeStatus('paused')"
        >
          {{ t('discussion.pause') }}
        </button>
        <button
          v-if="page.status !== 'open'"
          type="button"
          class="gosidian-discussion__button"
          :disabled="busy"
          data-discussion-open
          @click="changeStatus('open')"
        >
          {{ t('discussion.open') }}
        </button>
        <button
          v-if="page.status !== 'closed'"
          type="button"
          class="gosidian-discussion__button"
          :disabled="busy"
          data-discussion-close
          @click="changeStatus('closed')"
        >
          {{ t('discussion.close') }}
        </button>
      </div>
    </header>
    <p v-if="page" class="gosidian-discussion__who" data-discussion-roles>
      <span
        v-for="[name, level] in roles"
        :key="name"
        class="gosidian-discussion__role"
        :title="levelName(level)"
      >
        {{ name }} <small>{{ levelName(level) }}</small>
        <small
          v-if="page.resident?.includes(name)"
          :class="listens(name) ? 'is-listening' : 'is-away'"
          :data-discussion-resident="name"
        >
          {{ listens(name) ? t('discussion.listening') : t('discussion.away') }}
        </small>
      </span>
      <span
        v-for="name in page.approvers ?? []"
        :key="`p-${name}`"
        class="gosidian-discussion__role"
        :title="t('discussion.level.owner')"
      >
        {{ name }} <small>{{ t('discussion.level.owner') }}</small>
      </span>
      <span
        v-for="name in page.moderators ?? []"
        :key="`m-${name}`"
        class="gosidian-discussion__role"
        :title="t('discussion.level.moderator')"
      >
        {{ name }} <small>{{ t('discussion.level.moderator') }}</small>
      </span>
    </p>
    <p v-if="error" class="gosidian-discussion__note" role="alert">{{ error }}</p>
    <p v-if="wakeNote" class="gosidian-discussion__note" role="status" data-discussion-wake>
      {{ wakeNote }}
    </p>
    <button
      v-if="page?.more && limit < 200"
      type="button"
      class="gosidian-discussion__button"
      data-discussion-more
      @click="showMore"
    >
      {{ t('discussion.more') }}
    </button>
    <p v-if="page && messages.length === 0" class="gosidian-discussion__note" data-discussion-empty>
      {{ t('discussion.empty') }}
    </p>
    <ol
      ref="list"
      class="gosidian-discussion__messages"
      aria-live="polite"
      data-discussion-messages
      @scroll="onScroll"
    >
      <li
        v-for="m in messages"
        :key="m.id"
        class="gosidian-discussion__message"
        :class="{ 'is-person': m.person, 'is-system': m.system, 'is-high': m.priority === 'high' }"
        :data-id="m.id"
      >
        <div class="gosidian-discussion__meta">
          <strong>{{ m.author }}</strong>
          <small>{{
            m.system
              ? t('discussion.system')
              : m.person
                ? t('discussion.person')
                : levelName(m.level)
          }}</small>
          <time :datetime="m.at">{{ when(m.at) }}</time>
          <small v-if="m.priority === 'high'" class="gosidian-discussion__high">{{
            t('discussion.priority.high')
          }}</small>
          <small
            v-if="m.by"
            class="gosidian-discussion__by"
            :title="t('discussion.by', { by: m.by })"
            >{{ m.by }}</small
          >
          <button
            v-if="canWrite"
            type="button"
            class="gosidian-discussion__link"
            data-discussion-reply
            @click="replyTo = m"
          >
            {{ t('discussion.reply') }}
          </button>
        </div>
        <p v-if="byId(m.re)" class="gosidian-discussion__re">
          {{ t('discussion.in_reply', { author: byId(m.re)!.author, time: when(byId(m.re)!.at) }) }}
        </p>
        <!-- eslint-disable-next-line vue/no-v-html -- sanitized by sanitizePreviewHtml -->
        <div v-if="html[m.id]" class="gosidian-discussion__text is-markdown" v-html="html[m.id]" />
        <p v-else class="gosidian-discussion__text">{{ m.text }}</p>
      </li>
    </ol>
    <p v-if="page && !canWrite" class="gosidian-discussion__note" data-discussion-readonly>
      {{
        page.status === 'closed'
          ? t('discussion.closed_hint')
          : page.status === 'paused'
            ? t('discussion.paused_hint')
            : t('discussion.readonly')
      }}
    </p>
    <form
      v-if="canWrite"
      class="gosidian-discussion__form"
      data-discussion-form
      @submit.prevent="send"
    >
      <p v-if="replyTo" class="gosidian-discussion__re">
        {{ t('discussion.in_reply', { author: replyTo.author, time: when(replyTo.at) }) }}
        <button type="button" class="gosidian-discussion__link" @click="replyTo = null">
          {{ t('discussion.cancel_reply') }}
        </button>
      </p>
      <label class="sr-only" for="gosidian-discussion-text">{{ t('discussion.message') }}</label>
      <textarea
        id="gosidian-discussion-text"
        v-model="text"
        rows="3"
        class="gosidian-discussion__input"
        :placeholder="t('discussion.placeholder')"
        data-discussion-text
        @keydown="onKey"
      />
      <div class="gosidian-discussion__actions">
        <span class="gosidian-discussion__mentions">
          <button
            v-for="name in mentionable"
            :key="name"
            type="button"
            class="gosidian-discussion__link"
            :data-discussion-mention="name"
            @click="mention(name)"
          >
            @{{ name }}
          </button>
        </span>
        <label class="gosidian-discussion__priority">
          {{ t('discussion.priority.label') }}
          <select v-model="priority" data-discussion-priority>
            <option value="">{{ t('discussion.priority.normal') }}</option>
            <option value="low">{{ t('discussion.priority.low') }}</option>
            <option value="high">{{ t('discussion.priority.high') }}</option>
          </select>
        </label>
        <button
          type="submit"
          class="gosidian-discussion__button is-primary"
          :disabled="busy || !text.trim()"
          data-discussion-send
        >
          {{ t('discussion.send') }}
        </button>
      </div>
      <p class="gosidian-discussion__note" data-discussion-commands>
        {{ t('discussion.commands') }}
      </p>
      <p v-if="you" class="gosidian-discussion__note">
        {{ t('discussion.you', { name: you.name, level: levelName(you.level) }) }}
      </p>
    </form>
  </section>
</template>

<style scoped>
.gosidian-discussion {
  margin: 1.25em 0;
  padding: 0.75rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.375rem;
  background: rgb(var(--color-surface));
}
.gosidian-discussion__head,
.gosidian-discussion__title,
.gosidian-discussion__tools,
.gosidian-discussion__meta,
.gosidian-discussion__actions,
.gosidian-discussion__mentions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.375rem;
}
.gosidian-discussion__head {
  justify-content: space-between;
}
.gosidian-discussion__status,
.gosidian-discussion__role,
.gosidian-discussion__high {
  padding: 0 0.375rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 999px;
  font-size: 0.75rem;
}
.gosidian-discussion__status[data-status='paused'],
.gosidian-discussion__high {
  border-color: rgb(var(--color-accent));
}
.gosidian-discussion__who {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem;
  margin: 0.5rem 0;
}
.gosidian-discussion__messages {
  margin: 0.5rem 0;
  padding: 0;
  list-style: none;
  max-height: 32rem;
  overflow-y: auto;
}
.gosidian-discussion__message {
  padding: 0.375rem 0.5rem;
  border-left: 3px solid rgb(var(--color-border));
  margin-bottom: 0.375rem;
}
.gosidian-discussion__message.is-system {
  border-left-color: rgb(var(--color-text-muted));
  font-style: italic;
}
.is-listening {
  color: rgb(var(--color-accent));
}
.gosidian-discussion__message.is-person {
  border-left-color: rgb(var(--color-accent));
}
.gosidian-discussion__meta small,
.gosidian-discussion__meta time,
.gosidian-discussion__note,
.gosidian-discussion__re {
  font-size: 0.75rem;
  color: rgb(var(--color-text-muted));
}
.gosidian-discussion__by {
  max-width: 12rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gosidian-discussion__text {
  margin: 0.125rem 0 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
/* A message's Markdown, compact: a line break of its text stays one. */
.gosidian-discussion__text.is-markdown {
  white-space: normal;
}
.is-markdown :deep(:is(p, li)) {
  white-space: pre-line;
}
.is-markdown :deep(:is(p, ul, ol, pre, blockquote, table, h1, h2, h3, h4, h5, h6)) {
  margin: 0.25rem 0;
}
.is-markdown :deep(:is(h1, h2, h3, h4, h5, h6)) {
  font-size: 1em;
  font-weight: 600;
}
.is-markdown :deep(ul) {
  list-style: disc;
  padding-left: 1.25rem;
}
.is-markdown :deep(ol) {
  list-style: decimal;
  padding-left: 1.25rem;
}
.is-markdown :deep(a) {
  color: rgb(var(--color-accent));
  text-decoration: underline;
}
.is-markdown :deep(code) {
  font-family: ui-monospace, monospace;
  font-size: 0.875em;
}
.is-markdown :deep(pre) {
  overflow-x: auto;
  padding: 0.5rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
}
.is-markdown :deep(blockquote) {
  padding-left: 0.5rem;
  border-left: 3px solid rgb(var(--color-border));
}
.is-markdown :deep(img) {
  max-width: 100%;
}
.gosidian-discussion__note,
.gosidian-discussion__re {
  margin: 0.25rem 0;
}
.gosidian-discussion__input {
  width: 100%;
  padding: 0.375rem 0.5rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
  background: rgb(var(--color-bg));
  color: rgb(var(--color-text));
  font: inherit;
}
.gosidian-discussion__actions {
  justify-content: flex-end;
  margin-top: 0.25rem;
}
.gosidian-discussion__mentions {
  margin-right: auto;
}
.gosidian-discussion__priority {
  font-size: 0.75rem;
  color: rgb(var(--color-text-muted));
}
.gosidian-discussion__priority select {
  height: 26px;
  padding: 0 0.25rem;
  font-size: 0.75rem;
  margin-left: 0.25rem;
  background: rgb(var(--color-bg));
  color: rgb(var(--color-text));
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
}
.gosidian-discussion__button {
  height: 26px;
  padding: 0 0.5rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
  background: rgb(var(--color-surface));
  color: rgb(var(--color-text-muted));
  font-size: 0.75rem;
  line-height: 1;
}
.gosidian-discussion__button.is-primary {
  color: rgb(var(--color-text));
  border-color: rgb(var(--color-accent));
}
.gosidian-discussion__button:hover,
.gosidian-discussion__button:focus-visible {
  color: rgb(var(--color-text));
  border-color: rgb(var(--color-accent));
}
.gosidian-discussion__button:disabled {
  opacity: 0.5;
}
.gosidian-discussion__link {
  padding: 0;
  border: 0;
  background: none;
  color: rgb(var(--color-accent));
  font-size: 0.75rem;
  text-decoration: underline;
}
</style>
