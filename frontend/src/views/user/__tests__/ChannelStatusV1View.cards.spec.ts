import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MonitorDisplayOrder, MonitorTimelinePoint, UserMonitorView } from '@/api/channelMonitor'
import { hslForPct } from '@/composables/useChannelMonitorFormat'
import MonitorHero from '@/components/user/monitor/MonitorHero.vue'
import MonitorCard from '@/components/user/monitor/MonitorCard.vue'
import MonitorDetailDialog from '@/components/user/MonitorDetailDialog.vue'
import ChannelStatusV1View from '../ChannelStatusV1View.vue'

const api = vi.hoisted(() => ({ list: vi.fn(), status: vi.fn() }))
vi.mock('@/api/channelMonitor', () => api)
const publicSettings = reactive<{
  channel_monitor_enabled: boolean
  channel_monitor_use_legacy_ui?: boolean
  channel_monitor_show_cache_rate?: boolean
}>({ channel_monitor_enabled: true })
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ cachedPublicSettings: publicSettings, showError: vi.fn() }),
}))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({
    locale: { value: 'en' },
    t: (key: string) => key === 'monitorCommon.latencyEmpty' ? '—' : key,
  }),
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-09-19T01:00:00Z'))
  vi.resetAllMocks()
  delete publicSettings.channel_monitor_use_legacy_ui
  delete publicSettings.channel_monitor_show_cache_rate
  localStorage.clear()
})
afterEach(() => {
  vi.useRealTimers()
  localStorage.clear()
})

const primaryCheck: MonitorTimelinePoint = {
  status: 'operational', latency_ms: 120, ping_latency_ms: 789,
  checked_at: '2026-09-19T00:59:57Z',
}
const monitor: UserMonitorView = {
  id: 15, name: 'OpenAI', provider: 'openai', group_name: 'Premium',
  primary_model: 'gpt-5', primary_status: 'operational',
  primary_latency_ms: 120, primary_ping_latency_ms: 789,
  availability_7d: 99.37, availability_7d_has_data: true,
  extra_models: [], timeline: [primaryCheck],
}

async function mountView(items: UserMonitorView[], displayOrder?: MonitorDisplayOrder) {
  api.list.mockResolvedValue({ items, display_order: displayOrder })
  const wrapper = mount(ChannelStatusV1View, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        AutoRefreshButton: true, ProviderIcon: true, MonitorDetailDialog: true,
      },
    },
  })
  await flushPromises()
  return wrapper
}

const barSelector = '[data-testid="monitor-timeline-bar"]'
const cacheSelector = '[data-testid="monitor-group-cache-rate"]'
const cacheMeterSelector = '[data-testid="monitor-cache-meter"]'
const ringSelector = '[data-testid="monitor-availability-ring"]'

function availabilityColor(percent: number) {
  // Compare the same CSSOM representation even when the DOM serializes HSL as RGB.
  const swatch = document.createElement('span')
  swatch.style.color = hslForPct(percent)!
  return swatch.style.color
}

describe('channel monitor cards', () => {
  it('hides the cache gauge and its notice without hiding availability or the timeline', async () => {
    publicSettings.channel_monitor_show_cache_rate = false
    const wrapper = await mountView([{ ...monitor, group_cache_rate: 0.78 }])
    expect(wrapper.find(cacheSelector).exists()).toBe(false)
    expect(wrapper.find(cacheMeterSelector).exists()).toBe(false)
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')
    expect(wrapper.text()).not.toContain('channelStatus.cards.endpointLatency')
    expect(wrapper.get(ringSelector).text()).toContain('99.37%')
    expect(wrapper.findAll(barSelector)).toHaveLength(45)
    publicSettings.channel_monitor_show_cache_rate = true
    await flushPromises()
    expect(wrapper.get(cacheSelector).text()).toBe('79.8%')
    expect(wrapper.text()).toContain('channelStatus.cards.cacheAdjustment')
  })

  it('uses one legacy card per monitor and keeps the period, order and detail ID on a layout switch', async () => {
    publicSettings.channel_monitor_use_legacy_ui = true
    publicSettings.channel_monitor_show_cache_rate = true
    const gemini: UserMonitorView = {
      ...monitor, id: 17, provider: 'gemini', name: 'Gemini multi', primary_model: 'gemini-2.5-pro',
      group_cache_rate: 0.7,
      extra_models: [{ model: 'gemini-2.5-flash', status: 'operational', latency_ms: 42, timeline: [primaryCheck] }],
    }
    const wrapper = await mountView([monitor, gemini], {
      group_order: ['other', 'openai', 'anthropic'], monitor_order: [gemini.id, monitor.id],
    })
    expect(wrapper.find('.legacy-hero').exists()).toBe(true)
    expect(wrapper.find('.column-picker').exists()).toBe(false)
    expect(wrapper.findAll('.legacy-card')).toHaveLength(2)
    const first = wrapper.get('.legacy-card')
    expect(first.text()).toContain(gemini.name)
    expect(first.get('[data-testid="monitor-endpoint-latency"]').text()).toContain('789ms')
    expect(first.get('.monitor-availability-value').text()).toContain('99.37%')
    expect(first.findAll(barSelector)).toHaveLength(45)
    expect(wrapper.text()).toContain('channelStatus.groups.healthSummary')
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')
    expect(wrapper.find(cacheSelector).exists()).toBe(false)
    expect(wrapper.find(ringSelector).exists()).toBe(false)
    await first.trigger('click')
    expect(wrapper.getComponent(MonitorDetailDialog).props('monitorId')).toBe(17)
    wrapper.getComponent(MonitorDetailDialog).vm.$emit('close')
    api.status.mockImplementation(async (id: number) => ({
      id, models: [{ model: id === 17 ? gemini.primary_model : monitor.primary_model, availability_15d: 93.25 }],
    }))
    await wrapper.getComponent(MonitorHero).findAll('button[aria-pressed]')[1].trigger('click')
    await flushPromises()
    expect(wrapper.get('.monitor-availability-value').text()).toContain('93.25%')
    expect(api.status).toHaveBeenCalledTimes(2)
    publicSettings.channel_monitor_use_legacy_ui = false
    await flushPromises()
    expect(wrapper.find('.legacy-card').exists()).toBe(false)
    expect(wrapper.find('.column-picker').exists()).toBe(true)
    expect(wrapper.findAllComponents(MonitorCard)).toHaveLength(3)
    expect(wrapper.get(ringSelector).text()).toContain('93.25%')
    expect(wrapper.getComponent(MonitorHero).props('window')).toBe('15d')
    expect(api.status).toHaveBeenCalledTimes(2)
  })

  it('remembers the local column limit without reloading monitor data', async () => {
    const items = Array.from({ length: 5 }, (_, index) => ({ ...monitor, id: index + 1 }))
    const wrapper = await mountView(items)
    const picker = wrapper.get('.column-picker select')
    expect(wrapper.get('.monitor-layout').attributes('data-columns')).toBe('auto')
    await picker.setValue('4')
    expect(wrapper.get('.monitor-layout').attributes('data-columns')).toBe('4')
    expect(wrapper.findAllComponents(MonitorCard)).toHaveLength(5)
    expect(api.list).toHaveBeenCalledTimes(1)
    expect(api.status).not.toHaveBeenCalled()
    wrapper.unmount()

    const reopened = await mountView(items)
    expect(reopened.get('.monitor-layout').attributes('data-columns')).toBe('4')
    await reopened.get('.column-picker select').setValue('5')
    expect(reopened.get('.monitor-layout').attributes('data-columns')).toBe('5')
    await reopened.get('.column-picker select').setValue('auto')
    expect(reopened.get('.monitor-layout').attributes('data-columns')).toBe('auto')
  })

  it('falls back to automatic columns if the local preference is invalid', async () => {
    localStorage.setItem('channel-status-columns', '12')
    const wrapper = await mountView([monitor])
    expect(wrapper.get('.monitor-layout').attributes('data-columns')).toBe('auto')
  })

  it('displays the availability ring and the last checks without opening the detail dialog', async () => {
    const wrapper = await mountView([{ ...monitor, group_cache_rate: 0.8264 }])
    const card = wrapper.getComponent(MonitorCard)
    expect(card.get('.monitor-provider-icon').isVisible()).toBe(true)
    expect(card.get(ringSelector).text()).toContain('99.37%')
    expect(card.text()).toContain('channelStatus.cards.cacheRate')
    expect(card.get(cacheSelector).text()).toBe('84.4%')
    expect(card.get(cacheMeterSelector).attributes()).toMatchObject({
      role: 'meter', 'aria-valuenow': '84.4', title: 'channelStatus.cards.cacheRate',
    })
    expect(card.text()).not.toContain('channelStatus.cards.endpointLatency')
    expect(card.text()).not.toContain('789')
    const bars = card.findAll(barSelector)
    expect(bars).toHaveLength(45)
    expect(bars[44].isVisible()).toBe(true)
    expect(bars[44].attributes('data-checked-at')).toBe(primaryCheck.checked_at)
    expect(wrapper.getComponent(MonitorDetailDialog).props('show')).toBe(false)
    expect(api.status).not.toHaveBeenCalled()
  })

  it('colors the ring by the selected availability window independently of current status', async () => {
    const item = { ...monitor, group_cache_rate: 0.8264 }
    const wrapper = await mountView([item])
    const ringColor = () => wrapper.get<HTMLElement>('.availability-ring').element.style.color
    const originalColor = availabilityColor(item.availability_7d)
    expect(ringColor()).toBe(originalColor)

    api.list.mockResolvedValue({ items: [{
      ...item, primary_status: 'failed', timeline: [{ ...primaryCheck, status: 'failed' }],
    }] })
    await vi.advanceTimersByTimeAsync(60_000)
    await flushPromises()
    expect(wrapper.getComponent(MonitorCard).text()).toContain('monitorCommon.status.failed')
    expect(ringColor()).toBe(originalColor)

    api.status.mockResolvedValue({
      id: item.id,
      models: [{ model: item.primary_model, availability_15d: 44.2, availability_15d_has_data: true }],
    })
    wrapper.getComponent(MonitorHero).vm.$emit('update:window', '15d')
    await flushPromises()
    expect(ringColor()).toBe(availabilityColor(44.2))
    expect(ringColor()).not.toBe(originalColor)
    expect(wrapper.get(cacheSelector).text()).toBe('84.4%')
    expect(item.group_cache_rate).toBe(0.8264)
  })

  it('uses the raw cache ratio for the 90% threshold and rounds only for display', async () => {
    const rates = [0.88, 0.8999, 0.9, 0.95, 1, null, -0.1, 1.1]
    const items = rates.map((rate, index) => ({ ...monitor, id: index + 1, group_cache_rate: rate }))
    const wrapper = await mountView(items)
    expect(wrapper.findAll(cacheSelector).map(node => node.text())).toEqual([
      '89.8%', '91.8%', '90.0%', '95.0%', '100.0%', '—', '—', '—',
    ])
    expect(items.map(item => item.group_cache_rate)).toEqual(rates)
    expect(wrapper.text()).toContain('channelStatus.cards.cacheAdjustment')
  })

  it('distinguishes a zero cache rate from a missing sample, including after refresh', async () => {
    const wrapper = await mountView([{ ...monitor, group_cache_rate: 0 }])
    expect(wrapper.get(cacheSelector).text()).toBe('1.8%')
    expect(wrapper.get(cacheMeterSelector).attributes('aria-valuenow')).toBe('1.8')

    api.list.mockResolvedValueOnce({ items: [{ ...monitor, group_cache_rate: null }] })
    await vi.advanceTimersByTimeAsync(60_000)
    await flushPromises()
    expect(wrapper.get(cacheSelector).text()).toBe('—')
    expect(wrapper.find(cacheMeterSelector).exists()).toBe(false)
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')
  })

  it('distinguishes a fully failed monitor from one without any checks', async () => {
    const wrapper = await mountView([
      {
        ...monitor, primary_status: 'failed', availability_7d: 0,
        timeline: [{ ...primaryCheck, status: 'failed' }],
      },
      {
        ...monitor, id: 16, name: 'New monitor', availability_7d: 0,
        availability_7d_has_data: false, timeline: [],
      },
    ])
    const [failed, empty] = wrapper.findAllComponents(MonitorCard)
    expect(failed.get(ringSelector).text()).toContain('0.00%')
    expect(empty.get(ringSelector).text()).toContain('—')
    expect(empty.find('[data-checked-at]').exists()).toBe(false)
  })

  it('distinguishes missing availability from zero for each selected period', async () => {
    api.status.mockResolvedValue({
      id: monitor.id,
      models: [{
        model: monitor.primary_model,
        availability_15d: 0, availability_15d_has_data: false,
        availability_30d: 0, availability_30d_has_data: true,
      }],
    })
    const wrapper = await mountView([monitor])
    const hero = wrapper.getComponent(MonitorHero)
    hero.vm.$emit('update:window', '15d')
    await flushPromises()
    expect(wrapper.get(ringSelector).text()).toContain('—')
    expect(wrapper.get<HTMLElement>('.availability-ring').element.style.color).toBe('')
    hero.vm.$emit('update:window', '30d')
    await flushPromises()
    expect(wrapper.get(ringSelector).text()).toContain('0.00%')
    expect(wrapper.get<HTMLElement>('.availability-ring').element.style.color).toBe(availabilityColor(0))
  })

  it('keeps single-model Gemini in the ordinary cards and orders multi-model groups last by display order', async () => {
    const timeline = Array.from({ length: 50 }, (_, index) => ({
      ...primaryCheck,
      checked_at: new Date(Date.parse(primaryCheck.checked_at) - index * 60_000).toISOString(),
    }))
    const single: UserMonitorView = {
      ...monitor, id: 21, provider: 'gemini', name: 'Gemini Standard',
      primary_model: 'gemini-2.5-pro', group_billing_mode: 'per_request', group_cache_rate: 0.42,
      timeline,
    }
    const multi: UserMonitorView = {
      ...single, id: 22, name: 'Gemini A', group_billing_mode: 'token', group_cache_rate: 0.16,
      extra_models: [{ model: 'gemini-2.5-flash', status: 'operational', latency_ms: 120, timeline }],
    }
    const next: UserMonitorView = {
      ...multi, id: 23, name: 'Gemini B', group_billing_mode: undefined, group_cache_rate: 0.67,
    }
    const wrapper = await mountView([multi, { ...monitor, timeline }, next, single], {
      group_order: ['other', 'openai', 'anthropic'],
      monitor_order: [next.id, single.id, multi.id, monitor.id],
    })
    const cards = wrapper.findAllComponents(MonitorCard)
    const ids = cards.map(card => card.props('item').id)
    expect(ids.slice(0, 2).sort()).toEqual([monitor.id, single.id])
    expect(ids.slice(2)).toEqual([next.id, next.id, multi.id, multi.id])
    const regular = cards[ids.indexOf(single.id)]
    expect(regular.text()).toContain(single.name)
    expect(regular.get(cacheSelector).text()).toBe('43.8%')
    expect(regular.get(cacheMeterSelector).attributes('aria-valuenow')).toBe('43.8')
    expect(wrapper.text().match(/channelStatus\.groups\.perRequest/g)).toHaveLength(2)
    expect(wrapper.findAll(cacheSelector)).toHaveLength(2)
    expect(wrapper.findAll(cacheMeterSelector)).toHaveLength(1)
    expect(wrapper.text()).toContain('channelStatus.cards.cacheAdjustment')

    for (const [index, card] of cards.entries()) {
      const limit = index < 2 ? 45 : 30
      const bars = card.findAll(barSelector)
      expect(bars.map(bar => bar.attributes('data-checked-at'))).toEqual(
        timeline.slice(0, limit).reverse().map(point => point.checked_at),
      )
      expect(card.text()).toMatch(/monitorCommon\.past.*monitorCommon\.now/s)
      if (limit === 30) expect(card.find(cacheSelector).exists()).toBe(false)
    }

    api.list.mockResolvedValueOnce({ items: [multi, next, { ...single, group_cache_rate: 0.95 }] })
    await vi.advanceTimersByTimeAsync(60_000)
    await flushPromises()
    expect(wrapper.findAll(cacheSelector).map(value => value.text())).toEqual(['95.0%'])
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')
  })

  it('hides cache rates and adjustment notices for multi-model Gemini while retaining each model’s checks', async () => {
    const extraCheck: MonitorTimelinePoint = {
      status: 'failed', latency_ms: null, ping_latency_ms: null, checked_at: '2026-09-19T00:59:45Z',
    }
    const gemini: UserMonitorView = {
      ...monitor, provider: 'gemini', name: 'Gemini 按次', group_name: 'Gemini 按次',
      primary_model: 'gemini-2.5-pro', group_billing_mode: 'per_request', group_cache_rate: 0.764,
      extra_models: [{
        model: 'gemini-2.5-flash', status: 'failed', latency_ms: null,
        availability_7d: 93.14, timeline: [extraCheck],
      }],
    }
    const wrapper = await mountView([gemini])
    const cards = wrapper.findAllComponents(MonitorCard)
    expect(cards).toHaveLength(2)
    for (const card of cards) expect(card.get('.monitor-provider-icon').isVisible()).toBe(true)
    expect(cards[0].text()).toContain('Gemini 2.5 Pro')
    expect(cards[1].text()).toContain('Gemini 2.5 Flash')
    expect(wrapper.getComponent(MonitorHero).props('summary')).toMatchObject({
      total: 2, healthy: 1, failed: 1,
    })
    expect(wrapper.text()).toContain('channelStatus.groups.perRequest')
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheRate')
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')
    expect(wrapper.find(cacheSelector).exists()).toBe(false)
    expect(wrapper.find(cacheMeterSelector).exists()).toBe(false)
    expect(cards[0].get(ringSelector).text()).toContain('99.37%')
    expect(cards[1].get(ringSelector).text()).toContain('93.14%')
    expect(cards[0].get('[data-checked-at]').attributes('data-checked-at')).toBe(primaryCheck.checked_at)
    expect(cards[1].get('[data-checked-at]').attributes('data-checked-at')).toBe(extraCheck.checked_at)
    expect(cards[1].text()).toContain('monitorCommon.status.failed')
    expect(api.status).not.toHaveBeenCalled()

    api.status.mockResolvedValue({
      id: gemini.id,
      models: [
        { model: 'gemini-2.5-flash', availability_15d: 89.23 },
        { model: 'gemini-2.5-pro', availability_15d: 98.91 },
      ],
    })
    const fifteenDays = wrapper.getComponent(MonitorHero).findAll('button[aria-pressed]')
      .find(button => button.text() === 'channelStatus.windowTab.15d')!
    await fifteenDays.trigger('click')
    await flushPromises()
    expect(fifteenDays.attributes('aria-pressed')).toBe('true')
    expect(api.status).toHaveBeenCalledTimes(1)
    expect(wrapper.findAll(ringSelector).map(ring => ring.text())).toEqual([
      expect.stringContaining('98.91%'), expect.stringContaining('89.23%'),
    ])
    expect(wrapper.find(cacheSelector).exists()).toBe(false)
    expect(wrapper.find(cacheMeterSelector).exists()).toBe(false)
    expect(wrapper.text()).not.toContain('channelStatus.cards.cacheAdjustment')

    await wrapper.findAllComponents(MonitorCard)[1].trigger('click')
    const dialog = wrapper.getComponent(MonitorDetailDialog)
    expect(dialog.props('show')).toBe(true)
    expect(dialog.props('monitorId')).toBe(gemini.id)
  })
})
