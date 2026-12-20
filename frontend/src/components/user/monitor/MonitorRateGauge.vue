<template>
  <div
    class="rate-gauge"
    :class="[cache ? 'cache-meter' : 'availability-ring', { compact }]"
    :style="cache ? undefined : { color: hslForPct(percent) }"
    :role="percent == null ? undefined : 'meter'"
    :aria-label="label"
    :aria-valuemin="percent == null ? undefined : 0"
    :aria-valuemax="percent == null ? undefined : 100"
    :aria-valuenow="percent ?? undefined"
    :data-testid="cache ? (percent == null ? undefined : 'monitor-cache-meter') : 'monitor-availability-ring'"
  >
    <svg viewBox="0 0 80 80" fill="none" aria-hidden="true">
      <defs>
        <linearGradient :id="gradientId" x1="0" y1=".9" x2="1" y2="0">
          <stop stop-color="currentColor" stop-opacity=".62" />
          <stop offset="1" stop-color="currentColor" />
        </linearGradient>
      </defs>
      <g :transform="compact ? 'rotate(-90 40 40)' : 'rotate(128 40 40)'" stroke-linecap="round">
        <circle cx="40" cy="40" r="36" pathLength="100" :stroke-dasharray="`${arc} 100`" class="gauge-track" />
        <circle
          v-if="percent != null && percent > 0"
          cx="40" cy="40" r="36" pathLength="100"
          :stroke="`url(#${gradientId})`"
          :stroke-dasharray="`${arc * percent / 100} 100`"
        />
      </g>
    </svg>
    <span class="gauge-text">
      <strong :data-testid="cache ? 'monitor-group-cache-rate' : undefined">
        {{ percent == null ? '—' : percent.toFixed(cache ? 1 : 2) }}<small v-if="percent != null">%</small>
      </strong>
      <span class="gauge-label">{{ label }}</span>
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { hslForPct } from '@/composables/useChannelMonitorFormat'

const props = defineProps<{
  /** Both gauges receive percentage points, not a fraction. */
  percent: number | null
  label: string
  cache?: boolean
  compact?: boolean
}>()

const gradientId = useId()
const arc = computed(() => props.compact ? 100 : 284 / 360 * 100)
</script>

<style scoped>
.rate-gauge {
  @apply relative grid shrink-0 place-items-center whitespace-nowrap;
  width: clamp(65px, 32cqw, 82px);
  aspect-ratio: 1;
  container-type: inline-size;
}

.cache-meter {
  @apply text-indigo-500 dark:text-indigo-400;
}

.rate-gauge svg {
  @apply absolute inset-0 h-full w-full;
  stroke-width: 5px;
}

.gauge-track {
  @apply stroke-slate-100 dark:stroke-dark-700;
}

.rate-gauge[role='meter'] .gauge-track {
  stroke: currentColor;
  stroke-opacity: .13;
}

.gauge-text {
  @apply relative flex flex-col items-center gap-0.5 text-center;
}

.gauge-text strong {
  @apply font-semibold tabular-nums text-gray-900 dark:text-gray-100;
  font-size: clamp(12px, 18.5cqw, 15px);
  line-height: 1.2;
  letter-spacing: -.025em;
}

.gauge-text small {
  font-size: .74em;
  margin-left: 1px;
}

.gauge-label {
  @apply text-slate-500 dark:text-slate-400;
  font-size: clamp(10px, 14cqw, 11.5px);
  line-height: 1.25;
}

.compact {
  display: flex;
  width: auto;
  aspect-ratio: auto;
  container-type: normal;
  gap: 6px;
}

.compact svg {
  position: static;
  width: 17px;
  height: 17px;
  stroke-width: 10px;
  overflow: visible;
}

.compact .gauge-text {
  flex-direction: row-reverse;
  align-items: baseline;
  gap: 6px;
}

.compact .gauge-label {
  font-size: 11.5px;
}

.compact strong {
  font-size: 14px;
}
</style>
