<template>
  <div class="min-w-0" :title="detail" data-testid="upstream-cache-metric">
    <component :is="definition ? 'dt' : 'span'" class="block text-[10px] leading-4 text-gray-500 dark:text-dark-400">{{ label }}</component>
    <component :is="definition ? 'dd' : 'div'" class="mt-0.5">
      <strong class="block leading-tight" :class="rate === null ? 'text-xs font-normal text-gray-500 dark:text-dark-400' : [definition ? 'text-base' : 'text-xl', 'font-semibold tabular-nums text-primary-700 dark:text-primary-300']" data-testid="upstream-cache-rate">{{ display }}</strong>
    </component>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UpstreamCacheStats } from '@/api/admin/upstreamCenter'
import { dateTime } from './format'

const props = defineProps<{ stats?: UpstreamCacheStats | null; definition?: boolean }>()
const { t } = useI18n()
const stats = computed(() => {
  const s = props.stats
  if (!s || !Number.isInteger(s.window_minutes) || s.window_minutes <= 0 ||
      [s.request_count, s.reported_count, s.prompt_tokens, s.cache_read_tokens].some(value => !Number.isSafeInteger(value) || value < 0) ||
      s.reported_count > s.request_count || s.cache_read_tokens > s.prompt_tokens ||
      (!s.reported_count && s.prompt_tokens > 0)) return null
  return s
})
const label = computed(() => t('upstreamCenter.cacheMetric.label', { minutes: stats.value?.window_minutes ?? 15 }))
const rate = computed(() => {
  const s = stats.value
  return s && s.reported_count > 0 && s.prompt_tokens > 0 ? s.cache_read_tokens / s.prompt_tokens : null
})
const percent = new Intl.NumberFormat(undefined, { style: 'percent', maximumFractionDigits: 1 })
const status = computed(() => {
  const s = stats.value
  if (!s) return 'unavailable'
  if (s.request_count === 0) return 'noCalls'
  if (s.reported_count === 0) return 'noReport'
  return s.prompt_tokens === 0 ? 'noInput' : 'ok'
})
const display = computed(() => rate.value !== null ? percent.format(rate.value)
  : status.value === 'unavailable' ? '—' : t(`upstreamCenter.cacheMetric.short.${status.value}`))
const detail = computed(() => {
  const s = stats.value
  const parts = [label.value, t('upstreamCenter.cacheMetric.scope')]
  if (!s) return [...parts, t('upstreamCenter.cacheMetric.unavailable')].join('\n')
  if (status.value === 'ok') parts.push(t('upstreamCenter.cacheMetric.tokenTotals', { read: s.cache_read_tokens.toLocaleString(), total: s.prompt_tokens.toLocaleString() }))
  else parts.push(t(`upstreamCenter.cacheMetric.${status.value}`))
  parts.push(t('upstreamCenter.cacheMetric.coverage', { reported: s.reported_count, total: s.request_count }))
  if (s.last_reported_at) parts.push(t('upstreamCenter.cacheMetric.lastReport', { time: dateTime(s.last_reported_at) }))
  if (s.as_of) parts.push(t('upstreamCenter.cacheMetric.asOf', { time: dateTime(s.as_of) }))
  return parts.join('\n')
})
</script>
