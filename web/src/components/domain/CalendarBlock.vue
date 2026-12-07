<script lang="ts">
import type { Component } from 'vue'

// The chunk of plancia-calendar, asked for once for all the blocks of a
// page, and asked again after a failure, by the next block shown.
let chunk: Promise<Component> | null = null
function loadCalendarView(): Promise<Component> {
  chunk ??= import('./calendarView')
    .then((m) => m.CalendarView as Component)
    .catch((e: unknown) => {
      chunk = null
      throw e
    })
  return chunk
}
</script>

<script setup lang="ts">
/**
 * CalendarBlock — a ```calendar block of a note, drawn (IMP-240, F2).
 * plancia-calendar reads its YAML and shows its month, week, day or list;
 * the times come from the server (POST /api/v1/calendar), which alone
 * works the rules out. An event's note comes back as `link`, which
 * MarkdownPreview opens as a note window or a tab. «Edit» (for who may
 * change the note) opens the calendar window, «Code» shows the YAML as
 * written. The calendar loads on first use; when it cannot load, the
 * block shows its code.
 */
import { defineAsyncComponent, h, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { calendarTimes, forCalendar } from '@/api/calendar'
import { useCalendarLabels } from './calendarLabels'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import type { CalendarLoad, CalendarRange, CalendarTime } from 'plancia-calendar'

// editable: the reader may change the note the block is written in;
// notePath: that note, this to the calendar's sources.
const props = defineProps<{ source: string; editable?: boolean; notePath?: string }>()
// row: the note of a row a source brings, clicked.
const emit = defineEmits<{ link: [target: string]; edit: []; row: [path: string] }>()
const { t } = useI18n()
const { labels, where } = useCalendarLabels()
// The calendar's words come with it, out of the first load.
const { ready } = useExtraCatalog('calendar')

const showCode = ref(false)
const failed = ref(false)
// The zone the server read the calendar in: its own, or the instance's.
const zone = ref<string | undefined>(undefined)

const CalendarView = defineAsyncComponent({
  loader: loadCalendarView,
  loadingComponent: {
    render: () => h('p', { class: 'gosidian-calendar__status' }, t('calendar.opening')),
  },
  delay: 150,
  onError(_err, _retry, fail) {
    failed.value = true
    fail()
  },
})

async function load(range: CalendarRange): Promise<CalendarLoad> {
  const got = await calendarTimes(props.source, range.from, range.to, props.notePath)
  zone.value = got.timezone || undefined
  return { times: forCalendar(got.times), problems: got.problems, truncated: got.truncated }
}
</script>

<template>
  <div class="gosidian-calendar not-prose" data-calendar>
    <template v-if="ready">
      <div class="gosidian-calendar__tools">
        <button
          v-if="editable && !failed"
          type="button"
          class="gosidian-calendar__button"
          data-calendar-edit
          @click="emit('edit')"
        >
          {{ t('calendar.edit') }}
        </button>
        <button
          v-if="!failed"
          type="button"
          class="gosidian-calendar__button"
          :aria-pressed="showCode"
          data-calendar-code
          @click="showCode = !showCode"
        >
          {{ t('calendar.show_code') }}
        </button>
      </div>
      <template v-if="showCode || failed">
        <pre class="gosidian-calendar__code"><code>{{ source }}</code></pre>
        <p v-if="failed" class="gosidian-calendar__status" role="alert">
          {{ t('calendar.load_failed') }}
        </p>
      </template>
      <CalendarView
        v-else
        :model-value="source"
        :load="load"
        readonly
        :labels="labels"
        :locale="where.locale"
        :first-day="where.firstDay"
        :hour12="where.hour12"
        :timezone="zone"
        @link="(l: { target: string }) => emit('link', l.target)"
        @open-row="(r: { time: CalendarTime }) => r.time.row && emit('row', r.time.row)"
      />
    </template>
  </div>
</template>

<style scoped>
.gosidian-calendar {
  position: relative;
  margin: 1.25em 0;
}
.gosidian-calendar__tools {
  display: flex;
  justify-content: flex-end;
  gap: 0.25rem;
  margin-bottom: 0.25rem;
}
.gosidian-calendar__button {
  height: 26px;
  padding: 0 0.5rem;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.25rem;
  background: rgb(var(--color-surface));
  color: rgb(var(--color-text-muted));
  font-size: 0.75rem;
  line-height: 1;
}
.gosidian-calendar__button:hover,
.gosidian-calendar__button:focus-visible,
.gosidian-calendar__button[aria-pressed='true'] {
  color: rgb(var(--color-text));
  border-color: rgb(var(--color-accent));
}
.gosidian-calendar__code {
  margin: 0;
  padding: 0.75rem;
  overflow: auto;
  border: 1px solid rgb(var(--color-border));
  border-radius: 0.375rem;
  background: rgb(var(--color-bg-elevated));
  font-family: ui-monospace, monospace;
  font-size: 0.8125rem;
  white-space: pre;
}
.gosidian-calendar__status {
  margin: 0.25rem 0;
  font-size: 0.75rem;
  color: rgb(var(--color-text-muted));
}
</style>
