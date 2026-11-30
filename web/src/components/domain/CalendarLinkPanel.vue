<script setup lang="ts">
/**
 * CalendarLinkPanel — the account's calendar link of a note (IMP-240, F3):
 * an address a calendar app subscribes to, which gives the note's
 * calendars as .ics, read only. The address shows once, when it is made:
 * the server keeps a hash of it. A new link takes the place of the old
 * one; revoked, the apps that read it see the calendar no more.
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { linkAddresses, makeCalendarLink, revokeCalendarLink, type CalendarLink } from '@/api/calendarLinks'
import { errorText } from '@/api/errors'
import { confirmAction } from '@/composables/useConfirm'
import DateTime from '@/components/primitives/DateTime.vue'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'

const props = defineProps<{ path: string; link: CalendarLink | null }>()
const emit = defineEmits<{ change: [CalendarLink | null] }>()

const { t } = useI18n()
const busy = ref(false)
const error = ref<string | null>(null)
const copied = ref(false)
const revoked = ref(false)
const urlInput = ref<HTMLInputElement | null>(null)
const addresses = computed(() => (props.link?.url ? linkAddresses(props.link.url) : null))

async function make() {
  busy.value = true
  error.value = null
  revoked.value = false
  try {
    emit('change', await makeCalendarLink(props.path))
  } catch (e) {
    error.value = errorText(e, t, t('calendar.link_failed'))
  } finally {
    busy.value = false
  }
}

async function revoke() {
  const link = props.link
  if (!link || !(await confirmAction(t('calendar.link_revoke_confirm'), { confirmLabel: t('calendar.link_revoke_yes') }))) return
  busy.value = true
  error.value = null
  try {
    await revokeCalendarLink(link.id)
    revoked.value = true
    emit('change', null)
  } catch (e) {
    error.value = errorText(e, t, t('calendar.link_failed'))
  } finally {
    busy.value = false
  }
}

/** The address on the clipboard; where the browser keeps it closed (http), selected to copy by hand. */
async function copy() {
  if (!addresses.value) return
  try {
    await navigator.clipboard.writeText(addresses.value.https)
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    urlInput.value?.select()
  }
}
</script>

<template>
  <section
    class="flex flex-col gap-2 rounded border border-border p-3 text-sm"
    :aria-label="t('calendar.link')"
    data-calendar-link-panel
  >
    <p class="text-text-muted">{{ t('calendar.link_intro') }}</p>
    <template v-if="addresses">
      <p>{{ t('calendar.link_new') }}</p>
      <div class="flex flex-wrap items-center gap-2">
        <input
          ref="urlInput"
          readonly
          class="min-w-0 flex-1 rounded border border-border-input bg-bg-elevated px-2 py-1 font-mono text-xs focus:outline-none focus:ring-2 focus:ring-focus"
          :value="addresses.https"
          :aria-label="t('calendar.link')"
          data-calendar-link-url
          @focus="urlInput?.select()"
        />
        <button type="button" class="rounded border border-border px-2 py-1 hover:bg-surface-hover" @click="copy">
          {{ copied ? t('calendar.link_copied') : t('calendar.link_copy') }}
        </button>
        <a
          class="rounded border border-border px-2 py-1 hover:bg-surface-hover"
          :href="addresses.webcal"
          data-calendar-link-webcal
        >{{ t('calendar.link_open_app') }}</a>
      </div>
    </template>
    <i18n-t v-else-if="link" keypath="calendar.link_have" tag="p" scope="global">
      <template #date><DateTime :value="link.created" /></template>
    </i18n-t>
    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="rounded bg-accent px-3 py-1 text-accent-fg disabled:opacity-50"
        :disabled="busy"
        data-calendar-link-create
        @click="make"
      >
        {{ link ? t('calendar.link_renew') : t('calendar.link_create') }}
      </button>
      <span v-if="link" class="text-xs text-text-muted">{{ t('calendar.link_renew_note') }}</span>
      <button
        v-if="link"
        type="button"
        class="rounded border border-border px-2 py-1 hover:bg-surface-hover disabled:opacity-50"
        :disabled="busy"
        data-calendar-link-revoke
        @click="revoke"
      >
        {{ t('calendar.link_revoke') }}
      </button>
    </div>
    <p v-if="revoked" role="status" class="text-xs text-text-muted">{{ t('calendar.link_revoked') }}</p>
    <ErrorMessage v-if="error" :text="error" />
  </section>
</template>
