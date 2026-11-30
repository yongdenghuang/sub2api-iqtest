<template>
  <span v-if="!supported" class="text-xs text-gray-400">—</span>
  <span v-else-if="!brief" class="text-xs text-gray-400">…</span>
  <button
    v-else
    type="button"
    class="inline-flex items-center gap-1 whitespace-nowrap rounded-full border px-2 py-0.5 text-xs"
    :class="brief.error
      ? 'border-gray-200 text-gray-400 dark:border-dark-600'
      : brief.odd
        ? 'border-red-300 bg-red-50 font-semibold text-red-600 dark:border-red-800 dark:bg-red-950/30 dark:text-red-400'
        : 'border-gray-200 text-gray-600 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700'"
    :title="brief.error || (brief.odd ? t('iqtest.sessions.cellOddHint', { n: brief.odd, place: brief.usual }) : t('iqtest.sessions.cellHint'))"
    @click="emit('open')"
  >
    <template v-if="brief.error">{{ t('iqtest.sessions.cellError') }}</template>
    <template v-else>{{ t('iqtest.sessions.cell', { n: brief.n }) }}<span v-if="brief.odd"> · {{ t('iqtest.sessions.cellOdd', { n: brief.odd }) }}</span></template>
  </button>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ChatGPTSessionsBrief } from '@/api/admin/accounts'

defineProps<{ supported: boolean; brief?: ChatGPTSessionsBrief }>()
const emit = defineEmits<{ open: [] }>()
const { t } = useI18n()
</script>
