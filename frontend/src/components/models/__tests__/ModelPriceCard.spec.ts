import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, type DOMWrapper } from '@vue/test-utils'
import ModelPriceCard from '../ModelPriceCard.vue'
import type { ChannelTimePricing, UserPricingInterval } from '@/api/channels'
import type { ModelPricingVariant, ModelSquareModel } from '@/utils/modelSquare'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, values?: Record<string, unknown>) =>
        values ? `${key} ${Object.values(values).join(' ')}` : key,
    }),
  }
})

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn() }),
}))

enableAutoUnmount(afterEach)
afterEach(() => vi.useRealTimers())

const model: ModelSquareModel = {
  key: 'gemini::gemini-3.1-flash-image',
  name: 'gemini-3.1-flash-image',
  platform: 'gemini',
  channelNames: ['Gemini'],
  groupIds: [1],
  variants: [],
}

function imageVariant(
  perRequestPrice: number | null,
  intervals: UserPricingInterval[] = [],
): ModelPricingVariant {
  return {
    channelName: 'Gemini',
    groupIds: [1],
    pricing: {
      billing_mode: 'image',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: 0.0001,
      per_request_price: perRequestPrice,
      intervals,
    },
  }
}

function mountCard(
  perRequestPrice: number | null,
  showMultiplier = false,
  intervals: UserPricingInterval[] = [],
) {
  return mount(ModelPriceCard, {
    props: {
      model,
      variant: imageVariant(perRequestPrice, intervals),
      showMultiplier,
      multiplier: showMultiplier
        ? {
            value: 0.6,
            baseValue: 0.6,
            source: 'group',
            imageIndependent: false,
            peakActive: false,
            peakFactor: 1,
          }
        : null,
    },
    global: {
      stubs: {
        Icon: true,
        PlatformIcon: true,
        Teleport: true,
      },
    },
  })
}

describe('ModelPriceCard image pricing', () => {
  it('uses the configured per-request image price instead of the image token price', () => {
    const wrapper = mountCard(0.1)

    expect(wrapper.get('.price').text()).toBe('$0.1')
    expect(wrapper.text()).not.toContain('$0.0001')
  })

  it('keeps the per-request image price fixed when multiplier display is enabled', () => {
    const wrapper = mountCard(0.1, true)

    expect(wrapper.classes()).not.toContain('premium-model-card--adjusted')
    expect(wrapper.get('.price').text()).toBe('$0.1')
    expect(wrapper.find('.base-price').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('$0.06')
  })

  it('does not fall back to image token pricing when no per-request price is configured', () => {
    const wrapper = mountCard(null)
    expect(wrapper.get('.price').text()).toBe('\u2014')
    expect(wrapper.text()).not.toContain('$0.0001')
  })

  it('shows configured image resolution tiers when the default price is empty', () => {
    const intervals: UserPricingInterval[] = [
      {
        min_tokens: 0,
        max_tokens: null,
        tier_label: '1K',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        per_request_price: 0.04,
      },
      {
        min_tokens: 0,
        max_tokens: null,
        tier_label: '2K',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        per_request_price: 0.04,
      },
      {
        min_tokens: 0,
        max_tokens: null,
        tier_label: '4K',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        per_request_price: 0.09,
      },
    ]
    const wrapper = mountCard(null, true, intervals)

    expect(wrapper.findAll('.metric-tier').map((tier) => tier.text())).toEqual(['1K', '2K', '4K'])
    expect(wrapper.findAll('.price').map((price) => price.text())).toEqual(['$0.04', '$0.04', '$0.09'])
    expect(wrapper.find('.base-price').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('$0.0001')
  })

  it('uses the per-request price column in the image tier dialog', async () => {
    const intervals: UserPricingInterval[] = [{
      min_tokens: 0,
      max_tokens: null,
      tier_label: '4K',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      per_request_price: 0.09,
    }]
    const wrapper = mountCard(null, false, intervals)

    await wrapper.get('.tier-btn').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')

    expect(dialog.findAll('th').map((heading) => heading.text())).toEqual([
      'modelSquare.interval',
      'modelSquare.imageOutput',
    ])
    expect(dialog.text()).toContain('4K')
    expect(dialog.text()).toContain('$0.09')
    expect(dialog.text()).toContain('modelSquare.perRequest')
    expect(dialog.text()).not.toContain('modelSquare.input')
  })

})

function videoVariant(
  perSecondPrice: number | null,
  intervals: UserPricingInterval[] = [],
): ModelPricingVariant {
  return {
    channelName: 'SuperGrok Heavy',
    groupIds: [1],
    pricing: {
      billing_mode: 'video',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: perSecondPrice,
      intervals,
    },
  }
}

function mountVideoCard(
  perSecondPrice: number | null,
  intervals: UserPricingInterval[] = [],
) {
  return mount(ModelPriceCard, {
    props: {
      model: {
        ...model,
        name: 'grok-imagine-video-1.5',
        platform: 'grok',
      },
      variant: videoVariant(perSecondPrice, intervals),
      showMultiplier: false,
      multiplier: null,
    },
    global: {
      stubs: {
        Icon: true,
        PlatformIcon: true,
        Teleport: true,
      },
    },
  })
}

function referenceVariant(tiers: Record<string, number | null>, fallback: number | null = null) {
  const variant = videoVariant(fallback, Object.entries(tiers).map(([tier_label, per_request_price]) => ({
    min_tokens: 0, max_tokens: null, tier_label, input_price: null, output_price: null,
    cache_write_price: null, cache_read_price: null, per_request_price,
  })))
  variant.pricing!.billing_mode = 'per_request'
  return variant
}

describe('ModelPriceCard video pricing', () => {
  it.each([
    ['happywan-seconds', '720p', 0.135],
    ['muse2', '720p', 0.01],
    ['pixverse-v7', '2k', 0.38],
    ['seedance-2.5', '480p', 0.15],
    ['seedance-2.6', '4k', 1.2],
    ['happywanJM', '1080p', 0.25],
  ] as const)('shows generation and reference seconds for %s without a separate reference tier', async (name, resolution, rate) => {
    const variant = referenceVariant({ [resolution.toUpperCase()]: rate })
    variant.pricing!.billing_mode = 'video'
    const wrapper = mountAdjustedCard(variant, 0.5)
    await wrapper.setProps({ model: { ...model, name, platform: 'openai' } })
    await wrapper.get('.tier-btn').trigger('click')
    for (const comparison of [wrapper.get('.card-comparison'), wrapper.get('[role="dialog"] .video-comparison')]) {
      expect(comparison.get('th[scope="row"]').text()).toBe(resolution)
      expect(comparison.findAll('caption')).toHaveLength(name === 'seedance-2.5' ? 1 : 0)
      expect(comparison.findAll('thead th').map(el => el.text())).toEqual([
        'modelSquare.resolution', 'modelSquare.generationPrice', 'modelSquare.withReference',
      ])
      expect(comparison.findAll('strong').map(el => el.text())).toEqual(['$' + rate, '$' + rate])
      expect(comparison.findAll('.price-unit').map(el => el.text())).toEqual(['modelSquare.referenceUnit', 'modelSquare.referenceUnit'])
      expect(comparison.get('td:last-child').text()).toMatch(/^\+\s*\$/)
      expect(comparison.find('button, input, select, s, .rate-pill').exists()).toBe(false)
    }
  })

  it('orders video tiers, applies the configured fallback and preserves zero rates', async () => {
    const variant = referenceVariant({ '2K': 0.38, '480p': 0, '720p': 0.13 }, 0.22)
    variant.pricing!.billing_mode = 'video'
    const wrapper = mountAdjustedCard(variant)
    await wrapper.setProps({ model: { ...model, name: 'pixverse-v7' } })
    expect(wrapper.findAll('.card-comparison tbody tr').map(row => [
      row.get('th').text(), ...row.findAll('strong').map(price => price.text()),
    ])).toEqual([
      ['480p', '$0', '$0'],
      ['720p', '$0.13', '$0.13'],
      ['1080p', '$0.22', '$0.22'],
      ['2k', '$0.38', '$0.38'],
    ])
  })

  it.each(['muse-video-2', 'minimax-h3', 'kling-4.5', 'seedance-2.0-fast'])('does not invent a reference fee for %s billed per second', async name => {
    const wrapper = mountVideoCard(0.1)
    await wrapper.setProps({ model: { ...model, name, platform: 'openai' } })
    expect(wrapper.find('.video-comparison').exists()).toBe(false)
    expect(wrapper.get('.price').text()).toBe('$0.1')
  })

  it.each(['seedance-2.0-fast', 'seedance-2.6-flash', 'happywan'])('shows the fixed fee and per-second surcharge without a duration estimate for %s', async name => {
    const wrapper = mountAdjustedCard(referenceVariant({ '720p': 2, 'reference-720p': 0.1 }), 0.5)
    await wrapper.setProps({ model: { ...model, name, platform: 'openai' } })
    const prices = () => wrapper.findAll('.card-comparison strong').map(el => el.text())
    await wrapper.get('.tier-btn').trigger('click')
    for (const comparison of [wrapper.get('.card-comparison'), wrapper.get('[role="dialog"] .video-comparison')]) {
      expect(comparison.findAll('strong').map(el => el.text())).toEqual(['$1', '$0.05'])
      expect(comparison.findAll('s').map(el => el.text())).toEqual(['$2', '$0.1'])
      expect(comparison.findAll('.price-unit').map(el => el.text())).toEqual(['modelSquare.perVideo', 'modelSquare.referenceUnit'])
      expect(comparison.get('td:last-child').text()).toMatch(/\+\s*\$0\.05/)
      expect(comparison.get('.rate-pill').text()).toBe('×0.5')
      expect(comparison.text()).not.toContain('reference-720p')
      expect(comparison.find('.duration-options, button, input, select').exists()).toBe(false)
      expect(comparison.text()).not.toMatch(/modelSquare\.(referenceDuration|referenceEstimate)/)
    }
    await wrapper.setProps({ showMultiplier: false })
    expect(prices()).toEqual(['$2', '$0.1'])
    expect(wrapper.find('.rate-pill, s').exists()).toBe(false)
  })

  it('pairs unordered labels by resolution and never assumes a missing surcharge is free', async () => {
    const variant = referenceVariant({
      'reference-1080p': 0, ' Reference-480P ': 2, '720p': 3.8, '480P': 2, '1080p': 7,
    })
    const wrapper = mountAdjustedCard(variant, 1, false)
    await wrapper.setProps({ model: { ...model, name: 'happywan', platform: 'openai' } })
    const table = wrapper.get('.card-comparison table')
    expect(table.findAll('thead th').map(el => el.text())).toEqual([
      'modelSquare.resolution', 'modelSquare.generationPrice', 'modelSquare.withReference',
    ])
    expect(table.findAll('tbody tr').map(tr => [
      tr.get('th').text(), ...tr.findAll('td').map(td => td.find('strong').exists() ? td.get('strong').text() : td.text()),
    ])).toEqual([
      ['480p', '$2', '$2'],
      ['720p', '$3.8', 'modelSquare.noPricing'],
      ['1080p', '$7', '$0'],
    ])
  })

  it('uses the fallback for generation only and preserves ordinary request cards', async () => {
    const variant = referenceVariant({ 'reference-720p': 0.5 }, 1)
    const wrapper = mountAdjustedCard(variant, 1, false)
    expect(wrapper.find('.video-comparison').exists()).toBe(false)
    await wrapper.setProps({ model: { ...model, name: 'seedance-2.6-flash' } })
    expect(wrapper.findAll('strong').map(el => el.text())).toEqual(['$1', '$0.5'])
    await wrapper.setProps({ variant: referenceVariant({ '720p': 2 }) })
    expect(wrapper.find('.video-comparison').exists()).toBe(false)
    expect(wrapper.get('.price').text()).toBe('$2')
  })

  it('shows the configured default video price per second', () => {
    const wrapper = mountVideoCard(0.1)

    expect(wrapper.get('.price').text()).toBe('$0.1')
    expect(wrapper.get('.unit').text()).toBe('modelSquare.perSecond')
    expect(wrapper.get('.type-badge').text()).toBe('modelSquare.billingVideo')
  })

  it('shows configured video resolution tiers instead of token placeholders', () => {
    const wrapper = mountVideoCard(null, [
      {
        min_tokens: 0,
        max_tokens: null,
        tier_label: '480p',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        per_request_price: 0.1,
      },
      {
        min_tokens: 0,
        max_tokens: null,
        tier_label: '720p',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        per_request_price: 0.2,
      },
    ])

    expect(wrapper.findAll('.metric-tier').map((tier) => tier.text())).toEqual(['480p', '720p'])
    expect(wrapper.findAll('.price').map((price) => price.text())).toEqual(['$0.1', '$0.2'])
    expect(wrapper.text()).not.toContain('modelSquare.input')
  })
})

function tokenVariant(inputPrice: number | null = 0.00000075): ModelPricingVariant {
  return {
    channelName: 'Codex GPT',
    groupIds: [1],
    pricing: {
      billing_mode: 'token',
      input_price: inputPrice,
      output_price: 0.0000045,
      cache_write_price: 0,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: [],
    },
  }
}

function mountAdjustedCard(variant: ModelPricingVariant, rate = 0.15, showMultiplier = true) {
  return mount(ModelPriceCard, {
    props: {
      model: { ...model, name: 'gpt-5.4-mini', platform: 'openai' },
      variant,
      showMultiplier,
      multiplier: {
        value: rate,
        baseValue: rate,
        source: 'group',
        imageIndependent: false,
        peakActive: false,
        peakFactor: 1,
      },
    },
    global: {
      stubs: { Icon: true, PlatformIcon: true, Teleport: true },
    },
  })
}

describe('ModelPriceCard group multiplier prices', () => {
  it('shows adjusted token prices with their base prices, multiplier and units', () => {
    const wrapper = mountAdjustedCard(tokenVariant())
    const rows = wrapper.findAll('.metric-box')

    expect(wrapper.classes()).toContain('premium-model-card--adjusted')
    expect(rows.map((row) => row.get('.price').text())).toEqual(['$0.1125', '$0.675', '$0', '—'])
    expect(rows.map((row) => row.get('.unit').text())).toEqual(['/ 1M', '/ 1M', '/ 1M', '/ 1M'])
    expect(rows[0].get('.base-price').text()).toBe('$0.75 / 1M')
    expect(rows[1].get('.base-price').text()).toBe('$4.5 / 1M')
    expect(rows[2].get('.base-price').text()).toBe('$0 / 1M')
    expect(wrapper.findAll('.multiplier-pill').map((pill) => pill.text())).toEqual(['×0.15', '×0.15', '×0.15'])
    expect(rows[3].find('.adjusted-meta').exists()).toBe(false)
  })

  it('restores the original token prices and removes multiplier metadata when switched off', async () => {
    const wrapper = mountAdjustedCard(tokenVariant())

    await wrapper.setProps({ showMultiplier: false })

    expect(wrapper.classes()).not.toContain('premium-model-card--adjusted')
    expect(wrapper.findAll('.price').map((price) => price.text())).toEqual(['$0.75', '$4.5', '$0', '—'])
    expect(wrapper.find('.base-price').exists()).toBe(false)
    expect(wrapper.find('.multiplier-pill').exists()).toBe(false)
    expect(wrapper.find('.price--adjusted').exists()).toBe(false)

    await wrapper.setProps({ showMultiplier: true })

    expect(wrapper.classes()).toContain('premium-model-card--adjusted')
    expect(wrapper.get('.price').text()).toBe('$0.1125')
    expect(wrapper.get('.base-price').text()).toBe('$0.75 / 1M')
    expect(wrapper.get('.multiplier-pill').text()).toBe('×0.15')
  })

  it('keeps long decimal prices and fractional multipliers in the visible text', () => {
    const wrapper = mountAdjustedCard(tokenVariant(0.00000000123456), 0.12345678)
    const input = wrapper.findAll('.metric-box')[0]

    expect(input.get('.price').text()).toBe('$0.00015241')
    expect(input.get('.base-price').text()).toBe('$0.00123456 / 1M')
    expect(input.get('.multiplier-pill').text()).toBe('×0.12345678')
  })

  it.each([0.15, 2.5])('keeps the video price per second fixed when toggling multiplier display at ×%s', async (rate) => {
    const wrapper = mountAdjustedCard(videoVariant(0.3), rate)

    for (const showMultiplier of [true, false, true]) {
      await wrapper.setProps({ showMultiplier })

      expect(wrapper.get('.price').text()).toBe('$0.3')
      expect(wrapper.get('.price').attributes('title')).toBe('$0.3')
      expect(wrapper.get('.unit').text()).toBe('modelSquare.perSecond')
      expect(wrapper.get('.type-badge').text()).toBe('modelSquare.billingVideo')
      expect(wrapper.classes()).not.toContain('premium-model-card--adjusted')
      expect(wrapper.find('.base-price, .multiplier-pill, .price--adjusted').exists()).toBe(false)
    }
  })

  it('keeps all video resolution prices fixed in the card and tier dialog with multiplier display enabled', async () => {
    const intervals: UserPricingInterval[] = [
      { tier_label: '480p', per_request_price: 0.1 },
      { tier_label: '720p', per_request_price: 0.15 },
      { tier_label: '1080p', per_request_price: 0.2 },
    ].map((tier) => ({
      min_tokens: 0,
      max_tokens: null,
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      ...tier,
    }))
    const wrapper = mountAdjustedCard(videoVariant(null, intervals))

    expect(wrapper.findAll('.metric-tier').map((tier) => tier.text())).toEqual(['480p', '720p', '1080p'])
    expect(wrapper.findAll('.price').map((price) => price.text())).toEqual(['$0.1', '$0.15', '$0.2'])
    expect(wrapper.findAll('.unit').map((unit) => unit.text())).toEqual(Array(3).fill('modelSquare.perSecond'))
    expect(wrapper.find('.base-price, .multiplier-pill').exists()).toBe(false)

    await wrapper.get('.tier-btn').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.findAll('tbody tr').map((row) => row.findAll('td')[1].text())).toEqual([
      '$0.1 modelSquare.perSecond',
      '$0.15 modelSquare.perSecond',
      '$0.2 modelSquare.perSecond',
    ])
  })
})

function timePricing(overrides: Partial<ChannelTimePricing> = {}): ChannelTimePricing {
  return {
    timezone: 'Asia/Shanghai',
    weekdays_only: true,
    periods: [
      { start_time: '22:00', end_time: '00:00', multiplier: 0.5 },
      { start_time: '09:00', end_time: '18:00', multiplier: 1.5 },
    ],
    ...overrides,
  }
}

function repeatedRateTimePricing(): ChannelTimePricing {
  return timePricing({
    periods: [
      { start_time: '09:00:00', end_time: '12:00:00', multiplier: 1.5 },
      { start_time: '18:15:30', end_time: '19:45:15', multiplier: 0.5 },
      { start_time: '14:00:00', end_time: '18:00:00', multiplier: 1.5 },
      { start_time: '22:00:00', end_time: '00:00:00', multiplier: 1.5 },
    ],
  })
}

function withTimePricing(
  variant: ModelPricingVariant,
  schedule: ChannelTimePricing | null,
): ModelPricingVariant {
  return { ...variant, pricing: { ...variant.pricing!, time_pricing: schedule } }
}

function timePricedTokenVariant(schedule = timePricing()): ModelPricingVariant {
  const variant = tokenVariant(0.000002)
  return withTimePricing({
    ...variant,
    pricing: {
      ...variant.pricing!,
      output_price: 0.000008,
      cache_write_price: 0.000001,
      cache_read_price: 0.0000002,
    },
  }, schedule)
}

function timePrices(row: DOMWrapper<Element>): string[] {
  return row.findAll('.time-price-value').map((value) => value.text())
}

function timePricedTierVariant(): ModelPricingVariant {
  const variant = timePricedTokenVariant()
  return {
    ...variant,
    pricing: {
      ...variant.pricing!,
      cache_write_1h_price: 0.000002,
      cache_write_12h_price: 0.000004,
      intervals: [
        {
          min_tokens: 0,
          max_tokens: 128_000,
          tier_label: 'Up to 128K',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_read_price: null,
          per_request_price: null,
          input_multiplier: 2,
          output_multiplier: 0.5,
          cache_write_multiplier: 3,
          cache_read_multiplier: 2,
        },
        {
          min_tokens: 128_000,
          max_tokens: null,
          tier_label: 'Above 128K',
          input_price: 0.000005,
          output_price: 0,
          cache_write_price: 0.0000025,
          cache_write_1h_price: 0.000003,
          cache_write_12h_price: 0.000004,
          cache_read_price: 0.0000003,
          per_request_price: null,
          input_multiplier: 9,
          output_multiplier: 9,
          cache_write_multiplier: 9,
          cache_read_multiplier: 9,
        },
      ],
    },
  }
}

function tierPrices(dialog: DOMWrapper<Element>): string[][] {
  return dialog.findAll('tbody tr').map((row) => row.findAll('td').slice(1).map((cell) => cell.text()))
}

describe('ModelPriceCard channel time pricing', () => {
  it.each(['omitted', 'null', 'empty'] as const)('does not add a time-pricing panel when the schedule is %s', (state) => {
    const variant = state === 'omitted'
      ? tokenVariant()
      : withTimePricing(tokenVariant(), state === 'null' ? null : timePricing({ periods: [] }))
    const wrapper = mountAdjustedCard(variant, 0.25, false)

    expect(wrapper.find('.time-pricing-panel').exists()).toBe(false)
    expect(wrapper.find('[data-time-price-period]').exists()).toBe(false)
    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$0.75', '$4.5', '$0', '—'])
  })

  it('keeps standard prices only in the main metrics and always displays the configured time-pricing section', () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    // Wednesday 10:00 in the channel timezone, inside the configured surcharge window.
    vi.setSystemTime(new Date('2026-12-02T02:00:00Z'))
    const wrapper = mountAdjustedCard(timePricedTokenVariant(), 0.25, false)
    const panel = wrapper.get('.time-pricing-panel')

    expect(panel.element.tagName).toBe('SECTION')
    expect(panel.isVisible()).toBe(true)
    expect(wrapper.find('details, summary').exists()).toBe(false)
    expect(panel.text().match(/modelSquare\.peakTimePricing/g)).toHaveLength(1)
    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$2', '$8', '$1', '$0.2'])
    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.attributes('title')))
      .toEqual(['$2', '$8', '$1', '$0.2'])
    expect(wrapper.find('.metrics-grid .base-price, .metrics-grid .multiplier-pill').exists()).toBe(false)
    expect(panel.findAll('[data-time-price-period]')).toHaveLength(2)
    expect(panel.findAll('.time-price-value')).toHaveLength(8)
    expect(panel.find('[data-time-price-period="standard"]').exists()).toBe(false)
    expect(panel.text()).not.toContain('modelSquare.timeStandard')
    expect(timePrices(panel.get('[data-time-price-period="0"]'))).toEqual(['$1', '$4', '$0.5', '$0.1'])
    expect(timePrices(panel.get('[data-time-price-period="1"]'))).toEqual(['$3', '$12', '$1.5', '$0.3'])
  })

  it('shows configured windows, timezone and channel factors under one shared heading without rate classifications', () => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(), 0.25, false)
    const panel = wrapper.get('.time-pricing-panel')
    const discount = panel.get('[data-time-price-period="0"]')
    const surcharge = panel.get('[data-time-price-period="1"]')

    expect(panel.text()).toContain('Asia/Shanghai')
    expect(panel.text().match(/modelSquare\.peakTimePricing/g)).toHaveLength(1)
    expect(panel.text()).not.toContain('modelSquare.timeDiscount')
    expect(panel.text()).not.toContain('modelSquare.timeSurcharge')
    expect(panel.text()).not.toContain('modelSquare.timeBasePrice')
    expect(discount.text()).toContain('22:00')
    expect(discount.text()).toContain('24:00')
    expect(discount.text()).toContain('×0.5')
    expect(surcharge.text()).toContain('09:00')
    expect(surcharge.text()).toContain('18:00')
    expect(surcharge.text()).toContain('×1.5')
    expect(panel.text()).toContain('modelSquare.input')
    expect(panel.text()).toContain('modelSquare.output')
    expect(panel.text()).toContain('modelSquare.cacheWrite')
    expect(panel.text()).toContain('modelSquare.cacheRead')
    expect(panel.get('.time-price-unit').text()).toBe('/ 1M')
    expect(panel.get('.time-price-list').attributes('aria-label')).toBe('modelSquare.timePriceUnit')
    expect(panel.findAll('.time-price-value').every((value) => /^\$[\d.]+$/.test(value.text()))).toBe(true)
  })

  it('groups nonadjacent windows with the same rate into one price line and simplifies only zero seconds', async () => {
    const schedule = repeatedRateTimePricing()
    const originalSchedule = JSON.stringify(schedule)
    const wrapper = mountAdjustedCard(timePricedTokenVariant(schedule), 0.25, false)
    const panel = wrapper.get('.time-pricing-panel')
    const grouped = panel.get('[data-time-price-period="0"]')
    const distinct = panel.get('[data-time-price-period="1"]')

    expect(panel.findAll('[data-time-price-period]').map((row) => row.attributes('data-time-price-period')))
      .toEqual(['0', '1'])
    expect(panel.findAll('.time-price-value')).toHaveLength(8)
    expect(panel.find('[data-time-price-period="standard"]').exists()).toBe(false)
    expect(grouped.text()).toContain('09:00–12:00')
    expect(grouped.text()).toContain('14:00–18:00')
    expect(grouped.text()).toContain('22:00–24:00')
    expect(grouped.text()).not.toMatch(/\d{2}:\d{2}:00/)
    expect(grouped.text().match(/×1\.5/g)).toHaveLength(1)
    expect(timePrices(grouped)).toEqual(['$3', '$12', '$1.5', '$0.3'])
    expect(distinct.text()).toContain('18:15:30–19:45:15')
    expect(distinct.text()).toContain('×0.5')
    expect(timePrices(distinct)).toEqual(['$1', '$4', '$0.5', '$0.1'])

    await wrapper.setProps({ showMultiplier: true })

    expect(wrapper.findAll('[data-time-price-period]')).toHaveLength(2)
    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$0.75', '$3', '$0.375', '$0.075'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$0.25', '$1', '$0.125', '$0.025'])
    expect(JSON.stringify(schedule)).toBe(originalSchedule)
  })

  it.each([
    { weekdaysOnly: true, label: 'modelSquare.timeWeekdays', absent: 'modelSquare.timeDaily' },
    { weekdaysOnly: false, label: 'modelSquare.timeDaily', absent: 'modelSquare.timeWeekdays' },
    { weekdaysOnly: undefined, label: 'modelSquare.timeDaily', absent: 'modelSquare.timeWeekdays' },
  ])('shows the schedule day restriction when weekdays_only is $weekdaysOnly', ({ weekdaysOnly, label, absent }) => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(timePricing({ weekdays_only: weekdaysOnly })), 0.25, false)
    const panel = wrapper.get('.time-pricing-panel')

    expect(panel.text()).toContain(label)
    expect(panel.text()).not.toContain(absent)
    expect(panel.text()).toContain('Asia/Shanghai')
    expect(timePrices(panel.get('[data-time-price-period="0"]'))).toEqual(['$1', '$4', '$0.5', '$0.1'])
  })

  it('combines channel time factors with group rates only when group-price display is enabled', async () => {
    const variant = timePricedTokenVariant()
    const originalPricing = JSON.stringify(variant.pricing)
    const wrapper = mountAdjustedCard(variant, 0.25, false)

    await wrapper.setProps({ showMultiplier: true })

    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$0.5', '$2', '$0.25', '$0.05'])
    expect(wrapper.find('[data-time-price-period="standard"]').exists()).toBe(false)
    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$0.25', '$1', '$0.125', '$0.025'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$0.75', '$3', '$0.375', '$0.075'])
    expect(wrapper.get('[data-time-price-period="0"]').text()).toContain('×0.5')
    expect(wrapper.get('[data-time-price-period="1"]').text()).toContain('×1.5')

    await wrapper.setProps({ showMultiplier: false })

    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$2', '$8', '$1', '$0.2'])
    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$1', '$4', '$0.5', '$0.1'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$3', '$12', '$1.5', '$0.3'])
    expect(JSON.stringify(variant.pricing)).toBe(originalPricing)
  })

  it('updates standard and time prices when switching the effective group rate', async () => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(), 0.25)

    await wrapper.setProps({
      multiplier: { ...wrapper.props('multiplier')!, value: 2, baseValue: 2, source: 'user' },
    })

    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$4', '$16', '$2', '$0.4'])
    expect(wrapper.find('[data-time-price-period="standard"]').exists()).toBe(false)
    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$2', '$8', '$1', '$0.2'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$6', '$24', '$3', '$0.6'])
  })

  it('updates the schedule and its prices when changing the selected channel variant', async () => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(), 0.25, false)
    const variant = timePricedTokenVariant(timePricing({
      timezone: 'America/New_York',
      weekdays_only: false,
      periods: [{ start_time: '12:00', end_time: '15:00', multiplier: 2 }],
    }))
    variant.pricing!.input_price = 0.000004
    variant.channelName = 'Another group channel'
    variant.groupIds = [2]

    await wrapper.setProps({ variant })

    const panel = wrapper.get('.time-pricing-panel')
    expect(panel.findAll('[data-time-price-period]')).toHaveLength(1)
    expect(panel.text()).toContain('America/New_York')
    expect(panel.text()).not.toContain('Asia/Shanghai')
    expect(panel.text()).not.toContain('22:00')
    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$4', '$8', '$1', '$0.2'])
    expect(timePrices(panel.get('[data-time-price-period="0"]'))).toEqual(['$8', '$16', '$2', '$0.4'])
  })

  it('omits unconfigured cache prices from the time panel while retaining configured zero prices', async () => {
    const variant = timePricedTokenVariant()
    variant.pricing!.cache_write_price = null
    variant.pricing!.cache_read_price = null
    const wrapper = mountAdjustedCard(variant, 0.25, false)

    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$1', '$4'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$3', '$12'])
    expect(wrapper.get('.time-pricing-panel').text()).not.toContain('modelSquare.cacheWrite')
    expect(wrapper.get('.time-pricing-panel').text()).not.toContain('modelSquare.cacheRead')

    await wrapper.setProps({
      variant: { ...variant, pricing: { ...variant.pricing!, cache_write_price: 0, cache_read_price: 0 } },
    })

    expect(timePrices(wrapper.get('[data-time-price-period="0"]'))).toEqual(['$1', '$4', '$0', '$0'])
    expect(timePrices(wrapper.get('[data-time-price-period="1"]'))).toEqual(['$3', '$12', '$0', '$0'])
    expect(wrapper.get('.time-pricing-panel').text()).toContain('modelSquare.cacheWrite')
    expect(wrapper.get('.time-pricing-panel').text()).toContain('modelSquare.cacheRead')
  })

  it('preserves second-precision windows and displays midnight as the end of the day', () => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(timePricing({
      periods: [{ start_time: '22:15:30', end_time: '00:00:00', multiplier: 0.5 }],
    })), 0.25, false)
    const period = wrapper.get('[data-time-price-period="0"]')

    expect(period.text()).toContain('22:15:30')
    expect(period.text()).toContain('24:00')
    expect(period.text()).not.toContain('24:00:00')
    expect(timePrices(period)).toEqual(['$1', '$4', '$0.5', '$0.1'])
  })

  it('keeps explicitly configured ×1 windows visible under the same heading without adding a standard row', () => {
    const wrapper = mountAdjustedCard(timePricedTokenVariant(timePricing({
      periods: [{ start_time: '08:00', end_time: '09:00', multiplier: 1 }],
    })), 0.25, false)
    const period = wrapper.get('[data-time-price-period="0"]')

    expect(period.text()).toContain('08:00–09:00')
    expect(wrapper.get('.time-pricing-panel').text()).toContain('modelSquare.peakTimePricing')
    expect(period.text()).toContain('×1')
    expect(period.text()).not.toContain('modelSquare.timeBasePrice')
    expect(period.text()).not.toContain('modelSquare.timeDiscount')
    expect(period.text()).not.toContain('modelSquare.timeSurcharge')
    expect(wrapper.find('[data-time-price-period="standard"]').exists()).toBe(false)
    expect(timePrices(period)).toEqual(['$2', '$8', '$1', '$0.2'])
  })

  it('resolves interval fallback prices and combines tier, time and group factors without multiplying explicit overrides twice', async () => {
    const variant = timePricedTierVariant()
    const originalPricing = JSON.stringify(variant.pricing)
    const wrapper = mountAdjustedCard(variant, 0.25)

    await wrapper.get('.tier-btn').trigger('click')

    const dialog = wrapper.get('[role="dialog"]')
    expect((dialog.get('select').element as HTMLSelectElement).value).toBe('standard')
    expect(dialog.findAll('option').map((option) => option.attributes('value'))).toEqual(['standard', '0', '1'])
    expect(dialog.get('option[value="standard"]').text()).toBe('modelSquare.timeBasePrice')
    expect(dialog.get('option[value="0"]').text()).toContain('22:00–24:00')
    expect(dialog.get('option[value="1"]').text()).toContain('09:00–18:00')
    expect(dialog.findAll('option').filter((option) => option.attributes('value') !== 'standard')
      .map((option) => option.text()).join(' ')).not.toMatch(/timeDiscount|timeSurcharge|timeBasePrice/)
    expect(dialog.text()).toContain('Asia/Shanghai')
    expect(dialog.text()).toContain('modelSquare.timeWeekdays')
    expect(dialog.findAll('th').map((heading) => heading.text())).toEqual([
      'modelSquare.interval', 'modelSquare.input', 'modelSquare.output', 'modelSquare.cacheWrite',
      'modelSquare.timeCacheWrite1h', 'modelSquare.timeCacheWrite12h', 'modelSquare.cacheRead',
    ])
    expect(tierPrices(dialog)).toEqual([
      ['$1', '$1', '$0.75', '$1.5', '$3', '$0.1'],
      ['$1.25', '$0', '$0.625', '$0.75', '$1', '$0.075'],
    ])

    await wrapper.get('[role="dialog"] select').setValue('0')

    expect((wrapper.get('[role="dialog"] select').element as HTMLSelectElement).value).toBe('0')
    expect(tierPrices(wrapper.get('[role="dialog"]'))).toEqual([
      ['$0.5', '$0.5', '$0.375', '$0.75', '$1.5', '$0.05'],
      ['$0.625', '$0', '$0.3125', '$0.375', '$0.5', '$0.0375'],
    ])

    await wrapper.get('[role="dialog"] select').setValue('1')

    expect(tierPrices(wrapper.get('[role="dialog"]'))).toEqual([
      ['$1.5', '$1.5', '$1.125', '$2.25', '$4.5', '$0.15'],
      ['$1.875', '$0', '$0.9375', '$1.125', '$1.5', '$0.1125'],
    ])
    expect(wrapper.findAll('.metrics-grid .price').map((price) => price.text())).toEqual(['$0.5', '$2', '$0.25', '$0.05'])

    await wrapper.setProps({ showMultiplier: false })

    expect(tierPrices(wrapper.get('[role="dialog"]'))).toEqual([
      ['$6', '$6', '$4.5', '$9', '$18', '$0.6'],
      ['$7.5', '$0', '$3.75', '$4.5', '$6', '$0.45'],
    ])
    expect(JSON.stringify(variant.pricing)).toBe(originalPricing)
  })

  it('retains each configured window as an individual tier option even when the card groups their prices', async () => {
    const variant = timePricedTierVariant()
    variant.pricing!.time_pricing = repeatedRateTimePricing()
    const wrapper = mountAdjustedCard(variant, 0.25)

    expect(wrapper.get('.time-pricing-panel').findAll('[data-time-price-period]')).toHaveLength(2)
    await wrapper.get('.tier-btn').trigger('click')

    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.findAll('option').map((option) => option.attributes('value')))
      .toEqual(['standard', '0', '1', '2', '3'])
    expect(dialog.get('option[value="0"]').text()).toContain('09:00–12:00')
    expect(dialog.get('option[value="1"]').text()).toContain('18:15:30–19:45:15')
    expect(dialog.get('option[value="2"]').text()).toContain('14:00–18:00')
    expect(dialog.get('option[value="3"]').text()).toContain('22:00–24:00')
    for (const period of ['0', '2', '3']) {
      await wrapper.get('[role="dialog"] select').setValue(period)
      expect(tierPrices(wrapper.get('[role="dialog"]'))).toEqual([
        ['$1.5', '$1.5', '$1.125', '$2.25', '$4.5', '$0.15'],
        ['$1.875', '$0', '$0.9375', '$1.125', '$1.5', '$0.1125'],
      ])
    }
    await wrapper.get('[role="dialog"] select').setValue('1')
    expect(tierPrices(wrapper.get('[role="dialog"]'))).toEqual([
      ['$0.5', '$0.5', '$0.375', '$0.75', '$1.5', '$0.05'],
      ['$0.625', '$0', '$0.3125', '$0.375', '$0.5', '$0.0375'],
    ])
  })

  it('resets the tier time selector when reopened and closes stale tier prices when the variant changes', async () => {
    const wrapper = mountAdjustedCard(timePricedTierVariant(), 0.25)

    await wrapper.get('.tier-btn').trigger('click')
    await wrapper.get('[role="dialog"] select').setValue('0')
    await wrapper.get('[role="dialog"] button[title="common.close"]').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    await wrapper.get('.tier-btn').trigger('click')

    expect((wrapper.get('[role="dialog"] select').element as HTMLSelectElement).value).toBe('standard')
    expect(tierPrices(wrapper.get('[role="dialog"]'))[0]).toEqual(['$1', '$1', '$0.75', '$1.5', '$3', '$0.1'])
    await wrapper.get('[role="dialog"] select').setValue('1')
    const nextVariant = timePricedTierVariant()
    nextVariant.pricing!.input_price = 0.000004
    nextVariant.channelName = 'New pricing channel'
    nextVariant.groupIds = [2]

    await wrapper.setProps({ variant: nextVariant })

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await wrapper.get('.tier-btn').trigger('click')
    expect((wrapper.get('[role="dialog"] select').element as HTMLSelectElement).value).toBe('standard')
    expect(tierPrices(wrapper.get('[role="dialog"]'))[0]).toEqual(['$2', '$1', '$0.75', '$1.5', '$3', '$0.1'])
  })

  it.each(['image', 'video'] as const)('ignores time pricing for %s unit prices even with group multipliers enabled', async (mode) => {
    const intervals: UserPricingInterval[] = [{
      min_tokens: 0,
      max_tokens: null,
      tier_label: 'Configured media tier',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      per_request_price: 0.3,
    }]
    const variant = withTimePricing(mode === 'image' ? imageVariant(0.3, intervals) : videoVariant(0.3, intervals), timePricing())
    const wrapper = mountAdjustedCard(variant, 0.25)

    for (const showMultiplier of [true, false, true]) {
      await wrapper.setProps({ showMultiplier })

      expect(wrapper.get('.price').text()).toBe('$0.3')
      expect(wrapper.find('.time-pricing-panel').exists()).toBe(false)
      expect(wrapper.find('.base-price, .multiplier-pill, .price--adjusted').exists()).toBe(false)
      expect(wrapper.get('.unit').text()).toBe(mode === 'image' ? 'modelSquare.perRequest' : 'modelSquare.perSecond')
    }

    await wrapper.get('.tier-btn').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.find('select').exists()).toBe(false)
    expect(tierPrices(dialog)).toEqual([[
      mode === 'image' ? '$0.3 modelSquare.perRequest' : '$0.3 modelSquare.perSecond',
    ]])
  })
})
