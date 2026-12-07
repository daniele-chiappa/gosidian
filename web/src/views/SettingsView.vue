<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useWindowsStore } from 'plancia'
import { planciaKey } from '@/composables/planciaKey'
import { getSettings, updateSettings, type Settings, type UpdateSettings } from '@/api/settings'
import { listPlugins } from '@/api/pipelines'
import PasswordChange from '@/components/domain/PasswordChange.vue'
import { useAuthStore } from '@/stores/auth'
import { useUIStore, type LocaleCode, type ThemePreset } from '@/stores/ui'
import TotpEnroll from '@/components/domain/TotpEnroll.vue'
import MyTokens from '@/components/domain/MyTokens.vue'
import RecoveryCodes from '@/components/domain/RecoveryCodes.vue'
import { disenrollTOTP, regenerateRecoveryCodes } from '@/api/totp'
import { errorText } from '@/api/errors'
import ErrorMessage from '@/components/primitives/ErrorMessage.vue'
import { visibilityHelp, visibilityLabel } from '@/api/access'

const auth = useAuthStore()
const ui = useUIStore()
const { t } = useI18n()

// The settings in tabs (IMP-257), as the admin's: the `section` window prop
// opens one, and the tab chosen goes to the window's address and title.
// Projects is the owner's alone, and so is the tab of each plugin with
// settings of its own (plugin:<name>), which the list of the plugins names.
const props = defineProps<{ section?: string }>()
const pluginTabs = ref<string[]>([])
const tabs = computed(() => [
  'account',
  'appearance',
  ...(auth.isOwner ? ['projects'] : []),
  'server',
  ...pluginTabs.value.map((name) => `plugin:${name}`),
])
const isPluginTab = (key: string) => key.startsWith('plugin:')
// A plugin's tab named by the address opens before the list is in.
const active = ref(
  props.section && (tabs.value.includes(props.section) || (auth.isOwner && isPluginTab(props.section)))
    ? props.section
    : 'account',
)
const tabLabel = (key: string) => (isPluginTab(key) ? key.slice('plugin:'.length) : t(`settings_view.tab.${key}`))
const PluginSettingsTab = defineAsyncComponent(() => import('@/components/domain/PluginSettingsTab.vue'))
async function loadPluginTabs() {
  if (!auth.isOwner) return
  try {
    pluginTabs.value = (await listPlugins()).filter((p) => p.settings).map((p) => p.name)
  } catch {
    // Without the pipelines there are no plugins: no tab.
  }
}
const windows = useWindowsStore()
function select(key: string) {
  active.value = key
  const w = windows.windows.find((x) => x.type === 'settings' && x.key === planciaKey('settings'))
  if (!w) return
  windows.identify(w.id, w.key, { section: key })
  windows.setTitle(w.id, `${t('nav.settings')} · ${tabLabel(key)}`)
}

// The account's own password (IMP-063); an LDAP account's is the directory's.
const isLdap = computed(() => auth.user?.auth_source === 'ldap')
const passwordNotice = ref<string | null>(null)
function onPasswordChanged() {
  passwordNotice.value = t('password.changed')
}

const totpError = ref<string | null>(null)
function onTotpEnrolled(codeCount: number) {
  auth.setEnrolled(true)
  auth.setRecoveryCodesRemaining(codeCount)
}
// Removing the second factor asks for the password (IMP-088): a stolen
// session alone must not take it away.
const disableOpen = ref(false)
const disablePassword = ref('')
async function disableTotp() {
  if (!disablePassword.value) return
  totpError.value = null
  try {
    await disenrollTOTP(disablePassword.value)
    auth.setEnrolled(false)
    disableOpen.value = false
  } catch (e) {
    totpError.value = errorText(e, t, t('settings_view.totp_disable_failed'))
  } finally {
    disablePassword.value = ''
  }
}

// Recovery-code regeneration: gated on a current TOTP (the session alone must
// not be able to mint itself a lasting second factor); the fresh set is shown
// once through RecoveryCodes, then the counter is refreshed.
const regenOpen = ref(false)
const regenCode = ref('')
const regenBusy = ref(false)
const regenCodes = ref<string[]>([])
async function regenerate() {
  if (!regenCode.value.trim() || regenBusy.value) return
  regenBusy.value = true
  totpError.value = null
  try {
    const codes = await regenerateRecoveryCodes(regenCode.value.trim())
    regenCodes.value = codes
    auth.setRecoveryCodesRemaining(codes.length)
    regenOpen.value = false
    regenCode.value = ''
  } catch (e) {
    totpError.value = errorText(e, t, t('settings_view.regen_failed'))
  } finally {
    regenBusy.value = false
  }
}
function cancelRegen() {
  regenOpen.value = false
  regenCode.value = ''
}

interface PresetOption { value: ThemePreset; label: string; tone: 'dark' | 'light' }
const presetOptions: PresetOption[] = [
  { value: 'catppuccin-mocha', label: 'Catppuccin Mocha', tone: 'dark' },
  { value: 'tokyo-night', label: 'Tokyo Night', tone: 'dark' },
  { value: 'catppuccin-latte', label: 'Catppuccin Latte', tone: 'light' },
  { value: 'solarized-light', label: 'Solarized Light', tone: 'light' },
  { value: 'custom', label: 'Custom (Mocha)', tone: 'dark' },
]
interface LocaleOption { value: LocaleCode; label: string }
const localeOptions: LocaleOption[] = [
  { value: 'it', label: 'Italiano' },
  { value: 'en', label: 'English' },
  { value: 'es', label: 'Español' },
  { value: 'fr', label: 'Français' },
  { value: 'de', label: 'Deutsch' },
]
// The selector offers only the languages the operator enables (IMP-148).
const enabledLocaleOptions = computed(() =>
  localeOptions.filter((l) => ui.enabledLocales.includes(l.value)),
)
const data = ref<Settings | null>(null)
const draft = reactive<{
  git: {
    enabled: boolean
    remote: string
    branch: string
    debounce_ms: number
    max_wait_ms: number
    push: boolean
    token_env: string
  }
  trash: { enabled: boolean; retention_ms: number }
  i18n: { default_lang: string; enabled_langs: string[] }
  totp_mode: string
  default_visibility: string
  personal_projects: boolean
}>({
  git: { enabled: false, remote: '', branch: '', debounce_ms: 30000, max_wait_ms: 0, push: false, token_env: '' },
  trash: { enabled: false, retention_ms: 0 },
  i18n: { default_lang: 'en', enabled_langs: [] },
  totp_mode: 'off',
  default_visibility: 'private',
  personal_projects: true,
})
// The default is picked among the languages ticked below; the current one
// stays listed even when it is not (an environment variable may set it).
const defaultLangOptions = computed(() =>
  localeOptions.filter(
    (l) => draft.i18n.enabled_langs.includes(l.value) || l.value === draft.i18n.default_lang,
  ),
)
const loading = ref(false)
const saving = ref(false)
const message = ref<string | null>(null)
// A save refused: the form's beside Save, a toggle's where the form
// starts. In `error`, the loading's, it took the form's place, with what
// was typed in it, and nothing was left to put right.
const saveError = ref<string | null>(null)
const toggleError = ref<string | null>(null)
const error = ref<string | null>(null)

// Settings a GOSIDIAN_* environment variable sets: shown with their effective
// value but read-only, and left out of the save (the env would win anyway).
const envOverrides = computed(() => data.value?.env_overrides ?? [])
function fromEnv(key: string): boolean {
  return envOverrides.value.includes(key)
}
function withoutEnvFields<T extends object>(body: T): T {
  for (const key of envOverrides.value) {
    const parts = key.split('.')
    const last = parts.pop()
    let node = body as Record<string, unknown> | undefined
    for (const p of parts) node = node?.[p] as Record<string, unknown> | undefined
    if (node && last) delete node[last]
  }
  return body
}

function hydrate(s: Settings) {
  data.value = s
  draft.git = {
    enabled: s.git.enabled,
    remote: s.git.remote,
    branch: s.git.branch,
    debounce_ms: s.git.debounce_ms,
    max_wait_ms: s.git.max_wait_ms ?? 0,
    push: s.git.push,
    token_env: s.git.token_env,
  }
  draft.trash = { enabled: s.trash.enabled, retention_ms: s.trash.retention_ms }
  draft.i18n = {
    default_lang: s.i18n.default_lang,
    enabled_langs: [...(s.i18n.enabled_langs ?? [])],
  }
  draft.totp_mode = s.totp_mode ?? 'off'
  draft.default_visibility = s.default_visibility || 'private'
  draft.personal_projects = s.personal_projects ?? true
}

async function load() {
  loading.value = true
  error.value = null
  try {
    hydrate(await getSettings())
  } catch (e) {
    error.value = errorText(e, t, t('settings_view.load_failed'))
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  saveError.value = null
  message.value = null
  try {
    const result = await updateSettings(withoutEnvFields({
      git: { ...draft.git },
      trash: { ...draft.trash },
      i18n: {
        default_lang: draft.i18n.default_lang,
        enabled_langs: [...draft.i18n.enabled_langs],
      },
      totp_mode: draft.totp_mode,
      default_visibility: draft.default_visibility,
      personal_projects: draft.personal_projects,
    }))
    hydrate(result)
    message.value = t('settings_view.saved')
    // The languages apply at once: the selector above follows them.
    await ui.refreshLocales()
  } catch (e) {
    saveError.value = errorText(e, t, t('note.save_failed'))
  } finally {
    saving.value = false
  }
}

// The owner controls that save on change send their own field alone
// (BUG-109): the whole draft carried the form's half-made edits below, or,
// before the settings had loaded, its placeholders (git and trash off,
// retention 0, no languages), and the server saved them. The form's
// fields keep what is typed in them. While a save is on its way they are
// disabled: its reply would put back the value they replace.
type OwnerToggle = Pick<UpdateSettings, 'totp_mode' | 'default_visibility' | 'personal_projects'>
async function saveToggle(patch: OwnerToggle) {
  if (!data.value || saving.value) return
  saving.value = true
  toggleError.value = null
  message.value = null
  try {
    data.value = await updateSettings(withoutEnvFields(patch))
    message.value = t('settings_view.saved')
  } catch (e) {
    toggleError.value = errorText(e, t, t('note.save_failed'))
    // The control shows the saved value again, not the one refused.
    const s = data.value
    if (s && 'totp_mode' in patch) draft.totp_mode = s.totp_mode ?? 'off'
    if (s && 'default_visibility' in patch) draft.default_visibility = s.default_visibility || 'private'
    if (s && 'personal_projects' in patch) draft.personal_projects = s.personal_projects ?? true
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  void load()
  void loadPluginTabs()
})
</script>

<template>
  <div class="p-8 max-w-3xl mx-auto">
    <!-- The window's title bar shows the name: the heading is for screen readers. -->
    <h1
      class="sr-only"
      tabindex="-1"
      data-window-heading
    >
      {{ t('settings_view.title') }}
    </h1>
    <nav
      class="flex flex-wrap gap-1 mb-6 border-b border-border text-sm"
      data-settings-tabs
    >
      <button
        v-for="key in tabs"
        :key="key"
        type="button"
        :data-section="key"
        class="px-3 py-2 -mb-px border-b-2"
        :class="active === key ? 'border-accent text-accent' : 'border-transparent hover:text-text'"
        :aria-current="active === key ? 'page' : undefined"
        @click="select(key)"
      >
        {{ tabLabel(key) }}
      </button>
    </nav>
    <!-- The tab's name, shown on its button, for screen readers. -->
    <h2 class="sr-only">
      {{ tabLabel(active) }}
    </h2>

    <template v-if="active === 'account'">
      <fieldset
        v-if="!auth.isAnonymous"
        class="rounded border border-border bg-surface p-4 space-y-3 mb-6"
        data-password-section
      >
        <legend class="px-2 text-sm font-semibold">
          {{ t('password.section') }}
        </legend>
        <p v-if="isLdap" class="text-sm text-text-muted">
          {{ t('password.ldap') }}
        </p>
        <template v-else>
          <PasswordChange @done="onPasswordChanged" />
          <p v-if="passwordNotice" class="text-sm text-success">
            {{ passwordNotice }}
          </p>
        </template>
      </fieldset>

      <fieldset class="rounded border border-border bg-surface p-4 space-y-3 mb-6">
        <legend class="px-2 text-sm font-semibold">{{ t('settings_view.totp') }}</legend>
        <label v-if="auth.isOwner && data" class="block text-sm">
          <span class="text-text-muted">{{ t('settings_view.totp_policy') }}</span>
          <select
            v-model="draft.totp_mode"
            :disabled="saving || fromEnv('totp_mode')"
            class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
            @change="saveToggle({ totp_mode: draft.totp_mode })"
          >
            <option value="off">{{ t('settings_view.totp_off') }}</option>
            <option value="optional">{{ t('settings_view.totp_optional') }}</option>
            <option value="required">{{ t('settings_view.totp_required') }}</option>
          </select>
          <span class="text-xs text-text-muted">{{ t('settings_view.totp_per_user') }}</span>
        </label>
        <hr v-if="auth.isOwner && data" class="border-border" />
        <template v-if="auth.user?.totp_enrolled">
          <p class="text-sm text-success">{{ t('settings_view.totp_on') }}</p>
          <p class="text-sm text-text-muted">
            {{ t('settings_view.recovery_left') }}
            <span class="font-medium text-text">{{ auth.user?.recovery_codes_remaining ?? 0 }}</span>
            <span v-if="(auth.user?.recovery_codes_remaining ?? 0) <= 2" class="text-warning">
              — {{ t('settings_view.recovery_low') }}
            </span>
          </p>
          <p v-if="auth.user?.recovery_codes_older" class="text-sm text-warning" data-testid="recovery-older">
            {{ t('settings_view.recovery_older') }}
          </p>
          <RecoveryCodes v-if="regenCodes.length" :codes="regenCodes" @done="regenCodes = []" />
          <template v-else>
            <button
              v-if="!regenOpen"
              type="button"
              class="h-control rounded border border-border px-3 text-sm hover:bg-surface-hover"
              @click="regenOpen = true"
            >{{ t('settings_view.regen_open') }}</button>
            <div v-else class="space-y-2">
              <p class="text-xs text-text-muted">
                {{ t('settings_view.regen_hint') }}
              </p>
              <div class="flex gap-2">
                <input
                  v-model.trim="regenCode"
                  inputmode="numeric"
                  autocomplete="one-time-code"
                  placeholder="123 456"
                  :aria-label="t('totp.code_label')"
                  class="h-control py-0 w-40 rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
                  @keyup.enter="regenerate"
                />
                <button
                  type="button"
                  :disabled="regenBusy || !regenCode"
                  class="h-control rounded bg-accent text-accent-fg px-3 text-sm hover:bg-accent-hover disabled:opacity-60"
                  @click="regenerate"
                >{{ t('settings_view.regen') }}</button>
                <button
                  type="button"
                  class="h-control rounded border border-border px-3 text-sm hover:bg-surface-hover"
                  @click="cancelRegen"
                >{{ t('common.cancel') }}</button>
              </div>
            </div>
          </template>
          <button
            v-if="!disableOpen"
            type="button"
            class="h-control rounded border border-border px-3 text-sm hover:bg-surface-hover"
            @click="disableOpen = true"
          >{{ t('settings_view.totp_disable_open') }}</button>
          <div v-else class="flex flex-wrap items-end gap-2" data-totp-disable>
            <label class="block text-sm">
              <span class="text-text-muted">{{ t('password.confirm_action') }}</span>
              <input
                v-model="disablePassword"
                type="password"
                autocomplete="current-password"
                class="h-control py-0 mt-1 w-56 rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
                @keyup.enter="disableTotp"
              />
            </label>
            <button
              type="button"
              :disabled="!disablePassword"
              class="h-control rounded bg-danger text-bg px-3 text-sm disabled:opacity-60"
              @click="disableTotp"
            >{{ t('settings_view.totp_disable') }}</button>
            <button
              type="button"
              class="h-control rounded border border-border px-3 text-sm hover:bg-surface-hover"
              @click="disableOpen = false; disablePassword = ''"
            >{{ t('common.cancel') }}</button>
          </div>
          <ErrorMessage v-if="totpError" :text="totpError" class="text-sm" />
        </template>
        <TotpEnroll v-else @done="onTotpEnrolled" />
      </fieldset>

      <fieldset v-if="!auth.isOwner && !auth.isAnonymous" class="rounded border border-border bg-surface p-4 space-y-3 mb-6">
        <legend class="px-2 text-sm font-semibold">{{ t('settings_view.my_tokens') }}</legend>
        <MyTokens />
      </fieldset>
    </template>

    <template v-else-if="active === 'appearance'">
      <fieldset class="rounded border border-border bg-surface p-4 space-y-3 mb-6">
        <legend class="px-2 text-sm font-semibold">{{ t('settings_view.appearance') }}</legend>
        <label class="block text-sm">
          <span class="text-text-muted">{{ t('settings_view.theme') }}</span>
          <select
            :value="ui.preset"
            class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            @change="ui.setPreset(($event.target as HTMLSelectElement).value as ThemePreset)"
          >
            <option v-for="p in presetOptions" :key="p.value" :value="p.value">
              {{ p.label }} ({{ p.tone }})
            </option>
          </select>
        </label>
        <label class="block text-sm">
          <span class="text-text-muted">{{ t('settings_view.language') }}</span>
          <select
            :value="ui.locale"
            class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            @change="ui.setLocale(($event.target as HTMLSelectElement).value as LocaleCode)"
          >
            <option v-for="l in enabledLocaleOptions" :key="l.value" :value="l.value">
              {{ l.label }}
            </option>
          </select>
        </label>
        <p class="text-xs text-text-muted">
          {{ t('settings_view.appearance_hint') }}
        </p>
      </fieldset>
    </template>

    <template v-else-if="active === 'projects'">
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
      <fieldset v-else-if="auth.isOwner && data" class="rounded border border-border bg-surface p-4 space-y-3 mb-6">
        <legend class="px-2 text-sm font-semibold">{{ t('settings_view.project_access') }}</legend>
        <label class="block text-sm">
          <span class="text-text-muted">{{ t('settings_view.default_visibility') }}</span>
          <select
            v-model="draft.default_visibility"
            :disabled="saving"
            class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3 focus:outline-none focus:ring-2 focus:ring-focus"
            @change="saveToggle({ default_visibility: draft.default_visibility })"
          >
            <option value="private">{{ visibilityLabel('private') }}</option>
            <option value="internal">{{ visibilityLabel('internal') }}</option>
            <option value="public">{{ visibilityLabel('public') }}</option>
          </select>
          <span class="mt-1 block text-xs text-text-muted">{{ visibilityHelp(draft.default_visibility) }}</span>
          <span class="text-xs text-text-muted">
            {{ t('settings_view.default_visibility_hint') }}
          </span>
        </label>
        <label class="flex items-start gap-2 text-sm">
          <input
            v-model="draft.personal_projects"
            type="checkbox"
            :disabled="saving"
            class="mt-1"
            @change="saveToggle({ personal_projects: draft.personal_projects })"
          />
          <span>
            <span class="block">{{ t('settings_view.personal') }}</span>
            <span class="text-xs text-text-muted">
              {{ t('settings_view.personal_hint') }}
            </span>
          </span>
        </label>
      </fieldset>
    </template>

    <ErrorMessage
      v-if="toggleError && (active === 'account' || active === 'projects')"
      :text="toggleError"
    />

    <PluginSettingsTab
      v-if="isPluginTab(active)"
      :key="active"
      :plugin="active.slice('plugin:'.length)"
    />

    <template v-if="active === 'server'">
      <p
        v-if="!auth.isOwner"
        class="text-sm text-text-muted mb-6"
      >
        {{ t('settings_view.read_only') }}
      </p>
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
      <form
        v-else-if="data"
        class="space-y-8"
        @submit.prevent="save"
      >
        <p v-if="envOverrides.length" class="text-sm text-text-muted">
          {{ t('settings_view.env_overrides') }}
          <code class="font-mono text-xs">{{ envOverrides.join(', ') }}</code>.
        </p>
        <fieldset class="rounded border border-border bg-surface p-4 space-y-3">
          <legend class="px-2 text-sm font-semibold">{{ t('settings_view.git') }}</legend>
          <label class="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              :disabled="!auth.isOwner || fromEnv('git.enabled')"
              v-model="draft.git.enabled"
            />
            <span>{{ t('settings_view.enabled') }}</span>
          </label>
          <label class="block text-sm">
            <span class="text-text-muted">{{ t('settings_view.remote') }}</span>
            <input
              v-model.trim="draft.git.remote"
              :disabled="!auth.isOwner || fromEnv('git.remote')"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block text-sm">
              <span class="text-text-muted">{{ t('settings_view.branch') }}</span>
              <input
                v-model.trim="draft.git.branch"
                :disabled="!auth.isOwner || fromEnv('git.branch')"
                class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
              />
            </label>
            <label class="block text-sm">
              <span class="text-text-muted">{{ t('settings_view.debounce') }}</span>
              <input
                v-model.number="draft.git.debounce_ms"
                :disabled="!auth.isOwner || fromEnv('git.debounce_ms')"
                type="number"
                min="1000"
                class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
              />
            </label>
            <label class="block text-sm">
              <span class="text-text-muted">{{ t('settings_view.max_wait') }}</span>
              <input
                v-model.number="draft.git.max_wait_ms"
                :disabled="!auth.isOwner || fromEnv('git.max_wait_ms')"
                type="number"
                min="0"
                class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
              />
            </label>
          </div>
          <label class="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              :disabled="!auth.isOwner || fromEnv('git.push')"
              v-model="draft.git.push"
            />
            <span>{{ t('settings_view.push') }}</span>
          </label>
          <label class="block text-sm">
            <span class="text-text-muted">{{ t('settings_view.token_env') }}</span>
            <input
              v-model.trim="draft.git.token_env"
              :disabled="!auth.isOwner || fromEnv('git.token_env')"
              placeholder="GITEA_TOKEN"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3 font-mono"
            />
          </label>
        </fieldset>

        <fieldset class="rounded border border-border bg-surface p-4 space-y-3">
          <legend class="px-2 text-sm font-semibold">{{ t('trash.title') }}</legend>
          <label class="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              :disabled="!auth.isOwner || fromEnv('trash.enabled')"
              v-model="draft.trash.enabled"
            />
            <span>{{ t('settings_view.trash_enabled') }}</span>
          </label>
          <label class="block text-sm">
            <span class="text-text-muted">{{ t('settings_view.retention') }}</span>
            <input
              v-model.number="draft.trash.retention_ms"
              :disabled="!auth.isOwner || fromEnv('trash.retention_ms')"
              type="number"
              min="0"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            />
          </label>
        </fieldset>

        <fieldset class="rounded border border-border bg-surface p-4 space-y-3">
          <legend class="px-2 text-sm font-semibold">{{ t('settings_view.languages') }}</legend>
          <div class="text-sm">
            <span class="text-text-muted">{{ t('settings_view.languages_offered') }}</span>
            <div class="mt-1 flex flex-wrap gap-x-4 gap-y-1">
              <label v-for="l in localeOptions" :key="l.value" class="inline-flex items-center gap-2">
                <input
                  v-model="draft.i18n.enabled_langs"
                  type="checkbox"
                  :value="l.value"
                  :disabled="!auth.isOwner || fromEnv('i18n.enabled_langs')"
                />
                {{ l.label }}
              </label>
            </div>
          </div>
          <label class="block text-sm">
            <span class="text-text-muted">{{ t('settings_view.default_language') }}</span>
            <select
              v-model="draft.i18n.default_lang"
              :disabled="!auth.isOwner || fromEnv('i18n.default_lang')"
              class="h-control py-0 mt-1 w-full rounded bg-bg-elevated border border-border-input px-3"
            >
              <option v-for="l in defaultLangOptions" :key="l.value" :value="l.value">
                {{ l.label }}
              </option>
            </select>
          </label>
          <p class="text-xs text-text-muted">
            {{ t('settings_view.default_language_hint') }}
          </p>
        </fieldset>

        <div class="flex items-center gap-3">
          <button
            type="submit"
            :disabled="!auth.isOwner || saving"
            class="h-control px-4 rounded bg-accent text-accent-fg hover:bg-accent-hover disabled:opacity-50"
          >{{ saving ? t('note.saving') : t('common.save') }}</button>
          <p v-if="message" class="text-sm text-success">{{ message }}</p>
        </div>
        <ErrorMessage
          v-if="saveError"
          :text="saveError"
        />
      </form>
    </template>
  </div>
</template>
