import type { IntelligencePlan, IntelligenceRun } from '@/api/admin/intelligenceMonitor'

export const isIntelligenceRunActive = (run?: IntelligenceRun | null) => !!run && (run.status === 'pending' || run.status === 'running')
export const isIntelligencePlanActive = (plan: IntelligencePlan) =>
  (plan.pelican_enabled !== false && isIntelligenceRunActive(plan.latest_run)) ||
  (plan.fingerprint_enabled !== false && isIntelligenceRunActive(plan.fingerprint_latest_run))
// One poll per visible panel, independent of its card count. Speed up while
// either test is running or is about to become due; keep idle reads lightweight.
export function intelligenceRefreshInterval(plans: IntelligencePlan[], now = Date.now()) {
  const imminent = (value?: string | null) => !!value && Date.parse(value) <= now + 5000
  return plans.some(plan => isIntelligencePlanActive(plan) || (plan.enabled && !plan.oauth_account_status?.monitoring_paused && (
    (plan.pelican_enabled !== false && imminent(plan.next_run_at)) || (plan.fingerprint_enabled && imminent(plan.fingerprint_next_run_at))
  ))) ? 1000 : 5000
}

export const FINGERPRINT_HISTORY_LIMIT = 60

export const fingerprintText = {
  match: 'text-emerald-700 dark:text-emerald-300',
  mismatch: 'text-rose-600 dark:text-rose-300',
  unknown: 'text-amber-700 dark:text-amber-300',
  failed: 'text-slate-600 dark:text-slate-300',
  pending: 'text-violet-600 dark:text-violet-300',
  running: 'text-violet-600 dark:text-violet-300',
}

// Only a completed comparison can confirm a match. A 2xx response alone is inconclusive.
export function fingerprintResult(run: IntelligenceRun) {
  if (run.status === 'pending' || run.status === 'running') return run.status
  if (run.status === 'failed' || (run.http_status != null && run.http_status >= 400)) return 'failed'
  const verdict = run.fingerprint?.verdict
  return run.status === 'succeeded' && (verdict === 'match' || verdict === 'mismatch') ? verdict : 'unknown'
}

export function fingerprintLabel(run: IntelligenceRun) {
  const result = fingerprintResult(run)
  if (result === 'unknown' && run.fingerprint?.reason === 'shared_profile') return 'intelligenceMonitor.fingerprint.shared'
  if (result === 'unknown' && run.fingerprint?.reason === 'unsupported_model') return 'intelligenceMonitor.fingerprint.unsupported'
  return 'intelligenceMonitor.fingerprint.' + result
}

export function confidenceLabel(value?: number) {
  if (value == null || !Number.isFinite(value) || value < 0 || value > 1) return '—'
  return (value * 100).toFixed(1) + '%'
}

export function fingerprintHistory(plan: IntelligencePlan): IntelligenceRun[] {
  const latest = plan.fingerprint_latest_run
  const recent: IntelligenceRun[] = []
  const seen = new Set<number>()
  if (latest?.test_kind === 'fingerprint') {
    recent.push(latest)
    seen.add(latest.id)
  }
  const limit = FINGERPRINT_HISTORY_LIMIT + (isIntelligenceRunActive(recent[0]) ? 1 : 0)
  for (const run of plan.fingerprint_recent_runs ?? []) {
    if (run.test_kind !== 'fingerprint' || isIntelligenceRunActive(run) || seen.has(run.id)) continue
    recent.push(run)
    seen.add(run.id)
    if (recent.length >= limit) break
  }
  return recent
}
