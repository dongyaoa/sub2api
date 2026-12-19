<template>
  <details class="mt-3 border-t border-gray-200 pt-3 dark:border-dark-700">
    <summary class="cursor-pointer text-sm font-medium text-primary-700 dark:text-primary-300">{{ t(prefix + 'title') }}</summary>
    <form class="mt-3 flex flex-wrap items-end gap-2" @submit.prevent="lookup">
      <label class="min-w-0 grow">
        <span class="input-label">{{ t(prefix + 'id') }}</span>
        <input v-model.trim="id" class="input font-mono text-sm" placeholder="video_job_…" autocomplete="off"
          spellcheck="false" :aria-invalid="invalid" aria-describedby="queue-lookup-status" />
      </label>
      <button type="submit" class="btn btn-secondary" :disabled="loading">
        {{ t(prefix + (loading ? 'loading' : 'lookup')) }}
      </button>
    </form>
    <p id="queue-lookup-status" role="status" aria-live="polite" class="mt-2 text-sm text-gray-600 dark:text-gray-300">
      {{ notice ? t(prefix + notice) : '' }}
    </p>
    <div v-if="result" class="mt-3 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
      <DetailSection :rows="rows" />
      <p v-if="result.error_code === 'submission_unknown'" class="mt-3 text-sm text-amber-700 dark:text-amber-300">
        {{ t(prefix + 'reviewHint') }}
      </p>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getVideoSubmissionDiagnostic, type VideoSubmissionDiagnostic } from '@/api/admin/videoGenerations'
import DetailSection from './DetailSection.vue'

const { t, te, locale } = useI18n()
const prefix = 'admin.videoGenerations.queue.'
const exactID = /^video_(?:yy|job)_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/
const id = ref('')
const result = ref<VideoSubmissionDiagnostic | null>(null)
const notice = ref('')
const invalid = ref(false)
const loading = ref(false)
let controller: AbortController | undefined

function clearResult() {
  controller?.abort()
  controller = undefined
  loading.value = false
  invalid.value = false
  notice.value = ''
  result.value = null
}
watch(id, clearResult, { flush: 'sync' })
onBeforeUnmount(clearResult)

async function lookup() {
  if (loading.value) return
  clearResult()
  const requestedID = id.value
  if (!exactID.test(requestedID)) {
    invalid.value = true
    notice.value = 'invalidID'
    return
  }
  const request = new AbortController()
  controller = request
  loading.value = true
  notice.value = 'loading'
  try {
    const data = await getVideoSubmissionDiagnostic(requestedID, request.signal)
    if (controller === request) {
      result.value = data
      notice.value = 'found'
    }
  } catch (error) {
    if (controller !== request) return
    const status = (error as { status?: number })?.status
    notice.value = status === 404 ? 'notFound' : status === 403 ? 'forbidden' : 'unavailable'
  } finally {
    if (controller === request) {
      controller = undefined
      loading.value = false
    }
  }
}

function time(value: string | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }).format(date)
}

function labelForCode(category: string, code: string | undefined): string {
  if (!code) return '—'
  if (!/^[a-z0-9_]{1,80}$/.test(code)) return t(prefix + 'unknownCode')
  const key = prefix + category + '.' + code
  return te(key) ? t(key) : code
}

const rows = computed(() => {
  const task = result.value
  if (!task) return []
  const responseRecorded = Boolean(task.submission_diagnostic || task.submission_http_status || task.submission_error_code || task.submission_trace_id)
  const legacy = !task.submission_started_at &&
    (task.submission_started || task.state === 'failed' || task.state === 'completed')
  return [
    { label: t(prefix + 'id'), value: task.id, mono: true, wide: true },
    { label: t('admin.videoGenerations.model'), value: task.model },
    { label: t('admin.videoGenerations.account'), value: '#' + task.account_id },
    { label: t(prefix + 'state'), value: labelForCode('states', task.state) },
    { label: t('admin.videoGenerations.billing'), value: labelForCode('billing', task.billing_state) },
    { label: t(prefix + 'created'), value: time(task.created_at) },
    { label: t(prefix + 'startMarked'), value: t(prefix + (task.submission_started ? 'yes' : 'no')) },
    { label: t(prefix + 'startedAt'), value: time(task.submission_started_at) },
    { label: t(prefix + 'finishedAt'), value: time(task.completed_at) },
    { label: t(prefix + 'upstreamID'), value: task.upstream_id || '—', mono: true },
    ...(task.error_code ? [{ label: t(prefix + 'errorCode'), value: task.error_code, mono: true }] : []),
    ...(task.submission_http_status ? [{ label: t(prefix + 'http'), value: String(task.submission_http_status) }] : []),
    ...(task.submission_error_code ? [{ label: t(prefix + 'submissionErrorCode'), value: task.submission_error_code, mono: true }] : []),
    ...(task.submission_trace_id ? [{ label: t(prefix + 'submissionTraceID'), value: task.submission_trace_id, mono: true }] : []),
    ...(task.submission_diagnostic ? [{
      label: t(prefix + 'reason'), value: labelForCode('reasons', task.submission_diagnostic), wide: true,
    }] : []),
    ...(!responseRecorded ? [{
      label: t(prefix + 'response'), value: t(prefix + (legacy ? 'legacy' : 'noResponse')), wide: true,
    }] : []),
  ]
})
</script>
