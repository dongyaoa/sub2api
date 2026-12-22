<template>
  <button
    type="button"
    class="monitor-card w-full min-w-0 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
    :class="{ 'model-card': modelCard, 'legacy-card': legacy }"
    :data-provider="item.provider"
    :data-status="item.primary_status || 'unknown'"
    @click="emit('click')"
  >
    <div class="monitor-card-header flex" :class="legacy ? 'items-start gap-3' : 'items-center gap-2.5'">
      <span
        class="monitor-provider-icon grid shrink-0 place-items-center ring-1 ring-black/5 dark:ring-white/10"
        :class="[providerGradient(item.provider), providerTintClass(item.provider)]"
        :title="providerLabel(item.provider)"
      >
        <ProviderIcon :provider="item.provider" :size="modelCard ? 18 : 24" />
      </span>
      <div class="min-w-0 flex-1">
        <div
          class="monitor-card-name font-semibold text-gray-900 dark:text-gray-100"
          :class="legacy ? 'truncate' : 'break-words'"
          :title="modelCard ? item.primary_model : item.name"
        >{{ modelCard ? cardModelLabel : item.name }}</div>
        <div v-if="!modelCard" class="mt-1 flex min-w-0 items-center gap-1 text-[11px] text-slate-500 dark:text-slate-400">
          <span class="monitor-model-badge truncate" :class="{ 'legacy-badge': legacy }" :title="cardModelLabel">{{ cardModelLabel }}</span>
          <template v-if="item.group_rate_multiplier != null">
            <span
              data-testid="monitor-group-rate"
              class="shrink-0 whitespace-nowrap rounded bg-teal-50 px-1 py-0.5 text-[10.5px] font-medium text-teal-700 dark:bg-teal-500/10 dark:text-teal-300"
              :title="groupRateTitle"
            >{{ formatMultiplier(item.group_rate_multiplier) }}x</span>
          </template>
        </div>
      </div>
      <div
        data-testid="monitor-status-stack"
        class="flex shrink-0 flex-col items-end gap-1 text-xs"
        :class="{ 'self-start pt-0.5': !modelCard }"
      >
        <span
          class="inline-flex items-center gap-1.5 whitespace-nowrap font-medium"
          :class="legacy ? ['rounded-md px-2 py-[3px] leading-[18px]', statusBadgeClass(item.primary_status)] : 'monitor-status'"
        >
          <i v-if="!legacy" class="h-1.5 w-1.5 rounded-full bg-current" aria-hidden="true" />
          {{ item.primary_status ? statusLabel(item.primary_status) : t('channelStatus.cards.awaiting') }}
        </span>
        <span v-if="extraModelsCount && !modelCard" class="text-[11px] text-slate-500 dark:text-slate-400">
          {{ t('channelStatus.cards.extraModels', { n: extraModelsCount }) }}
        </span>
      </div>
    </div>

    <LegacyMonitorMetrics v-if="legacy" :item="item" :window="window" :availability="availability" />
    <div v-else class="monitor-metrics">
      <div class="response">
        <div class="metric-label">{{ t('channelStatus.cards.responseLatency') }}</div>
        <div class="response-value">
          {{ item.primary_latency_ms == null ? '—' : formatLatency(item.primary_latency_ms) }}<span
            v-if="item.primary_latency_ms != null"
            class="ml-0.5 text-[11px] font-normal tracking-normal text-slate-500 dark:text-slate-400"
          >ms</span>
        </div>
      </div>
      <div class="monitor-rates">
        <MonitorRateGauge
          v-if="!modelCard && showCacheRate"
          cache
          :percent="groupCachePercent(item.group_cache_rate)"
          :label="t('channelStatus.cards.cacheRate')"
          :title="t('channelStatus.cards.cacheRate')"
        />
        <MonitorRateGauge
          :compact="modelCard"
          :percent="availability"
          :label="t('channelStatus.cards.uptime')"
          :title="t('channelStatus.cards.availability', { days: window.slice(0, -1) })"
        />
      </div>
    </div>

    <MonitorQuotaView v-if="quotaVisible" :snapshot="item.latest_quota" />
    <MonitorTimeline
      class="mt-auto"
      :legacy="legacy"
      :buckets="item.timeline"
      :length="modelCard ? MODEL_TIMELINE_LENGTH : undefined"
      :compact="modelCard"
      :last-checked-at="lastCheckedAt"
      :stale="freshness === 'stale'"
      :now="now"
    />
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserMonitorView } from '@/api/channelMonitor'
import { providerGradient, useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { formatMultiplier } from '@/utils/formatters'
import { isChannelMonitorQuotaVisible } from '@/utils/featureFlags'
import {
  getMonitorFreshness, getMonitorLastCheckedAt, groupCachePercent, MODEL_TIMELINE_LENGTH, providerTintClass,
} from '@/utils/channelMonitorDisplay'
import LegacyMonitorMetrics from './LegacyMonitorMetrics.vue'
import MonitorTimeline from './MonitorTimeline.vue'
import MonitorRateGauge from './MonitorRateGauge.vue'
import ProviderIcon from './ProviderIcon.vue'
import MonitorQuotaView from '@/components/common/MonitorQuotaView.vue'

const props = withDefaults(defineProps<{
  item: UserMonitorView
  modelCard?: boolean
  legacy?: boolean
  showCacheRate?: boolean
  window: '7d' | '15d' | '30d'
  availabilityValue: number | null
  /** Kept for callers upgrading from the previous card; refresh is now page-wide. */
  countdownSeconds?: number
  now?: number
}>(), {
  now: () => Date.now(),
  showCacheRate: true,
})

const emit = defineEmits<{
  (e: 'click'): void
}>()

const { t } = useI18n()
const { statusLabel, statusBadgeClass, providerLabel, formatLatency, formatMonitorModel } = useChannelMonitorFormat()

// These aliases belong only to the card; keep the model ID intact for probes and details.
const cardModelLabel = computed(() => {
  switch (props.item.primary_model) {
    case 'gpt-5.6-sol': return 'GPT-5.6 Sol'
    case 'gpt-6-astra': return 'GPT-6 Astra'
    case 'gpt-6.1-sol': return 'GPT-6.1 Sol'
    case 'grok-4.5': return 'Grok 4.5'
    case 'claude-opus-4-6': return 'Claude Opus 4.6'
    case 'gemini-3.7-flash-high': return 'Gemini 3.7 Flash (high)'
    case 'gemini-3.1-pro-preview': return 'Gemini 3.1 Pro'
    case 'gemini-3-flash-preview': return 'Gemini 3 Flash'
    case 'gemini-2.5-pro': return 'Gemini 2.5 Pro'
    case 'gemini-2.5-flash': return 'Gemini 2.5 Flash'
    case 'gemini-3-pro-image-preview': return 'Gemini 3 Pro Image'
    case 'gemini-3.1-flash-image-preview': return 'Gemini 3.1 Flash Image'
    case 'claude-opus-4-7': return 'Claude Opus 4.7'
    case 'claude-sonnet-5': return 'Claude Sonnet 5'
    default: return formatMonitorModel(props.item.primary_model)
  }
})

const quotaVisible = computed(() => isChannelMonitorQuotaVisible() && !!props.item.latest_quota)
const lastCheckedAt = computed(() => getMonitorLastCheckedAt(props.item))
const freshness = computed(() => getMonitorFreshness(props.item, props.now))
const extraModelsCount = computed(() => props.item.extra_models?.length ?? 0)
const availability = computed(() => {
  const value = props.availabilityValue
  return value != null && Number.isFinite(value) && value >= 0 && value <= 100 ? value : null
})

const groupRateTitle = computed(() => {
  if (props.item.group_rate_multiplier == null) return ''
  const value = formatMultiplier(props.item.group_rate_multiplier)
  if (!props.item.group_name) return t('channelStatus.groupRateValue', { value })
  return t('channelStatus.groupRateTitle', { group: props.item.group_name, value })
})
</script>

<style scoped>
.monitor-card {
  container-type: inline-size;
}

.monitor-card:not(.legacy-card) {
  --glow: rgb(113 151 211 / 10%);
  @apply flex flex-col gap-2 rounded-[20px] border border-gray-200/90 bg-white px-4 py-3.5 text-gray-900 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-100;
  background-image: radial-gradient(ellipse 88% 85% at 100% 100%, var(--glow), transparent);
  box-shadow: 0 2px 3px rgb(20 33 46 / 2%), 0 8px 18px -12px rgb(20 33 46 / 11%);
  transition: transform 160ms, box-shadow 160ms;
}

.monitor-card[data-provider='openai'] {
  --glow: rgb(36 211 174 / 9%);
}

.monitor-card[data-provider='anthropic'] {
  --glow: rgb(245 147 75 / 10%);
}

.monitor-card[data-provider='gemini'] {
  --glow: rgb(136 121 239 / 10%);
}

.monitor-card:not(.legacy-card)[data-status='degraded'] {
  --glow: rgb(245 170 50 / 11%);
  @apply border-amber-300/80 dark:border-amber-500/40;
}

.monitor-card:not(.legacy-card):is([data-status='failed'], [data-status='error']) {
  --glow: rgb(244 78 106 / 9%);
  @apply border-rose-200 dark:border-rose-500/40;
}

@media (hover: hover) and (prefers-reduced-motion: no-preference) {
  .monitor-card:not(.legacy-card):hover {
    transform: translateY(-2px);
    box-shadow: 0 6px 18px -6px rgb(20 33 46 / 12%);
  }
}

.legacy-card {
  @apply flex flex-col rounded-[28px] border border-white/90 bg-white/75 shadow-card backdrop-blur-xl transition-shadow hover:border-emerald-200/80 hover:shadow-card-hover dark:border-dark-700/70 dark:bg-dark-800/65 dark:hover:border-emerald-500/30;
  aspect-ratio: 1.46;
  min-height: 248px;
  padding: clamp(14px, 1.25cqw, 24px);
  gap: 14px;
}

.legacy-card .monitor-card-name {
  @apply text-sm sm:text-base;
  line-height: 1.2;
}

.legacy-badge {
  @apply rounded-md bg-teal-50/50 px-1.5 py-0.5 text-[10.5px] leading-4 dark:bg-teal-950/25;
}

[data-provider='anthropic'] .legacy-badge {
  @apply bg-orange-50 dark:bg-orange-950/25;
}
[data-provider='gemini'] .legacy-badge {
  @apply bg-sky-50 dark:bg-sky-950/25;
}
[data-provider='grok'] .legacy-badge {
  @apply bg-gray-50 dark:bg-slate-700/25;
}

.monitor-provider-icon {
  @apply h-[38px] w-[38px] rounded-xl;
}

.monitor-card-name {
  font-size: 15px;
  line-height: 1.35;
  letter-spacing: -.015em;
  overflow-wrap: anywhere;
}

.monitor-status {
  @apply text-slate-500 dark:text-slate-400;
}
[data-status='operational'] .monitor-status {
  @apply text-emerald-600 dark:text-emerald-400;
}
[data-status='degraded'] :is(.monitor-status, .response-value) {
  @apply text-amber-700 dark:text-amber-400;
}
[data-status='degraded'] .monitor-status i {
  @apply rotate-45 rounded-sm;
}
:is([data-status='failed'], [data-status='error']) :is(.monitor-status, .response-value) {
  @apply text-rose-600 dark:text-rose-400;
}
:is([data-status='failed'], [data-status='error']) .monitor-status i {
  @apply rounded-sm;
}

.metric-label {
  @apply text-[11.5px] leading-4 text-slate-500 dark:text-slate-400;
}

.monitor-metrics {
  --value-size: clamp(16px, 7.6cqw, 21px);
  @apply flex items-center justify-between gap-2;
}

.response {
  min-width: 0;
}

.monitor-rates {
  display: flex;
  align-items: center;
  gap: clamp(5px, 3cqw, 14px);
}

.response-value {
  @apply mt-1 whitespace-nowrap font-semibold tabular-nums;
  font-size: var(--value-size);
  line-height: 1.2;
  letter-spacing: -.025em;
}

.model-card {
  @apply gap-2.5 rounded-2xl py-3;
  background-image: linear-gradient(110deg, var(--glow), transparent 42%);
}

.model-card .monitor-provider-icon {
  @apply h-7 w-7 rounded-lg ring-0;
}

.model-card .monitor-card-name {
  font-size: 14px;
}

.model-card .monitor-metrics {
  @apply flex-wrap gap-x-2 gap-y-1;
}

.model-card .response {
  @apply flex items-baseline gap-1.5;
}

.model-card .response-value {
  @apply mt-0 text-[15px];
}

@container (max-width: 223px) {
  .monitor-card-header {
    gap: 7px;
  }

  .monitor-card-name {
    font-size: 14px;
  }

  .monitor-metrics {
    --value-size: 15px;
    gap: 5px;
  }
}

@container (max-width: 196px) {
  .monitor-metrics {
    flex-wrap: wrap;
  }
}
</style>
