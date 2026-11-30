<script setup lang="ts">
/**
 * CalendarImportReport — what an .ics import did (IMP-240, F3): the events
 * added and those the calendar had, what stayed out and what came in
 * otherwise, each with how many events and the first of them. The events
 * are in the window's calendar, not saved yet.
 */
import { useI18n } from 'vue-i18n'
import type { ImportNote, ImportResult } from '@/api/calendarLinks'

defineProps<{ report: ImportResult }>()
const emit = defineEmits<{ close: [] }>()
const { t, te } = useI18n()

/** A note in the reader's language, the server's English for a code it has no words for. */
function said(n: ImportNote): string {
  const key = `calendar.import_note.${n.code}`
  return te(key) ? t(key, { detail: n.detail ?? '' }) : n.message
}
</script>

<template>
  <section
    class="flex flex-col gap-1 rounded border border-border p-3 text-sm"
    role="status"
    data-calendar-import-report
  >
    <div class="flex items-start gap-2">
      <p class="flex-1">
        <span data-import-added>{{ t('calendar.import_added', { n: report.added }, report.added) }}</span>
        <template v-if="report.already">
          · <span data-import-already>{{ t('calendar.import_already', { n: report.already }, report.already) }}</span>
        </template>
      </p>
      <button type="button" class="rounded border border-border px-2 py-0.5 hover:bg-surface-hover" @click="emit('close')">
        {{ t('calendar.close') }}
      </button>
    </div>
    <template v-for="group in (['left_out', 'changed'] as const)" :key="group">
      <div v-if="report[group]?.length" :data-import-group="group">
        <p class="font-medium">{{ t(group === 'left_out' ? 'calendar.import_left_out' : 'calendar.import_changed') }}</p>
        <ul class="list-disc pl-5 text-text-muted">
          <li v-for="n in report[group]" :key="n.code + (n.detail ?? '')" :data-import-note="n.code">
            {{ said(n) }} — {{ t('calendar.import_events', { n: n.count }, n.count) }}<template v-if="n.events?.length">:
              {{ n.events.join(', ') }}</template>
          </li>
        </ul>
      </div>
    </template>
    <p v-if="report.added > 0" class="text-xs text-text-muted">{{ t('calendar.import_hint') }}</p>
  </section>
</template>
