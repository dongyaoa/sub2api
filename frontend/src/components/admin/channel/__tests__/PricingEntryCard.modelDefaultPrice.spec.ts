import { flushPromises, shallowMount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import type { PricingFormEntry } from '../types'
import channelsAPI from '@/api/admin/channels'

vi.mock('@/api/admin/channels', () => ({
  default: { getModelDefaultPricing: vi.fn() },
}))

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const getModelDefaultPricing = vi.mocked(channelsAPI.getModelDefaultPricing)

function createEntry(models: string[] = []): PricingFormEntry {
  return {
    models,
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [],
    },
  }
}

function addModels(entry: PricingFormEntry, models: string[]) {
  const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
  wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', models)
  return wrapper
}

const emittedEntries = (wrapper: ReturnType<typeof shallowMount>) =>
  (wrapper.emitted('update') ?? []).map(e => e[0] as PricingFormEntry)

describe('video pricing tiers', () => {
  const fillButton = (wrapper: ReturnType<typeof shallowMount>) =>
    wrapper.findAll('button').find(button => button.text().includes('admin.channels.form.fillVideoTiers'))

  it.each([
    ['happywan', ['480p', '720p', '1080p', 'reference-480p', 'reference-720p', 'reference-1080p']],
    ['seedance-2.0-fast', ['480p', '720p', 'reference-480p', 'reference-720p']],
    ['seedance-2.6-flash', ['720p', 'reference-720p']],
    ['muse2', ['720p']],
    ['happywan-seconds', ['480p', '720p', '1080p']],
    ['seedance-2.5', ['480p', '720p', '1080p']],
    ['seedance-2.6', ['720p', '1080p', '4k']],
    ['pixverse-v7', ['480p', '720p', '1080p', '2k']],
    ['kling-4.5', ['480p', '1080p']],
    ['happywanJM', ['480p', '720p', '1080p']],
    ['minimax-h3', ['768p', '480p', '1088p', '1440p', '1536p']],
    ['minimax-h3-30s', ['768p', '480p', '1088p', '1440p', '1536p']],
    ['muse-video-2', ['720p']],
  ] as const)('adds only the supported tiers for %s and leaves prices blank', async (model, tiers) => {
    const perVideo = tiers.some(label => label.startsWith('reference-'))
    const entry: PricingFormEntry = { ...createEntry([model]), billing_mode: perVideo ? 'per_request' : 'video' }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    expect(wrapper.text()).toContain(perVideo ? 'admin.channels.form.perVideoPrices' : 'admin.channels.form.videoSecondTiers')
    await fillButton(wrapper)!.trigger('click')
    const updated = emittedEntries(wrapper).at(-1)!
    expect(updated.intervals.map(iv => iv.tier_label)).toEqual(tiers)
    expect(updated.intervals.every(iv => iv.per_request_price === null)).toBe(true)
    await wrapper.setProps({ entry: updated })
    expect(fillButton(wrapper)).toBeUndefined()
    const rows = wrapper.findAllComponents({ name: 'IntervalRow' })
    expect(rows).toHaveLength(tiers.length)
    expect(rows.every(row => row.props('videoTier') === true)).toBe(true)
  })

  it('unites model tiers and preserves manual prices, even for differently cased labels', async () => {
    const entry: PricingFormEntry = { ...createEntry(['kling-4.5', 'seedance-2.6']), billing_mode: 'video' }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    await wrapper.findAll('button').find(button => button.text().includes('admin.channels.form.addTier'))!.trigger('click')
    const first = emittedEntries(wrapper).at(-1)!
    const existing = { ...first.intervals[0], tier_label: '1080P', per_request_price: '0.30' }
    await wrapper.setProps({ entry: { ...first, intervals: [existing] } })
    await fillButton(wrapper)!.trigger('click')
    const updated = emittedEntries(wrapper).at(-1)!
    expect(updated.intervals.map(iv => iv.tier_label)).toEqual(['1080P', '480p', '720p', '4k'])
    expect(updated.intervals[0]).toEqual(existing)
  })

  it.each([
    ['happywan', 'happywanJM'],
    ['seedance-2.0-fast', 'muse2'],
    ['seedance-2.6-flash', 'muse2'],
  ])('explains when %s and %s need separate pricing rules in the same group', (fixed, timed) => {
    const entry: PricingFormEntry = { ...createEntry([fixed, timed]), billing_mode: 'video' }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    expect(wrapper.text()).toContain('admin.channels.form.separateVideoPrices')
    expect(fillButton(wrapper)).toBeUndefined()
    expect(wrapper.emitted('update')).toBeUndefined()
  })
})

describe('PricingEntryCard default price auto-fill', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getModelDefaultPricing.mockResolvedValue({ found: true, input_price: 3e-6, output_price: 15e-6 })
  })

  it('auto-fills the default price when a model is added to an empty entry', async () => {
    const wrapper = addModels(createEntry(), ['claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).toHaveBeenCalledTimes(1)
    expect(getModelDefaultPricing).toHaveBeenCalledWith('claude-opus-4-8')
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-8'],
      input_price: 3,
      output_price: 15,
    })
  })

  it('does not overwrite prices when appending a model to an entry that already has one', async () => {
    const entry = createEntry(['claude-opus-4-7'])
    const wrapper = addModels(entry, ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-7', 'claude-opus-4-8'],
    })
    for (const emitted of emittedEntries(wrapper)) {
      expect(emitted.input_price).toBeNull()
      expect(emitted.output_price).toBeNull()
      expect(emitted.cache_write_price).toBeNull()
      expect(emitted.cache_read_price).toBeNull()
    }
  })

  it('does not auto-fill a shared price when several models are added to an empty entry at once', async () => {
    const wrapper = addModels(createEntry(), ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-7', 'claude-opus-4-8'],
      input_price: null,
      output_price: null,
    })
  })

  it('keeps manual prices untouched when a model is appended', async () => {
    const entry = { ...createEntry(['claude-opus-4-7']), input_price: '1.5' }
    const wrapper = addModels(entry, ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    for (const emitted of emittedEntries(wrapper)) {
      expect(emitted.input_price).toBe('1.5')
    }
  })

  it.each([
    ['muse-video', '5s', '10s'],
    ['muse-video-60s', '5s', '10s'],
    ['magi-2', 'standard', 'premium'],
    ['other-model', '', ''],
  ] as const)('offers named task tiers for %s in a normal group', async (model, first, second) => {
    const entry: PricingFormEntry = { ...createEntry([model]), billing_mode: 'per_request' }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    await wrapper.get('div.cursor-pointer').trigger('click')
    const addTier = wrapper.findAll('button').find(button => button.text().includes('admin.channels.form.addTier'))!
    await addTier.trigger('click')
    const updated = emittedEntries(wrapper).at(-1)!
    expect(updated.intervals.map(interval => interval.tier_label)).toEqual([first])
    await wrapper.setProps({ entry: updated })
    await addTier.trigger('click')
    expect(emittedEntries(wrapper).at(-1)!.intervals.map(interval => interval.tier_label)).toEqual([first, second])
  })
})
