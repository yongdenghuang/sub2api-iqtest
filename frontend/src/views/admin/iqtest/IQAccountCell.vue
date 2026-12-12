<template>
  <!-- IQ-test results of one account, shown as a column of the official account list. -->
  <div class="flex flex-col gap-1">
    <span v-if="!candyState" class="text-xs text-gray-400">{{ t('iqtest.column.none') }}</span>
    <button
      v-else
      type="button"
      class="flex items-center gap-1.5 rounded px-1 py-0.5 text-left text-xs hover:bg-gray-100 dark:hover:bg-dark-700"
      :title="tooltip(candyState)"
      @click="openHistory(candyState)"
    >
      <span class="w-8 shrink-0 text-gray-500 dark:text-gray-400">{{ t('iqtest.kindShort.candy') }}</span>
      <span class="badge" :class="accountStateClass(candyState)">{{ accountStateLabel(candyState) }}</span>
      <span v-if="candyState.consecutive_fails > 0 && candyState.last_outcome === 'quality_fail'" class="text-red-600 dark:text-red-400">×{{ candyState.consecutive_fails }}</span>
      <span class="inline-flex gap-0.5">
        <span
          v-for="(ok, i) in (candyState.recent || []).slice(-RECENT)"
          :key="i"
          class="inline-block h-2 w-2 rounded-sm"
          :class="ok ? 'bg-green-500' : 'bg-red-500'"
        ></span>
      </span>
    </button>
  </div>

  <IQResultListDialog :show="showList" :title="listTitle" :items="listItems" :loading="listLoading" @close="closeHistory" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatIQDateTime as formatDateTime } from './time'
import iqtestAPI from '@/api/admin/iqtest'
import type { IQResult, IQStateRow } from '@/api/admin/iqtest'
import IQResultListDialog from './IQResultListDialog.vue'
import { accountStateClass, useIQLabels } from './labels'

const props = defineProps<{ states?: IQStateRow[] }>()
const candyState = computed(() => props.states?.find(state => state.kind === 'candy'))

const RECENT = 6
const { t } = useI18n()
const appStore = useAppStore()
const { outcomeLabel, reasonLabel, accountStateLabel } = useIQLabels()

function tooltip(s: IQStateRow) {
  const parts = [`${t('iqtest.column.last')}: ${outcomeLabel(s.last_outcome)}`]
  if (s.last_reason) parts.push(reasonLabel(s.last_reason))
  parts.push(`${formatDateTime(s.updated_at)} ${t('iqtest.result.timezone')}`)
  return `${t(`iqtest.kind.${s.kind}`)} · ${parts.join(' · ')}`
}

const showList = ref(false)
const listTitle = ref('')
const listItems = ref<IQResult[]>([])
const listLoading = ref(false)

let historyRequest = 0

function closeHistory() {
  historyRequest++
  showList.value = false
}
onBeforeUnmount(closeHistory)

async function openHistory(s: IQStateRow) {
  const request = ++historyRequest
  listTitle.value = `${s.account_name} #${s.account_id} · ${t(`iqtest.kind.${s.kind}`)}`
  listItems.value = []
  showList.value = true
  listLoading.value = true
  try {
    const items = await iqtestAPI.listAccountResults(s.account_id, 'candy', 100)
    if (request === historyRequest) listItems.value = items
  } catch (e) {
    if (request === historyRequest) appStore.showError(extractApiErrorMessage(e, t('iqtest.common.loadFailed')))
  } finally {
    if (request === historyRequest) listLoading.value = false
  }
}
</script>
