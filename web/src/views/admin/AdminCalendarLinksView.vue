<script setup lang="ts">
/**
 * AdminCalendarLinksView — the calendar links of the instance (IMP-240,
 * F3): which note, whose, since when. The admin revokes any; the apps that
 * read a link revoked see the calendar no more. The words are the
 * calendar's catalogue.
 */
import { useI18n } from 'vue-i18n'
import { inject, onMounted, ref } from 'vue'
import { useWindowsStore, type OpenSpec } from 'plancia'
import { adminCalendarLinks, revokeCalendarLink, type AdminCalendarLink } from '@/api/calendarLinks'
import { errorText } from '@/api/errors'
import { confirmAction } from '@/composables/useConfirm'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { planciaKey, base } from '@/composables/planciaKey'
import ScrollRegion from '@/components/primitives/ScrollRegion.vue'
import DateTime from '@/components/primitives/DateTime.vue'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'

const { t } = useI18n()
const { ready } = useExtraCatalog('calendar')
const store = useWindowsStore()
const openWindow = inject<(spec: OpenSpec) => string>('openWindow', (s) => store.open(s))

const enabled = ref(true)
const links = ref<AdminCalendarLink[]>([])
const loaded = ref(false)
const error = ref<string | null>(null)

async function load() {
  error.value = null
  try {
    const got = await adminCalendarLinks()
    enabled.value = got.enabled
    links.value = got.feeds
    loaded.value = true
  } catch (e) {
    error.value = errorText(e, t, t('calendar.links_failed'))
  }
}

async function revoke(l: AdminCalendarLink) {
  if (!(await confirmAction(t('calendar.link_revoke_confirm'), { confirmLabel: t('calendar.link_revoke_yes') }))) return
  try {
    await revokeCalendarLink(l.id)
    await load()
  } catch (e) {
    error.value = errorText(e, t, t('calendar.link_failed'))
  }
}

function openNote(path: string) {
  openWindow({ type: 'note', key: planciaKey('note', path), title: base(path), props: { path } })
}

onMounted(load)
</script>

<template>
  <template v-if="ready">
    <ErrorMessage v-if="error" :text="error" class="mb-3" />
    <p v-if="!loaded && !error" class="text-text-muted">{{ t('calendar.loading') }}</p>
    <template v-else-if="loaded">
      <p v-if="!enabled" class="mb-3 text-sm text-text-muted" data-calendar-links-off>{{ t('calendar.links_off') }}</p>
      <p v-if="!links.length" class="text-sm text-text-muted">{{ t('calendar.links_none') }}</p>
      <ScrollRegion v-else :label="t('calendar.links_tab')">
        <table class="w-full text-sm" data-calendar-links>
          <thead class="text-text-muted text-xs [&_th]:font-medium">
            <tr>
              <th class="text-left py-2 px-3">{{ t('calendar.links_note') }}</th>
              <th class="text-left py-2 px-3">{{ t('calendar.links_account') }}</th>
              <th class="text-left py-2 px-3">{{ t('calendar.links_created') }}</th>
              <th class="py-2 px-3"><span class="sr-only">{{ t('calendar.link_revoke') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="l in links" :key="l.id" class="border-t border-border">
              <td class="py-2 px-3">
                <button type="button" class="text-left font-mono text-xs hover:underline" @click="openNote(l.path)">{{ l.path }}</button>
              </td>
              <td class="py-2 px-3">{{ l.username || l.user_id }}</td>
              <td class="py-2 px-3 text-xs whitespace-nowrap"><DateTime :value="l.created" /></td>
              <td class="py-2 px-3 text-right">
                <button
                  type="button"
                  class="rounded border border-border px-2 py-0.5 text-xs hover:bg-surface-hover"
                  :data-calendar-link-revoke="l.id"
                  @click="revoke(l)"
                >
                  {{ t('calendar.link_revoke') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </ScrollRegion>
    </template>
  </template>
</template>
