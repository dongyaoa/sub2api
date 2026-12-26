<template>
  <article
    class="premium-model-card"
    :class="{ 'premium-model-card--adjusted': showAdjustedPrice }"
    :style="platformStyle"
  >
    <div class="card-glow"></div>

    <header class="card-header">
      <div class="badge-row">
        <div class="brand-badge">
          <PlatformIcon :platform="model.platform as GroupPlatform" size="sm" />
          <span>{{ model.platform }}</span>
        </div>
        <div class="type-badge">
          {{ billingModeLabel }}<template v-if="timePricing"> · {{ t('modelSquare.timeBasePrice') }}</template>
        </div>
      </div>

      <div class="title-row">
        <button
          type="button"
          class="model-title"
          :title="`${model.name} · ${t('modelSquare.copyModel')}`"
          @click="copyModelName"
        >
          <span>{{ model.name }}</span>
        </button>
        <button
          type="button"
          class="action-btn"
          :title="t('modelSquare.copyModel')"
          @click="copyModelName"
        >
          <Icon name="copy" size="sm" />
        </button>
      </div>
    </header>

    <div v-if="!pricing" class="no-pricing">
      <Icon name="inbox" size="lg" />
      <span>{{ t('modelSquare.noPricing') }}</span>
    </div>

    <ReferenceVideoComparison
      v-else-if="referenceRows.length"
      class="card-comparison"
      :model-name="model.name"
      :rows="referenceRows"
      :per-second="pricing.billing_mode === BILLING_MODE_VIDEO"
      :format-price="videoPrice"
      :original-price="showAdjustedPrice ? videoBasePrice : undefined"
      :multiplier-label="showAdjustedPrice ? multiplierLabel : undefined"
    />

    <div v-else class="metrics-grid">
      <div
        v-for="row in priceRows"
        :key="row.key"
        class="metric-box"
        :class="metricBoxClass(row.key)"
      >
        <div class="metric-header">
          <Icon :name="row.icon" size="sm" class="metric-icon" />
          <span class="metric-label">{{ row.label }}</span>
          <span v-if="row.tier" class="metric-tier">{{ row.tier }}</span>
        </div>
        <div class="metric-value">
          <span
            class="price"
            :class="{ 'price--adjusted': showAdjustedPrice }"
            :title="primaryPrice(row.value, row.scale)"
          >{{ primaryPrice(row.value, row.scale) }}</span>
          <span class="unit">{{ displayUnit(row) }}</span>
        </div>
        <div v-if="showAdjustedPrice && row.value != null" class="adjusted-meta">
          <span class="base-price">{{ basePrice(row.value, row.scale) }} {{ displayUnit(row) }}</span>
          <span class="multiplier-pill">
            <Icon name="bolt" size="xs" class="multiplier-icon" />
            <span>×{{ multiplierLabel }}</span>
          </span>
        </div>
      </div>
    </div>

    <section v-if="timePricing" class="time-pricing-panel" :aria-label="t('modelSquare.peakTimePricing')">
      <div class="time-pricing-heading">
        <h3 class="time-pricing-title">
          <Icon name="clock" size="xs" aria-hidden="true" />
          {{ t('modelSquare.peakTimePricing') }}
        </h3>
        <span class="time-pricing-note">{{ t(timePricing.weekdays_only ? 'modelSquare.timeWeekdays' : 'modelSquare.timeDaily') }} · {{ timePricing.timezone }}</span>
      </div>
      <div v-for="rate in peakRateGroups" :key="rate.id" :data-time-price-period="rate.id" class="time-price-period">
        <div class="time-price-period-heading">
          <div class="time-period-windows">
            <span v-for="window in rate.windows" :key="window" class="time-period-window">{{ window }}</span>
            <span class="time-period-factor">×{{ rate.multiplier }}</span>
          </div>
          <span v-if="timeBaseRows.length" class="time-price-unit" :title="t('modelSquare.timePriceUnit')" aria-hidden="true">/ 1M</span>
        </div>
        <dl v-if="timeBaseRows.length" class="time-price-list" :aria-label="t('modelSquare.timePriceUnit')">
          <div v-for="row in timeBaseRows" :key="row.key" class="time-price-item">
            <dt class="time-price-label">{{ row.label }}</dt>
            <dd class="time-price-value">{{ primaryPrice(row.value, row.scale, rate.multiplier) }}</dd>
          </div>
        </dl>
      </div>
    </section>

    <footer class="card-footer">
      <div class="footer-left">
        <span class="status-dot"></span>
        <span class="channel-name" :title="channelLabel">{{ channelLabel }}</span>
      </div>
      <div class="footer-actions">
        <button
          v-if="pricing && pricing.intervals.length > 0"
          type="button"
          class="tier-btn"
          :title="t('modelSquare.tierPricing', { count: pricing.intervals.length })"
          @click="openIntervals"
        >
          <Icon name="chart" size="xs" />
        </button>
        <div class="footer-right" title="充值比例：¥1 = $1">
          <Icon name="creditCard" size="xs" class="ratio-icon" />
          <span class="ratio-currency">¥1</span>
          <span class="ratio-equals">=</span>
          <span class="ratio-currency">$1</span>
        </div>
      </div>
    </footer>

    <Teleport to="body">
      <div
        v-if="showIntervals && pricing"
        class="fixed inset-0 z-[100000] flex items-center justify-center bg-black/45 p-4"
        role="dialog"
        aria-modal="true"
        :aria-label="t('modelSquare.tierDialogTitle', { model: model.name })"
        @click.self="showIntervals = false"
      >
        <div class="flex max-h-[min(80vh,680px)] w-full max-w-2xl flex-col overflow-hidden rounded-lg bg-white shadow-2xl dark:bg-dark-900">
          <div class="flex items-center justify-between gap-3 border-b border-gray-200 px-5 py-4 dark:border-dark-700">
            <div class="min-w-0">
              <h2 class="truncate text-base font-semibold text-gray-900 dark:text-white">{{ model.name }}</h2>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('modelSquare.tierPricingTitle') }}</p>
            </div>
            <button
              type="button"
              class="btn-icon flex-shrink-0"
              :title="t('common.close')"
              @click="showIntervals = false"
            >
              <Icon name="x" size="md" />
            </button>
          </div>

          <div v-if="timePricing" class="border-b border-gray-200 px-5 py-3 dark:border-dark-700">
            <label class="flex flex-wrap items-center gap-2 text-xs font-medium text-gray-600 dark:text-gray-300">
              {{ t('modelSquare.timeTierPeriod') }}
              <select v-model="tierTimePeriod" class="input !w-auto min-w-0 max-w-full !py-1.5 !text-xs">
                <option value="standard">{{ t('modelSquare.timeBasePrice') }}</option>
                <option v-for="period in timePricePeriods" :key="period.id" :value="period.id">
                  {{ t('modelSquare.peakTimePricing') }} · {{ period.window }} · ×{{ period.multiplier }}
                </option>
              </select>
            </label>
            <p class="mt-2 break-words text-xs text-gray-500 dark:text-gray-400">
              {{ timePricing.timezone }} · {{ t(timePricing.weekdays_only ? 'modelSquare.timeWeekdays' : 'modelSquare.timeDaily') }}
              ({{ t('modelSquare.timePriceUnit') }})
            </p>
          </div>

          <div class="min-h-0 overflow-auto p-5">
            <ReferenceVideoComparison
              v-if="referenceRows.length"
              :style="platformStyle"
              :model-name="model.name"
              :rows="referenceRows"
              :per-second="pricing.billing_mode === BILLING_MODE_VIDEO"
              :format-price="videoPrice"
              :original-price="showAdjustedPrice ? videoBasePrice : undefined"
              :multiplier-label="showAdjustedPrice ? multiplierLabel : undefined"
            />
            <table v-else class="w-full min-w-[560px] text-left text-xs">
              <thead class="text-gray-500 dark:text-gray-400">
                <tr class="border-b border-gray-200 dark:border-dark-700">
                  <th class="px-2 py-2 font-medium">{{ t('modelSquare.interval') }}</th>
                  <template v-if="isRequestBasedPricing">
                    <th class="px-2 py-2 font-medium">{{ tierPriceLabel }}</th>
                  </template>
                  <template v-else>
                    <th class="px-2 py-2 font-medium">{{ t('modelSquare.input') }}</th>
                    <th class="px-2 py-2 font-medium">{{ t('modelSquare.output') }}</th>
                    <th class="px-2 py-2 font-medium">{{ t('modelSquare.cacheWrite') }}</th>
                    <th v-if="showTierCache1h" class="px-2 py-2 font-medium">{{ t('modelSquare.timeCacheWrite1h') }}</th>
                    <th v-if="showTierCache12h" class="px-2 py-2 font-medium">{{ t('modelSquare.timeCacheWrite12h') }}</th>
                    <th class="px-2 py-2 font-medium">{{ t('modelSquare.cacheRead') }}</th>
                  </template>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(interval, index) in tierIntervals"
                  :key="index"
                  class="border-b border-gray-100 last:border-0 dark:border-dark-800"
                >
                  <td class="whitespace-nowrap px-2 py-3 text-gray-700 dark:text-gray-300">
                    {{ interval.tier_label || intervalRange(interval.min_tokens, interval.max_tokens) }}
                  </td>
                  <template v-if="isRequestBasedPricing">
                    <td class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">
                      {{ primaryPrice(interval.per_request_price, 1) }}
                      <span class="ml-1 font-normal text-gray-400 dark:text-gray-500">{{ tierPriceUnit(interval.tier_label) }}</span>
                    </td>
                  </template>
                  <template v-else>
                    <td class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.input_price, 1_000_000, tierTimeMultiplier) }}</td>
                    <td class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.output_price, 1_000_000, tierTimeMultiplier) }}</td>
                    <td class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.cache_write_price, 1_000_000, tierTimeMultiplier) }}</td>
                    <td v-if="showTierCache1h" class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.cache_write_1h_price ?? null, 1_000_000, tierTimeMultiplier) }}</td>
                    <td v-if="showTierCache12h" class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.cache_write_12h_price ?? null, 1_000_000, tierTimeMultiplier) }}</td>
                    <td class="px-2 py-3 font-semibold tabular-nums" :class="priceTextClass">{{ primaryPrice(interval.cache_read_price, 1_000_000, tierTimeMultiplier) }}</td>
                  </template>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </Teleport>
  </article>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import modelSquareMessages from '@/i18n/modelSquare'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import ReferenceVideoComparison from './ReferenceVideoComparison.vue'
import { referenceVideoPrices } from './referenceVideoPricing'
import { useClipboard } from '@/composables/useClipboard'
import { platformTextClass } from '@/utils/platformColors'
import { isVideoReferenceTier, resolveIntervalPrices } from '@/utils/pricing'
import { formatModelPrice, type EffectiveMultiplier, type ModelPricingVariant, type ModelSquareModel } from '@/utils/modelSquare'
import {
  BILLING_MODE_IMAGE,
  BILLING_MODE_PER_REQUEST,
  BILLING_MODE_TOKEN,
  BILLING_MODE_VIDEO,
} from '@/constants/channel'
import type { GroupPlatform } from '@/types'

const props = defineProps<{
  model: ModelSquareModel
  variant: ModelPricingVariant | null
  showMultiplier: boolean
  multiplier: EffectiveMultiplier | null
  pricePlatform?: string
}>()

const { t } = useI18n({ useScope: 'local', messages: modelSquareMessages })
const { copyToClipboard } = useClipboard()
const showIntervals = ref(false)
const pricing = computed(() => props.variant?.pricing ?? null)
const referenceRows = computed(() => referenceVideoPrices(props.model.name, pricing.value))
const videoPrice = (value: number) => primaryPrice(value, 1)
const videoBasePrice = (value: number) => basePrice(value, 1)
const timePricing = computed(() => {
  const current = pricing.value
  return current?.billing_mode === BILLING_MODE_TOKEN && current.time_pricing?.periods.length
    ? current.time_pricing
    : null
})
const tierTimePeriod = ref('standard')
// Image and per-second video prices stay at their configured unit prices.
const showAdjustedPrice = computed(() =>
  props.showMultiplier &&
  pricing.value?.billing_mode !== BILLING_MODE_IMAGE &&
  pricing.value?.billing_mode !== BILLING_MODE_VIDEO)
const isRequestBasedPricing = computed(() =>
  pricing.value?.billing_mode === BILLING_MODE_IMAGE ||
  pricing.value?.billing_mode === BILLING_MODE_PER_REQUEST ||
  pricing.value?.billing_mode === BILLING_MODE_VIDEO)
function referenceTier(tier?: string) {
  return pricing.value?.billing_mode === BILLING_MODE_PER_REQUEST && isVideoReferenceTier(props.model.name, tier)
}
const tierPriceLabel = computed(() => {
  if (pricing.value?.billing_mode === BILLING_MODE_IMAGE) return t('modelSquare.imageOutput')
  if (pricing.value?.billing_mode === BILLING_MODE_VIDEO) return t('modelSquare.videoOutput')
  return pricing.value?.intervals.some(iv => referenceTier(iv.tier_label))
    ? t('modelSquare.unitPrice')
    : t('modelSquare.requestPrice')
})
function tierPriceUnit(tier?: string) {
  return pricing.value?.billing_mode === BILLING_MODE_VIDEO || referenceTier(tier)
    ? t('modelSquare.perSecond')
    : t('modelSquare.perRequest')
}

const billingModeLabel = computed(() => {
  switch (pricing.value?.billing_mode) {
    case BILLING_MODE_IMAGE:
      return t('modelSquare.billingImage')
    case BILLING_MODE_PER_REQUEST:
      return t('modelSquare.billingRequest')
    case BILLING_MODE_TOKEN:
      return t('modelSquare.billingToken')
    case BILLING_MODE_VIDEO:
      return t('modelSquare.billingVideo')
    default:
      return t('modelSquare.billingUnknown')
  }
})

const channelLabel = computed(() => {
  const names = props.variant ? [props.variant.channelName] : props.model.channelNames
  if (names.length === 0) return t('modelSquare.channelUnknown')
  if (names.length === 1) return names[0]
  return t('modelSquare.channelCount', { count: names.length })
})

type PriceRow = {
  key: string
  label: string
  tier?: string
  value: number | null
  scale: number
  unit: string
  icon: 'upload' | 'download' | 'database' | 'sparkles' | 'bolt'
  toneClass: string
}

const priceRows = computed<PriceRow[]>(() => {
  const value = pricing.value
  if (!value) return []

  if (value.billing_mode === BILLING_MODE_IMAGE) {
    const intervalRows = value.intervals.flatMap<PriceRow>((interval, index) =>
      interval.per_request_price == null
        ? []
        : [{
            key: `image-${index}`,
            label: t('modelSquare.imageOutput'),
            tier: interval.tier_label || intervalRange(interval.min_tokens, interval.max_tokens),
            value: interval.per_request_price,
            scale: 1,
            unit: t('modelSquare.perRequest'),
            icon: 'sparkles',
            toneClass: 'text-pink-500 dark:text-pink-400',
          }],
    )
    if (intervalRows.length > 0) return intervalRows

    return [
      {
        key: 'image',
        label: t('modelSquare.imageOutput'),
        value: value.per_request_price,
        scale: 1,
        unit: t('modelSquare.perRequest'),
        icon: 'sparkles',
        toneClass: 'text-pink-500 dark:text-pink-400',
      },
    ]
  }

  if (value.billing_mode === BILLING_MODE_PER_REQUEST) {
    const intervalRows = value.intervals.flatMap<PriceRow>((interval, index) =>
      interval.per_request_price == null
        ? []
        : [{
            key: `request-${index}`,
            label: referenceTier(interval.tier_label) ? t('modelSquare.referenceVideo') : t('modelSquare.requestPrice'),
            tier: interval.tier_label || intervalRange(interval.min_tokens, interval.max_tokens),
            value: interval.per_request_price,
            scale: 1,
            unit: tierPriceUnit(interval.tier_label),
            icon: 'bolt',
            toneClass: 'text-amber-500 dark:text-amber-400',
          }],
    )
    if (intervalRows.length > 0) return intervalRows

    return [
      {
        key: 'request',
        label: t('modelSquare.requestPrice'),
        value: value.per_request_price,
        scale: 1,
        unit: t('modelSquare.perRequest'),
        icon: 'bolt',
        toneClass: 'text-amber-500 dark:text-amber-400',
      },
    ]
  }

  if (value.billing_mode === BILLING_MODE_VIDEO) {
    const intervalRows = value.intervals.flatMap<PriceRow>((interval, index) =>
      interval.per_request_price == null
        ? []
        : [{
            key: `video-${index}`,
            label: t('modelSquare.videoOutput'),
            tier: interval.tier_label || intervalRange(interval.min_tokens, interval.max_tokens),
            value: interval.per_request_price,
            scale: 1,
            unit: t('modelSquare.perSecond'),
            icon: 'sparkles',
            toneClass: 'text-pink-500 dark:text-pink-400',
          }],
    )
    if (intervalRows.length > 0) return intervalRows

    return [
      {
        key: 'video',
        label: t('modelSquare.videoOutput'),
        value: value.per_request_price,
        scale: 1,
        unit: t('modelSquare.perSecond'),
        icon: 'sparkles',
        toneClass: 'text-pink-500 dark:text-pink-400',
      },
    ]
  }

  const rows: PriceRow[] = [
    { key: 'input', label: t('modelSquare.input'), value: value.input_price, scale: 1_000_000, unit: t('modelSquare.perMillion'), icon: 'upload' as const, toneClass: 'text-emerald-500 dark:text-emerald-400' },
    { key: 'output', label: t('modelSquare.output'), value: value.output_price, scale: 1_000_000, unit: t('modelSquare.perMillion'), icon: 'download' as const, toneClass: 'text-blue-500 dark:text-blue-400' },
    { key: 'cacheWrite', label: t('modelSquare.cacheWrite'), value: value.cache_write_price, scale: 1_000_000, unit: t('modelSquare.perMillion'), icon: 'database' as const, toneClass: 'text-amber-500 dark:text-amber-400' },
    { key: 'cacheRead', label: t('modelSquare.cacheRead'), value: value.cache_read_price, scale: 1_000_000, unit: t('modelSquare.perMillion'), icon: 'database' as const, toneClass: 'text-violet-500 dark:text-violet-400' },
  ]
  if (value.image_output_price != null && value.image_output_price > 0) {
    rows.push({ key: 'imageOutput', label: t('modelSquare.imageOutput'), value: value.image_output_price, scale: 1_000_000, unit: t('modelSquare.perMillion'), icon: 'sparkles', toneClass: 'text-pink-500 dark:text-pink-400' })
  }
  return rows
})

type TimePriceRow = Pick<PriceRow, 'key' | 'label' | 'scale'> & { value: number }

const timeBaseRows = computed<TimePriceRow[]>(() => {
  const current = pricing.value
  if (!current) return []
  return [
    ...priceRows.value,
    { key: 'cacheWrite1h', label: t('modelSquare.timeCacheWrite1h'), value: current.cache_write_1h_price, scale: 1_000_000 },
    { key: 'cacheWrite12h', label: t('modelSquare.timeCacheWrite12h'), value: current.cache_write_12h_price, scale: 1_000_000 },
  ].filter((row): row is TimePriceRow => row.value != null)
})

const timePricePeriods = computed(() =>
  (timePricing.value?.periods ?? []).map((period, index) => ({
    id: String(index),
    window: `${formatTime(period.start_time)}–${formatTime(period.end_time.replace(/^00(?=:00(?::00)?$)/, '24'))}`,
    multiplier: period.multiplier,
  })),
)

function formatTime(time: string): string {
  return time.replace(/^(\d{2}:\d{2}):00$/, '$1')
}

const peakRateGroups = computed(() => {
  const rates = new Map<number, { id: string; multiplier: number; windows: string[] }>()
  for (const period of timePricePeriods.value) {
    const rate = rates.get(period.multiplier)
    if (rate) rate.windows.push(period.window)
    else rates.set(period.multiplier, { id: period.id, multiplier: period.multiplier, windows: [period.window] })
  }
  return [...rates.values()]
})

const tierTimeMultiplier = computed(() =>
  timePricePeriods.value.find((period) => period.id === tierTimePeriod.value)?.multiplier ?? 1,
)
const tierIntervals = computed(() => {
  const current = pricing.value
  if (!current) return []
  return timePricing.value
    ? current.intervals.map((interval) => resolveIntervalPrices(interval, current))
    : current.intervals
})
const showTierCache1h = computed(() => !!timePricing.value && tierIntervals.value.some((interval) => interval.cache_write_1h_price != null))
const showTierCache12h = computed(() => !!timePricing.value && tierIntervals.value.some((interval) => interval.cache_write_12h_price != null))

function openIntervals() {
  tierTimePeriod.value = 'standard'
  showIntervals.value = true
}

watch(() => props.variant, () => { showIntervals.value = false })

const effectivePricePlatform = computed(() => props.pricePlatform || props.model.platform)

const priceTextClass = computed(() => {
  if (!showAdjustedPrice.value) return 'text-gray-900 dark:text-white'
  return platformTextClass(effectivePricePlatform.value)
})

const multiplierLabel = computed(() => {
  const value = props.multiplier?.value ?? 1
  return `${Number(value.toPrecision(8))}`
})

function primaryPrice(value: number | null, scale: number, timeMultiplier = 1): string {
  return formatModelPrice(value, {
    scale,
    multiplier: timeMultiplier * (showAdjustedPrice.value ? (props.multiplier?.value ?? 1) : 1),
    symbol: '$',
  })
}

type PlatformPalette = {
  color: string
  background: string
  glow: string
}

const PLATFORM_PALETTES: Record<string, PlatformPalette> = {
  anthropic: {
    color: '#ea580c',
    background: '#fff7ed',
    glow: 'rgba(234, 88, 12, 0.08)',
  },
  openai: {
    color: '#16a34a',
    background: '#f0fdf4',
    glow: 'rgba(22, 163, 74, 0.08)',
  },
  gemini: {
    color: '#2563eb',
    background: '#eff6ff',
    glow: 'rgba(37, 99, 235, 0.08)',
  },
  antigravity: {
    color: '#9333ea',
    background: '#faf5ff',
    glow: 'rgba(147, 51, 234, 0.08)',
  },
  grok: {
    color: '#27272a',
    background: '#e8eaed',
    glow: 'rgba(39, 39, 42, 0.07)',
  },
}

function paletteFor(platform: string): PlatformPalette {
  return PLATFORM_PALETTES[platform.toLowerCase()] ?? {
    color: '#0d9488',
    background: '#f0fdfa',
    glow: 'rgba(13, 148, 136, 0.08)',
  }
}

const platformStyle = computed(() => {
  const brand = paletteFor(props.model.platform)
  const priceBrand = paletteFor(effectivePricePlatform.value)
  return {
    '--brand-color': brand.color,
    '--brand-bg': brand.background,
    '--brand-glow': brand.glow,
    '--price-brand': priceBrand.color,
    '--price-brand-bg': priceBrand.background,
  }
})

function metricBoxClass(key: string): string {
  if (key === 'input' || key === 'request') return 'box-input'
  if (key === 'output' || key === 'image') return 'box-output'
  if (key === 'cacheWrite') return 'box-cache-write'
  if (key === 'cacheRead') return 'box-cache-read'
  return 'box-image'
}

function displayUnit(row: PriceRow): string {
  return row.scale === 1_000_000 ? '/ 1M' : row.unit
}

function basePrice(value: number | null, scale: number): string {
  return formatModelPrice(value, { scale, symbol: '$' })
}

function intervalRange(min: number, max: number | null): string {
  return max == null ? `>${min}` : `${min}–${max}`
}

async function copyModelName() {
  await copyToClipboard(props.model.name, t('modelSquare.modelCopied'))
}

function handleEscape(event: KeyboardEvent) {
  if (event.key === 'Escape') showIntervals.value = false
}

onMounted(() => window.addEventListener('keydown', handleEscape))
onBeforeUnmount(() => window.removeEventListener('keydown', handleEscape))
</script>

<style scoped>
.premium-model-card {
  container: model-card / inline-size;
  position: relative;
  display: flex;
  width: 100%;
  min-width: 0;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid #eaeaea;
  border-radius: 20px;
  background: #fff;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.02), 0 8px 24px rgba(0, 0, 0, 0.04);
  font-family: Inter, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  transition: transform 0.3s cubic-bezier(0.16, 1, 0.3, 1), box-shadow 0.3s cubic-bezier(0.16, 1, 0.3, 1);
}

.premium-model-card:hover {
  transform: translateY(-4px);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.03), 0 16px 40px rgba(0, 0, 0, 0.08);
}

.card-glow {
  position: absolute;
  z-index: 0;
  top: -50px;
  left: -50px;
  width: 200px;
  height: 200px;
  background: radial-gradient(circle, var(--brand-glow) 0%, transparent 70%);
  pointer-events: none;
}

.card-header {
  position: relative;
  z-index: 1;
  padding: 14px 16px 12px;
  border-bottom: 1px solid #f0f0f0;
}

.badge-row,
.title-row,
.metric-header,
.metric-value,
.card-footer,
.footer-left,
.footer-actions,
.footer-right {
  display: flex;
  align-items: center;
}

.badge-row,
.card-footer {
  justify-content: space-between;
}

.badge-row {
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
}

.brand-badge,
.type-badge {
  border-radius: 999px;
  font-size: 12px;
  line-height: 1;
}

.brand-badge {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  background: var(--brand-bg);
  color: var(--brand-color);
  font-weight: 600;
  text-transform: uppercase;
}

.type-badge {
  max-width: 100%;
  padding: 7px 10px;
  background: #f5f5f5;
  color: #737373;
  font-weight: 500;
  overflow-wrap: anywhere;
}

.title-row {
  min-width: 0;
  gap: 8px;
}

.model-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: #0a0a0a;
  font-size: 18px;
  font-weight: 700;
  line-height: 1.35;
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-title span {
  overflow: hidden;
  text-overflow: ellipsis;
}

.action-btn,
.tier-btn {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: 1px solid transparent;
  background: transparent;
  color: #a3a3a3;
  transition: all 0.2s ease;
}

.action-btn {
  width: 28px;
  height: 28px;
  border-radius: 8px;
}

.action-btn:hover,
.tier-btn:hover {
  border-color: #e4e4e7;
  background: #f4f4f5;
  color: #0a0a0a;
}

.card-comparison {
  position: relative;
  padding: 12px 16px 14px;
}

.metrics-grid {
  position: relative;
  z-index: 1;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  padding: 12px 16px 14px;
}

.time-pricing-panel {
  @apply relative z-[1] mx-4 mb-3.5 min-w-0 rounded-[14px] border border-[#f0f0f0] bg-[#fafafa] dark:border-dark-700 dark:bg-dark-800;
}

.time-pricing-heading {
  @apply flex min-w-0 flex-wrap items-center justify-between gap-x-2.5 gap-y-1 px-3 pb-1.5 pt-2.5;
}

.time-pricing-title {
  @apply inline-flex items-center gap-1.5 rounded-full bg-primary-50 px-2 py-1 text-xs font-semibold leading-none text-primary-700 dark:bg-primary-900/25 dark:text-primary-300;
}

.time-pricing-note {
  @apply min-w-0 text-[11px] leading-4 text-gray-500 dark:text-gray-400;
  overflow-wrap: anywhere;
}

.time-price-period {
  @apply min-w-0 px-3 pb-2.5 pt-1;
}

.time-price-period + .time-price-period {
  @apply border-t border-gray-200/70 pt-2.5 dark:border-dark-700;
}

.time-price-period-heading {
  @apply flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1;
}

.time-period-windows {
  @apply flex min-w-0 flex-wrap items-center gap-1.5;
}

.time-period-window {
  @apply min-w-0 rounded-md bg-white px-1.5 py-0.5 text-[11px] font-medium leading-4 tabular-nums text-gray-700 ring-1 ring-inset ring-gray-200/80 dark:bg-dark-900 dark:text-gray-200 dark:ring-dark-700;
  overflow-wrap: anywhere;
}

.time-period-factor {
  @apply min-w-0 text-[11px] font-medium leading-4 tabular-nums text-gray-500 dark:text-gray-400;
  overflow-wrap: anywhere;
}

.time-price-list {
  @apply mt-2 grid min-w-0 gap-x-2.5 gap-y-2 border-t border-gray-200/70 pt-2 dark:border-dark-700;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 64px), 1fr));
}

.time-price-item {
  min-width: 0;
}

.time-price-label {
  @apply mb-0.5 text-[11px] leading-4 text-gray-500 dark:text-gray-400;
  overflow-wrap: anywhere;
}

.time-price-value {
  @apply text-[13px] font-bold leading-4 tabular-nums text-gray-900 dark:text-gray-100;
  font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, Consolas, monospace;
  overflow-wrap: anywhere;
}

.premium-model-card--adjusted .time-price-value {
  color: var(--price-brand);
}

:global(.dark .premium-model-card--adjusted .time-price-value) {
  color: color-mix(in srgb, var(--price-brand) 45%, #f8fafc);
}

.time-price-unit {
  @apply text-[10px] leading-4 text-gray-500 dark:text-gray-400;
}

@container model-card (max-width: 344px) {
  .time-price-list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.metric-box {
  display: flex;
  min-width: 0;
  min-height: 76px;
  box-sizing: border-box;
  flex-direction: column;
  justify-content: flex-start;
  padding: 10px;
  border: 1px solid #f0f0f0;
  border-radius: 14px;
  background: #fafafa;
  transition: background-color 0.25s ease, border-color 0.25s ease;
}

/* Base prices are compact; adjusted prices retain room for the original and rate. */
.premium-model-card--adjusted .metric-box {
  min-height: 96px;
}

.metric-box:only-child {
  grid-column: 1 / -1;
}

.metric-box:last-child:nth-child(odd) {
  grid-column: 1 / -1;
}

.metric-header {
  min-width: 0;
  flex-wrap: wrap;
  gap: 4px 8px;
}

.metric-icon {
  flex-shrink: 0;
  color: #737373;
  transition: color 0.25s ease;
}

.metric-label {
  overflow: hidden;
  color: #737373;
  font-size: 12px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.metric-tier {
  flex-shrink: 0;
  max-width: 100%;
  margin-left: auto;
  padding: 2px 6px;
  border-radius: 4px;
  background: var(--brand-bg);
  color: var(--brand-color);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.2;
  overflow-wrap: anywhere;
}

.metric-value {
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  margin-top: auto;
  padding-top: 8px;
  gap: 4px;
}

.price {
  max-width: 100%;
  color: #0a0a0a;
  font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 18px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
  overflow-wrap: anywhere;
}

.price.price--adjusted {
  color: var(--price-brand);
}

.unit {
  flex-shrink: 0;
  color: #a3a3a3;
  font-size: 11px;
  font-weight: 500;
  white-space: nowrap;
}

.adjusted-meta {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-height: 14px;
  margin-top: 4px;
  color: #a3a3a3;
  font-size: 10px;
  font-weight: 500;
  line-height: 1.4;
}
.base-price {
  min-width: 0;
  max-width: 100%;
  color: #a3a3a3;
  font-variant-numeric: tabular-nums;
  text-decoration-line: line-through;
  text-decoration-color: #a3a3a3;
  text-decoration-thickness: 1px;
  overflow-wrap: anywhere;
}


.multiplier-pill {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 2px;
  padding: 2px 6px;
  border-radius: 999px;
  background: var(--price-brand-bg);
  color: var(--price-brand);
  font-weight: 700;
}


.multiplier-icon {
  width: 10px;
  height: 10px;
  stroke-width: 2;
}
.box-input:hover { border-color: #a7f3d0; background: #ecfdf5; }
.box-input:hover .metric-icon { color: #10b981; }
.box-output:hover { border-color: #bfdbfe; background: #eff6ff; }
.box-output:hover .metric-icon { color: #3b82f6; }
.box-cache-write:hover { border-color: #fde68a; background: #fffbeb; }
.box-cache-write:hover .metric-icon { color: #f59e0b; }
.box-cache-read:hover { border-color: #ddd6fe; background: #f5f3ff; }
.box-cache-read:hover .metric-icon { color: #8b5cf6; }
.box-image:hover { border-color: #fbcfe8; background: #fdf2f8; }
.box-image:hover .metric-icon { color: #ec4899; }

.no-pricing {
  position: relative;
  z-index: 1;
  display: flex;
  min-height: 186px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #a3a3a3;
  font-size: 13px;
  font-weight: 500;
}

.card-footer {
  position: relative;
  z-index: 1;
  margin-top: auto;
  min-width: 0;
  gap: 10px;
  padding: 10px 16px;
  border-top: 1px solid #eaeaea;
  background: #fbfbfb;
}

.footer-left {
  min-width: 0;
  gap: 8px;
  color: #737373;
  font-size: 12px;
  font-weight: 500;
}

.status-dot {
  width: 7px;
  height: 7px;
  flex-shrink: 0;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 0 2px rgba(16, 185, 129, 0.18);
}

.channel-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.footer-actions,
.footer-right {
  flex-shrink: 0;
}

.footer-actions {
  gap: 6px;
}

.tier-btn {
  width: 26px;
  height: 26px;
  border-radius: 7px;
}

.footer-right {
  gap: 5px;
  min-height: 26px;
  padding: 5px 9px;
  border: 1px solid color-mix(in srgb, var(--brand-color) 20%, #e5e7eb);
  border-radius: 8px;
  background: color-mix(in srgb, var(--brand-bg) 76%, #fff);
  color: var(--brand-color);
  font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.025);
}

.ratio-icon {
  margin-right: 1px;
  opacity: 0.72;
}

.ratio-currency {
  font-variant-numeric: tabular-nums;
}

.ratio-equals {
  color: #a3a3a3;
  font-weight: 500;
}

:global(.dark .premium-model-card) {
  border-color: #334155;
  background: #0f172a;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.18);
}

:global(.dark .premium-model-card:hover) {
  box-shadow: 0 6px 16px rgba(0, 0, 0, 0.2), 0 18px 44px rgba(0, 0, 0, 0.32);
}

:global(.dark .premium-model-card .type-badge),
:global(.dark .premium-model-card .metric-box) {
  background: #1e293b;
}

:global(.dark .premium-model-card .brand-badge),
:global(.dark .premium-model-card .metric-tier) {
  background: color-mix(in srgb, var(--brand-color) 14%, #1e293b);
  color: color-mix(in srgb, var(--brand-color) 45%, #f8fafc);
}

:global(.dark .premium-model-card .model-title) {
  color: #f8fafc;
}

:global(.dark .premium-model-card .type-badge),
:global(.dark .premium-model-card .metric-label),
:global(.dark .premium-model-card .metric-icon),
:global(.dark .premium-model-card .footer-left) {
  color: #cbd5e1;
}

:global(.dark .premium-model-card .metric-box) {
  border-color: #334155;
}

:global(.dark .premium-model-card .price) {
  color: #f8fafc;
}

:global(.dark .premium-model-card .price.price--adjusted) {
  color: color-mix(in srgb, var(--price-brand) 45%, #f8fafc);
}

:global(.dark .premium-model-card .unit),
:global(.dark .premium-model-card .adjusted-meta),
:global(.dark .premium-model-card .base-price),
:global(.dark .premium-model-card .ratio-equals),
:global(.dark .premium-model-card .no-pricing) {
  color: #94a3b8;
}

:global(.dark .premium-model-card .multiplier-pill) {
  background: color-mix(in srgb, var(--price-brand) 14%, #1e293b);
  color: color-mix(in srgb, var(--price-brand) 45%, #f8fafc);
}

:global(.dark .premium-model-card .action-btn:hover),
:global(.dark .premium-model-card .tier-btn:hover) {
  border-color: #475569;
  background: #1e293b;
  color: #f8fafc;
}

:global(.dark .premium-model-card .card-footer) {
  border-color: #334155;
  background: rgba(30, 41, 59, 0.65);
}

:global(.dark .premium-model-card .card-header) {
  border-color: #334155;
}

:global(.dark .premium-model-card .footer-right) {
  border-color: color-mix(in srgb, var(--brand-color) 34%, #334155);
  background: color-mix(in srgb, var(--brand-color) 12%, #0f172a);
  color: color-mix(in srgb, var(--brand-color) 45%, #f8fafc);
}

:global(.dark .premium-model-card .box-input:hover) { border-color: rgba(16, 185, 129, 0.45); background: rgba(16, 185, 129, 0.1); }
:global(.dark .premium-model-card .box-output:hover) { border-color: rgba(59, 130, 246, 0.45); background: rgba(59, 130, 246, 0.1); }
:global(.dark .premium-model-card .box-cache-write:hover) { border-color: rgba(245, 158, 11, 0.45); background: rgba(245, 158, 11, 0.1); }
:global(.dark .premium-model-card .box-cache-read:hover) { border-color: rgba(139, 92, 246, 0.45); background: rgba(139, 92, 246, 0.1); }
:global(.dark .premium-model-card .box-image:hover) { border-color: rgba(236, 72, 153, 0.45); background: rgba(236, 72, 153, 0.1); }

/* Narrower outer padding preserves the price area at the smaller card width. */
@container model-card (max-width: 316px) {
  .metrics-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

</style>
