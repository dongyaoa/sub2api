import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { IntelligencePlan, IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import IntelligenceFingerprintBar from './IntelligenceFingerprintBar.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, values?: { count?: number }) => values?.count === undefined ? key : `${key}:${values.count}` }) }))
const run = (id: number, fields: Partial<IntelligenceRun> = {}) => ({ id, plan_id: 1, test_kind: 'fingerprint', status: 'succeeded', fingerprint: { verdict: 'match', reason: 'matched', valid_samples: 3, confidence: 0.951 }, model: 'gpt-6-astra', reasoning_effort: 'high', created_at: '2026-09-27T01:00:00Z', duration_ms: 1200, ...fields }) as IntelligenceRun
const plan = (fields: Partial<IntelligencePlan> = {}) => ({ id: 1, fingerprint_enabled: true, latest_run: null, ...fields }) as IntelligencePlan
function render(value: IntelligencePlan, busy = false) {
  return mount(IntelligenceFingerprintBar, { props: { plan: value, busy }, global: { stubs: { Icon: true, HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' } } } })
}

describe('compact fingerprint strip', () => {
  it('keeps failed checks visible, distinct from disagreements, and selects the exact run', async () => {
    const failed = run(4, { status: 'failed', error: 'upstream unavailable', http_status: 502 })
    const mismatch = run(3, { fingerprint: { verdict: 'mismatch', reason: 'different_model', valid_samples: 3, matched_model: 'gpt-6.2-sol' } })
    const unknown = run(2, { fingerprint: undefined })
    const view = render(plan({ fingerprint_latest_run: failed, fingerprint_recent_runs: [failed, mismatch, unknown, run(1)] }))
    expect(view.findAll('[data-fingerprint-status]')).toHaveLength(60)
    expect(view.findAll('[data-fingerprint-status="empty"]')).toHaveLength(56)
    for (const status of ['match', 'mismatch', 'unknown', 'failed']) {
      expect(view.get('[data-fingerprint-status="' + status + '"]').classes()).toContain('fingerprint-bar-' + status)
    }
    expect(view.text()).toContain('upstream unavailable')
    expect(view.text()).toContain('HTTP 502')
    expect(view.text()).toContain('gpt-6-astra')
    expect(view.text()).toContain('gpt-6.2-sol')
    expect(view.text()).toContain('95.1%')
    expect(view.text()).toContain('intelligenceMonitor.seconds:1.2')
    await view.get('[data-fingerprint-status="mismatch"]').trigger('click')
    await view.get('[data-testid="fingerprint-latest"]').trigger('click')
    expect(view.emitted('select')).toEqual([[mismatch], [failed]])
    await view.get('[data-testid="fingerprint-run"]').trigger('click')
    expect(view.emitted('run')).toEqual([[]])
    view.unmount()
  })

  it('labels shared profiles without claiming a version match', () => {
    const shared = run(2, { fingerprint: { verdict: 'unknown', reason: 'shared_profile', valid_samples: 3, confidence: 0.991 } })
    const view = render(plan({ fingerprint_recent_runs: [shared] }))
    expect(view.get('[data-testid="fingerprint-latest"]').text()).toContain('intelligenceMonitor.fingerprint.shared')
    expect(view.get('[data-fingerprint-status="unknown"]').attributes('aria-label')).toContain('intelligenceMonitor.fingerprint.shared')
    expect(view.find('[data-fingerprint-status="match"]').exists()).toBe(false)
    view.unmount()
  })

  it('shows both model names for a mismatch and preserves the historical request after a plan edit', () => {
    const mismatch = run(3, { fingerprint: { verdict: 'mismatch', reason: 'different_model', valid_samples: 3, matched_model: 'gpt-6.2-sol' } })
    const view = render(plan({ model: 'gpt-6.3-astra', fingerprint_latest_run: mismatch }))
    const latest = view.get('[data-testid="fingerprint-latest"]')
    expect(latest.text()).toContain('gpt-6-astra')
    expect(latest.text()).toContain('gpt-6.2-sol')
    expect(latest.text()).not.toContain('gpt-6.3-astra')
    view.unmount()
  })

  it.each(['pending', 'running'] as const)('keeps the %s run neutral and retains all sixty completed results', status => {
    const view = render(plan({ fingerprint_latest_run: run(61, { status }), fingerprint_recent_runs: Array.from({ length: 60 }, (_, index) => run(60 - index)) }))
    expect(view.findAll('[data-fingerprint-status]')).toHaveLength(61)
    expect(view.get(`[data-fingerprint-status="${status}"]`).classes()).toContain('fingerprint-bar-' + status)
    expect(view.get('[data-testid="fingerprint-run"]').attributes('disabled')).toBeDefined()
    expect(view.text()).toContain('intelligenceMonitor.fingerprint.' + status)
    view.unmount()
  })

  it('allows fingerprint to queue independently of pelican but blocks submission during an action', async () => {
    const view = render(plan({ latest_run: run(9, { test_kind: 'pelican', status: 'running' }) }))
    await view.get('[data-testid="fingerprint-run"]').trigger('click')
    expect(view.emitted('run')).toEqual([[]])
    await view.setProps({ plan: plan(), busy: true })
    expect(view.get('[data-testid="fingerprint-run"]').attributes('disabled')).toBeDefined()
    view.unmount()
  })
})
