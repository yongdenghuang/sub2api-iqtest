<template>
  <BaseDialog :show="show" :title="t('iqtest.sessions.title', { name: account?.name || '' })" width="wide" @close="emit('close')">
    <p class="mb-3 text-xs text-gray-500 dark:text-gray-400">{{ t('iqtest.sessions.hint') }}</p>
    <div class="mb-3 flex items-center gap-3">
      <p v-if="data" class="flex-1 text-sm" :class="oddCount ? 'text-red-600 dark:text-red-400' : 'text-gray-600 dark:text-gray-300'">
        {{ t('iqtest.sessions.summary', { n: devices.length }) }}{{ usual ? t('iqtest.sessions.usual', { place: usual }) : '' }}{{ oddCount ? t('iqtest.sessions.odd', { n: oddCount }) : '' }}
      </p>
      <span v-else class="flex-1"></span>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
        {{ loading ? t('iqtest.sessions.loading') : t('iqtest.sessions.refresh') }}
      </button>
    </div>
    <p v-if="error" role="alert" class="mb-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <ul v-if="data" class="space-y-2">
      <li
        v-for="d in devices"
        :key="d.session_id || d.session_id_tail"
        class="flex items-center gap-3 rounded-lg border px-3 py-2"
        :class="isOdd(d) ? 'border-red-300 bg-red-50 dark:border-red-800 dark:bg-red-950/30' : 'border-gray-200 dark:border-dark-600'"
      >
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-1.5">
            <b class="text-sm">{{ d.display_name || t('iqtest.sessions.unknown') }}</b>
            <span
              v-for="c in d.clients"
              :key="c"
              class="rounded-full px-2 py-0.5 text-xs"
              :class="/codex/i.test(c) ? 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300' : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'"
            >{{ c }}</span>
          </div>
          <div class="truncate text-xs" :class="isOdd(d) ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
            {{ [d.description, placeOf(d)].filter(Boolean).join(' · ') }}
          </div>
        </div>
        <div class="shrink-0 text-right text-xs text-gray-500 dark:text-gray-400">
          <div>{{ t('iqtest.sessions.lastSeen', { ago: ago(d.last_signed_in_at) }) }}</div>
          <div v-if="d.created_at">{{ t('iqtest.sessions.firstSeen', { date: new Date(d.created_at * 1000).toLocaleDateString() }) }}</div>
        </div>
        <span v-if="d.is_current_device" class="shrink-0 rounded-full bg-gray-100 px-2 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300" :title="t('iqtest.sessions.currentHint')">
          {{ t('iqtest.sessions.current') }}
        </span>
        <button
          v-else
          type="button"
          class="btn btn-danger btn-sm shrink-0"
          :disabled="revoking === d.session_id"
          @click="pending = d"
        >{{ revoking === d.session_id ? t('iqtest.sessions.loggingOut') : t('iqtest.sessions.logout') }}</button>
      </li>
      <li v-if="!devices.length" class="py-4 text-center text-sm text-gray-500">{{ t('iqtest.sessions.empty') }}</li>
    </ul>
    <p v-else-if="loading" class="py-6 text-center text-sm text-gray-500" role="status">{{ t('iqtest.sessions.loading') }}</p>
    <ConfirmDialog
      :show="pending !== null"
      :title="t('iqtest.sessions.confirmTitle')"
      :message="t('iqtest.sessions.confirmMessage', { where: pending ? describe(pending) : '' })"
      :confirm-text="t('iqtest.sessions.logout')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="confirmRevoke"
      @cancel="pending = null"
    />
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { adminAPI } from '@/api/admin'
import type { ChatGPTSessionDevice, ChatGPTSessions } from '@/api/admin/accounts'
import type { Account } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'

const props = defineProps<{ show: boolean; account: Account | null }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const appStore = useAppStore()
const data = ref<ChatGPTSessions | null>(null)
const loading = ref(false)
const error = ref('')
const pending = ref<ChatGPTSessionDevice | null>(null)
const revoking = ref('')

const devices = computed(() => data.value?.devices ?? [])
const placeOf = (d: ChatGPTSessionDevice) => [d.city, d.region, d.country].filter(Boolean).join(', ')
// 最常见的登录地点当作常用地点，其他地点标红
const usual = computed(() => {
  const freq = new Map<string, number>()
  for (const d of devices.value) {
    const p = placeOf(d)
    if (p) freq.set(p, (freq.get(p) ?? 0) + 1)
  }
  let best = ''
  let n = 0
  for (const [p, c] of freq) if (c > n) { best = p; n = c }
  return best
})
const isOdd = (d: ChatGPTSessionDevice) => !!placeOf(d) && placeOf(d) !== usual.value
const oddCount = computed(() => devices.value.filter(isOdd).length)
const describe = (d: ChatGPTSessionDevice) => [d.display_name, d.clients.join(', '), placeOf(d)].filter(Boolean).join(' · ')

function ago(sec: number) {
  if (!sec) return '—'
  const d = Math.max(0, Date.now() / 1000 - sec)
  if (d < 3600) return t('iqtest.sessions.minutes', { n: Math.max(1, Math.round(d / 60)) })
  if (d < 86400) return t('iqtest.sessions.hours', { n: Math.round(d / 3600) })
  return t('iqtest.sessions.days', { n: Math.round(d / 86400) })
}

async function load() {
  if (!props.account) return
  loading.value = true
  error.value = ''
  try {
    data.value = await adminAPI.accounts.getChatGPTSessions(props.account.id)
  } catch (e) {
    error.value = extractApiErrorMessage(e)
  } finally {
    loading.value = false
  }
}

async function confirmRevoke() {
  const d = pending.value
  pending.value = null
  if (!d || !props.account) return
  revoking.value = d.session_id
  try {
    data.value = await adminAPI.accounts.revokeChatGPTSession(props.account.id, d.session_id)
    appStore.showSuccess(t('iqtest.sessions.done'))
  } catch (e) {
    appStore.showError(extractApiErrorMessage(e))
  } finally {
    revoking.value = ''
  }
}

watch(() => [props.show, props.account?.id], ([show]) => {
  if (show) { data.value = null; load() }
})
</script>
