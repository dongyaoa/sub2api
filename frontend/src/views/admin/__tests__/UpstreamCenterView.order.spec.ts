import { defineComponent } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UpstreamCenterView from '../UpstreamCenterView.vue'
import type { UpstreamOverview, UpstreamSupplier, UpstreamTarget } from '@/api/admin/upstreamCenter'

const mocks = vi.hoisted(() => ({ overview: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn(), showError: vi.fn(), syncBalance: vi.fn(), forceSync: vi.fn(), deleteSupplier: vi.fn(), deleteTarget: vi.fn(), purge: vi.fn() }))
vi.mock('@/api/admin/upstreamCenter', () => ({ upstreamCenterAPI: { overview: mocks.overview, syncBalance: mocks.syncBalance, forceSync: mocks.forceSync, deleteSupplier: mocks.deleteSupplier, deleteTarget: mocks.deleteTarget, purge: mocks.purge } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: mocks.showSuccess, showInfo: mocks.showInfo, showError: mocks.showError }) }))
vi.mock('vue-i18n', async importOriginal => {
  const original = await importOriginal<typeof import('vue-i18n')>()
  const { default: messages } = await import('@/i18n/locales/zh/upstreamCenter')
  return { ...original, useI18n: () => ({ t: (key: string, values: Record<string, unknown> = {}) => {
    const [, section, name] = key.split('.')
    if (section !== 'finance' && section !== 'totalFinance') return key
    const text = (messages.upstreamCenter[section] as Record<string, string>)[name!] || key
    return text.replace(/\{(\w+)\}/g, (placeholder, field) => String(values[field] ?? placeholder))
  } }) }
})
const supplierCard = defineComponent({ props: ['supplier', 'syncingIds', 'busyIds'], emits: ['order-groups', 'delete', 'intelligence', 'force-sync', 'sync'], template: '<article data-supplier><h2>{{ supplier.name }}</h2><button data-group-order @click="$emit(\'order-groups\',supplier)">groups</button></article>' })
const targetCard = defineComponent({ props: ['target'], template: '<article data-monitor>{{ target.name }}</article>' })
const orderDialog = defineComponent({ name: 'UpstreamOrderDialog', props: ['show','scope','supplierId','supplierName'], emits: ['close','saved'], template: '<div v-if="show" data-order-dialog><button data-cancel-order @click="$emit(\'close\')">cancel</button><button data-save-order @click="$emit(\'saved\')">save</button></div>' })
const target = (id: number, name: string) => ({ id, name, endpoint: 'https://example.com', provider: 'openai', models: ['model'], statistics: [] } as unknown as UpstreamTarget)
const supplier = (id: number, name: string) => ({ id, name, website: 'https://example.com', targets: [target(id*10,'Group A'),target(id*10+1,'Group B')] } as unknown as UpstreamSupplier)
const overview = (): UpstreamOverview => ({ suppliers: [supplier(1,'Alpha'),supplier(2,'Beta')], monitors: [target(3,'Monitor A'),target(4,'Monitor B')], summary: {} } as UpstreamOverview)
let wrapper: VueWrapper | undefined
function render() {
  wrapper = mount(UpstreamCenterView, { global: { stubs: {
    AppLayout: { template: '<div><slot /></div>' }, Icon: true, BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, EmptyState: true,
    IntelligenceMonitorPanel: true, UpstreamIntelligenceDialog: defineComponent({ name: 'UpstreamIntelligenceDialog', props: ['target', 'overview'], emits: ['close', 'changed', 'refreshOverview'], template: '<div data-gallery>{{ target.name }}</div>' }), UpstreamSupplierCard: supplierCard, UpstreamTargetCard: targetCard,
    UpstreamOrderDialog: orderDialog, UpstreamSupplierDialog: true, UpstreamTargetDialog: true, UpstreamDetailDialog: true, UpstreamStorageDialog: true,
  } } })
  return wrapper
}
beforeEach(() => { vi.resetAllMocks(); localStorage.removeItem('upstream-supplier-navigation-side'); localStorage.removeItem('upstream-supplier-navigation-visible'); vi.useFakeTimers({ toFake: ['setInterval','clearInterval'] }); vi.spyOn(document,'hidden','get').mockReturnValue(false); mocks.overview.mockResolvedValue(overview()) })
afterEach(() => { wrapper?.unmount(); wrapper=undefined; vi.useRealTimers(); vi.restoreAllMocks() })

describe('upstream center manual ordering', () => {
  it('reports incomplete daily usage sync and translates a subsequent statistics failure', async () => {
    mocks.syncBalance.mockResolvedValueOnce({ status: 'ok', error: 'newapi_usage_incomplete' })
    const view = render(); await flushPromises()
    view.findAllComponents(supplierCard)[0].vm.$emit('sync', 10); await flushPromises()
    expect(mocks.showSuccess).not.toHaveBeenCalled()
    expect(mocks.showInfo).toHaveBeenCalledWith('upstreamCenter.balanceSynced · upstreamCenter.newapi.errors.usageIncomplete')
    mocks.syncBalance.mockResolvedValueOnce({ status: 'error', error: 'upstream_dns_failed' })
    view.findAllComponents(supplierCard)[0].vm.$emit('sync', 10); await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith('upstreamCenter.syncErrors.dnsFailed')
  })
  it('forces New API usage sync once, refreshes finance and releases the busy state', async () => {
    const data = overview()
    const item = { ...data.suppliers[0].targets[0], newapi_user_id: 9, newapi_access_token_configured: true }
    data.suppliers[0].targets[0] = item
    mocks.overview.mockResolvedValue(data)
    let finish!: (value: unknown) => void
    mocks.forceSync.mockImplementation(() => new Promise(resolve => { finish = resolve }))
    const view = render(); await flushPromises()
    const card = view.findAllComponents(supplierCard)[0]
    card.vm.$emit('force-sync', item); card.vm.$emit('force-sync', item)
    await flushPromises()
    expect(mocks.forceSync).toHaveBeenCalledTimes(1)
    expect(mocks.forceSync).toHaveBeenCalledWith(item.id)
    expect(card.props('syncingIds').has(item.id)).toBe(true)
    expect(card.props('busyIds').has(item.id)).toBe(true)
    finish({ status: 'ok', usage_sync_status: 'synced', error: '' }); await flushPromises()
    expect(mocks.showSuccess).toHaveBeenCalledWith('upstreamCenter.newapi.forceSyncComplete')
    expect(mocks.overview).toHaveBeenCalledTimes(2)
    expect(card.props('syncingIds').has(item.id)).toBe(false)
    expect(card.props('busyIds').has(item.id)).toBe(false)
  })

  it.each([
    [{ status: 'ok', error: '' }, 'info', 'forceSyncPending'],
    [{ status: 'ok', usage_sync_status: 'pending', error: 'newapi_usage_incomplete' }, 'info', 'forceSyncPending'],
    [{ status: 'ok', usage_sync_status: 'synced', error: 'newapi_usage_incomplete' }, 'info', 'forceSyncPartial'],
    [{ status: 'error', usage_sync_status: 'failed', error: 'newapi_account_auth_failed' }, 'error', 'forceSyncFailed'],
  ])('does not report a successful usage sync for partial or failed data %#', async (snapshot, kind, message) => {
    const view = render(); await flushPromises()
    const card = view.findAllComponents(supplierCard)[0]
    const item = { ...supplier(1, 'Alpha').targets[0], newapi_user_id: 9, newapi_access_token_configured: true }
    mocks.forceSync.mockResolvedValue(snapshot)
    card.vm.$emit('force-sync', item); await flushPromises()
    expect(mocks.showSuccess).not.toHaveBeenCalled()
    expect(kind === 'info' ? mocks.showInfo : mocks.showError).toHaveBeenCalledWith(expect.stringContaining(`upstreamCenter.newapi.${message}`))
  })
  it('shows a numeric total without using legacy estimated cost or profit', async () => {
    const data = overview()
    data.summary = { revenue: 0, remote_used: null, business_cost: 999, profit: -0.007152, cost_source: 'estimated', currency: 'USD', request_count: 0 } as UpstreamOverview['summary']
    mocks.overview.mockResolvedValue(data)
    const view = render(); await flushPromises()
    const cards = view.findAll('section[aria-label="消费与利润"] > div')
    expect(cards).toHaveLength(4)
    expect(cards[1]!.text()).toContain('上游今日实际消费')
    expect(cards[1]!.findAll('p')[1].text()).toBe('$0.00')
    expect(cards[1]!.text()).toContain('已计入成本合计暂为 0')
    expect(cards[3]!.findAll('p')[1].text()).toBe('$0.00')
    expect(cards[3]!.text()).not.toContain('等待上游消费')
    expect(cards[3]!.text()).not.toContain('0.007152')
    expect(cards[3]!.text()).not.toContain('upstreamCenter.finance.')
    expect(view.text()).not.toContain('upstreamCenter.financeUnavailable')
    expect(view.text()).toContain('总利润 = 今日用户消费合计')
  })
  it('keeps the total visible during a stale upstream sync and updates it when costs catch up', async () => {
    const data = overview()
    data.summary = { revenue: 2451.88, remote_used: 1607.51, profit: null, remote_stale: true, cost_source: 'reported', currency: 'USD' } as UpstreamOverview['summary']
    mocks.overview.mockResolvedValue(data)
    const view = render(); await flushPromises()
    let cards = view.findAll('section[aria-label="消费与利润"] > div')
    expect(cards[1].findAll('p')[1].text()).toBe('$1,607.51')
    expect(cards[2].findAll('p')[1].text()).toBe('$2,451.88')
    expect(cards[3].findAll('p')[1].text()).toBe('$844.37')
    expect(cards[3].text()).toContain('按当天最近一次成功同步的消费计算')
    expect(cards[3].text()).not.toContain('等待上游消费')
    mocks.overview.mockResolvedValue({ ...data, summary: { ...data.summary, remote_used: 1700, profit: 751.88, remote_stale: false } })
    await view.get('[data-testid="upstream-refresh"]').trigger('click'); await flushPromises()
    cards = view.findAll('section[aria-label="消费与利润"] > div')
    expect(cards[1].findAll('p')[1].text()).toBe('$1,700.00')
    expect(cards[3].findAll('p')[1].text()).toBe('$751.88')
    expect(cards[3].text()).not.toContain('按当天最近一次成功同步的消费计算')
  })
  it.each([
    { name: 'some costs missing', summary: { revenue: 200, remote_used: 70, cost_partial: true, missing_key_count: 2 }, cost: '$70.00', profit: '$130.00', note: '暂未计入成本' },
    { name: 'all costs missing', summary: { revenue: 200, remote_used: null, cost_source: 'unknown', cost_partial: true, missing_key_count: 3 }, cost: '$0.00', profit: '$200.00', note: '已计入成本合计暂为 0' },
    { name: 'local income import pending', summary: { revenue: 70, remote_used: 20, history_sync_pending: 1 }, cost: '$20.00', profit: '$50.00', note: '本站今日消费仍在补齐' },
    { name: 'zero recorded usage', summary: { revenue: 0, remote_used: 0 }, cost: '$0.00', profit: '$0.00', note: '' },
    { name: 'negative total', summary: { revenue: 10, remote_used: 20 }, cost: '$20.00', profit: '-$10.00', note: '' },
  ])('shows the current difference for $name', async ({ summary, cost, profit, note }) => {
    const data = overview()
    data.summary = { cost_source: 'reported', currency: 'USD', profit: null, ...summary } as UpstreamOverview['summary']
    mocks.overview.mockResolvedValue(data)
    const view = render(); await flushPromises()
    const cards = view.findAll('section[aria-label="消费与利润"] > div')
    expect(cards[1].findAll('p')[1].text()).toBe(cost)
    expect(cards[3].findAll('p')[1].text()).toBe(profit)
    expect(cards[3].text()).not.toContain('等待上游消费')
    if (note) expect(cards[3].text()).toContain(note)
    if ('missing_key_count' in summary) expect(cards[3].text()).toContain(`${summary.missing_key_count} 个 Key`)
    if (summary.revenue < (summary.remote_used ?? 0)) expect(cards[3].findAll('p')[1].classes()).toContain('!text-rose-600')
  })
  it('opens a dedicated local group tab and retains its panel while other intelligence tabs are shown', async () => {
    const view = render(); await flushPromises()
    await view.get('#upstream-tab-local').trigger('click')
    const local = view.getComponent({ name: 'IntelligenceMonitorPanel' })
    expect(local.props('localOnly')).toBe(true)
    expect(local.props('active')).toBe(true)
    const element = local.element
    await view.get('#upstream-tab-intelligence').trigger('click')
    expect(local.props('active')).toBe(false)
    expect(view.findAllComponents({ name: 'IntelligenceMonitorPanel' })).toHaveLength(2)
    await view.get('#upstream-tab-local').trigger('click')
    expect(local.element).toBe(element)
    expect(local.props('active')).toBe(true)
  })
  it('opens only the selected group gallery lazily, keeps metadata fresh and unloads it on close or deletion', async () => {
    const view = render(); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
    const cards = view.findAllComponents(supplierCard)
    cards[0].vm.$emit('intelligence', supplier(1, 'Alpha').targets[1]); await flushPromises()
    let dialog = view.getComponent({ name: 'UpstreamIntelligenceDialog' })
    expect(dialog.props('target').id).toBe(11)
    const original = dialog.element
    const updated = overview(); updated.suppliers[0].targets[1].name = 'Updated group'
    mocks.overview.mockResolvedValue(updated)
    await vi.advanceTimersByTimeAsync(59_999)
    expect(mocks.overview).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1); await flushPromises()
    expect(view.getComponent({ name: 'UpstreamIntelligenceDialog' }).element).toBe(original)
    expect(dialog.props('target').name).toBe('Updated group')
    dialog.vm.$emit('close'); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
    cards[0].vm.$emit('intelligence', updated.suppliers[0].targets[1]); await flushPromises()
    dialog = view.getComponent({ name: 'UpstreamIntelligenceDialog' })
    dialog.vm.$emit('refreshOverview'); await flushPromises()
    expect(mocks.overview).toHaveBeenCalledTimes(3)
    updated.suppliers[0].targets = updated.suppliers[0].targets.slice(0, 1)
    mocks.overview.mockResolvedValue(updated)
    await vi.advanceTimersByTimeAsync(60_000); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(5000)
    expect(mocks.overview).toHaveBeenCalledTimes(5)
  })
  it('closes a group gallery on tab changes and refuses unsupported providers', async () => {
    const view = render(); await flushPromises()
    const card = view.findAllComponents(supplierCard)[0]
    card.vm.$emit('intelligence', { ...supplier(1, 'Alpha').targets[0], provider: 'gemini' }); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
    card.vm.$emit('intelligence', supplier(1, 'Alpha').targets[0]); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(true)
    await view.get('#upstream-tab-intelligence').trigger('click')
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
    await view.get('#upstream-tab-suppliers').trigger('click'); await flushPromises()
    expect(view.findComponent({ name: 'UpstreamIntelligenceDialog' }).exists()).toBe(false)
  })

  it('updates current monitor data after five seconds and lets manual refresh replace a slow request', async () => {
    const view = render(); await flushPromises()
    const updated = overview(); updated.suppliers[0].name = 'Updated supplier'
    mocks.overview.mockResolvedValue(updated)
    await vi.advanceTimersByTimeAsync(5000); await flushPromises()
    expect(view.findAll('[data-supplier] h2')[0].text()).toBe('Updated supplier')
    let resolveOld!: (value: UpstreamOverview) => void
    mocks.overview.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
    await view.get('[data-testid="upstream-refresh"]').trigger('click')
    const oldSignal = mocks.overview.mock.calls.at(-1)![1] as AbortSignal
    const newest = overview(); newest.suppliers[0].name = 'Latest supplier'
    mocks.overview.mockResolvedValue(newest)
    expect(view.get('[data-testid="upstream-refresh"]').attributes('disabled')).toBeUndefined()
    await view.get('[data-testid="upstream-refresh"]').trigger('click'); await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    resolveOld(updated); await flushPromises()
    expect(view.findAll('[data-supplier] h2')[0].text()).toBe('Latest supplier')
  })
  it('opens storage from every tab and refreshes retained intelligence panels after a storage change', async () => {
    const view = render(); await flushPromises()
    await view.get('#upstream-tab-intelligence').trigger('click')
    await view.get('[data-testid="upstream-storage"]').trigger('click')
    const storage = view.getComponent({ name: 'UpstreamStorageDialog' })
    expect(storage.props('show')).toBe(true)
    storage.vm.$emit('changed'); await flushPromises()
    expect(mocks.overview).toHaveBeenCalledTimes(2)
    expect(view.getComponent({ name: 'IntelligenceMonitorPanel' }).props('refreshKey')).toBe(1)
  })
  it.each(['archive', 'purge'] as const)('dispatches supplier %s through the explicit removal choice', async mode => {
    const view = render(); await flushPromises()
    view.findAllComponents(supplierCard)[0]!.vm.$emit('delete', supplier(1, 'Alpha'))
    await flushPromises()
    const removal = view.getComponent({ name: 'UpstreamDeleteDialog' })
    expect(removal.props('item')).toEqual({ kind: 'supplier', id: 1, name: 'Alpha' })
    removal.vm.$emit('confirm', mode); await flushPromises()
    if (mode === 'purge') { expect(mocks.purge).toHaveBeenCalledWith({ kind: 'supplier', id: 1, confirm_name: 'Alpha' }); expect(mocks.deleteSupplier).not.toHaveBeenCalled() }
    else { expect(mocks.deleteSupplier).toHaveBeenCalledWith(1); expect(mocks.purge).not.toHaveBeenCalled() }
  })
  it('keeps a failed permanent deletion open for review and retry', async () => {
    mocks.purge.mockRejectedValue({ status: 409, message: 'An active check is running.' })
    const view = render(); await flushPromises()
    await view.get('#upstream-tab-monitors').trigger('click')
    view.findAllComponents(targetCard)[0]!.vm.$emit('delete', target(3, 'Monitor A')); await flushPromises()
    const removal = view.getComponent({ name: 'UpstreamDeleteDialog' })
    removal.vm.$emit('confirm', 'purge'); await flushPromises()
    expect(removal.props('show')).toBe(true)
    expect(removal.props('error')).toBe('An active check is running.')
    expect(removal.props('busy')).toBe(false)
    expect(mocks.purge).toHaveBeenCalledWith({ kind: 'target', id: 3, confirm_name: 'Monitor A' })
  })
  it('lazily opens intelligence tabs and retains each panel DOM when switching away and back', async () => {
    const view = render()
    await flushPromises()
    expect(view.findAllComponents({ name: 'IntelligenceMonitorPanel' })).toHaveLength(0)
    await view.get('#upstream-tab-intelligence').trigger('click')
    const intelligence = view.getComponent({ name: 'IntelligenceMonitorPanel' })
    const intelligenceElement = intelligence.element
    expect(intelligence.props('active')).toBe(true)
    await view.get('#upstream-tab-oauth').trigger('click')
    const panels = view.findAllComponents({ name: 'IntelligenceMonitorPanel' })
    expect(panels).toHaveLength(2)
    const oauth = panels.find(panel => panel.props('oauthOnly'))!
    const oauthElement = oauth.element
    expect(intelligence.props('active')).toBe(false)
    expect(intelligence.attributes('style')).toContain('display: none')
    await view.get('#upstream-tab-suppliers').trigger('click')
    expect(oauth.props('active')).toBe(false)
    await view.get('#upstream-tab-intelligence').trigger('click')
    expect(view.findAllComponents({ name: 'IntelligenceMonitorPanel' })[0].element).toBe(intelligenceElement)
    expect(intelligence.props('active')).toBe(true)
    await view.get('#upstream-tab-oauth').trigger('click')
    expect(view.findAllComponents({ name: 'IntelligenceMonitorPanel' })[1].element).toBe(oauthElement)
  })

  it('quickly filters one supplier while keeping search and the complete manual order available', async () => {
    const ordered = overview(); ordered.suppliers.reverse(); mocks.overview.mockResolvedValue(ordered)
    const view = render(); await flushPromises()
    expect(view.get('[data-testid="supplier-quick-tabs"]').findAll('[role="tab"]').map(item => item.attributes('title'))).toEqual(['upstreamCenter.allSuppliers', 'Beta', 'Alpha'])
    await view.get('#supplier-filter-2').trigger('click')
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Beta'])
    expect(view.get('#supplier-filter-2').attributes('aria-selected')).toBe('true')
    await view.get('input').setValue('Alpha')
    expect(view.findAll('[data-supplier]')).toHaveLength(0)
    expect(view.get('[data-testid="upstream-order"]').attributes('disabled')).toBeUndefined()
    await view.get('#supplier-filter-all').trigger('click')
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Alpha'])
    await view.get('input').setValue('')
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Beta', 'Alpha'])
    await view.get('#upstream-tab-monitors').trigger('click')
    expect(view.find('[data-testid="supplier-quick-tabs"]').exists()).toBe(false)
    expect(view.findAll('[data-monitor]')).toHaveLength(2)
  })

  it('preserves the selected supplier across refreshes and tab visits, and resets when it is deleted', async () => {
    const view = render(); await flushPromises()
    await view.get('#supplier-filter-2').trigger('click')
    await view.get('#upstream-tab-monitors').trigger('click')
    await view.get('#upstream-tab-suppliers').trigger('click')
    await vi.advanceTimersByTimeAsync(30000); await flushPromises()
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Beta'])
    mocks.overview.mockResolvedValue({ ...overview(), suppliers: [supplier(1, 'Alpha')] })
    await vi.advanceTimersByTimeAsync(30000); await flushPromises()
    expect(view.get('#supplier-filter-all').attributes('aria-selected')).toBe('true')
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Alpha'])
  })

  it('keeps navigation expanded and remembers visibility and position from the general settings', async () => {
    vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: false } as MediaQueryList)
    const view = render(); await flushPromises()
    const scrollIntoView = vi.fn()
    Object.defineProperty(view.get('#supplier-results').element, 'scrollIntoView', { value: scrollIntoView, configurable: true })
    expect(view.find('[data-testid="floating-supplier-toggle"]').exists()).toBe(false)
    expect(view.get('[data-testid="supplier-browse"]').attributes('data-navigation-side')).toBe('left')
    await view.get('#supplier-filter-2').trigger('click'); await flushPromises()
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Beta'])
    expect(view.get('#supplier-filter-2').attributes('aria-selected')).toBe('true')
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'start', behavior: 'smooth' })
    expect(view.get('[data-testid="supplier-navigation"]').isVisible()).toBe(true)
    expect(view.get('[data-testid="supplier-navigation"]').find('[data-navigation-side]').exists()).toBe(false)
    await view.get('[data-testid="upstream-settings"]').trigger('click')
    await view.get('[data-navigation-side="right"][aria-pressed]').trigger('click')
    expect(localStorage.getItem('upstream-supplier-navigation-side')).toBe('right')
    expect(view.get('[data-testid="supplier-browse"]').attributes('data-navigation-side')).toBe('right')
    await view.get('[data-testid="upstream-settings-close"]').trigger('click')
    await view.get('#supplier-filter-1').trigger('click')
    expect(view.get('#supplier-filter-1').attributes('aria-selected')).toBe('true')
    await view.get('[data-testid="upstream-settings"]').trigger('click')
    await view.get('[data-testid="upstream-navigation-visible"]').trigger('click')
    expect(localStorage.getItem('upstream-supplier-navigation-visible')).toBe('false')
    expect(view.find('[data-testid="supplier-navigation"]').exists()).toBe(false)
    expect(view.get('[data-testid="supplier-browse"]').classes()).not.toContain('supplier-browse-with-navigation')
    expect(view.get('#supplier-results').attributes('aria-labelledby')).toBeUndefined()
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Alpha', 'Beta'])
    await view.get('[data-testid="upstream-settings-close"]').trigger('click')
    view.unmount(); wrapper = undefined
    const reopened = render(); await flushPromises()
    expect(reopened.get('[data-testid="supplier-browse"]').attributes('data-navigation-side')).toBe('right')
    expect(reopened.find('[data-testid="supplier-navigation"]').exists()).toBe(false)
    await reopened.get('[data-testid="upstream-settings"]').trigger('click')
    await reopened.get('[data-testid="upstream-navigation-visible"]').trigger('click')
    expect(localStorage.getItem('upstream-supplier-navigation-visible')).toBe('true')
    expect(reopened.get('[data-testid="supplier-navigation"]').isVisible()).toBe(true)
    expect(reopened.get('[data-testid="supplier-browse"]').classes()).toContain('supplier-browse-with-navigation')
    await reopened.get('[data-testid="upstream-settings-close"]').trigger('click')
    await reopened.get('#upstream-tab-monitors').trigger('click')
    expect(reopened.find('[data-testid="supplier-navigation"]').exists()).toBe(false)
  })

  it('supports keyboard switching in the supplier tab row', async () => {
    const view = render(); await flushPromises()
    await view.get('#supplier-filter-all').trigger('keydown', { key: 'ArrowRight' })
    expect(view.get('#supplier-filter-1').attributes('aria-selected')).toBe('true')
    expect(view.findAll('[data-supplier] h2').map(item => item.text())).toEqual(['Alpha'])
    await view.get('#supplier-filter-1').trigger('keydown', { key: 'End' })
    expect(view.get('#supplier-filter-2').attributes('aria-selected')).toBe('true')
    await view.get('#supplier-filter-2').trigger('keydown', { key: 'ArrowRight' })
    expect(view.get('#supplier-filter-all').attributes('aria-selected')).toBe('true')
  })

  it('opens each full-list scope even when search hides all cards and does not save on cancel', async () => {
    const view = render(); await flushPromises()
    await view.get('input[aria-label="upstreamCenter.search"]').setValue('no match')
    expect(view.findAll('[data-supplier]')).toHaveLength(0)
    expect(view.get('[data-testid="upstream-order"]').attributes('disabled')).toBeUndefined()
    await view.get('[data-testid="upstream-order"]').trigger('click')
    expect(view.getComponent(orderDialog).props()).toMatchObject({ show:true, scope:'suppliers' })
    await view.get('[data-cancel-order]').trigger('click')
    expect(view.getComponent(orderDialog).props('show')).toBe(false)
    expect(mocks.overview).toHaveBeenCalledTimes(1)
    await view.get('#upstream-tab-monitors').trigger('click')
    await view.get('[data-testid="upstream-order"]').trigger('click')
    expect(view.getComponent(orderDialog).props('scope')).toBe('monitors')
  })

  it('passes the selected supplier as the key-group ordering scope', async () => {
    const view=render(); await flushPromises()
    await view.findAll('[data-group-order]')[1]!.trigger('click')
    expect(view.getComponent(orderDialog).props()).toMatchObject({show:true,scope:'groups',supplierId:2,supplierName:'Beta'})
  })

  it('keeps server order after saving, filtering and a later automatic refresh', async () => {
    const view=render(); await flushPromises()
    await view.get('[data-testid="upstream-order"]').trigger('click')
    await vi.advanceTimersByTimeAsync(30000)
    expect(mocks.overview).toHaveBeenCalledTimes(1)
    const ordered=overview(); ordered.suppliers.reverse()
    mocks.overview.mockResolvedValue(ordered)
    await view.get('[data-save-order]').trigger('click'); await flushPromises()
    expect(view.findAll('[data-supplier] h2').map(item=>item.text())).toEqual(['Beta','Alpha'])
    expect(view.getComponent(orderDialog).props('show')).toBe(false)
    expect(mocks.showSuccess).not.toHaveBeenCalled()
    await view.get('input').setValue('Alpha')
    expect(view.findAll('[data-supplier] h2').map(item=>item.text())).toEqual(['Alpha'])
    await view.get('input').setValue('')
    await vi.advanceTimersByTimeAsync(30000); await flushPromises()
    expect(view.findAll('[data-supplier] h2').map(item=>item.text())).toEqual(['Beta','Alpha'])
  })

  it('aborts an older overview read when order saving refreshes the list', async () => {
    const view=render(); await flushPromises()
    let resolveOld: (value:UpstreamOverview)=>void=()=>undefined
    mocks.overview.mockReturnValueOnce(new Promise(resolve=>{resolveOld=resolve}))
    await vi.advanceTimersByTimeAsync(30000)
    const oldSignal=mocks.overview.mock.calls.at(-1)![1] as AbortSignal
    await view.get('[data-testid="upstream-order"]').trigger('click')
    const ordered=overview(); ordered.suppliers.reverse(); mocks.overview.mockResolvedValue(ordered)
    await view.get('[data-save-order]').trigger('click'); await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    resolveOld(overview()); await flushPromises()
    expect(view.findAll('[data-supplier] h2').map(item=>item.text())).toEqual(['Beta','Alpha'])
  })

  it('disables list ordering when there are fewer than two items', async () => {
    mocks.overview.mockResolvedValue({...overview(),suppliers:[supplier(1,'Only')],monitors:[]})
    const view=render(); await flushPromises()
    expect(view.get('[data-testid="upstream-order"]').attributes('disabled')).toBeDefined()
    await view.get('#upstream-tab-monitors').trigger('click')
    expect(view.get('[data-testid="upstream-order"]').attributes('disabled')).toBeDefined()
  })
})
