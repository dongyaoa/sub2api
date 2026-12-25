<template>
  <article :class="{ 'intelligence-card-compact': compact && pelican, 'fingerprint-only': !pelican, 'fingerprint-tile': fingerprintTile && !pelican }" class="grid min-w-0 overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm lg:grid-cols-[232px_minmax(0,1fr)] dark:border-dark-700 dark:bg-dark-800">
    <aside class="plan-sidebar flex min-w-0 flex-col justify-between gap-3 border-b border-gray-100 px-3.5 py-3 lg:border-b-0 lg:border-r dark:border-dark-700">
      <div class="plan-identity flex min-w-0 items-start gap-2.5">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"><Icon :name="oauth ? 'shield' : pelican ? 'server' : 'cpu'" size="sm" /></div>
        <div class="min-w-0 flex-1">
          <div v-if="pelican" class="flex min-w-0 items-center gap-1.5">
            <h3 class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900 dark:text-white" :title="plan.name">{{ plan.name }}</h3>
            <span class="shrink-0 whitespace-nowrap rounded-md border px-1.5 py-0.5 text-[10px] font-semibold leading-3" :class="sourceBadgeClass" :title="t(`intelligenceMonitor.source.${plan.source_type}`)">{{ oauth ? 'OAuth' : t(`intelligenceMonitor.source.${plan.source_type}`) }}</span>
          </div>
          <template v-else>
            <IntelligenceModelInfo :model="plan.model" :effort="plan.reasoning_effort" class="fingerprint-model" data-testid="intelligence-plan-model" />
            <div class="mt-0.5 flex min-w-0 items-center gap-1.5 text-[10px] leading-4 text-gray-500 dark:text-dark-300">
              <span class="shrink-0" :title="t(`intelligenceMonitor.source.${plan.source_type}`)">{{ oauth ? 'OAuth' : t(`intelligenceMonitor.source.${plan.source_type}`) }}</span>
              <span class="truncate" :title="fingerprintSource">{{ fingerprintSource }}</span>
              <span v-if="!oauth && rateLabel" class="shrink-0 font-semibold tabular-nums" :class="rate?.stale ? 'text-amber-500' : 'text-primary-600 dark:text-primary-400'" :title="t('intelligenceMonitor.rate')">{{ rateLabel }}</span>
            </div>
            <p v-if="notes" class="truncate text-[10px] text-gray-400" :title="notes">{{ notes }}</p>
          </template>
          <div v-if="oauth" class="mt-1 flex items-start justify-between gap-2">
            <p class="shrink-0 text-[11px] leading-4 text-gray-500 dark:text-dark-400">{{ siteName }}</p>
            <div class="flex min-w-0 flex-wrap justify-end gap-1" role="group" :aria-label="t('intelligenceMonitor.oauth.groups')" data-testid="oauth-account-groups">
              <span v-for="group in accountStatus?.groups || []" :key="group.id" class="max-w-full truncate rounded-md border border-sky-200/80 bg-sky-50 px-1.5 py-0.5 text-[10px] font-medium leading-3 text-sky-700 dark:border-sky-500/20 dark:bg-sky-500/10 dark:text-sky-300" :title="group.name">{{ group.name }}</span>
              <span v-if="!accountStatus?.groups?.length" class="rounded-md border border-gray-200 bg-gray-50 px-1.5 py-0.5 text-[10px] leading-3 text-gray-400 dark:border-dark-600 dark:bg-dark-900/40">{{ t(accountStatus?.groups ? 'intelligenceMonitor.oauth.ungrouped' : 'intelligenceMonitor.oauth.groupsUnknown') }}</span>
            </div>
          </div>
          <p v-else-if="pelican && siteName" class="mt-1 truncate text-[11px] text-gray-500 dark:text-dark-400" :title="siteName">{{ siteName }}</p>
          <p v-if="pelican && !oauth && plan.custom_prompt?.trim()" class="mt-1 text-[10px] text-primary-600 dark:text-primary-300" data-testid="intelligence-custom-prompt">{{ t('intelligenceMonitor.promptSettings.configured') }}</p>
        </div>
      </div>
      <div v-if="pelican" class="plan-metadata grid min-w-0 gap-1.5">
        <div class="plan-group flex items-start justify-between gap-3">
          <div class="min-w-0"><p class="text-[10px] text-gray-400">{{ t(oauth ? 'intelligenceMonitor.oauth.account' : 'intelligenceMonitor.group') }}</p><p class="mt-0.5 truncate text-xs font-medium leading-5 text-gray-700 dark:text-gray-200" :title="groupName">{{ groupName }}</p></div>
          <div v-if="!oauth" class="shrink-0 text-right"><p class="text-[10px] text-gray-400">{{ t('intelligenceMonitor.rate') }}</p><p class="mt-0.5 text-lg font-semibold leading-5 tabular-nums" :class="rate?.stale ? 'text-amber-500' : 'text-primary-600 dark:text-primary-400'">{{ rateLabel || '—' }}</p></div>
        </div>
        <p v-if="notes" class="plan-notes line-clamp-1 text-[10px] text-gray-400" :title="notes">{{ notes }}</p>
        <IntelligenceModelInfo :model="plan.model" :effort="plan.reasoning_effort" class="plan-model" data-testid="intelligence-plan-model" />
      </div>
      <div v-if="oauth || pelican" class="plan-status grid min-w-0 gap-1">
        <div v-if="oauth" class="rounded-lg border px-2.5 py-2" :class="accountStatusClass" data-testid="oauth-account-status">
          <div class="flex items-center justify-between gap-2 text-[10px]">
            <span class="text-gray-500 dark:text-dark-400">{{ t('intelligenceMonitor.oauth.accountStatus') }}</span>
            <span class="inline-flex items-center gap-1.5 font-semibold"><span class="h-1.5 w-1.5 rounded-full bg-current" />{{ t(`intelligenceMonitor.oauth.accountStates.${accountStatus?.status || 'unknown'}`) }}</span>
          </div>
          <template v-if="monitoringPaused">
            <p class="mt-1.5 text-[10px] leading-4 opacity-90">{{ t(accountStatus?.status === 'weekly_limited' ? 'intelligenceMonitor.oauth.cooldownHint' : 'intelligenceMonitor.oauth.unavailableHint') }}</p>
            <p v-if="accountStatus?.reset_at" class="mt-1 text-[10px] tabular-nums"><span class="mr-1 opacity-75">{{ t('intelligenceMonitor.oauth.resetAt') }}</span><time :datetime="accountStatus.reset_at">{{ dateTime(accountStatus.reset_at) }}</time></p>
          </template>
        </div>
        <div v-if="pelican" class="plan-interval flex items-center justify-between gap-2 text-[10px]"><span class="inline-flex items-center gap-1" :class="plan.enabled ? 'text-primary-600 dark:text-primary-400' : 'text-gray-400'"><Icon name="clock" size="xs" />{{ plan.enabled ? intervalLabel : t('intelligenceMonitor.manual') }}</span><span class="rounded-md px-1.5 py-0.5 font-medium" :class="statusClass(plan.latest_run?.status)">{{ t(`intelligenceMonitor.status.${plan.latest_run?.status || 'idle'}`) }}</span></div>
        <div v-if="pelican && plan.enabled && !monitoringPaused" class="plan-countdown flex min-h-5 items-center justify-between gap-2 text-[10px]" data-testid="intelligence-schedule">
          <span class="shrink-0 text-gray-400 dark:text-dark-400">{{ t('intelligenceMonitor.nextCheck') }}</span>
          <span v-if="active" class="text-right text-gray-500 dark:text-dark-400">{{ t('intelligenceMonitor.afterCurrentRun') }}</span>
          <time v-else-if="remainingSeconds !== null && remainingSeconds > 0" :datetime="plan.next_run_at || undefined" :title="dateTime(plan.next_run_at)" class="font-mono text-xs font-semibold tabular-nums text-primary-600 dark:text-primary-400" data-testid="intelligence-countdown">{{ countdownLabel }}</time>
          <span v-else class="text-amber-600 dark:text-amber-400" data-testid="intelligence-waiting-schedule">{{ t('intelligenceMonitor.waitingSchedule') }}</span>
        </div>
      </div>
      <div class="plan-actions flex flex-wrap items-center justify-between gap-x-1 gap-y-0.5 border-t border-gray-100 pt-2 dark:border-dark-700">
        <button v-if="pelican" type="button" class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-xs font-semibold text-primary-600 disabled:opacity-40 dark:text-primary-400" :disabled="busy || active || monitoringPaused" @click="emit('run')"><Icon :name="active ? 'clock' : 'play'" size="xs" />{{ t(active ? `intelligenceMonitor.status.${plan.latest_run?.status}` : 'intelligenceMonitor.run') }}</button>
        <div class="flex items-center gap-0.5"><button class="action" :disabled="busy || (!plan.enabled && monitoringPaused)" :title="t(plan.enabled ? 'intelligenceMonitor.pause' : 'intelligenceMonitor.resume')" :aria-label="t(plan.enabled ? 'intelligenceMonitor.pause' : 'intelligenceMonitor.resume')" @click="emit('toggle')"><Icon :name="plan.enabled ? 'clock' : 'play'" size="sm" /></button><button class="action" :disabled="busy || planActive" :title="t('intelligenceMonitor.edit')" :aria-label="t('intelligenceMonitor.edit')" @click="emit('edit')"><Icon name="edit" size="sm" /></button><button class="action hover:!text-rose-500" :disabled="busy || (!oauth && planActive)" :title="t(oauth ? 'intelligenceMonitor.permanentDelete' : 'intelligenceMonitor.archive')" :aria-label="t(oauth ? 'intelligenceMonitor.permanentDelete' : 'intelligenceMonitor.archive')" @click="emit('archive')"><Icon name="trash" size="sm" /></button></div>
      </div>
    </aside>
    <section class="plan-works flex min-w-0 flex-col px-3 py-2.5">
      <IntelligenceFingerprintBar v-if="plan.fingerprint_enabled" class="plan-fingerprint" :plan="plan" :busy="busy" :compact="compact && pelican" :standalone="!pelican" @run="emit('fingerprintRun')" @select="run => emit('fingerprintSelect', run)" />
      <div v-if="pelican" class="plan-works-heading mb-2 flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <span class="text-xs font-medium text-gray-700 dark:text-gray-200">{{ t('intelligenceMonitor.recentWorks') }}</span>
          <span v-if="previewLimit" class="text-[10px] text-gray-400">{{ works.length }}/{{ previewLimit }}</span>
          <span class="text-[10px] text-gray-400">{{ t('intelligenceMonitor.newestFirst') }}</span>
        </div>
        <button type="button" class="text-[11px] text-primary-600 dark:text-primary-400" @click="emit('history')">{{ t('intelligenceMonitor.history') }}<span v-if="!previewLimit" class="ml-1 text-gray-400">{{ completedWorks.length }}/{{ PELICAN_ARTWORK_LIMIT }}</span></button>
      </div>
      <div v-if="pelican && works.length" ref="worksScroller" v-memo="[works, locale]" class="plan-works-scroller flex min-h-0 flex-1 snap-x items-stretch gap-3 overflow-x-auto" :aria-label="t('intelligenceMonitor.recentWorks')">
        <div v-for="(work, index) in works" :key="work.id" class="flex w-48 max-w-full shrink-0 snap-start flex-col overflow-hidden rounded-xl border sm:w-[12.5rem]" :class="index === 0 ? 'border-primary-200 dark:border-primary-600/40' : 'border-gray-100 dark:border-dark-700'">
          <IntelligenceArtifactPreview class="plan-preview" :run="work" @open="emit('history', work.id)" />
          <button type="button" class="plan-work-caption w-full shrink-0 p-2 text-left hover:bg-gray-50 dark:hover:bg-dark-700/50" @click="emit('history', work.id)">
            <div class="flex items-center justify-between gap-1 text-[10px] tabular-nums">
              <time class="text-gray-600 dark:text-dark-300" :datetime="work.started_at || work.created_at">{{ dateTime(work.started_at || work.created_at) }}</time>
              <span v-if="isActive(work)" class="shrink-0 font-semibold text-primary-600 dark:text-primary-400">{{ t(`intelligenceMonitor.status.${work.status}`) }}</span>
              <span v-else-if="index > 0" class="truncate text-gray-400">#{{ work.id }}</span>
            </div>
            <div class="mt-1 flex min-w-0 items-center justify-between gap-2 text-[9px]" data-testid="artwork-metadata">
              <span class="min-w-0 truncate text-gray-400" :title="`${work.model} · ${work.reasoning_effort}`">{{ work.model }} · {{ work.reasoning_effort }}</span>
              <span v-if="work.status === 'succeeded' && intelligenceDurationLabel(work, t)" class="ml-auto shrink-0 whitespace-nowrap font-medium tabular-nums text-gray-600 dark:text-dark-300" :title="`${t('intelligenceMonitor.duration')} · ${intelligenceDurationLabel(work, t)}`" data-testid="artwork-duration">{{ intelligenceDurationLabel(work, t) }}</span>
            </div>
          </button>
        </div>
      </div>
      <div v-else-if="pelican" class="plan-works-empty flex min-h-[196px] flex-1 items-center justify-center rounded-xl border border-dashed border-gray-200 bg-gray-50/50 text-xs text-gray-400 dark:border-dark-700 dark:bg-dark-900/30"><Icon name="lightbulb" size="sm" class="mr-2" />{{ t('intelligenceMonitor.waiting') }}</div>
    </section>
  </article>
</template>
<script setup lang="ts">
import { computed, inject, nextTick, onBeforeUnmount, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { PELICAN_ARTWORK_LIMIT, retainedPelicanArtworks } from '@/utils/pelicanArtworks'
import IntelligenceModelInfo from './IntelligenceModelInfo.vue'
import Icon from '@/components/icons/Icon.vue'
import type { IntelligencePlan, IntelligenceRate, IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import type { UpstreamOverview } from '@/api/admin/upstreamCenter'
import IntelligenceArtifactPreview from './IntelligenceArtifactPreview.vue'
import IntelligenceFingerprintBar from './IntelligenceFingerprintBar.vue'
import { isIntelligencePlanActive } from './intelligenceFingerprint'
import { intelligenceRateLabel } from './intelligencePreview'
import { intelligenceDurationLabel } from './intelligenceDuration'
import { intelligencePanelActiveKey } from './intelligenceMonitorContext'
import { dateTime } from './format'
const props = withDefaults(defineProps<{ plan: IntelligencePlan; overview: UpstreamOverview | null; busy: boolean; visible?: boolean; compact?: boolean; previewLimit?: number; fingerprintTile?: boolean }>(), { visible: true, compact: false })
const emit = defineEmits<{ run: []; fingerprintRun: []; fingerprintSelect: [run: IntelligenceRun]; toggle: []; edit: []; archive: []; history: [runID?: number] }>()
const { t, locale } = useI18n()
const panelActive = inject(intelligencePanelActiveKey, ref(true))
const cardActive = computed(() => panelActive.value && props.visible)
// Filtered cards retain their artwork DOM; hidden cards must pause playback.
provide(intelligencePanelActiveKey, cardActive)
const pelican = computed(() => props.plan.pelican_enabled !== false)
const oauth = computed(() => props.plan.source_type === 'openai_oauth')
const accountStatus = computed(() => oauth.value ? props.plan.oauth_account_status : undefined)
const monitoringPaused = computed(() => !!accountStatus.value?.monitoring_paused)
const accountStatusClass = computed(() => accountStatus.value?.status === 'weekly_limited'
  ? 'border-amber-200/70 bg-amber-50/70 text-amber-700 dark:border-amber-500/20 dark:bg-amber-500/5 dark:text-amber-300'
  : accountStatus.value?.status === 'normal'
    ? 'border-emerald-100 bg-emerald-50/50 text-emerald-700 dark:border-emerald-500/15 dark:bg-emerald-500/5 dark:text-emerald-300'
    : 'border-gray-100 bg-gray-50 text-gray-500 dark:border-dark-600 dark:bg-dark-900/40 dark:text-dark-300')
const sourceBadgeClass = computed(() => ({
  external: 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-500/20 dark:bg-amber-500/10 dark:text-amber-300',
  upstream: 'border-blue-200 bg-blue-50 text-blue-600 dark:border-blue-500/20 dark:bg-blue-500/10 dark:text-blue-300',
  local_group: 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/20 dark:bg-emerald-500/10 dark:text-emerald-300',
  openai_oauth: 'border-violet-200 bg-violet-50 text-violet-600 dark:border-violet-500/20 dark:bg-violet-500/10 dark:text-violet-300'
})[props.plan.source_type])
const supplier = computed(() => props.overview?.suppliers.find(item => item.targets.some(target => target.id === props.plan.upstream_target_id)))
const target = computed(() => supplier.value?.targets.find(item => item.id === props.plan.upstream_target_id) || props.overview?.monitors?.find(item => item.id === props.plan.upstream_target_id))
const siteName = computed(() => {
  if (oauth.value) return 'OpenAI'
  const name = (supplier.value?.name || props.plan.supplier_note || props.plan.source_name || '').trim()
  return name !== props.plan.name && !/^https?:\/\//i.test(name) ? name : ''
})
const groupName = computed(() => target.value?.name || props.plan.group_note || props.plan.source_name || props.plan.name)
const fingerprintSource = computed(() => [...new Set([props.plan.name, oauth.value ? '' : siteName.value, groupName.value].filter(Boolean))].join(' · '))
const notes = computed(() => [props.plan.rate_note, props.plan.notes].filter(Boolean).join(' · '))
const rate = computed<IntelligenceRate>(() => target.value?.balance?.billing as unknown as IntelligenceRate || props.plan.rate_snapshot)
const rateLabel = computed(() => intelligenceRateLabel(rate.value))
const isActive = (run: IntelligenceRun) => run.status === 'running' || run.status === 'pending'
const active = computed(() => !!props.plan.latest_run && isActive(props.plan.latest_run))
const planActive = computed(() => isIntelligencePlanActive(props.plan))
const now = ref(Date.now())
const nextRunTime = computed(() => {
  const timestamp = pelican.value && props.plan.next_run_at ? Date.parse(props.plan.next_run_at) : NaN
  return Number.isFinite(timestamp) ? timestamp : null
})
const remainingSeconds = computed(() => nextRunTime.value === null ? null : Math.max(0, Math.ceil((nextRunTime.value - now.value) / 1000)))
const countdownLabel = computed(() => {
  const seconds = remainingSeconds.value ?? 0
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60].map(value => String(value).padStart(2, '0')).join(':')
})
const worksScroller = ref<HTMLElement | null>(null)
let countdownTimer: ReturnType<typeof setInterval> | undefined
function stopCountdown() {
  clearInterval(countdownTimer)
  countdownTimer = undefined
}
// Active runs only have a provisional next_run_at; completion sets the actual deadline.
watch([() => props.plan.enabled, active, nextRunTime, cardActive, monitoringPaused], () => {
  stopCountdown()
  now.value = Date.now()
  if (!cardActive.value || !props.plan.enabled || monitoringPaused.value || active.value || !remainingSeconds.value) return
  countdownTimer = setInterval(() => {
    now.value = Date.now()
    if (!remainingSeconds.value) stopCountdown()
  }, 1000)
}, { immediate: true })
onBeforeUnmount(stopCountdown)
const completedWorks = computed(() => retainedPelicanArtworks(props.plan))
const works = computed(() => {
  const recent = active.value && props.plan.latest_run ? [props.plan.latest_run, ...completedWorks.value] : completedWorks.value
  return props.previewLimit === undefined ? recent : recent.slice(0, props.previewLimit)
})
watch(() => props.plan.latest_run?.id, async () => {
  if (!active.value) return
  await nextTick()
  if (worksScroller.value) worksScroller.value.scrollLeft = 0
})
const intervalLabel = computed(() => {
  const seconds = props.plan.interval_seconds
  if (seconds % 3600 === 0) return t('intelligenceMonitor.hours', { count: seconds / 3600 })
  if (seconds % 60 === 0) return t('intelligenceMonitor.minutes', { count: seconds / 60 })
  return t('intelligenceMonitor.seconds', { count: seconds })
})
function statusClass(status?: string) {
  if (status === 'succeeded') return 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400'
  if (status === 'failed') return 'bg-rose-50 text-rose-600 dark:bg-rose-500/10 dark:text-rose-400'
  if (status === 'running' || status === 'pending') return 'bg-amber-50 text-amber-600 dark:bg-amber-500/10'
  return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'
}
</script>
<style scoped>
.action { @apply flex h-7 w-7 items-center justify-center rounded-md text-gray-400 transition-colors hover:bg-gray-100 hover:text-primary-600 disabled:opacity-40 dark:text-dark-400 dark:hover:bg-dark-700; }
.fingerprint-only { container: fingerprint-card / inline-size; display: flex; flex-wrap: wrap; align-content: space-between; }
.fingerprint-only .plan-sidebar {
  @apply grid items-start gap-x-1 gap-y-2 border-0 px-3 pb-0 pt-3;
  flex: 1 1 100%;
  grid-template-columns: minmax(0, 1fr) auto;
}
.fingerprint-only .plan-identity { @apply gap-2; }
.fingerprint-only .plan-actions { @apply border-0 pt-0; grid-area: 1 / 2; }
.fingerprint-only .plan-status { grid-column: 1 / -1; }
.fingerprint-only .plan-works { flex: 1 1 100%; justify-content: center; }
.fingerprint-only .fingerprint-model { @apply bg-transparent p-0; }
.fingerprint-model :deep(.model-summary) { justify-content: flex-start; }
.fingerprint-model :deep(.model-name) { font-size: 13px; }
@container fingerprint-card (min-width: 46rem) {
  .fingerprint-only .plan-sidebar { @apply items-center border-r py-3; flex: 0 0 21rem; }
  .fingerprint-only .plan-works { flex: 1 1 0; padding-inline: 1rem; }
}
/* Longer notes and fingerprint results can grow the row without hiding its actions or artwork. */
@media (min-width: 640px) {
  .intelligence-card-compact { grid-template-columns: 218px minmax(0, 1fr); }
  .intelligence-card-compact .plan-sidebar { border-bottom-width: 0; border-right-width: 1px; gap: 6px; padding: 10px 12px; }
  .intelligence-card-compact .plan-identity { gap: 6px; }
  .intelligence-card-compact .plan-identity > :first-child { width: 28px; height: 28px; }
  .intelligence-card-compact .plan-actions { padding-top: 6px; }
  .intelligence-card-compact .plan-works { padding: 8px 10px; }
  .intelligence-card-compact .plan-fingerprint { margin-bottom: 6px; padding: 6px 8px; }
  .intelligence-card-compact .plan-works-scroller { align-items: flex-start; }
  .intelligence-card-compact .plan-preview { flex: none; min-height: 0; height: clamp(104px, 15vh, 148px); }
  .intelligence-card-compact .plan-works-empty { min-height: 120px; }
}
</style>
