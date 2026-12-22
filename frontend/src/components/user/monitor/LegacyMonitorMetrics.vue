<template>
  <div class="legacy-metrics mt-2 grid grid-cols-3 gap-2.5">
    <div class="monitor-metric">
      <div class="monitor-metric-label">
        <Icon name="bolt" aria-hidden="true" />
        <span>{{ t('channelStatus.cards.responseLatency') }}</span>
      </div>
      <div class="monitor-metric-value text-gray-900 dark:text-gray-100">
        {{ formatLatency(item.primary_latency_ms) }}<span v-if="item.primary_latency_ms != null" class="monitor-metric-unit text-gray-400">ms</span>
      </div>
    </div>
    <div class="monitor-metric">
      <div class="monitor-metric-label">
        <Icon name="globe" aria-hidden="true" />
        <span>{{ t('channelStatus.cards.endpointLatency') }}</span>
      </div>
      <div data-testid="monitor-endpoint-latency" class="monitor-metric-value text-gray-900 dark:text-gray-100">
        {{ formatLatency(item.primary_ping_latency_ms) }}<span v-if="item.primary_ping_latency_ms != null" class="monitor-metric-unit text-gray-400">ms</span>
      </div>
    </div>
    <div class="monitor-metric">
      <div class="monitor-metric-label">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
          <path d="M3 12h4l3-8 4 16 3-8h4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span>{{ t('channelStatus.cards.availability', { days: window.slice(0, -1) }) }}</span>
      </div>
      <div class="monitor-metric-value monitor-availability-value" :style="{ color: hslForPct(availability) }">
        {{ availability == null ? '—' : availability.toFixed(2) }}<span v-if="availability != null" class="monitor-metric-unit">%</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { UserMonitorView } from '@/api/channelMonitor'
import { hslForPct, useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  item: UserMonitorView
  window: '7d' | '15d' | '30d'
  availability: number | null
}>()

const { t } = useI18n()
const { formatLatency } = useChannelMonitorFormat()
</script>

<style scoped>
.monitor-metric {
  @apply min-w-0 rounded-2xl border border-gray-100 bg-gray-50/80 dark:border-dark-700/60 dark:bg-dark-900/35;
  min-height: clamp(64px, 20cqw, 88px);
  padding: clamp(8px, 3cqw, 14px);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.12);
}

.monitor-metric-label {
  @apply mb-[5px] flex items-center gap-1 text-[9px] font-normal leading-[14px] text-gray-400;
}

.monitor-metric-label svg {
  width: 10px;
  height: 10px;
  flex-shrink: 0;
}

.monitor-metric-value {
  font-size: 17px;
  line-height: 1.25;
  letter-spacing: -0.5px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.monitor-availability-value {
  font-size: clamp(16px, 6.3cqw, 22px);
}

.monitor-metric-unit {
  margin-left: 2px;
  font-size: 10px;
  font-weight: 400;
  letter-spacing: 0;
}

@container (max-width: 300px) {
  .legacy-metrics {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1.2fr);
    gap: 4px;
  }

  .monitor-metric {
    padding-inline: 2px;
  }

  .monitor-metric-label {
    gap: 2px;
  }

  .monitor-metric-value {
    font-size: 14px;
  }

  .monitor-availability-value {
    font-size: 16px;
  }

  .monitor-metric-label svg {
    width: 8px;
    height: 8px;
  }

  .monitor-metric-unit {
    margin-left: 1px;
    font-size: 9px;
  }
}
</style>
