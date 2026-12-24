<script setup lang="ts">
/**
 * AppReferences — the references of an app's project, a page of the app
 * over its own (docs/plugins.md), in a frame that runs nothing. It takes
 * the focus as it opens; who opened it takes it back on close.
 */
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ url: string }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
const src = computed(() => new URL('about', props.url).href)
const closeButton = ref<HTMLElement | null>(null)
onMounted(() => closeButton.value?.focus())
</script>

<template>
  <div
    class="absolute inset-0 z-10 flex flex-col gap-3 bg-surface p-4"
    role="dialog"
    aria-modal="true"
    :aria-label="t('plugin_app.references')"
    data-app-about
    @keydown.esc.prevent="$emit('close')"
  >
    <div class="flex items-center gap-2">
      <h2 class="text-sm font-semibold">
        {{ t('plugin_app.references') }}
      </h2>
      <span class="flex-1" />
      <button
        ref="closeButton"
        type="button"
        class="rounded border border-border px-2 py-1 text-sm hover:bg-surface-hover"
        data-about-close
        @click="$emit('close')"
      >
        {{ t('common.dismiss') }}
      </button>
    </div>
    <iframe
      :src="src"
      :title="t('plugin_app.references')"
      sandbox="allow-popups allow-popups-to-escape-sandbox"
      class="min-h-0 w-full flex-1 border-0"
    />
  </div>
</template>
