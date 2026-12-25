<template>
  <section class="min-w-0 shrink-0 text-[11px]" :class="standalone ? 'standalone-bar' : 'mb-3 rounded-lg border border-gray-100 bg-gray-50/70 px-3 py-2 dark:border-dark-700 dark:bg-dark-900/40'" data-testid="fingerprint-monitor">
    <div class="mb-1.5 flex flex-wrap items-center gap-x-2 gap-y-1.5">
      <span class="fingerprint-title font-semibold text-gray-700 dark:text-gray-200">{{ t(plan.pelican_enabled === false ? 'intelligenceMonitor.fingerprint.only' : 'intelligenceMonitor.fingerprint.title') }}</span>
      <button v-if="latest" type="button" class="inline-flex max-w-full items-center gap-1 rounded-md bg-white px-1.5 py-0.5 font-semibold shadow-sm hover:underline dark:bg-dark-800"
        :class="fingerprintText[fingerprintResult(latest)]" :data-result="fingerprintResult(latest)" data-testid="fingerprint-latest" @click="emit('select', latest)">
        <Icon v-if="active" name="refresh" size="xs" class="shrink-0 motion-safe:animate-spin" />
        <span class="shrink-0">{{ t(fingerprintLabel(latest)) }}</span>
        <span v-if="!standalone || latest.model !== plan.model" class="truncate font-normal text-gray-500 dark:text-dark-300" :title="latest.model">{{ latest.model }}</span>
        <template v-if="fingerprintResult(latest) === 'mismatch' && latest.fingerprint?.matched_model">
          <Icon name="arrowRight" size="xs" class="shrink-0" />
          <span class="truncate" :title="latest.fingerprint.matched_model">{{ latest.fingerprint.matched_model }}</span>
        </template>
        <span v-if="!compact && latest.status === 'succeeded' && latest.fingerprint?.confidence != null"
          class="tabular-nums" :title="t('intelligenceMonitor.fingerprint.confidence')">{{ confidenceLabel(latest.fingerprint.confidence) }}</span>
        <Icon name="chevronRight" size="xs" class="shrink-0" />
      </button>
      <span v-else class="text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.empty') }}</span>
      <div class="ml-auto flex flex-wrap items-center justify-end gap-x-2 gap-y-1 text-gray-500 dark:text-dark-300">
        <span v-if="monitoringPaused" class="text-amber-600 dark:text-amber-400">{{ t('intelligenceMonitor.oauth.monitoringPaused') }}</span>
        <template v-else-if="plan.enabled && !active">
          <span v-if="!compact">{{ t('intelligenceMonitor.minutes', { count: (plan.fingerprint_interval_seconds || 180) / 60 }) }}</span>
          <time v-if="remaining !== null && remaining > 0" :datetime="plan.fingerprint_next_run_at || undefined"
            :title="dateTime(plan.fingerprint_next_run_at)" class="font-mono tabular-nums" data-testid="fingerprint-countdown">{{ countdown }}</time>
          <span v-else>{{ t('intelligenceMonitor.waitingSchedule') }}</span>
        </template>
        <span v-else-if="!active">{{ t('intelligenceMonitor.manual') }}</span>
        <button type="button" class="shrink-0 font-semibold text-primary-600 disabled:opacity-40 dark:text-primary-300"
          :class="standalone ? 'rounded-md bg-primary-50 px-2 py-1 hover:bg-primary-100 dark:bg-primary-500/10 dark:hover:bg-primary-500/20' : 'hover:underline'"
          :disabled="busy || active || monitoringPaused" data-testid="fingerprint-run" @click="emit('run')">{{ t('intelligenceMonitor.fingerprint.run') }}</button>
      </div>
    </div>
    <div class="flex items-center gap-2">
      <span v-if="!compact" class="shrink-0 text-[10px] text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.recent') }}</span>
      <div class="fingerprint-strip" :style="{ gridTemplateColumns: 'repeat(' + bars.length + ', minmax(0, 1fr))' }"
        role="group" :aria-label="t('intelligenceMonitor.fingerprint.recent')">
        <template v-for="(run, index) in bars" :key="run?.id ?? 'empty-' + index">
          <HelpTooltip v-if="run" lazy class="!ml-0 min-w-0 !items-stretch" width-class="w-72 max-w-[calc(100vw-2rem)]">
            <template #trigger>
              <button type="button" class="fingerprint-bar transition-opacity hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
                :class="'fingerprint-bar-' + fingerprintResult(run)" :data-fingerprint-status="fingerprintResult(run)"
                :aria-label="[dateTime(run.started_at || run.created_at), run.model, t(fingerprintLabel(run))].join(' · ')"
                @click="emit('select', run)" />
            </template>
            <div class="max-h-[min(360px,65vh)] space-y-1.5 overflow-y-auto break-words text-xs">
              <p class="font-semibold">{{ dateTime(run.started_at || run.created_at) }}</p>
              <p>{{ t(fingerprintLabel(run)) }}<span v-if="run.http_status"> · HTTP {{ run.http_status }}</span></p>
              <p>{{ t('intelligenceMonitor.fingerprint.requested') }} · {{ run.model }}</p>
              <template v-if="run.status === 'succeeded' && run.fingerprint">
                <p v-if="run.fingerprint.matched_model">{{ t('intelligenceMonitor.fingerprint.candidate') }} · {{ run.fingerprint.matched_model }}</p>
                <p v-if="run.fingerprint.confidence != null">{{ t('intelligenceMonitor.fingerprint.confidence') }} · {{ confidenceLabel(run.fingerprint.confidence) }}</p>
                <p v-if="run.fingerprint.reason && run.fingerprint.verdict === 'unknown'" class="text-amber-200">{{ t('intelligenceMonitor.fingerprint.reasons.' + run.fingerprint.reason) }}</p>
              </template>
              <p>{{ t('intelligenceMonitor.totalDuration') }} · {{ intelligenceDurationLabel(run, t) || '—' }}</p>
              <p v-if="run.error" class="max-h-32 overflow-auto whitespace-pre-wrap text-rose-200">{{ run.error }}</p>
            </div>
          </HelpTooltip>
          <span v-else class="fingerprint-bar bg-gray-200 dark:bg-dark-600" data-fingerprint-status="empty" aria-hidden="true" />
        </template>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, inject, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligencePlan, IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import { FINGERPRINT_HISTORY_LIMIT, confidenceLabel, fingerprintHistory, fingerprintLabel, fingerprintResult, fingerprintText, isIntelligenceRunActive } from './intelligenceFingerprint'
import { intelligenceDurationLabel } from './intelligenceDuration'
import { dateTime } from './format'
import { intelligencePanelActiveKey } from './intelligenceMonitorContext'
import { useIntelligenceCountdown } from './useIntelligenceCountdown'

const props = defineProps<{ plan: IntelligencePlan; busy: boolean; compact?: boolean; standalone?: boolean }>()
const emit = defineEmits<{ run: []; select: [run: IntelligenceRun] }>()
const { t } = useI18n()
const records = computed(() => fingerprintHistory(props.plan))
const latest = computed(() => records.value[0])
const active = computed(() => isIntelligenceRunActive(latest.value))
const monitoringPaused = computed(() => props.plan.source_type === 'openai_oauth' && !!props.plan.oauth_account_status?.monitoring_paused)
const panelActive = inject(intelligencePanelActiveKey, ref(true))
const { remaining, label: countdown } = useIntelligenceCountdown(
  () => props.plan.fingerprint_next_run_at,
  () => props.plan.enabled && !active.value && !monitoringPaused.value && panelActive.value,
)
const bars = computed(() => {
  const empty = Math.max(0, FINGERPRINT_HISTORY_LIMIT - records.value.length)
  return [...Array<null>(empty).fill(null), ...records.value.slice().reverse()]
})
</script>

<style scoped>
@container fingerprint-card (max-width: 26rem) {
  .standalone-bar .fingerprint-title { @apply sr-only; }
}
.standalone-bar [data-result] { @apply bg-slate-100 py-1 shadow-none dark:bg-dark-700; }
.standalone-bar [data-result="match"] { @apply bg-emerald-50 dark:bg-emerald-500/10; }
.standalone-bar [data-result="mismatch"] { @apply bg-rose-50 dark:bg-rose-500/10; }
.standalone-bar [data-result="unknown"] { @apply bg-amber-50 dark:bg-amber-500/10; }
.standalone-bar [data-result="pending"], .standalone-bar [data-result="running"] { @apply bg-violet-50 dark:bg-violet-500/10; }
.fingerprint-strip { display: grid; flex: 1; min-width: 0; gap: clamp(1px, .35%, 3px); }
.fingerprint-bar { display: block; width: 100%; min-width: 0; height: 16px; border-radius: 2px; }
.fingerprint-bar-match { @apply bg-emerald-500; }
.fingerprint-bar-mismatch { @apply bg-rose-500; }
.fingerprint-bar-unknown { @apply bg-amber-400; }
.fingerprint-bar-failed { background: repeating-linear-gradient(135deg, #94a3b8 0 3px, #64748b 3px 5px); }
.fingerprint-bar-pending, .fingerprint-bar-running { @apply bg-violet-400; }
</style>
