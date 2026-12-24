<script setup lang="ts">
/**
 * CardFields — the fields a card of a board shows, each with its name. A
 * component of its own: dragging a card draws the board again at each
 * column it crosses, and the fields of its cards do not change by that.
 */
import type { ViewColumn, ViewRow } from '@/api/preview'
import { cellValue } from './cellValue'
import FieldValueView from './FieldValue.vue'
import { useFieldNames } from './fieldNames'

defineProps<{ row: ViewRow; columns: ViewColumn[] }>()
const { fieldName } = useFieldNames()
</script>

<template>
  <dl class="m-0 mt-1 text-xs">
    <template v-for="c in columns" :key="c.name">
      <div v-if="cellValue(row, c)?.length" class="flex gap-1">
        <dt
          class="text-text-muted"
          :title="c.name"
        >
          {{ fieldName(c) }}:
        </dt>
        <dd class="m-0">
          <FieldValueView
            :value="cellValue(row, c)"
            :links="row.links?.[c.name]"
            :column="c"
          />
        </dd>
      </div>
    </template>
  </dl>
</template>
