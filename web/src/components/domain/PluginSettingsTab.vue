<script setup lang="ts">
/** PluginSettingsTab — a plugin's own settings (IMP-257): the form drawn
 *  from the schema of the plugin's accepted manifest, in the reader's
 *  language when the plugin gives it, and the plugin's state beside it,
 *  read only, with the accept command when the manifest waits for it. A
 *  secret is typed and saved, never shown again; Save sends the fields
 *  changed alone. */
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  getPluginSettings,
  savePluginSettings,
  testPluginSettings,
  type PluginSettings,
  type PluginSettingsField,
} from '@/api/pluginSettings'
import { errorText } from '@/api/errors'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'

const props = defineProps<{ plugin: string }>()
const { t, locale } = useI18n()

const data = ref<PluginSettings | null>(null)
const draft = reactive<Record<string, unknown>>({})
const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const error = ref<string | null>(null)
const saveError = ref<string | null>(null)
const message = ref<string | null>(null)
const testResult = ref<{ ok: boolean; message?: string } | null>(null)

const fields = computed(() => Object.entries(data.value?.schema.properties ?? {}))
const label = (name: string, f: PluginSettingsField) => f.titles?.[locale.value] ?? f.title ?? name
const help = (f: PluginSettingsField) => f.descriptions?.[locale.value] ?? f.description ?? ''
const isNumber = (f: PluginSettingsField) => f.type === 'number' || f.type === 'integer'
const empty = (f: PluginSettingsField) => (f.type === 'boolean' ? false : '')
const waitsForAccept = computed(() => data.value?.status === 'unaccepted' || data.value?.status === 'changed')

function hydrate(s: PluginSettings) {
  data.value = s
  for (const [name, f] of Object.entries(s.schema.properties)) {
    draft[name] = f.writeOnly ? '' : (s.values[name] ?? empty(f))
  }
}

// What Save sends: a secret typed, a field whose value differs from the
// saved one; an emptied number is no value.
const changed = computed(() => {
  const out: Record<string, unknown> = {}
  const saved = data.value?.values ?? {}
  for (const [name, f] of fields.value) {
    const v = draft[name]
    if (f.writeOnly) {
      if (typeof v === 'string' && v !== '') out[name] = v
    } else if (isNumber(f)) {
      if (v !== '' && v !== null && v !== undefined && Number(v) !== saved[name]) out[name] = Number(v)
    } else if (v !== (saved[name] ?? empty(f))) {
      out[name] = v
    }
  }
  return out
})

async function load() {
  loading.value = true
  error.value = null
  try {
    hydrate(await getPluginSettings(props.plugin))
  } catch (e) {
    error.value = errorText(e, t, t('settings_view.plugin.load_failed'))
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value || !Object.keys(changed.value).length) return
  saving.value = true
  saveError.value = null
  message.value = null
  testResult.value = null
  try {
    hydrate(await savePluginSettings(props.plugin, changed.value))
    message.value = t('settings_view.saved')
  } catch (e) {
    saveError.value = errorText(e, t, t('note.save_failed'))
  } finally {
    saving.value = false
  }
}

async function check() {
  testing.value = true
  testResult.value = null
  saveError.value = null
  try {
    testResult.value = await testPluginSettings(props.plugin)
  } catch (e) {
    testResult.value = { ok: false, message: errorText(e, t, t('settings_view.plugin.load_failed')) }
  } finally {
    testing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div data-plugin-settings>
    <p
      v-if="loading"
      class="text-text-muted"
    >
      {{ t('common.loading') }}
    </p>
    <ErrorMessage
      v-else-if="error"
      :text="error"
    />
    <template v-else-if="data">
      <fieldset
        class="rounded border border-border bg-surface p-4 space-y-2 mb-6 text-sm"
        data-plugin-state
      >
        <legend class="px-2 text-sm font-semibold">
          {{ t('settings_view.plugin.state') }}
        </legend>
        <p>
          <span class="font-mono">{{ data.plugin }} {{ data.version }}</span>
          · {{ t(`runs.plugin_state.${data.status}`) }}
        </p>
        <p class="text-text-muted">
          {{ t('settings_view.plugin.exposed') }}:
          {{ data.exposed_in.length ? data.exposed_in.join(', ') : t('settings_view.plugin.exposed_none') }}
        </p>
        <p
          v-if="waitsForAccept"
          class="text-xs text-text-muted"
        >
          {{ t('runs.plugin_accept') }}
          <code class="font-mono">gosidian plugin accept {{ data.plugin }} {{ data.state.sha ?? '<sha>' }}</code>
        </p>
      </fieldset>

      <form
        class="rounded border border-border bg-surface p-4 space-y-3"
        data-plugin-form
        @submit.prevent="save"
      >
        <p class="text-xs text-text-muted">
          {{ t('settings_view.plugin.intro') }}
        </p>
        <template
          v-for="[name, f] in fields"
          :key="name"
        >
          <label
            v-if="f.type === 'boolean'"
            class="flex items-start gap-2 text-sm"
          >
            <input
              v-model="draft[name]"
              type="checkbox"
              class="mt-1"
              :data-field="name"
            >
            <span>
              <span class="block">{{ label(name, f) }}</span>
              <span
                v-if="help(f)"
                class="text-xs text-text-muted"
              >{{ help(f) }}</span>
            </span>
          </label>
          <label
            v-else
            class="block text-sm"
          >
            <span class="text-text-muted">{{ label(name, f) }}</span>
            <select
              v-if="f.enum"
              v-model="draft[name]"
              :data-field="name"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            >
              <option
                v-for="o in f.enum"
                :key="o"
                :value="o"
              >
                {{ o || '—' }}
              </option>
            </select>
            <input
              v-else-if="f.writeOnly"
              v-model="draft[name]"
              type="password"
              autocomplete="new-password"
              :placeholder="data.secrets[name]?.set ? t('settings_view.plugin.secret_keep') : ''"
              :data-field="name"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3 font-mono"
            >
            <input
              v-else-if="isNumber(f)"
              v-model="draft[name]"
              type="number"
              :min="f.minimum"
              :max="f.maximum"
              :step="f.type === 'integer' ? 1 : 'any'"
              :data-field="name"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            >
            <input
              v-else
              v-model.trim="draft[name]"
              :data-field="name"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            >
            <span
              v-if="f.writeOnly"
              class="block text-xs"
              :class="data.secrets[name]?.set ? 'text-success' : 'text-text-muted'"
              :data-secret="name"
            >
              {{ data.secrets[name]?.set ? t('settings_view.plugin.secret_set') : t('settings_view.plugin.secret_unset') }}
            </span>
            <span
              v-if="help(f)"
              class="block text-xs text-text-muted"
            >{{ help(f) }}</span>
          </label>
        </template>
        <div class="flex flex-wrap items-center gap-3">
          <button
            type="submit"
            :disabled="saving || !Object.keys(changed).length"
            class="h-control px-4 rounded bg-accent text-accent-fg hover:bg-accent-hover disabled:opacity-50"
          >
            {{ saving ? t('note.saving') : t('common.save') }}
          </button>
          <button
            v-if="data.test"
            type="button"
            :disabled="testing"
            class="h-control px-4 rounded border border-border hover:bg-surface-hover disabled:opacity-50"
            data-plugin-test
            @click="check"
          >
            {{ t('settings_view.plugin.test') }}
          </button>
          <p
            v-if="message"
            class="text-sm text-success"
          >
            {{ message }}
          </p>
        </div>
        <ErrorMessage
          v-if="saveError"
          :text="saveError"
        />
        <p
          v-if="testResult"
          class="text-sm"
          :class="testResult.ok ? 'text-success' : 'text-danger'"
          data-plugin-test-result
        >
          {{ testResult.ok ? t('settings_view.plugin.test_ok') : t('settings_view.plugin.test_failed', { message: testResult.message ?? '' }) }}
        </p>
      </form>
    </template>
  </div>
</template>
