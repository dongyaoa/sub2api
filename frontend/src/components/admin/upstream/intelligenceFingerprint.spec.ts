import { describe, expect, it } from 'vitest'
import type { IntelligencePlan, IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import { fingerprintHistory, fingerprintResult, intelligenceRefreshInterval, isIntelligencePlanActive } from './intelligenceFingerprint'

const run = (id: number, fields: Partial<IntelligenceRun> = {}) => ({
  id, test_kind: 'fingerprint', status: 'succeeded', fingerprint: { verdict: 'match', reason: 'matched', valid_samples: 3 }, ...fields,
}) as IntelligenceRun
const plan = (fields: Partial<IntelligencePlan> = {}) => ({ latest_run: null, ...fields }) as IntelligencePlan

describe('fingerprint record state', () => {
  it.each([
    [{ fingerprint: { verdict: 'match', reason: 'matched', valid_samples: 3 } }, 'match'],
    [{ fingerprint: { verdict: 'mismatch', reason: 'different_model', valid_samples: 3 } }, 'mismatch'],
    [{ fingerprint: { verdict: 'unknown', reason: 'insufficient_samples', valid_samples: 0 } }, 'unknown'],
    [{ fingerprint: undefined, http_status: 200 }, 'unknown'],
    [{ status: 'failed' }, 'failed'], [{ status: 'pending' }, 'pending'],
    [{ status: 'running' }, 'running'], [{ http_status: 502 }, 'failed'],
  ] as const)('uses the server verdict only for completed requests %o', (fields, expected) => {
    expect(fingerprintResult(run(1, fields))).toBe(expected)
  })

  it('includes unknown and failed requests so gaps in coverage remain visible', () => {
    const failed = run(5, { status: 'failed' })
    const noEvidence = run(4, { fingerprint: undefined })
    const httpError = run(3, { http_status: 502 })
    const mismatch = run(2, { fingerprint: { verdict: 'mismatch', reason: 'different_model', valid_samples: 3 } })
    const records = [failed, noEvidence, httpError, mismatch, run(1)]
    expect(fingerprintHistory(plan({ fingerprint_latest_run: failed, fingerprint_recent_runs: records }))).toEqual(records)
  })

  it('never includes artwork or records of an unspecified kind', () => {
    expect(fingerprintHistory(plan({
      fingerprint_latest_run: run(3, { test_kind: 'pelican' }),
      fingerprint_recent_runs: [run(2, { test_kind: undefined }), run(1)],
    }))).toEqual([run(1)])
  })

  it('preserves newest-first server order, deduplicates and caps completed history at sixty', () => {
    const records = Array.from({ length: 65 }, (_, index) => run(100 - index))
    const result = fingerprintHistory(plan({ fingerprint_recent_runs: [run(101, { test_kind: 'pelican' }), run(102, { status: 'pending' }), records[0]!, ...records] }))
    expect(result.map(item => item.id)).toEqual(records.slice(0, 60).map(item => item.id))
  })

  it('replaces stale same-id metadata and adds an active run without evicting completed records', () => {
    const recent = Array.from({ length: 60 }, (_, index) => run(60 - index))
    const active = run(61, { status: 'running' })
    expect(fingerprintHistory(plan({ fingerprint_latest_run: active, fingerprint_recent_runs: recent }))).toEqual([active, ...recent])
    expect(fingerprintHistory(plan({ fingerprint_latest_run: active, fingerprint_recent_runs: [run(61), ...recent] }))).toEqual([active, ...recent])
    const completed = run(61, { fingerprint: { verdict: 'mismatch', reason: 'different_model', valid_samples: 3 } })
    const result = fingerprintHistory(plan({ fingerprint_latest_run: completed, fingerprint_recent_runs: [active, ...recent] }))
    expect(result[0]).toEqual(completed)
    expect(result).toHaveLength(60)
    expect(result.at(-1)?.id).toBe(2)
  })

  it('treats either independent test as active', () => {
    expect(isIntelligencePlanActive(plan({ latest_run: run(1, { test_kind: 'pelican', status: 'running' }) }))).toBe(true)
    expect(isIntelligencePlanActive(plan({ fingerprint_latest_run: run(2, { status: 'pending' }) }))).toBe(true)
    expect(isIntelligencePlanActive(plan({ latest_run: run(1), fingerprint_latest_run: run(2) }))).toBe(false)
  })

  it('polls running and imminent tests every second and leaves inactive schedules at five seconds', () => {
    const now = Date.parse('2026-09-27T12:00:00Z')
    const inSeconds = (seconds: number) => new Date(now + seconds * 1000).toISOString()
    const solo = plan({ enabled: true, pelican_enabled: false, fingerprint_enabled: true, next_run_at: inSeconds(1), latest_run: run(9, { test_kind: 'pelican', status: 'running' }) })
    expect(intelligenceRefreshInterval([solo], now)).toBe(5000)
    expect(intelligenceRefreshInterval([{ ...solo, fingerprint_next_run_at: inSeconds(2) }], now)).toBe(1000)
    expect(intelligenceRefreshInterval([plan({ latest_run: run(1, { status: 'running' }) })], now)).toBe(1000)
    expect(intelligenceRefreshInterval([plan({ fingerprint_latest_run: run(2, { status: 'pending' }) })], now)).toBe(1000)
    expect(intelligenceRefreshInterval([plan({ enabled: true, next_run_at: inSeconds(5) })], now)).toBe(1000)
    expect(intelligenceRefreshInterval([plan({ enabled: true, fingerprint_enabled: true, fingerprint_next_run_at: inSeconds(-1) })], now)).toBe(1000)
    expect(intelligenceRefreshInterval([plan({ enabled: true, next_run_at: inSeconds(60) })], now)).toBe(5000)
    expect(intelligenceRefreshInterval([plan({ enabled: false, fingerprint_enabled: true, fingerprint_next_run_at: inSeconds(0) })], now)).toBe(5000)
    expect(intelligenceRefreshInterval([plan({ enabled: true, fingerprint_enabled: false, fingerprint_next_run_at: inSeconds(0), next_run_at: 'invalid' })], now)).toBe(5000)
    const cooling = plan({ source_type: 'openai_oauth', enabled: true, fingerprint_enabled: true, next_run_at: inSeconds(-1), fingerprint_next_run_at: inSeconds(-1), oauth_account_status: { status: 'weekly_limited', monitoring_paused: true } })
    expect(intelligenceRefreshInterval([cooling], now)).toBe(5000)
    expect(intelligenceRefreshInterval([{ ...cooling, fingerprint_latest_run: run(3, { status: 'running' }) }], now)).toBe(1000)
  })
})
