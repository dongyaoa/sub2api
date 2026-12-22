<template>
  <div
    class="monitor-layout"
    :class="legacy ? 'space-y-6' : 'space-y-5'"
    :data-columns="legacy ? undefined : columns"
  >
    <div v-if="loading && !items.length" :class="legacy ? 'legacy-grid' : 'monitor-grid'" aria-busy="true">
      <div
        v-for="i in (legacy ? 4 : 5)"
        :key="i"
        :class="{ 'legacy-skeleton': legacy }"
        class="animate-pulse rounded-[20px] border border-gray-200/80 bg-white p-4 dark:border-dark-700 dark:bg-dark-800"
      >
        <div class="flex items-center gap-2.5">
          <div class="h-[38px] w-[38px] rounded-xl bg-gray-100 dark:bg-dark-700" />
          <div class="h-4 w-1/2 rounded bg-gray-200 dark:bg-dark-700" />
        </div>
        <div class="my-4 flex items-center gap-2">
          <div class="mr-auto h-10 w-12 rounded-lg bg-gray-100 dark:bg-dark-700" />
          <div class="h-10 w-14 rounded-lg bg-gray-100 dark:bg-dark-700" />
          <div class="aspect-square w-[30%] rounded-full border-[5px] border-gray-100 dark:border-dark-700" />
        </div>
        <div class="h-[19px] rounded bg-gray-100 dark:bg-dark-700" />
      </div>
    </div>
    <EmptyState
      v-else-if="!items.length"
      :title="t('channelStatus.empty.title')"
      :description="t('channelStatus.empty.description')"
    />
    <template v-else>
      <section
        v-for="group in groups"
        :key="group.id"
        :aria-labelledby="`monitor-group-${group.id}`"
      >
        <div class="mb-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <button
            :id="`monitor-group-${group.id}`"
            type="button"
            class="inline-flex min-w-0 flex-wrap items-center gap-2 rounded-lg text-left focus-visible:ring-2 focus-visible:ring-primary-500"
            :aria-expanded="!collapsed.has(group.id)"
            :aria-controls="`monitor-grid-${group.id}`"
            @click="toggleGroup(group.id)"
          >
            <span v-if="legacy" class="legacy-icon" :class="[providerGradient(group.provider), providerTintClass(group.provider)]">
              <Icon v-if="group.provider === 'other'" name="grid" size="sm" />
              <ProviderIcon v-else :provider="group.provider" :size="19" />
            </span>
            <Icon v-else-if="group.provider === 'other'" name="grid" size="md" class="text-slate-500" />
            <ProviderIcon
              v-else
              :provider="group.provider"
              :size="24"
              :class="group.perRequest ? 'text-violet-500' : providerTintClass(group.provider)"
            />
            <span class="font-semibold tracking-tight text-gray-900 dark:text-gray-100" :class="legacy ? 'text-sm' : 'text-base'">
              {{ group.perRequest ? providerLabel('gemini') : t(`channelStatus.groups.${group.provider}`) }}
            </span>
            <template v-if="group.perRequest">
              <span
                class="rounded-full bg-violet-100/80 px-2 py-0.5 text-[11px] font-medium text-violet-700 dark:bg-violet-400/15 dark:text-violet-300"
              >{{ t('channelStatus.groups.perRequest') }}</span>
              <span v-if="geminiLabel(group.perRequest)" class="max-w-[15rem] truncate text-xs text-slate-500 dark:text-slate-400" :title="group.perRequest.name">
                {{ geminiLabel(group.perRequest) }}
              </span>
            </template>
            <span class="text-xs tabular-nums text-slate-500 dark:text-slate-400" :class="{ 'legacy-count': legacy }">
              {{ group.perRequest ? t('channelStatus.groups.models', { count: group.items.length }) : group.items.length }}
            </span>
            <span v-if="group.perRequest" class="text-xs text-slate-500 dark:text-slate-400">
              · {{ t('channelStatus.cards.timelineLabel', { n: MODEL_TIMELINE_LENGTH }) }}
            </span>
            <Icon :name="collapsed.has(group.id) ? 'chevronRight' : 'chevronDown'" size="xs" class="text-gray-400" />
          </button>
          <div class="ml-auto flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
            <span v-if="legacy || collapsed.has(group.id)">
              {{ t('channelStatus.groups.healthSummary', { normal: group.stats.healthy, abnormal: group.stats.degraded + group.stats.failed }) }}
            </span>
            <span v-if="group.stats.stale" class="text-amber-700 dark:text-amber-400">
              {{ t('channelStatus.groups.staleCount', { count: group.stats.stale }) }}
            </span>
            <span v-if="group.stats.unknown">{{ t('channelStatus.groups.unknownCount', { count: group.stats.unknown }) }}</span>
          </div>
        </div>
        <div
          v-show="!collapsed.has(group.id)"
          :id="`monitor-grid-${group.id}`"
          :class="legacy ? 'legacy-grid' : {
            'monitor-grid': true,
            'model-grid': group.perRequest,
            'four-cards': group.items.length === 4,
            'small-group': !group.perRequest && group.items.length < 4,
          }"
          :style="{ '--card-count': group.items.length }"
        >
          <MonitorCard
            v-for="item in group.items"
            :key="`${item.id}:${item.primary_model}`"
            :item="item"
            :legacy="legacy"
            :show-cache-rate="showCacheRate"
            :model-card="!!group.perRequest"
            :window="window"
            :availability-value="resolveAvailability(item)"
            :countdown-seconds="countdownSeconds"
            :now="now"
            @click="emit('cardClick', group.perRequest ?? item)"
          />
        </div>
      </section>
      <p v-if="hasAdjustedRates" class="text-xs text-slate-500 dark:text-slate-400">
        {{ t('channelStatus.cards.cacheAdjustment') }}
      </p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorDisplayGroup, MonitorDisplayOrder, UserMonitorView, UserMonitorDetail } from '@/api/channelMonitor'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import { providerGradient, useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import {
  groupMonitorItems, hasCacheRateAdjustment, modelAvailability, monitorCards, providerTintClass, summarizeMonitors,
  MODEL_TIMELINE_LENGTH, type MonitorColumns,
} from '@/utils/channelMonitorDisplay'
import MonitorCard from './MonitorCard.vue'
import ProviderIcon from './ProviderIcon.vue'

const props = withDefaults(defineProps<{
  items: UserMonitorView[]
  columns?: MonitorColumns
  legacy?: boolean
  showCacheRate?: boolean
  window: '7d' | '15d' | '30d'
  countdownSeconds: number
  loading: boolean
  detailCache: Record<number, UserMonitorDetail>
  displayOrder?: MonitorDisplayOrder
  now?: number
}>(), { now: () => Date.now(), showCacheRate: true })
const emit = defineEmits<{ (e: 'cardClick', item: UserMonitorView): void }>()
const { t } = useI18n()
const { providerLabel } = useChannelMonitorFormat()
const collapsed = ref(new Set<string>())

interface Section {
  id: string
  provider: MonitorDisplayGroup | 'gemini'
  items: UserMonitorView[]
  perRequest?: UserMonitorView
}

// Partition after sorting so the configured order survives in both sections.
// The multi-model layout is a display convention, independent of billing rules.
const sections = computed<Section[]>(() => {
  const ordered = groupMonitorItems(props.items, props.displayOrder)
  // The original page has one card per monitor. Extra models stay in the detail dialog.
  if (props.legacy) return ordered.map(group => ({ ...group, provider: group.id }))
  const regular: Section[] = []
  const perRequest: Section[] = []
  for (const group of ordered) {
    const items: UserMonitorView[] = []
    for (const item of group.items) {
      const cards = monitorCards(item)
      if (cards.length > 1) {
        perRequest.push({ id: `gemini-${item.id}`, provider: 'gemini', items: cards, perRequest: item })
      } else {
        items.push(item)
      }
    }
    if (items.length) regular.push({ id: group.id, provider: group.id, items })
  }
  return [...regular, ...perRequest]
})
const hasAdjustedRates = computed(() => !props.legacy && props.showCacheRate && sections.value.some(
  section => !section.perRequest && section.items.some(item => hasCacheRateAdjustment(item.group_cache_rate)),
))
const groups = computed(() => sections.value.map(section => ({
  ...section,
  stats: summarizeMonitors(section.items, props.now),
})))

function geminiLabel(item: UserMonitorView) {
  const name = item.name.trim()
  return /^gemini(?:[\s-]*(?:按次|per request))?$/i.test(name) ? '' : name
}

function toggleGroup(id: string) {
  if (collapsed.value.has(id)) collapsed.value.delete(id)
  else collapsed.value.add(id)
}

function resolveAvailability(item: UserMonitorView): number | null {
  if (props.window === '7d') return item.availability_7d_has_data === false ? null : item.availability_7d ?? null
  const model = props.detailCache[item.id]?.models.find(m => m.model === item.primary_model)
  return model ? modelAvailability(model, props.window) : null
}
</script>

<style scoped>
.monitor-layout {
  container: monitor-layout / inline-size;
}

.legacy-icon {
  @apply grid h-8 w-8 shrink-0 place-items-center rounded-xl ring-1 ring-black/5 dark:ring-white/10;
}

.legacy-count {
  @apply rounded-md bg-white/60 px-1.5 py-0.5 text-[11px] dark:bg-dark-800;
}

.legacy-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: clamp(14px, 1.2cqw, 24px);
  align-items: start;
}

.legacy-skeleton {
  aspect-ratio: 1.46;
  min-height: 248px;
  padding: clamp(14px, 1.25cqw, 24px);
}

@container monitor-layout (min-width: 560px) {
  .legacy-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@container monitor-layout (min-width: 840px) {
  .legacy-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@container monitor-layout (min-width: 1080px) {
  .legacy-grid {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

.monitor-grid {
  --gap: clamp(12px, 1.1cqw, 18px);
  --max-card-width: 360px;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 236px), 1fr));
  gap: var(--gap);
  max-width: calc((var(--max-card-width) + var(--gap)) * var(--card-count, 5) - var(--gap));
}

.model-grid {
  --max-card-width: 450px;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 285px), 1fr));
  gap: 12px;
}

/* Let a full row of four reach both edges without stretching smaller groups. */
.monitor-grid.four-cards {
  max-width: none;
}

/* Cap auto-fit before it starts packing five narrow cards into a laptop window. */
@container monitor-layout (min-width: 980px) {
  .monitor-grid {
    grid-template-columns: repeat(min(var(--column-limit, 4), var(--card-count, 5)), minmax(0, 1fr));
  }

  /* Small groups take half the extra width of a stretched four-card row. */
  .monitor-grid.small-group {
    --four-column-width: calc((100cqw - 3 * var(--gap)) / 4);
    --max-card-width: clamp(360px, (360px + var(--four-column-width)) / 2, 390px);
  }

  .monitor-grid.four-cards {
    --timeline-max-height: 20px;
  }

  .model-grid.four-cards {
    gap: var(--gap);
  }
}

/* Even the explicit five-column setting needs room for five 236px cards. */
@container monitor-layout (min-width: 1250px) {
  .monitor-layout[data-columns='5'] .monitor-grid:not(.model-grid) {
    --column-limit: 5;
  }
}

/* Auto uses the space left after sidebar, page padding and browser scaling. */
@container monitor-layout (min-width: 1640px) {
  .monitor-layout:not([data-columns='4']) .monitor-grid:not(.model-grid) {
    --column-limit: 5;
  }
}

@container monitor-layout (min-width: 1500px) {
  .monitor-grid.four-cards {
    --timeline-extra-gap: 0.5px;
  }
}
</style>
