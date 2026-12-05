<template>
  <article class="deepseek-tools-card" :aria-label="t('modelSquare.deepSeekTools.title')">
    <header class="tool-header">
      <div class="tool-header-badges">
        <span class="tool-brand"><PlatformIcon platform="deepseek" size="sm" aria-hidden="true" /> DeepSeek</span>
        <span class="tool-kind">{{ t('modelSquare.deepSeekTools.kind') }}</span>
      </div>
      <h3 class="tool-title">{{ t('modelSquare.deepSeekTools.title') }}</h3>
    </header>

    <dl class="tool-price-list">
      <div v-for="tariff in tariffs" :key="tariff.tool" :data-deepseek-tool="tariff.tool" class="tool-price-row">
        <dt class="tool-details">
          <span class="tool-icon"><Icon :name="toolIcons[tariff.tool]" size="sm" aria-hidden="true" /></span>
          <span class="min-w-0">
            <span class="tool-name">{{ t(`modelSquare.deepSeekTools.tools.${tariff.tool}`) }}</span>
            <code class="tool-path">{{ tariff.endpoint }}</code>
          </span>
        </dt>
        <dd class="tool-cost">
          <div class="tool-price-line">
            <span class="tool-price-value" :class="{ 'tool-price-value--adjusted': showMultiplier }">{{ priceFor(tariff) }}</span>
            <span class="tool-price-unit">{{ unitFor(tariff) }}</span>
          </div>
          <del v-if="showMultiplier" class="tool-original-price">{{ formatModelPrice(tariff.price) }}</del>
        </dd>
      </div>
    </dl>

    <footer class="tool-footer">
      <span>{{ t('modelSquare.deepSeekTools.reference') }}</span>
      <span v-if="showMultiplier" class="tool-multiplier" :title="t('modelSquare.deepSeekTools.rate')">
        <Icon name="bolt" size="xs" aria-hidden="true" /> ×{{ Number(multiplier.toPrecision(8)) }}
      </span>
    </footer>
  </article>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { DeepSeekToolTariff } from '@/api/modelSquare'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import modelSquareMessages from '@/i18n/modelSquare'
import { formatModelPrice } from '@/utils/modelSquare'

const props = defineProps<{
  tariffs: DeepSeekToolTariff[]
  multiplier: number
  showMultiplier: boolean
}>()

const { t, n } = useI18n({ useScope: 'local', messages: modelSquareMessages })

const toolIcons = {
  search: 'search', fetch: 'globe', ocr: 'document', tts: 'chatBubble', asr: 'chat',
} as const

function priceFor(tariff: DeepSeekToolTariff): string {
  return formatModelPrice(tariff.price, { multiplier: props.showMultiplier ? props.multiplier : 1 })
}

function unitFor(tariff: DeepSeekToolTariff): string {
  const units = tariff.units_per_charge
  if (tariff.unit === 'characters' && units === 1_000_000) return t('modelSquare.deepSeekTools.perMillionCharacters')
  if (tariff.unit === 'seconds' && units === 3600) return t('modelSquare.deepSeekTools.perHour')
  if (tariff.unit === 'calls' && units === 1) return t('modelSquare.perRequest')
  if (tariff.unit === 'pages' && units === 1) return t('modelSquare.deepSeekTools.perPage')
  return t('modelSquare.deepSeekTools.perUnits', {
    count: n(units),
    unit: t(`modelSquare.deepSeekTools.units.${tariff.unit}`),
  })
}
</script>

<style scoped>
.deepseek-tools-card {
  @apply flex min-w-0 flex-col overflow-hidden rounded-[20px] border border-[#eaeaea] bg-white dark:border-dark-700 dark:bg-dark-900;
  box-shadow: 0 1px 2px rgb(0 0 0 / 2%), 0 8px 24px rgb(0 0 0 / 4%);
}

.tool-header {
  @apply border-b border-gray-100 px-4 pb-3 pt-3.5 dark:border-dark-700;
  background: radial-gradient(ellipse at 0% 0%, rgb(13 148 136 / 8%), transparent 64%);
}

.tool-header-badges {
  @apply mb-2.5 flex flex-wrap items-center justify-between gap-2;
}

.tool-brand,
.tool-kind {
  @apply inline-flex items-center gap-1.5 rounded-full px-2.5 py-1.5 text-xs font-medium leading-none;
}

.tool-brand {
  @apply bg-primary-50 font-semibold uppercase text-primary-700 dark:bg-primary-900/30 dark:text-primary-300;
}

.tool-kind {
  @apply bg-[#f5f5f5] text-gray-600 dark:bg-dark-800 dark:text-gray-300;
}

.tool-title {
  @apply text-lg font-bold leading-snug text-gray-950 dark:text-gray-50;
}

.tool-price-list {
  @apply mx-4 my-3 divide-y divide-gray-200/80 rounded-[14px] border border-[#f0f0f0] bg-[#fafafa] px-2.5 dark:divide-dark-700 dark:border-dark-700 dark:bg-dark-800;
}

.tool-price-row {
  @apply flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5 py-2;
}

.tool-details {
  @apply flex min-w-0 items-center gap-2;
}

.tool-icon {
  @apply inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-white text-primary-700 ring-1 ring-inset ring-gray-200/80 dark:bg-dark-900 dark:text-primary-300 dark:ring-dark-700;
}

.tool-name {
  @apply block text-xs font-semibold text-gray-800 dark:text-gray-100;
}

.tool-path {
  @apply block text-[10px] text-gray-500 dark:text-gray-400;
  overflow-wrap: anywhere;
}

.tool-cost {
  @apply ml-auto min-w-0 max-w-full text-right;
}

.tool-price-line {
  @apply flex flex-wrap items-baseline justify-end gap-x-1;
}

.tool-price-value {
  @apply min-w-0 text-sm font-bold tabular-nums text-gray-950 dark:text-gray-50;
  font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, Consolas, monospace;
  overflow-wrap: anywhere;
}

.tool-price-value--adjusted {
  @apply text-primary-700 dark:text-primary-300;
}

.tool-price-unit,
.tool-original-price {
  @apply text-[10px] leading-4 text-gray-500 dark:text-gray-400;
  overflow-wrap: anywhere;
}

.tool-footer {
  @apply mt-auto flex flex-wrap items-center justify-between gap-2 border-t border-[#eaeaea] bg-[#fbfbfb] px-4 py-2.5 text-[11px] leading-4 text-gray-500 dark:border-dark-700 dark:bg-dark-800/65 dark:text-gray-400;
}

.tool-multiplier {
  @apply inline-flex items-center gap-0.5 rounded-full bg-primary-50 px-1.5 py-0.5 font-semibold tabular-nums text-primary-700 dark:bg-primary-900/30 dark:text-primary-300;
}
</style>
