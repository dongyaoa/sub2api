<template>
  <section
    class="monitor-toolbar"
    :class="legacy ? 'legacy-hero' : 'mb-5'"
    :aria-label="t('channelStatus.title')"
  >
    <div v-if="legacy" class="mb-3 flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-3">
        <h1 class="text-lg font-semibold tracking-tight text-gray-900 dark:text-gray-100">{{ t('channelStatus.title') }}</h1>
        <span class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] font-medium" :class="overallChipClass">
          <span class="h-1.5 w-1.5 rounded-full bg-current" />
          {{ t(`channelStatus.health.${overallStatus}`) }}
        </span>
      </div>
      <span class="text-[11px] tabular-nums text-gray-500 dark:text-gray-400" aria-live="polite">
        <template v-if="lastUpdated">
          {{ t('channelStatus.toolbar.updatedAt') }}
          <time :datetime="lastUpdated" class="ml-1 text-gray-700 dark:text-gray-300">{{ formattedUpdatedAt }}</time>
        </template>
        <template v-else>{{ t('channelStatus.toolbar.notUpdated') }}</template>
      </span>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-x-5 gap-y-3 text-xs text-slate-500 dark:text-slate-400">
      <h1 v-if="!legacy" class="sr-only">{{ t('channelStatus.title') }}</h1>
      <div v-if="!legacy" class="flex flex-wrap items-center gap-x-3.5 gap-y-2 tabular-nums">
        <strong class="border-r border-gray-200 pr-3.5 text-sm font-semibold text-gray-900 dark:border-dark-700 dark:text-gray-100">
          {{ t('channelStatus.toolbar.total', { count: summary.total }) }}
        </strong>
        <span v-if="summary.healthy" class="indicator">
          <i class="bg-emerald-500"/>{{ t('channelStatus.toolbar.healthy', { count: summary.healthy }) }}
        </span>
        <span v-if="summary.degraded" class="indicator text-amber-700 dark:text-amber-400">
          <i class="rotate-45 rounded-sm bg-amber-500"/>{{ t('channelStatus.toolbar.degraded', { count: summary.degraded }) }}
        </span>
        <span v-if="summary.failed" class="indicator text-rose-600 dark:text-rose-400">
          <i class="rounded-sm bg-rose-500"/>{{ t('channelStatus.toolbar.failed', { count: summary.failed }) }}
        </span>
        <span v-if="summary.stale" class="indicator text-amber-700 dark:text-amber-400">
          <i class="bg-amber-400"/>{{ t('channelStatus.groups.staleCount', { count: summary.stale }) }}
        </span>
        <span v-if="summary.unknown" class="indicator">
          <i class="bg-gray-400"/>{{ t('channelStatus.groups.unknownCount', { count: summary.unknown }) }}
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-x-3 gap-y-2" :class="{ 'w-full': legacy }">
        <span v-if="legacy">{{ t('channelStatus.toolbar.statisticsPeriod') }}</span>
        <label v-else class="column-picker relative items-center" :title="t('channelStatus.toolbar.columns')">
          <Icon name="grid" size="sm" class="pointer-events-none absolute left-2.5" aria-hidden="true" />
          <select
            v-model="columns"
            :aria-label="t('channelStatus.toolbar.columns')"
            class="h-8 cursor-pointer appearance-none rounded-lg border border-gray-200 bg-white pl-8 pr-7 text-xs text-gray-700 shadow-sm transition-colors hover:text-primary-600 focus-visible:ring-2 focus-visible:ring-primary-500 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300"
          >
            <option value="auto">{{ t('channelStatus.toolbar.autoColumns') }}</option>
            <option v-for="count in [4, 5]" :key="count" :value="String(count)">
              {{ t('channelStatus.toolbar.maxColumns', { count }) }}
            </option>
          </select>
          <Icon name="chevronDown" size="xs" class="pointer-events-none absolute right-2" aria-hidden="true" />
        </label>
        <div
          role="group"
          :aria-label="t('channelStatus.toolbar.statisticsPeriod')"
          class="flex items-center gap-0.5 rounded-[11px] bg-slate-200/60 p-[3px] dark:bg-dark-800"
        >
          <span v-if="!legacy" class="hidden px-2 sm:inline">{{ t('channelStatus.cards.uptime') }}</span>
          <button
            v-for="opt in windowOptions"
            :key="opt.value"
            type="button"
            :aria-pressed="window === opt.value"
            class="rounded-lg px-3 py-1.5 transition-colors focus-visible:ring-2 focus-visible:ring-primary-500"
            :class="window === opt.value
              ? 'bg-white font-semibold text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white'
              : 'hover:text-gray-900 dark:hover:text-white'"
            @click="emit('update:window', opt.value)"
          >
            {{ opt.label }}
          </button>
        </div>
        <span v-if="!legacy" aria-live="polite" class="text-[11.5px] tabular-nums">
          <time v-if="lastUpdated" :datetime="lastUpdated">{{ t('monitorCommon.updatedAt', { time: formattedUpdatedAt }) }}</time>
          <template v-else>{{ t('channelStatus.toolbar.notUpdated') }}</template>
        </span>
        <div class="flex items-center gap-2" :class="{ 'ml-auto': legacy }">
          <button
            type="button"
            class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2.5 text-xs text-gray-600 shadow-sm transition-colors hover:text-primary-600 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300"
            :disabled="loading || refreshing"
            @click="emit('refresh')"
          >
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading || refreshing }" />
            {{ t('common.refresh') }}
          </button>
          <AutoRefreshButton
            v-if="autoRefresh"
            :enabled="autoRefresh.enabled.value"
            :interval-seconds="autoRefresh.intervalSeconds.value"
            :countdown="autoRefresh.countdown.value"
            :intervals="autoRefresh.intervals"
            @update:enabled="autoRefresh.setEnabled"
            @update:interval="autoRefresh.setInterval"
          />
        </div>
      </div>
    </div>
    <p v-if="refreshError" role="status" class="mt-3 text-xs text-amber-700 dark:text-amber-300">
      {{ t('channelStatus.toolbar.refreshFailed') }}
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorColumns, summarizeMonitors } from '@/utils/channelMonitorDisplay'
import Icon from '@/components/icons/Icon.vue'
import AutoRefreshButton from '@/components/common/AutoRefreshButton.vue'
export type MonitorWindow = '7d' | '15d' | '30d'
const columns = defineModel<MonitorColumns>('columns', { default: 'auto' })
const props = defineProps<{
  summary: ReturnType<typeof summarizeMonitors>
  legacy?: boolean
  window: MonitorWindow
  loading: boolean
  refreshing?: boolean
  lastUpdated?: string | null
  refreshError?: boolean
  autoRefresh?: {
    enabled: { value: boolean }
    intervalSeconds: { value: number }
    countdown: { value: number }
    intervals: readonly number[]
    setEnabled: (v: boolean) => void
    setInterval: (v: number) => void
  }
}>()
const emit = defineEmits<{
  (e: 'update:window', value: MonitorWindow): void
  (e: 'refresh'): void
}>()
const { t, locale } = useI18n()
const windowOptions = computed(() => (['7d', '15d', '30d'] as const).map(value => ({ value, label: t(`channelStatus.windowTab.${value}`) })))
const formattedUpdatedAt = computed(() => {
  if (!props.lastUpdated) return ''
  return new Date(props.lastUpdated).toLocaleString(locale.value === 'zh' ? 'zh-CN' : 'en-US', {
    ...(props.legacy ? { month: '2-digit', day: '2-digit' } as const : {}),
    hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
  })
})
const overallStatus = computed(() => {
  const { total, healthy, unknown } = props.summary
  if (unknown === total) return 'unknown'
  return healthy === total ? 'operational' : 'degraded'
})

const overallChipClass = computed(() => {
  if (overallStatus.value === 'operational') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300'
  if (overallStatus.value === 'degraded') return 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300'
  return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
})
</script>

<style scoped>
.monitor-toolbar {
  container: monitor-toolbar / inline-size;
}

.legacy-hero {
  @apply mb-6 rounded-2xl border border-white/80 bg-white/65 p-4 shadow-sm backdrop-blur-xl dark:border-dark-700/70 dark:bg-dark-800/60;
}

.column-picker {
  display: none;
}

@container monitor-toolbar (min-width: 1250px) {
  .column-picker {
    display: inline-flex;
  }
}

.indicator {
  @apply inline-flex items-center gap-1.5 whitespace-nowrap;
}
.indicator i {
  @apply h-[7px] w-[7px] rounded-full;
}
.indicator i.rounded-sm {
  border-radius: 2px;
}
</style>
