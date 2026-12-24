<template>
  <BaseDialog :show="true" :title="t('intelligenceMonitor.fingerprint.detail')" width="wide" motion="fade" @close="close">
    <div class="fingerprint-detail flex min-h-0 flex-col gap-4" data-testid="fingerprint-detail">
      <header class="flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-base font-semibold" :class="fingerprintText[result]" data-testid="fingerprint-verdict">{{ t(fingerprintLabel(display)) }}</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-dark-300">{{ dateTime(display.started_at || display.created_at) }}</p>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :aria-busy="loading" @click="load">
          <Icon name="refresh" size="sm" class="mr-1.5" :class="loading && 'motion-safe:animate-spin'" />{{ t('intelligenceMonitor.refresh') }}
        </button>
      </header>

      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1 text-xs leading-5 text-gray-700 dark:text-gray-200" data-testid="fingerprint-detail-scroll">
        <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-900/50">
          <dl class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
            <div>
              <dt>{{ t('intelligenceMonitor.fingerprint.requested') }}</dt>
              <dd class="mt-0.5 break-words font-mono text-sm font-semibold">{{ display.model }}</dd>
            </div>
            <div>
              <dt>{{ t('intelligenceMonitor.fingerprint.candidate') }}</dt>
              <dd class="mt-0.5 break-words font-mono text-sm font-semibold" :class="fingerprintText[result]">{{ summary?.matched_model || '—' }}</dd>
            </div>
            <div>
              <dt>{{ t('intelligenceMonitor.fingerprint.confidence') }}</dt>
              <dd class="mt-0.5 text-sm font-semibold tabular-nums">{{ confidenceLabel(summary?.confidence) }}</dd>
            </div>
          </dl>
          <p v-if="summary?.reason" class="mt-3 border-t border-gray-200 pt-2 dark:border-dark-700" data-testid="fingerprint-reason">
            {{ t('intelligenceMonitor.fingerprint.reasons.' + summary.reason) }}
            <span v-if="skipped">{{ t('intelligenceMonitor.fingerprint.skipped') }}</span>
          </p>
        </div>

        <p v-if="display.error" class="max-h-28 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-amber-50 p-3 text-amber-800 dark:bg-amber-500/10 dark:text-amber-300">{{ display.error }}</p>
        <p v-if="error" role="alert" class="text-rose-600 dark:text-rose-300">{{ error }}</p>
        <div v-if="loading && !detail" class="flex min-h-24 items-center justify-center text-gray-400" role="status">{{ t('common.loading') }}</div>
        <template v-else-if="evidence">
          <div v-if="!skipped" class="grid items-start gap-4 md:grid-cols-2">
            <section class="min-w-0 space-y-3" data-testid="fingerprint-candidates">
              <h4 class="font-semibold">{{ t('intelligenceMonitor.fingerprint.ranking') }}</h4>
              <ol v-if="candidates.length" class="space-y-2">
                <li v-for="(candidate, index) in candidates" :key="candidate.model" class="space-y-1">
                  <div class="flex items-center gap-2">
                    <span class="text-gray-400">{{ index + 1 }}</span>
                    <span class="min-w-0 flex-1 break-words font-mono">{{ candidate.model }}</span>
                    <span class="shrink-0 tabular-nums">{{ confidenceLabel(candidate.confidence) }}</span>
                  </div>
                  <div class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
                    <div class="h-full rounded-full" :class="index === 0 ? 'bg-primary-500' : 'bg-primary-300 dark:bg-primary-700'"
                      :style="{ width: confidenceLabel(candidate.confidence ?? 0) }" />
                  </div>
                </li>
              </ol>
              <p v-else class="text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.noRanking') }}</p>
              <p v-if="evidence.requested_rank" class="text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.rank', { rank: evidence.requested_rank }) }}</p>
            </section>
            <section class="min-w-0 space-y-2" data-testid="fingerprint-samples">
              <h4 class="flex items-center justify-between gap-2 font-semibold">
                {{ t('intelligenceMonitor.fingerprint.samples') }}
                <span v-if="summary" class="font-medium text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.valid', { count: summary.valid_samples }) }}</span>
              </h4>
              <table v-if="evidence.samples?.length" class="w-full text-left tabular-nums">
                <thead class="text-gray-500 dark:text-dark-300">
                  <tr>
                    <th class="py-1 font-normal">{{ t('intelligenceMonitor.fingerprint.request') }}</th>
                    <th class="py-1 text-right font-normal">{{ t('intelligenceMonitor.fingerprint.parsed') }}</th>
                    <th class="py-1 text-right font-normal">{{ t('intelligenceMonitor.fingerprint.status') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(sample, index) in evidence.samples" :key="index" class="border-t border-gray-100 dark:border-dark-700">
                    <td class="py-1.5">
                      #{{ index + 1 }}
                      <span v-if="sample.account_id" class="block break-all text-[10px] text-gray-500 dark:text-dark-300">
                        {{ t('intelligenceMonitor.execution.account') }} #{{ sample.account_id }}
                      </span>
                    </td>
                    <td class="py-1.5 text-right">{{ sample.parsed }} / {{ sample.expected }}</td>
                    <td class="py-1.5 text-right" :class="sample.accepted ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-700 dark:text-amber-300'">{{ t(sample.accepted ? 'intelligenceMonitor.fingerprint.accepted' : 'intelligenceMonitor.fingerprint.rejected') }}</td>
                  </tr>
                </tbody>
              </table>
              <p class="text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.sampleHint') }}</p>
            </section>
          </div>
          <p class="flex flex-wrap items-center gap-x-2 text-gray-500 dark:text-dark-300">
            <a href="https://lm.ikale.io/#/library" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-primary-600 hover:underline dark:text-primary-300">
              {{ t('intelligenceMonitor.fingerprint.library') }}<Icon name="externalLink" size="xs" />
            </a>
            <span class="break-all" :title="evidence.library_version">{{ evidence.library_version?.slice(0, 10) }}</span>
            <span v-if="evidence.model_count">{{ t('intelligenceMonitor.fingerprint.profiles', { count: evidence.model_count }) }}</span>
          </p>
        </template>
        <p v-else-if="display.status === 'succeeded' && !error" class="text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.noEvidence') }}</p>
        <IntelligenceExecutionSource v-if="summary?.reason !== 'mixed_sources'" :run="display" class="!mt-0" />
        <footer class="space-y-2 border-t border-gray-100 pt-3 text-gray-500 dark:border-dark-700 dark:text-dark-300">
          <p class="flex flex-wrap gap-x-4 tabular-nums">
            <span>{{ t('intelligenceMonitor.totalDuration') }} · {{ intelligenceDurationLabel(display, t) || '—' }}</span>
            <span v-if="display.http_status">HTTP {{ display.http_status }}</span>
            <span v-if="display.reasoning_effort">{{ t('intelligenceMonitor.reasoning') }} · {{ display.reasoning_effort }}</span>
          </p>
          <p>{{ t('intelligenceMonitor.fingerprint.limitations') }}</p>
        </footer>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { intelligenceMonitorAPI, type IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import { extractApiErrorMessage } from '@/utils/apiError'
import { confidenceLabel, fingerprintLabel, fingerprintResult, fingerprintText } from './intelligenceFingerprint'
import { intelligenceDurationLabel } from './intelligenceDuration'
import { dateTime } from './format'
import IntelligenceExecutionSource from './IntelligenceExecutionSource.vue'
const props = defineProps<{ run: IntelligenceRun }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const detail = ref<IntelligenceRun | null>(null), loading = ref(false), error = ref('')
const display = computed(() => detail.value || props.run)
const result = computed(() => fingerprintResult(display.value))
const summary = computed(() => display.value.status === 'succeeded' && result.value !== 'failed' ? display.value.fingerprint : undefined)
const skipped = computed(() => summary.value?.reason === 'unsupported_model' && summary.value.valid_samples === 0 && !display.value.http_status)
const evidence = computed(() => detail.value?.fingerprint_detail)
const candidates = computed(() => evidence.value?.candidates?.slice(0, 3) ?? [])
let controller: AbortController | undefined, closed = false
function close() { closed = true; controller?.abort(); emit('close') }
async function load() {
  if (closed) return
  controller?.abort()
  const current = new AbortController()
  controller = current
  loading.value = true
  error.value = ''
  const id = props.run.id
  try {
    const response = await intelligenceMonitorAPI.detail(id, current.signal)
    if (closed || current.signal.aborted || controller !== current) return
    if (response.id !== id || response.plan_id !== props.run.plan_id || response.test_kind !== 'fingerprint') throw new Error(t('intelligenceMonitor.loadFailed'))
    detail.value = response
  } catch (cause) {
    if (!closed && !current.signal.aborted && controller === current) error.value = extractApiErrorMessage(cause, t('intelligenceMonitor.loadFailed'))
  } finally { if (controller === current && !closed) loading.value = false }
}
watch([() => props.run.id, () => props.run.status, () => props.run.finished_at], () => {
  detail.value = null
  void load()
}, { immediate: true })
onBeforeUnmount(() => { closed = true; controller?.abort() })
</script>
<style scoped>
.fingerprint-detail { height: min(600px, calc(90vh - 112px)); height: min(600px, calc(90dvh - 112px)); }
</style>
