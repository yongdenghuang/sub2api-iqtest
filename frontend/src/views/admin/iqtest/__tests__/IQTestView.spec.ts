import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import iqtestAPI, { type IQCheckConfig, type IQPlan } from '@/api/admin/iqtest'
import IQTestView from '../IQTestView.vue'

const route = vi.hoisted(() => ({ query: { tab: 'plans' } }))
vi.mock('vue-router', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-router')>(), useRoute: () => route, useRouter: () => ({}) }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAll: async () => [] } } }))
vi.mock('@/api/admin/iqtest', () => ({ default: {
  defaults: async () => ({ default_model: 'auto', candy_prompt: 'Candy question' }),
  listPlans: vi.fn(), updatePlan: vi.fn(), createPlan: vi.fn(), runPlan: vi.fn(), listStates: vi.fn()
} }))

async function render(checks?: IQCheckConfig[]) {
  vi.mocked(iqtestAPI.listPlans).mockResolvedValue(checks ? [{
    id: 8, name: 'Existing', enabled: true, checks, schedule_type: 'interval', interval_minutes: 60,
    scope_type: 'accounts', account_ids: [21]
  } as IQPlan] : [])
  const wrapper = mount(IQTestView, { global: { stubs: {
    AppLayout: { template: '<div><slot /></div>' },
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
    ConfirmDialog: true, Pagination: true, IQResultListDialog: true
  } } })
  await flushPromises()
  return wrapper
}

describe('candy-only IQ plans', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    route.query.tab = 'plans'
  })

  it('creates a scheduled plan with exactly one candy check', async () => {
    const wrapper = await render()
    await wrapper.findAll('button').find(b => b.text() === 'iqtest.plan.create')!.trigger('click')
    const form = wrapper.get('form')
    expect(form.findAll('textarea')).toHaveLength(1)
    expect(form.get('textarea').attributes('placeholder')).toBe('Candy question')
    expect(form.text()).not.toContain('iqtest.kind.pelican_svg')
    await form.get('input[required]').setValue('Hourly')
    await form.get('input[type=checkbox]').setValue(true)
    await form.trigger('submit')
    expect(iqtestAPI.createPlan).toHaveBeenCalledWith(expect.objectContaining({
      enabled: true, name: 'Hourly', checks: [{ kind: 'candy', model: 'auto', candy_mode: 'anywhere' }]
    }))
    wrapper.unmount()
  })

  it('preserves candy settings and scope when editing a legacy mixed plan', async () => {
    const candy: IQCheckConfig = { kind: 'candy', prompt: 'Question', candy_mode: 'final', model: 'custom', max_tokens: 321, timeout_seconds: 45 }
    const wrapper = await render([{ kind: 'pelican_svg', prompt: 'Draw' }, candy])
    expect(wrapper.get('tbody').text()).not.toContain('iqtest.kind.pelican_svg')
    await wrapper.findAll('button').find(b => b.text() === 'common.edit')!.trigger('click')
    expect(wrapper.findAll('textarea')).toHaveLength(1)
    expect(wrapper.get('textarea').element.value).toBe(candy.prompt)
    await wrapper.get('form').trigger('submit')
    expect(iqtestAPI.updatePlan).toHaveBeenCalledWith(8, expect.objectContaining({
      enabled: true, interval_minutes: 60, account_ids: [21], checks: [candy]
    }))
    wrapper.unmount()
  })

  it.each([
    { format: 'empty', checks: [] },
    { format: 'SVG-only', checks: [{ kind: 'pelican_svg' as const, prompt: 'Draw' }] }
  ])(
    'prevents running a retired $format plan and leaves scheduling off on conversion', async ({ checks }) => {
      const wrapper = await render(checks)
      const run = wrapper.findAll('button').find(b => b.text() === 'iqtest.plan.runNow')!
      expect(run.attributes('disabled')).toBeDefined()
      await run.trigger('click')
      expect(iqtestAPI.runPlan).not.toHaveBeenCalled()
      await wrapper.findAll('button').find(b => b.text() === 'common.edit')!.trigger('click')
      await wrapper.get('form').trigger('submit')
      expect(iqtestAPI.updatePlan).toHaveBeenCalledWith(8, expect.objectContaining({
        enabled: false, checks: [{ kind: 'candy', model: 'auto', candy_mode: 'anywhere' }]
      }))
      wrapper.unmount()
    }
  )

  it('defaults to candy states but still lets admins inspect SVG history', async () => {
    route.query.tab = 'flagged'
    vi.mocked(iqtestAPI.listStates).mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    const wrapper = await render()
    expect(iqtestAPI.listStates).toHaveBeenCalledWith(1, 20, { flagged: false, kind: 'candy' })
    await wrapper.get('select').setValue('pelican_svg')
    expect(iqtestAPI.listStates).toHaveBeenLastCalledWith(1, 20, { flagged: false, kind: 'pelican_svg' })
    wrapper.unmount()
  })
})
