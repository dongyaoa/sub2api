<template>
  <component
    :is="embedded ? 'section' : BaseDialog"
    v-bind="embedded ? {} : {
      show: !closed, title: t(`${contextMessages}.title`, { name: contextName }),
      width: 'extra-wide', motion: 'fade', unmountAfterLeave: true,
      closeOnEscape: !childOpen, showCloseButton: true, onClose: close, onAfterLeave: finishClose,
    }"
  >
    <div class="group-intelligence-content flex min-h-0 flex-col" :class="embedded ? 'group-intelligence-embedded gap-2' : 'gap-1.5'" data-testid="group-intelligence-content">
      <div class="group-intelligence-heading flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-100 bg-gray-50/70 px-3 py-1.5 dark:border-dark-700 dark:bg-dark-900/40">
        <div v-if="!embedded" class="flex min-w-0 flex-1 items-center gap-2">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"><Icon name="lightbulb" size="sm" /></div>
          <div class="min-w-0"><p class="truncate text-sm font-semibold text-gray-800 dark:text-gray-100">{{ contextName }}</p><p class="truncate text-[10px] text-gray-500 dark:text-dark-400" :title="contextModels">{{ contextModels }}</p></div>
        </div>
        <h4 v-else class="inline-flex items-center gap-2 text-sm font-semibold text-gray-800 dark:text-gray-100"><Icon name="lightbulb" size="sm" class="text-primary-600 dark:text-primary-400" />{{ t('intelligenceMonitor.title') }}</h4>
        <div class="flex max-w-full items-center gap-2">
          <span v-if="embedded" class="hidden min-w-0 truncate text-[11px] text-gray-400 sm:inline" :title="contextModels">{{ contextModels }}</span>
          <button v-if="plans.length && canAddModel" type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="loading || !!error" data-testid="group-intelligence-add-model" @click="openEditor()"><Icon name="plus" size="sm" class="mr-1" />{{ t('intelligenceMonitor.addModel') }}</button>
          <button v-if="!embedded" type="button" class="inline-flex items-center gap-1.5 rounded-lg px-2 py-2 text-xs font-medium text-gray-500 hover:bg-white hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400" :aria-busy="loading" data-testid="group-intelligence-refresh" @click="manualRefresh"><Icon name="refresh" size="sm" :class="loading && 'animate-spin'" />{{ t('intelligenceMonitor.refresh') }}</button>
        </div>
      </div>
      <div class="group-intelligence-viewport min-h-0" :class="embedded ? '' : 'flex-auto overflow-y-auto overscroll-contain'" data-testid="group-intelligence-viewport" @scroll.capture.passive="thumbnailQueue.onScroll" :aria-busy="loading && !loaded">
        <p v-if="error" role="alert" class="mb-3 rounded-xl bg-rose-50 px-4 py-3 text-sm text-rose-600 dark:bg-rose-500/10 dark:text-rose-400">{{ error }}</p>
        <div v-if="!loaded && !error" class="min-h-[220px] animate-pulse rounded-2xl border border-gray-100 bg-gray-50 motion-reduce:animate-none dark:border-dark-700 dark:bg-dark-800" data-testid="group-intelligence-loading" />
        <div v-if="plans.length" class="group-intelligence-plans grid min-w-0 grid-cols-1 gap-2">
          <IntelligencePlanCard v-for="plan in plans" :key="plan.id" :plan="plan" :overview="overview" :busy="busy.has(plan.id)" :visible="!childOpen"
            :compact="compactCards" :preview-limit="previewLimit" :fingerprint-tile="!embedded && fingerprintCount >= 2 && plan.pelican_enabled === false"
            @run="run(plan)" @fingerprint-run="runFingerprint(plan)" @fingerprint-select="openFingerprint" @toggle="toggle(plan)" @edit="openEditor(plan)" @history="runID => openHistory(plan, runID)" @archive="openArchive(plan)" />
        </div>
        <div v-else-if="loaded && !error" class="flex min-h-[220px] flex-col items-center justify-center rounded-2xl border border-dashed border-gray-200 px-6 py-6 text-center dark:border-dark-700" data-testid="group-intelligence-empty">
          <div class="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-primary-50 text-primary-500 dark:bg-primary-500/10"><Icon name="lightbulb" size="xl" /></div>
          <h4 class="text-sm font-semibold text-gray-800 dark:text-gray-100">{{ t(`${contextMessages}.emptyTitle`) }}</h4>
          <p class="mt-2 max-w-md text-xs leading-6 text-gray-500 dark:text-dark-400">{{ t(`${contextMessages}.emptyHint`) }}</p>
          <button type="button" class="btn btn-primary btn-sm mt-4" :disabled="loading" data-testid="group-intelligence-create" @click="openEditor()"><Icon name="plus" size="sm" class="mr-1.5" />{{ t('intelligenceMonitor.groupMonitor.create') }}</button>
        </div>
      </div>
      <div class="flex shrink-0 flex-wrap justify-between gap-2 text-[10px] text-gray-400 dark:text-dark-400" :class="embedded ? 'leading-5' : 'leading-4'"><span>{{ t(`${contextMessages}.sharedHint`) }}</span><span v-if="plans.length">{{ hasPelican ? t('intelligenceMonitor.dialogPreviewHint', { count: previewLimit }) : t('intelligenceMonitor.fingerprint.retention') }}</span></div>
    </div>
  </component>
  <IntelligencePlanDialog v-if="editor" :show="true" :plan="editing" :overview="overview" :upstream-target-id="account ? undefined : target?.id" :oauth-only="!!account" :oauth-account-id="account?.id" :initial-model="creatingModel" :monitored-plans="plans" @close="closeEditor" @saved="saved" />
  <IntelligenceHistoryDialog v-if="history" :show="true" :plan="selectedPlan" :initial-run-id="selectedRunID" @close="history = false" @deleted="manualRefresh" />
  <IntelligenceFingerprintDetailDialog v-if="selectedFingerprintRun" :run="selectedFingerprintRun" @close="selectedFingerprint = null" />
  <IntelligencePermanentDeleteDialog v-if="archiving?.source_type === 'openai_oauth'" :name="archiving.name" :busy="deleting" :error="deleteError" @close="!deleting && (archiving = null)" @confirm="archive('purge')" />
  <UpstreamDeleteDialog v-else-if="archiving" :show="true" :item="{ kind: 'intelligence', id: archiving.id, name: archiving.name }" :busy="deleting" :error="deleteError" @close="!deleting && (archiving = null)" @confirm="archive" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, provide, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { intelligenceMonitorAPI, PELICAN_MODEL, type IntelligencePlan, type IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import { upstreamCenterAPI, type UpstreamOverview, type UpstreamTarget } from '@/api/admin/upstreamCenter'
import type { Account } from '@/types'
import { useAppStore } from '@/stores/app'
import { MONITOR_DIALOG_REFRESH_MS, useMonitorRefresh } from '@/composables/useMonitorRefresh'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import IntelligencePlanCard from './IntelligencePlanCard.vue'
import IntelligencePlanDialog from './IntelligencePlanDialog.vue'
import IntelligenceHistoryDialog from './IntelligenceHistoryDialog.vue'
import IntelligenceFingerprintDetailDialog from './IntelligenceFingerprintDetailDialog.vue'
import { isIntelligenceRunActive } from './intelligenceFingerprint'
import UpstreamDeleteDialog from './UpstreamDeleteDialog.vue'
import IntelligencePermanentDeleteDialog from './IntelligencePermanentDeleteDialog.vue'
import { PELICAN_MODELS, DEFAULT_CLAUDE_PELICAN_MODEL, claudePelicanOptions, pelicanModelLabel } from '@/utils/pelicanModels'
import { intelligencePanelActiveKey, intelligencePreviewRefreshKey } from './intelligenceMonitorContext'
import { reconcileMonitorData } from './monitorReconcile'
import { provideIntelligenceThumbnailQueue } from './intelligenceThumbnailQueue'

// Both entry points operate on the original plan, including its schedule and history.
const props = withDefaults(defineProps<{ target?: UpstreamTarget; account?: Pick<Account, 'id' | 'name'>; overview: UpstreamOverview | null; embedded?: boolean; active?: boolean }>(), { embedded: false, active: true })
const emit = defineEmits<{ close: []; changed: []; refreshOverview: []; childOpen: [open: boolean] }>()
const { t } = useI18n()
const app = useAppStore()
const previewLimit = 5
const thumbnailQueue = provideIntelligenceThumbnailQueue()
const plans = shallowRef<IntelligencePlan[]>([]), loaded = ref(false), error = ref('')
const fingerprintCount = computed(() => plans.value.filter(plan => plan.pelican_enabled === false).length)
const hasPelican = computed(() => fingerprintCount.value < plans.value.length)
const compactCards = computed(() => !props.embedded && plans.value.length >= 2)
const contextMessages = computed(() => props.account ? 'intelligenceMonitor.accountMonitor' : 'intelligenceMonitor.groupMonitor')
const contextName = computed(() => props.account ? plans.value[0]?.source_name || props.account.name : props.target?.name || '')
const anthropic = computed(() => props.target?.provider === 'anthropic' && !props.account)
const catalog = computed(() => anthropic.value ? claudePelicanOptions(props.target?.models) : PELICAN_MODELS)
const availableModel = computed(() => catalog.value.find(model => !plans.value.some(plan => (plan.model || PELICAN_MODEL) === model.value))?.value)
const canAddModel = computed(() => anthropic.value || !!availableModel.value)
const defaultModel = computed(() => anthropic.value ? DEFAULT_CLAUDE_PELICAN_MODEL : PELICAN_MODEL)
const contextModels = computed(() => [...new Set(plans.value.map(plan => pelicanModelLabel(plan.model)))].join(' · ') || pelicanModelLabel(defaultModel.value))
const creatingModel = ref<string>(PELICAN_MODEL)
const busy = ref(new Set<number>()), closed = ref(false), previewRefresh = ref(0)
const editor = ref(false), editing = ref<IntelligencePlan | null>(null)
const history = ref(false), selectedID = ref<number | null>(null), selectedRunID = ref<number | null>(null)
const archiving = ref<IntelligencePlan | null>(null), deleting = ref(false), deleteError = ref('')
const selectedFingerprint = ref<IntelligenceRun | null>(null)
const childOpen = computed(() => editor.value || history.value || !!archiving.value || !!selectedFingerprint.value)
watch(childOpen, open => emit('childOpen', open), { immediate: true })
const selectedPlan = computed(() => plans.value.find(plan => plan.id === selectedID.value) || null)
watch(selectedPlan, plan => { if (plan?.pelican_enabled === false) history.value = false })
const selectedFingerprintRun = computed(() => {
  const selected = selectedFingerprint.value
  if (!selected) return null
  const plan = plans.value.find(item => item.id === selected.plan_id)
  return [plan?.fingerprint_latest_run, ...(plan?.fingerprint_recent_runs || [])].find(run => run?.id === selected.id) || selected
})
let disposed = false
const live = () => !disposed && !closed.value
const belongs = (plan: IntelligencePlan) => props.account
  ? plan.source_type === 'openai_oauth' && plan.account_id === props.account.id
  : plan.source_type === 'upstream' && plan.upstream_target_id === props.target?.id
provide(intelligencePanelActiveKey, computed(() => !closed.value && props.active))
provide(intelligencePreviewRefreshKey, previewRefresh)

const { loading, refresh } = useMonitorRefresh({
  active: () => !closed.value && props.active,
  intervalMs: () => MONITOR_DIALOG_REFRESH_MS,
  request: signal => props.account
    ? intelligenceMonitorAPI.plansForOAuthAccount(props.account.id, signal)
    : intelligenceMonitorAPI.plans(signal, props.target?.id),
  apply: result => {
    if (!live()) return
    plans.value = reconcileMonitorData(plans.value, (result.items || []).filter(belongs))
    loaded.value = true
    error.value = ''
  },
  onError: cause => { if (live()) error.value = extractApiErrorMessage(cause, t('intelligenceMonitor.loadFailed')) },
})
function close() {
  if (!live() || childOpen.value) return
  closed.value = true
}
function finishClose() {
  if (closed.value) emit('close')
}
function manualRefresh() {
  if (!live()) return
  previewRefresh.value++
  if (!props.account) emit('refreshOverview')
  void refresh()
}
function openEditor(plan: IntelligencePlan | null = null) {
  if (!live() || !props.active || childOpen.value || (!plan && (!loaded.value || loading.value || error.value || !canAddModel.value))) return
  creatingModel.value = plan?.model || availableModel.value || defaultModel.value
  editing.value = plan
  editor.value = true
}
function closeEditor() {
  if (!live() || !editor.value) return
  editor.value = false
  editing.value = null
  void refresh()
}
function openHistory(plan: IntelligencePlan, runID?: number) {
  if (!live() || childOpen.value || plan.pelican_enabled === false) return
  selectedID.value = plan.id
  selectedRunID.value = runID ?? null
  history.value = true
}
function openFingerprint(run: IntelligenceRun) {
  if (!live() || childOpen.value) return
  selectedFingerprint.value = run
}
function openArchive(plan: IntelligencePlan) {
  if (!live() || childOpen.value) return
  deleteError.value = ''
  archiving.value = plan
}
function saved(plan?: IntelligencePlan) {
  if (!live()) return
  editor.value = false
  if (plan && belongs(plan)) {
    const previous = plans.value.find(item => item.id === plan.id)
    const updated = previous ? { ...previous, ...plan, latest_run: plan.latest_run || previous.latest_run, recent_runs: plan.recent_runs || previous.recent_runs, fingerprint_latest_run: plan.fingerprint_latest_run || previous.fingerprint_latest_run, fingerprint_recent_runs: plan.fingerprint_recent_runs || previous.fingerprint_recent_runs } : plan
    plans.value = previous ? plans.value.map(item => item.id === plan.id ? updated : item) : [...plans.value, updated]
    loaded.value = true
  }
  app.showSuccess(t('intelligenceMonitor.saved'))
  emit('changed')
  previewRefresh.value++
  void refresh()
}
async function action(plan: IntelligencePlan, callback: () => Promise<void>) {
  if (!live() || !props.active || busy.value.has(plan.id)) return
  busy.value = new Set([...busy.value, plan.id])
  try {
    await callback()
    if (!live()) return
    emit('changed')
    previewRefresh.value++
    await refresh()
  } catch (cause) {
    if (live()) {
      const code = extractApiErrorCode(cause)
      const paused = code === 'INTELLIGENCE_OAUTH_COOLING_DOWN' || code === 'INTELLIGENCE_OAUTH_UNAVAILABLE'
      app.showError(paused ? t(code === 'INTELLIGENCE_OAUTH_COOLING_DOWN' ? 'intelligenceMonitor.oauth.cooldownHint' : 'intelligenceMonitor.oauth.unavailableHint') : extractApiErrorMessage(cause, t('intelligenceMonitor.actionFailed')))
      if (paused) await refresh()
    }
  } finally {
    if (live()) { const next = new Set(busy.value); next.delete(plan.id); busy.value = next }
  }
}
function run(plan: IntelligencePlan) {
  const current = plans.value.find(item => item.id === plan.id)
  if (!current || current.pelican_enabled === false || current.oauth_account_status?.monitoring_paused || isIntelligenceRunActive(current.latest_run)) return
  void action(plan, async () => {
    const queued = await intelligenceMonitorAPI.run(plan.id)
    if (!live()) return
    plans.value = plans.value.map(item => item.id === plan.id ? { ...item, latest_run: queued } : item)
    app.showSuccess(t('intelligenceMonitor.queued'))
  })
}
function runFingerprint(plan: IntelligencePlan) {
  const current = plans.value.find(item => item.id === plan.id)
  if (!current?.fingerprint_enabled || current.oauth_account_status?.monitoring_paused || isIntelligenceRunActive(current.fingerprint_latest_run)) return
  void action(plan, async () => {
    const queued = await intelligenceMonitorAPI.runFingerprint(plan.id)
    if (!live()) return
    plans.value = plans.value.map(item => item.id === plan.id ? { ...item, fingerprint_latest_run: queued } : item)
    app.showSuccess(t('intelligenceMonitor.fingerprint.queued'))
  })
}
function toggle(plan: IntelligencePlan) {
  const current = plans.value.find(item => item.id === plan.id) || plan
  if (!current.enabled && current.oauth_account_status?.monitoring_paused) return
  void action(plan, async () => {
    const updated = await intelligenceMonitorAPI.update(plan.id, { enabled: !current.enabled })
    if (!live()) return
    plans.value = plans.value.map(item => item.id === plan.id ? { ...item, enabled: updated.enabled, next_run_at: updated.next_run_at, fingerprint_next_run_at: updated.fingerprint_next_run_at } : item)
  })
}
async function archive(mode: 'archive' | 'purge') {
  if (!live() || !archiving.value || deleting.value) return
  const plan = archiving.value
  deleting.value = true
  deleteError.value = ''
  try {
    if (plan.source_type === 'openai_oauth') await intelligenceMonitorAPI.permanentDelete(plan.id)
    else if (mode === 'purge') await upstreamCenterAPI.purge({ kind: 'intelligence', id: plan.id, confirm_name: plan.name })
    else await intelligenceMonitorAPI.archive(plan.id)
    if (!live()) return
    plans.value = plans.value.filter(item => item.id !== plan.id)
    archiving.value = null
    app.showSuccess(t(mode === 'purge' ? 'upstreamCenter.storage.purged' : 'intelligenceMonitor.archived'))
    emit('changed')
    await refresh()
  } catch (cause) {
    if (live()) deleteError.value = extractApiErrorMessage(cause, t('upstreamCenter.storage.actionFailed'))
  } finally { if (live()) deleting.value = false }
}
onBeforeUnmount(() => { disposed = true })
defineExpose({ refresh: () => { previewRefresh.value++; return refresh() } })
</script>

<style scoped>
/* Grow around the plans until the viewport limit; keep the controls visible. */
.group-intelligence-content:not(.group-intelligence-embedded) {
  max-height: calc(95vh - 96px);
  max-height: calc(95dvh - 96px);
}
@media (min-width: 640px) {
  .group-intelligence-content:not(.group-intelligence-embedded) {
    max-height: calc(90vh - 104px);
    max-height: calc(90dvh - 104px);
  }
}
.group-intelligence-viewport { container: monitor-plans / inline-size; }
/* Two 20rem cards plus the gap. An odd final card keeps the same width. */
@container monitor-plans (min-width: 40.5rem) {
  .group-intelligence-plans { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .group-intelligence-plans > :not(.fingerprint-tile) { grid-column: 1 / -1; }
}
</style>
