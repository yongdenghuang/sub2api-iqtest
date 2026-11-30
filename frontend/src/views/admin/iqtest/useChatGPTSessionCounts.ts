import { ref, watch } from 'vue'
import { adminAPI } from '@/api/admin'
import type { ChatGPTSessionsBrief } from '@/api/admin/accounts'

type Row = { id: number; platform?: string; type?: string; parent_account_id?: number | null }

// 只有 OpenAI OAuth 主账号有 ChatGPT 登录设备（影子账号共用主账号的登录）
export const hasChatGPTSessions = (r: Row) => r.platform === 'openai' && r.type === 'oauth' && r.parent_account_id == null

// The account list is replaced on every small local update; refetch for the
// same accounts only after this long (the server caches each account 10 minutes).
const MIN_REFETCH_MS = 60_000
const CHUNK = 200

/** 账号列表「设备」一列：当前页 OpenAI OAuth 账号的登录设备数。查不到的账号只显示问号。 */
export function useChatGPTSessionCounts(rows: () => Row[], enabled: () => boolean, refreshToken: () => number = () => 0) {
  const byAccount = ref<Record<number, ChatGPTSessionsBrief>>({})
  let seq = 0
  let lastKey = ''
  let lastAt = 0

  async function load(ids: number[]) {
    const mine = ++seq
    const next: Record<number, ChatGPTSessionsBrief> = {}
    for (let i = 0; i < ids.length; i += CHUNK) {
      const got = await adminAPI.accounts.getChatGPTSessionsSummary(ids.slice(i, i + CHUNK))
      for (const [id, v] of Object.entries(got)) next[Number(id)] = v
    }
    if (mine === seq) byAccount.value = next
  }

  watch(
    () => [rows(), enabled(), refreshToken()] as const,
    ([list, on, token], previous) => {
      const ids = on ? list.filter(hasChatGPTSessions).map((r) => r.id) : []
      if (!ids.length) {
        seq++
        lastKey = ''
        byAccount.value = {}
        return
      }
      const key = ids.join(',')
      if (token === previous?.[2] && key === lastKey && Date.now() - lastAt < MIN_REFETCH_MS) return
      lastKey = key
      lastAt = Date.now()
      load(ids).catch(() => {})
    },
    { immediate: true }
  )

  return byAccount
}
