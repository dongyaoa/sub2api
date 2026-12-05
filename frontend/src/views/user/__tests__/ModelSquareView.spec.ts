import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ModelSquareView from '../ModelSquareView.vue'
import ModelPriceCard from '@/components/models/ModelPriceCard.vue'
import type {
  UserAvailableChannel,
  UserAvailableGroup,
  UserChannelPlatformSection,
  UserSupportedModel,
  UserSupportedModelPricing,
} from '@/api/channels'

const { get, getDeepSeekTools, showError, authState, publicSettings } = vi.hoisted(() => ({
  get: vi.fn(),
  getDeepSeekTools: vi.fn(),
  showError: vi.fn(),
  authState: { isAdmin: false, isSimpleMode: false },
  publicSettings: { available_channels_enabled: false, server_utc_offset: '+08:00' },
}))

vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => authState }))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    cachedPublicSettings: publicSettings,
    showError,
  }),
}))
vi.mock('vue-router', () => ({ useRoute: () => ({ meta: {} }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string, values?: Record<string, unknown>) => values ? `${key} ${Object.values(values).join(' ')}` : key,
    n: (value: number) => new Intl.NumberFormat('en-US').format(value),
    locale: ref('zh'),
  }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<main><slot /></main>' },
}))
vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn() }),
}))

enableAutoUnmount(afterEach)
afterEach(() => vi.useRealTimers())

function group(id: number, name: string, platform: string, rate = 1): UserAvailableGroup {
  return {
    id,
    name,
    platform,
    subscription_type: 'standard',
    rate_multiplier: rate,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
  }
}

function pricing(inputPrice: number): UserSupportedModelPricing {
  return {
    billing_mode: 'token',
    input_price: inputPrice,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
  }
}

function model(name: string, platform: string, inputPrice = 0.000002): UserSupportedModel {
  return { name, platform, pricing: pricing(inputPrice) }
}

function channel(name: string, platforms: UserChannelPlatformSection[]): UserAvailableChannel {
  return { name, description: '', platforms }
}

function catalogFixture() {
  const basic = group(1, 'A Basic', 'openai', 0.6)
  const premium = group(2, 'B Premium', 'openai', 1.2)
  const anthropic = group(3, 'C Anthropic', 'anthropic', 2.5)
  const composite = group(4, 'D Composite', 'composite', 0.4)
  return {
    groups: [basic, premium, anthropic, composite],
    rates: { 2: 0.25 } as Record<number, number>,
    channels: [
      channel('Basic channel', [{
        platform: 'openai',
        groups: [basic],
        supported_models: [model('shared-model', 'openai'), model('basic-only', 'openai')],
      }]),
      channel('Premium channel', [{
        platform: 'openai',
        groups: [premium],
        supported_models: [model('shared-model', 'openai', 0.000005), model('premium-only', 'openai')],
      }]),
      channel('Anthropic channel', [{
        platform: 'anthropic',
        groups: [anthropic],
        supported_models: [model('claude-only', 'anthropic')],
      }]),
      channel('Composite channel', [
        {
          platform: 'openai',
          groups: [composite],
          supported_models: [model('composite-openai', 'openai')],
        },
        {
          platform: 'anthropic',
          groups: [composite],
          supported_models: [model('composite-anthropic', 'anthropic')],
        },
      ]),
    ],
  }
}

let catalog: ReturnType<typeof catalogFixture>

function deepSeekToolPrices() {
  return [
    { tool: 'search', endpoint: '/v1/tools/search', unit: 'calls', units_per_charge: 1, price: 0.005 },
    { tool: 'fetch', endpoint: '/v1/tools/fetch', unit: 'calls', units_per_charge: 1, price: 0.005 },
    { tool: 'ocr', endpoint: '/v1/tools/ocr', unit: 'pages', units_per_charge: 1, price: 0.0015 },
    { tool: 'tts', endpoint: '/v1/tools/tts', unit: 'characters', units_per_charge: 1_000_000, price: 300 },
    { tool: 'asr', endpoint: '/v1/tools/asr', unit: 'seconds', units_per_charge: 3600, price: 0.78 },
  ]
}

function addDeepSeekCatalog() {
  const standard = group(5, 'DeepSeek Standard', 'deepseek', 0.6)
  const premium = group(6, 'DeepSeek Premium', 'deepseek', 1.2)
  catalog.groups.push(standard, premium)
  catalog.rates[6] = 0.25
  for (const entry of [standard, premium]) {
    catalog.channels.push(channel(`${entry.name} channel`, [{
      platform: 'deepseek',
      groups: [entry],
      supported_models: [model('deepseek-chat', 'deepseek'), model('deepseek-reasoner', 'deepseek')],
    }]))
  }
  catalog.channels[3].platforms.push({
    platform: 'deepseek',
    groups: [catalog.groups[3]],
    supported_models: [model('deepseek-chat', 'deepseek')],
  })
  return { standard, premium }
}

beforeEach(() => {
  get.mockReset()
  getDeepSeekTools.mockReset()
  getDeepSeekTools.mockResolvedValue(deepSeekToolPrices())
  showError.mockReset()
  authState.isAdmin = false
  authState.isSimpleMode = false
  catalog = catalogFixture()
  get.mockImplementation(async (url: string) => {
    switch (url) {
      case '/model-square/catalog':
        return { data: catalog.channels }
      case '/model-square/deepseek-tools':
        return { data: await getDeepSeekTools() }
      case '/groups/available':
        return { data: catalog.groups }
      case '/groups/rates':
        return { data: catalog.rates }
      default:
        throw new Error(`Unexpected request: ${url}`)
    }
  })
})

async function mountView(stubCards = true) {
  const wrapper = mount(ModelSquareView, {
    global: {
      stubs: {
        Icon: true,
        PlatformIcon: true,
        ModelPriceCard: stubCards,
        Teleport: true,
      },
    },
  })
  await flushPromises()
  return wrapper
}

function cardNames(wrapper: VueWrapper) {
  return wrapper.findAllComponents(ModelPriceCard).map((card) => card.props('model').name)
}

function cardFor(wrapper: VueWrapper, name: string) {
  const card = wrapper.findAllComponents(ModelPriceCard).find((item) => item.props('model').name === name)
  expect(card, `expected a card for ${name}`).toBeDefined()
  return card!
}

function groupIds(wrapper: VueWrapper) {
  return wrapper.findAll('[data-group-id]').map((button) => button.attributes('data-group-id'))
}

function platformIds(wrapper: VueWrapper) {
  return wrapper.findAll('[data-platform]').map((button) => button.attributes('data-platform'))
}

async function refresh(wrapper: VueWrapper) {
  await wrapper.get('button[aria-label="common.refresh"]').trigger('click')
  await flushPromises()
}

describe('ModelSquareView independent catalog', () => {
  it.each([false, true])('uses management order without manual sorting controls (admin: %s)', async (isAdmin) => {
    authState.isAdmin = isAdmin
    catalog.groups = [catalog.groups[2], catalog.groups[1], catalog.groups[3], catalog.groups[0]]
    const wrapper = await mountView()

    expect(groupIds(wrapper)).toEqual(['3', '2', '4', '1'])
    expect(wrapper.find('[data-sort-groups]').exists()).toBe(false)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await wrapper.get('[data-platform="openai"]').trigger('click')
    expect(groupIds(wrapper)).toEqual(['2', '4', '1'])
    await refresh(wrapper)
    expect(groupIds(wrapper)).toEqual(['2', '4', '1'])
    expect(get.mock.calls.some(([url]) => url.startsWith('/admin/'))).toBe(false)
  })

  it('adopts updated management order on refresh while preserving selected group, platform and adjusted prices', async () => {
    const wrapper = await mountView()
    await wrapper.get('[data-platform="openai"]').trigger('click')
    await wrapper.get('[data-group-id="2"]').trigger('click')
    await wrapper.get('input[role="switch"]').setValue(true)
    catalog.groups = [catalog.groups[3], catalog.groups[2], catalog.groups[0], catalog.groups[1]]
    await refresh(wrapper)

    expect(groupIds(wrapper)).toEqual(['4', '1', '2'])
    expect(wrapper.get('[data-group-id="2"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-platform="openai"]').attributes('aria-pressed')).toBe('true')
    expect(cardFor(wrapper, 'shared-model').props('showMultiplier')).toBe(true)
    expect(cardFor(wrapper, 'shared-model').props('variant').pricing).toEqual(pricing(0.000005))

    await wrapper.get('[data-platform=""]').trigger('click')
    expect(groupIds(wrapper)).toEqual(['4', '3', '1', '2'])
  })

  it('loads prices with Available Channels disabled and selects the first group on all platforms', async () => {
    const wrapper = await mountView()

    expect(get.mock.calls.map(([url]) => url)).toEqual([
      '/model-square/catalog', '/groups/available', '/groups/rates',
    ])
    expect(get.mock.calls.some(([url]) => url === '/channels/available')).toBe(false)
    expect(wrapper.get('[data-platform=""]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
    expect(cardFor(wrapper, 'shared-model').props('showMultiplier')).toBe(false)
    expect(cardFor(wrapper, 'shared-model').props('variant').pricing).toEqual(pricing(0.000002))
    expect(showError).not.toHaveBeenCalled()
  })

  it('loads independently configured image prices while Available Channels is disabled', async () => {
    const imagePrice: UserSupportedModelPricing = {
      ...pricing(0), billing_mode: 'image', input_price: null, per_request_price: 0.04,
    }
    catalog.channels = [channel('Image channel', [{
      platform: 'openai',
      groups: [catalog.groups[0]],
      supported_models: [{ name: 'test-image', platform: 'openai', pricing: imagePrice }],
    }])]
    const wrapper = await mountView(false)

    expect(cardNames(wrapper)).toEqual(['test-image'])
    expect(cardFor(wrapper, 'test-image').props('variant').pricing).toEqual(imagePrice)
    expect(cardFor(wrapper, 'test-image').get('.price').text()).toBe('$0.04')
    await wrapper.get('input[role="switch"]').setValue(true)
    expect(cardFor(wrapper, 'test-image').get('.price').text()).toBe('$0.04')
    expect(cardFor(wrapper, 'test-image').find('.base-price').exists()).toBe(false)
    expect(get.mock.calls.some(([url]) => url === '/channels/available')).toBe(false)
    expect(showError).not.toHaveBeenCalled()
  })

  it('shows the selected group’s channel time pricing for the same DeepSeek model', async () => {
    const standard = group(5, 'DeepSeek Standard', 'deepseek', 0.6)
    const premium = group(6, 'DeepSeek Plus', 'deepseek', 0.25)
    const name = 'deepseek-flash'
    catalog.groups = [standard, premium]
    catalog.channels = [standard, premium].map((entry, index) => channel(entry.name, [{
      platform: 'deepseek',
      groups: [entry],
      supported_models: [{
        name,
        platform: 'deepseek',
        pricing: {
          ...pricing(index ? 0.000004 : 0.00000015),
          output_price: 0.0000006,
          cache_write_price: 0,
          cache_read_price: 0.000000003,
          time_pricing: {
            timezone: 'Asia/Shanghai',
            weekdays_only: true,
            periods: index
              ? [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 1.5 }]
              : [
                  { start_time: '09:00:00', end_time: '12:00:00', multiplier: 0.70 },
                  { start_time: '14:00:00', end_time: '18:00:00', multiplier: 0.70 },
                ],
          },
        },
      }],
    }]))
    const wrapper = await mountView(false)

    const card = cardFor(wrapper, name)
    const panel = card.get('section.time-pricing-panel')
    expect(panel.text()).toContain('modelSquare.peakTimePricing')
    expect(panel.find('details, summary').exists()).toBe(false)
    expect(panel.findAll('[data-time-price-period]')).toHaveLength(1)
    expect(panel.findAll('.time-period-window').map((window) => window.text())).toEqual(['09:00–12:00', '14:00–18:00'])
    expect(panel.findAll('.time-price-value').map((price) => price.text())).toEqual(['$0.105', '$0.42', '$0', '$0.0021'])
    expect(card.get('.metrics-grid .price').text()).toBe('$0.15')

    await wrapper.get('[data-group-id="6"]').trigger('click')
    expect(cardFor(wrapper, name).findAll('.time-period-window').map((window) => window.text())).toEqual(['09:00–12:00'])
    expect(cardFor(wrapper, name).get('[data-time-price-period="0"] .time-price-value').text()).toBe('$6')

    await wrapper.get('input[role="switch"]').setValue(true)
    expect(cardFor(wrapper, name).get('.metrics-grid .price').text()).toBe('$1')
    expect(cardFor(wrapper, name).get('[data-time-price-period="0"] .time-price-value').text()).toBe('$1.5')
  })

  it('uses platform and group buttons without search or a platform dropdown', async () => {
    const wrapper = await mountView()

    expect(platformIds(wrapper)).toEqual(['', 'anthropic', 'openai'])
    expect(groupIds(wrapper)).toEqual(['1', '2', '3', '4'])
    expect(wrapper.find('input[type="search"], input[type="text"], select, [role="combobox"], select-stub').exists())
      .toBe(false)
    expect(wrapper.findAll('input')).toHaveLength(1)
    expect(wrapper.get('input').attributes('role')).toBe('switch')
    expect(wrapper.text()).not.toContain('modelSquare.searchLabel')
  })

  it('keeps the only multiplier switch in the group heading without a footer or summary row', async () => {
    const wrapper = await mountView()

    expect(wrapper.findAll('input[role="switch"]')).toHaveLength(1)
    expect(wrapper.get('.group-section-heading .multiplier-control input[role="switch"]').element)
      .toBe(wrapper.get('input[role="switch"]').element)
    expect(wrapper.find('.filter-panel-footer, .selection-summary, .selection-summary-notes').exists()).toBe(false)
    expect(wrapper.find('.selected-group-name, .selected-model-count, .filter-status-pill').exists()).toBe(false)
    expect(wrapper.find('.custom-rate-note, .peak-rate-note').exists()).toBe(false)
  })

  it('switches the price and model list to the selected group without borrowing another channel price', async () => {
    const wrapper = await mountView()

    await wrapper.get('[data-group-id="2"]').trigger('click')

    expect(cardNames(wrapper)).toEqual(['premium-only', 'shared-model'])
    expect(cardFor(wrapper, 'shared-model').props('variant')).toMatchObject({
      channelName: 'Premium channel', groupIds: [2], pricing: pricing(0.000005),
    })
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-group-id="2"]').attributes('aria-pressed')).toBe('true')

    await wrapper.get('[data-group-id="1"]').trigger('click')

    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
    expect(cardFor(wrapper, 'shared-model').props('variant')).toMatchObject({
      channelName: 'Basic channel', groupIds: [1], pricing: pricing(0.000002),
    })
  })

  it('renders each group rate and resets adjusted prices when changing groups', async () => {
    const wrapper = await mountView(false)

    expect(cardFor(wrapper, 'shared-model').get('.price').text()).toBe('$2')
    await wrapper.get('input[role="switch"]').setValue(true)
    expect(cardFor(wrapper, 'shared-model').get('.price').text()).toBe('$1.2')
    expect(cardFor(wrapper, 'shared-model').get('.base-price').text()).toBe('$2 / 1M')
    expect(cardFor(wrapper, 'shared-model').get('.multiplier-pill').text()).toBe('×0.6')

    await wrapper.get('[data-group-id="2"]').trigger('click')

    expect((wrapper.get('input[role="switch"]').element as HTMLInputElement).checked).toBe(false)
    expect(cardFor(wrapper, 'shared-model').get('.price').text()).toBe('$5')
    expect(cardFor(wrapper, 'shared-model').find('.base-price').exists()).toBe(false)
    expect(cardFor(wrapper, 'shared-model').props('multiplier')).toMatchObject({ value: 0.25, source: 'user' })
    expect(wrapper.get('[data-group-id="2"] .group-rate').text()).toBe('×0.25')
    expect(wrapper.get('.multiplier-control').attributes('title')).toContain('modelSquare.customRate')
    expect(wrapper.text()).not.toContain('modelSquare.customRate')

    await wrapper.get('input[role="switch"]').setValue(true)
    expect(cardFor(wrapper, 'shared-model').get('.price').text()).toBe('$1.25')
    expect(cardFor(wrapper, 'shared-model').get('.base-price').text()).toBe('$5 / 1M')
    expect(cardFor(wrapper, 'shared-model').get('.multiplier-pill').text()).toBe('×0.25')
  })

  it('keeps every catalog platform and its count visible when changing groups', async () => {
    const wrapper = await mountView()
    const initialPlatforms = wrapper.findAll('[data-platform]').map((button) => button.text())

    await wrapper.get('[data-group-id="3"]').trigger('click')

    expect(cardNames(wrapper)).toEqual(['claude-only'])
    expect(platformIds(wrapper)).toEqual(['', 'anthropic', 'openai'])
    expect(wrapper.findAll('[data-platform]').map((button) => button.text())).toEqual(initialPlatforms)
    expect(wrapper.get('[data-platform=""]').attributes('aria-pressed')).toBe('true')
  })

  it('filters groups by catalog platform and selects its first group if the old group is unavailable', async () => {
    const wrapper = await mountView()

    await wrapper.get('[data-platform="openai"]').trigger('click')
    expect(groupIds(wrapper)).toEqual(['1', '2', '4'])
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('input[role="switch"]').setValue(true)

    await wrapper.get('[data-platform="anthropic"]').trigger('click')

    expect(groupIds(wrapper)).toEqual(['3', '4'])
    expect(wrapper.get('[data-group-id="3"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['claude-only'])
    expect(cardFor(wrapper, 'claude-only').props('showMultiplier')).toBe(false)
    expect(cardFor(wrapper, 'claude-only').props('multiplier')).toMatchObject({ value: 2.5, source: 'group' })
    expect(platformIds(wrapper)).toEqual(['', 'anthropic', 'openai'])
  })

  it('keeps a composite group selected across its concrete catalog platforms', async () => {
    const wrapper = await mountView()

    await wrapper.get('[data-group-id="4"]').trigger('click')
    expect(cardNames(wrapper)).toEqual(['composite-anthropic', 'composite-openai'])

    await wrapper.get('[data-platform="openai"]').trigger('click')
    expect(groupIds(wrapper)).toContain('4')
    expect(wrapper.get('[data-group-id="4"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['composite-openai'])

    await wrapper.get('[data-platform="anthropic"]').trigger('click')
    expect(groupIds(wrapper)).toContain('4')
    expect(wrapper.get('[data-group-id="4"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['composite-anthropic'])
    expect(cardFor(wrapper, 'composite-anthropic').props('variant').groupIds).toEqual([4])
    expect(cardFor(wrapper, 'composite-anthropic').props('multiplier')).toMatchObject({ value: 0.4 })
  })

  it('defaults to the first group with models but preserves a manually selected empty group', async () => {
    const emptyGroup = group(5, '0 Empty', 'openai')
    catalog.groups.unshift(emptyGroup)
    catalog.channels.push(channel('Empty channel', [{
      platform: 'openai', groups: [emptyGroup], supported_models: [],
    }]))
    const wrapper = await mountView()

    expect(groupIds(wrapper)).toEqual(['5', '1', '2', '3', '4'])
    expect(wrapper.get('[data-group-id="5"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])

    await wrapper.get('[data-group-id="5"]').trigger('click')
    await wrapper.get('[data-platform="openai"]').trigger('click')
    await refresh(wrapper)

    expect(wrapper.get('[data-group-id="5"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('false')
    expect(cardNames(wrapper)).toEqual([])
    expect(wrapper.text()).toContain('modelSquare.emptyFiltered')
  })

  it('shows an empty state for a group with no models instead of displaying another group models', async () => {
    const emptyGroup = group(5, 'E Empty', 'openai')
    catalog.groups.push(emptyGroup)
    catalog.channels.push(channel('Empty channel', [{
      platform: 'openai', groups: [emptyGroup], supported_models: [],
    }]))
    const wrapper = await mountView()

    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(cardNames(wrapper)).toEqual([])
    expect(wrapper.get('[data-group-id="5"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.text()).toContain('modelSquare.emptyFiltered')
    expect(wrapper.text()).toContain('modelSquare.emptyFilteredHint')
    expect(platformIds(wrapper)).toEqual(['', 'anthropic', 'openai'])
  })

  it('keeps missing group pricing empty even when another group configures the same model price', async () => {
    catalog.channels[1].platforms[0].supported_models[0].pricing = null
    const wrapper = await mountView()

    await wrapper.get('[data-group-id="2"]').trigger('click')

    expect(cardFor(wrapper, 'shared-model').props('variant')).toEqual({
      channelName: 'Premium channel', groupIds: [2], pricing: null,
    })
  })

  it('does not fall back to catalog models when no catalog group is accessible', async () => {
    catalog.groups = [group(99, 'Unbound group', 'openai')]
    const wrapper = await mountView()

    expect(groupIds(wrapper)).toEqual([])
    expect(cardNames(wrapper)).toEqual([])
    expect(platformIds(wrapper)).toEqual([''])
    expect(wrapper.get('input[role="switch"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('modelSquare.noGroups')
    expect(wrapper.get('.multiplier-control').attributes('title')).toContain('modelSquare.selectGroupHint')
    expect(wrapper.text()).toContain('modelSquare.emptyFiltered')
  })

  it('selects the first remaining group on refresh when the active group is removed', async () => {
    const wrapper = await mountView()
    await wrapper.get('[data-platform="openai"]').trigger('click')
    await wrapper.get('[data-group-id="2"]').trigger('click')
    await wrapper.get('input[role="switch"]').setValue(true)
    catalog.groups = catalog.groups.filter((item) => item.id !== 2)

    await refresh(wrapper)

    expect(wrapper.get('[data-platform="openai"]').attributes('aria-pressed')).toBe('true')
    expect(groupIds(wrapper)).toEqual(['1', '4'])
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
    expect(cardFor(wrapper, 'shared-model').props('variant').pricing).toEqual(pricing(0.000002))
    expect(cardFor(wrapper, 'shared-model').props('showMultiplier')).toBe(false)
  })

  it('returns to all platforms and a valid group when refresh removes the selected platform', async () => {
    const wrapper = await mountView()
    await wrapper.get('[data-platform="anthropic"]').trigger('click')
    await wrapper.get('input[role="switch"]').setValue(true)
    catalog.channels = catalog.channels.map((item) => ({
      ...item, platforms: item.platforms.filter((section) => section.platform !== 'anthropic'),
    }))

    await refresh(wrapper)

    expect(platformIds(wrapper)).toEqual(['', 'openai'])
    expect(wrapper.get('[data-platform=""]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-group-id="1"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
    expect(cardFor(wrapper, 'shared-model').props('showMultiplier')).toBe(false)
  })

  it('clears stale cards and disables adjusted prices when refresh removes every available group', async () => {
    const wrapper = await mountView()
    await wrapper.get('input[role="switch"]').setValue(true)
    catalog.groups = []

    await refresh(wrapper)

    expect(groupIds(wrapper)).toEqual([])
    expect(cardNames(wrapper)).toEqual([])
    expect(wrapper.find('.selected-group-name').exists()).toBe(false)
    expect((wrapper.get('input[role="switch"]').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('input[role="switch"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('modelSquare.noGroups')
    expect(wrapper.text()).toContain('modelSquare.emptyFiltered')
  })

  it('shows the unavailable empty state after refreshing to an empty catalog', async () => {
    const wrapper = await mountView()
    await wrapper.get('[data-platform="openai"]').trigger('click')
    catalog.channels = []

    await refresh(wrapper)

    expect(platformIds(wrapper)).toEqual([''])
    expect(wrapper.get('[data-platform=""]').attributes('aria-pressed')).toBe('true')
    expect(groupIds(wrapper)).toEqual([])
    expect(cardNames(wrapper)).toEqual([])
    expect(wrapper.get('input[role="switch"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('modelSquare.emptyUnavailable')
    expect(wrapper.text()).toContain('modelSquare.emptyUnavailableHint')
    expect(showError).not.toHaveBeenCalled()
  })
})

describe('ModelSquareView DeepSeek tools card', () => {
  it('does not request or show tool prices when the catalog has no DeepSeek models', async () => {
    const wrapper = await mountView()

    expect(get.mock.calls.some(([url]) => url === '/model-square/deepseek-tools')).toBe(false)
    expect(getDeepSeekTools).not.toHaveBeenCalled()
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
  })

  it.each(['empty platform', 'group platform only', 'model name only', 'inaccessible group'] as const)(
    'requires an accessible actual DeepSeek model before loading tool prices (%s)',
    async (scenario) => {
      const deepSeekGroup = group(5, 'DeepSeek group', 'deepseek', 0.6)
      const supportedModels = scenario === 'empty platform'
        ? []
        : [model(scenario === 'model name only' ? 'deepseek-chat' : 'model-a', scenario === 'inaccessible group' ? 'deepseek' : 'openai')]
      if (scenario !== 'inaccessible group') catalog.groups.push(deepSeekGroup)
      catalog.channels.push(channel('Potential DeepSeek channel', [{
        platform: scenario === 'group platform only' || scenario === 'model name only' ? 'openai' : 'deepseek',
        groups: [deepSeekGroup],
        supported_models: supportedModels,
      }]))
      const wrapper = await mountView()

      expect(getDeepSeekTools).not.toHaveBeenCalled()
      expect(get.mock.calls.some(([url]) => url === '/model-square/deepseek-tools')).toBe(false)
      expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    },
  )

  it('loads the tools once and shows one collective card in the grid without inflating model counts', async () => {
    addDeepSeekCatalog()
    const wrapper = await mountView()

    expect(getDeepSeekTools).toHaveBeenCalledTimes(1)
    expect(get.mock.calls.map(([url]) => url).indexOf('/model-square/deepseek-tools'))
      .toBeGreaterThan(get.mock.calls.map(([url]) => url).indexOf('/model-square/catalog'))
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    expect(wrapper.get('[data-platform=""] .platform-count').text()).toBe('8')
    expect(wrapper.get('[data-platform="deepseek"] .platform-count').text()).toBe('2')

    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(wrapper.get('[data-platform=""]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('.deepseek-tools-card')).toHaveLength(1)
    expect(wrapper.find('.model-card-grid .deepseek-tools-card').exists()).toBe(true)
    expect(wrapper.get('.deepseek-tools-card').findAll('[data-deepseek-tool]').map((row) => row.attributes('data-deepseek-tool')))
      .toEqual(['search', 'fetch', 'ocr', 'tts', 'asr'])
    expect(cardNames(wrapper)).toEqual(['deepseek-chat', 'deepseek-reasoner'])
    expect(wrapper.get('[data-group-id="5"] .group-option-details').text()).toContain('modelSquare.modelCount 2')
    expect(wrapper.get('[data-platform=""] .platform-count').text()).toBe('8')
    expect(wrapper.get('[data-platform="deepseek"] .platform-count').text()).toBe('2')
  })

  it('follows actual filtered models across platform and composite-group changes without refetching', async () => {
    addDeepSeekCatalog()
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')
    expect(wrapper.findAll('.deepseek-tools-card')).toHaveLength(1)

    await wrapper.get('[data-platform="deepseek"]').trigger('click')
    expect(wrapper.findAll('.deepseek-tools-card')).toHaveLength(1)
    await wrapper.get('[data-platform="openai"]').trigger('click')
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)

    await wrapper.get('[data-platform=""]').trigger('click')
    await wrapper.get('[data-group-id="4"]').trigger('click')
    expect(cardNames(wrapper)).toContain('deepseek-chat')
    expect(wrapper.findAll('.deepseek-tools-card')).toHaveLength(1)

    await wrapper.get('[data-platform="openai"]').trigger('click')
    expect(wrapper.get('[data-group-id="4"]').attributes('aria-pressed')).toBe('true')
    expect(cardNames(wrapper)).toEqual(['composite-openai'])
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)

    await wrapper.get('[data-platform=""]').trigger('click')
    await wrapper.get('[data-group-id="1"]').trigger('click')
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    expect(getDeepSeekTools).toHaveBeenCalledTimes(1)
  })

  it('renders the configured unit prices and applies only the selected group rate when enabled', async () => {
    addDeepSeekCatalog()
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')
    const prices = () => wrapper.get('.deepseek-tools-card').findAll('.tool-price-value').map((price) => price.text())

    expect(prices()).toEqual(['$0.005', '$0.005', '$0.0015', '$300', '$0.78'])
    expect(wrapper.find('.deepseek-tools-card .tool-original-price').exists()).toBe(false)
    const unitLabels = ['search', 'fetch', 'ocr', 'tts', 'asr'].map((tool) =>
      wrapper.get(`[data-deepseek-tool="${tool}"] .tool-price-unit`).text())
    expect(unitLabels).toEqual([
      'modelSquare.perRequest', 'modelSquare.perRequest', 'modelSquare.deepSeekTools.perPage',
      'modelSquare.deepSeekTools.perMillionCharacters', 'modelSquare.deepSeekTools.perHour',
    ])

    await wrapper.get('input[role="switch"]').setValue(true)

    expect(prices()).toEqual(['$0.003', '$0.003', '$0.0009', '$180', '$0.468'])
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-original-price').text()).toBe('$0.005')
    expect(wrapper.get('[data-deepseek-tool="tts"] .tool-original-price').text()).toBe('$300')
    expect(['search', 'fetch', 'ocr', 'tts', 'asr'].map((tool) =>
      wrapper.get(`[data-deepseek-tool="${tool}"] .tool-price-unit`).text())).toEqual(unitLabels)

    await wrapper.get('input[role="switch"]').setValue(false)

    expect(prices()).toEqual(['$0.005', '$0.005', '$0.0015', '$300', '$0.78'])
    expect(wrapper.find('.deepseek-tools-card .tool-original-price').exists()).toBe(false)
  })

  it('preserves a nonstandard tariff charge quantity and its matching price instead of assuming per-call billing', async () => {
    addDeepSeekCatalog()
    getDeepSeekTools.mockResolvedValueOnce([{
      tool: 'search', endpoint: '/v1/tools/search', unit: 'calls', units_per_charge: 1000, price: 5,
    }])
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$5')
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-unit').text())
      .toBe('modelSquare.deepSeekTools.perUnits 1,000 modelSquare.deepSeekTools.units.calls')
    expect(wrapper.get('[data-deepseek-tool="search"]').text()).toContain('/v1/tools/search')

    await wrapper.get('input[role="switch"]').setValue(true)

    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$3')
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-original-price').text()).toBe('$5')
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-unit').text())
      .toBe('modelSquare.deepSeekTools.perUnits 1,000 modelSquare.deepSeekTools.units.calls')
  })

  it.each([
    { rate: 0.25, expected: '$0.00125' },
    { rate: 0, expected: '$0' },
  ])('resets to base prices on group changes and honors a personal rate of $rate', async ({ rate, expected }) => {
    addDeepSeekCatalog()
    catalog.rates[6] = rate
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')
    await wrapper.get('input[role="switch"]').setValue(true)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$0.003')

    await wrapper.get('[data-group-id="6"]').trigger('click')

    expect((wrapper.get('input[role="switch"]').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$0.005')
    expect(wrapper.find('[data-deepseek-tool="search"] .tool-original-price').exists()).toBe(false)
    await wrapper.get('input[role="switch"]').setValue(true)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe(expected)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-original-price').text()).toBe('$0.005')
  })

  it('excludes token peak factors even while the selected subscription group has an active peak rate', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-12-02T02:00:00Z'))
    const { standard } = addDeepSeekCatalog()
    standard.subscription_type = 'subscription'
    standard.peak_rate_enabled = true
    standard.peak_start = '09:00'
    standard.peak_end = '18:00'
    standard.peak_rate_multiplier = 3
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')
    await wrapper.get('input[role="switch"]').setValue(true)

    expect(cardFor(wrapper, 'deepseek-chat').props('multiplier')).toMatchObject({
      peakActive: true, peakFactor: 3, baseValue: 0.6,
    })
    expect(cardFor(wrapper, 'deepseek-chat').props('multiplier').value).toBeCloseTo(1.8)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$0.003')
    expect(wrapper.get('[data-deepseek-tool="tts"] .tool-price-value').text()).toBe('$180')
  })

  it('keeps the model catalog and pricing usable when the optional tools request fails', async () => {
    addDeepSeekCatalog()
    getDeepSeekTools.mockRejectedValueOnce(new Error('Tool pricing unavailable'))
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(getDeepSeekTools).toHaveBeenCalledTimes(1)
    expect(cardNames(wrapper)).toEqual(['deepseek-chat', 'deepseek-reasoner'])
    expect(cardFor(wrapper, 'deepseek-chat').props('variant').pricing).toEqual(pricing(0.000002))
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    expect(wrapper.get('[data-platform="deepseek"] .platform-count').text()).toBe('2')
    expect(showError).not.toHaveBeenCalledWith('modelSquare.loadFailed')
    await wrapper.get('input[role="switch"]').setValue(true)
    expect(cardFor(wrapper, 'deepseek-chat').props('showMultiplier')).toBe(true)
  })

  it('does not render an empty tools card when the endpoint returns no prices', async () => {
    addDeepSeekCatalog()
    getDeepSeekTools.mockResolvedValueOnce([])
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(cardNames(wrapper)).toEqual(['deepseek-chat', 'deepseek-reasoner'])
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
  })

  it('shows models while tool prices load and ignores a response from before a catalog refresh', async () => {
    addDeepSeekCatalog()
    let resolveTariffs!: (tariffs: ReturnType<typeof deepSeekToolPrices>) => void
    getDeepSeekTools.mockReturnValueOnce(new Promise((resolve) => { resolveTariffs = resolve }))
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')

    expect(cardNames(wrapper)).toEqual(['deepseek-chat', 'deepseek-reasoner'])
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)

    getDeepSeekTools.mockResolvedValueOnce(deepSeekToolPrices().map((row) => row.tool === 'search' ? { ...row, price: 0.01 } : row))
    await refresh(wrapper)
    resolveTariffs(deepSeekToolPrices())
    await flushPromises()

    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$0.01')
  })

  it('refreshes the tool prices without duplicate cards and drops them when no accessible DeepSeek models remain', async () => {
    addDeepSeekCatalog()
    const wrapper = await mountView()
    await wrapper.get('[data-group-id="5"]').trigger('click')
    getDeepSeekTools.mockResolvedValueOnce(deepSeekToolPrices().map((row) => row.tool === 'search' ? { ...row, price: 0.01 } : row))

    await refresh(wrapper)

    expect(getDeepSeekTools).toHaveBeenCalledTimes(2)
    expect(wrapper.findAll('.deepseek-tools-card')).toHaveLength(1)
    expect(wrapper.get('[data-deepseek-tool="search"] .tool-price-value').text()).toBe('$0.01')
    catalog = catalogFixture()
    await refresh(wrapper)

    expect(getDeepSeekTools).toHaveBeenCalledTimes(2)
    expect(wrapper.find('.deepseek-tools-card').exists()).toBe(false)
    expect(cardNames(wrapper)).toEqual(['basic-only', 'shared-model'])
    expect(wrapper.find('[data-platform="deepseek"]').exists()).toBe(false)
  })
})
