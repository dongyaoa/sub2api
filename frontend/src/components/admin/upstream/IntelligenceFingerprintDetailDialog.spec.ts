import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IntelligenceRun } from '@/api/admin/intelligenceMonitor'
import IntelligenceFingerprintDetailDialog from './IntelligenceFingerprintDetailDialog.vue'

const mocks = vi.hoisted(() => ({ detail: vi.fn() }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/intelligenceMonitor', () => ({ intelligenceMonitorAPI: mocks }))
const run = (id = 1, fields: Partial<IntelligenceRun> = {}) => ({
  id, plan_id: 4, test_kind: 'fingerprint', status: 'succeeded',
  model: 'gpt-6-astra', reasoning_effort: 'high', created_at: '2026-09-27T01:00:00Z',
  duration_ms: 1200, http_status: 200,
  fingerprint: { verdict: 'match', reason: 'matched', confidence: 0.93, valid_samples: 3, matched_model: 'gpt-6-astra' },
  ...fields,
}) as IntelligenceRun
const evidence = {
  library_version: 'test-v1', model_count: 30, requested_rank: 4,
  candidates: [
    { model: 'gpt-6.3-astra', confidence: 0.923 },
    { model: 'gpt-6.2-sol', confidence: 0.071 },
    { model: '<b>sample</b>', confidence: 0 },
    { model: 'hidden fourth model', confidence: 0 },
  ],
  samples: [
    { expected: 300, parsed: 300, accepted: true },
    { expected: 315, parsed: 214, accepted: true },
    { expected: 310, parsed: 5, accepted: false },
  ],
}
const mismatch = run(1, {
  fingerprint: { verdict: 'mismatch', reason: 'different_model', confidence: 0.923, valid_samples: 2, matched_model: 'gpt-6.3-astra' },
  fingerprint_detail: evidence,
})
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(yes => { resolve = yes }); return { promise, resolve } }
let wrapper: VueWrapper | undefined
function render(value = run()) {
  wrapper = mount(IntelligenceFingerprintDetailDialog, { props: { run: value }, global: { stubs: { Icon: true, BaseDialog: { name: 'BaseDialog', props: ['show', 'title', 'width', 'motion'], emits: ['close'], template: '<div><slot /></div>' } } } })
  return wrapper
}
beforeEach(() => { vi.resetAllMocks(); mocks.detail.mockResolvedValue(run()) })
afterEach(() => { wrapper?.unmount(); wrapper = undefined })

describe('fingerprint result detail', () => {
  it('shows each account when routing changed and avoids attributing the round to one account', async () => {
    const value = run(1, {
      source_type: 'local_group',
      fingerprint: { verdict: 'unknown', reason: 'mixed_sources', valid_samples: 1 },
      fingerprint_detail: {
        ...evidence, candidates: [], requested_rank: undefined,
        samples: [
          { expected: 303, parsed: 303, accepted: true, account_id: 42 },
          { expected: 309, parsed: 309, accepted: false, account_id: 57 },
        ],
      },
    })
    mocks.detail.mockResolvedValue(value)
    const view = render(value); await flushPromises()
    expect(view.text()).toContain('intelligenceMonitor.execution.account #42')
    expect(view.text()).toContain('intelligenceMonitor.execution.account #57')
    expect(view.find('[data-testid="execution-source"]').exists()).toBe(false)
  })

  it('preserves request errors without presenting them as a mismatch', async () => {
    const value = run(1, { status: 'failed', error: 'Upstream timed out', http_status: 504 })
    mocks.detail.mockResolvedValue(value)
    const view = render(value); await flushPromises()
    expect(view.text()).toContain('Upstream timed out')
    expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.failed')
    expect(view.text()).not.toContain('intelligenceMonitor.fingerprint.mismatch')
    expect(view.text()).not.toContain('93.0%')
  })

  it('shows server evidence, escapes candidate text and displays the first three only', async () => {
    mocks.detail.mockResolvedValue(mismatch)
    const view = render(); await flushPromises()
    expect(view.getComponent({ name: 'BaseDialog' }).props()).toMatchObject({ show: true, width: 'wide', motion: 'fade' })
    expect(mocks.detail).toHaveBeenCalledWith(1, expect.any(AbortSignal))
    expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.mismatch')
    expect(view.get('[data-testid="fingerprint-reason"]').text()).toBe('intelligenceMonitor.fingerprint.reasons.different_model')
    const ranking = view.get('[data-testid="fingerprint-candidates"]')
    expect(ranking.findAll('li')).toHaveLength(3)
    expect(ranking.text()).toContain('gpt-6.3-astra')
    expect(ranking.text()).toContain('92.3%')
    expect(ranking.text()).toContain('<b>sample</b>')
    expect(ranking.text()).toContain('0.0%')
    expect(ranking.text()).not.toContain('hidden fourth model')
    expect(view.find('b, script, iframe').exists()).toBe(false)
    expect(view.get('[data-testid="fingerprint-samples"]').text()).toContain('5 / 310')
    expect(view.text()).toContain('intelligenceMonitor.fingerprint.rejected')
    expect(view.text()).toContain('test-v1')
    expect(view.get('a').attributes('href')).toBe('https://lm.ikale.io/#/library')
    expect(view.get('[data-testid="fingerprint-detail-scroll"]').classes()).toContain('overflow-y-auto')
  })

  it('explains skipped sampling and shows only the date of the library snapshot', async () => {
    const value = run(1, {
      http_status: null,
      fingerprint: { verdict: 'unknown', reason: 'unsupported_model', valid_samples: 0 },
      fingerprint_detail: { library_version: '2026-12-22T07:32:45.044Z', model_count: 30, samples: [], candidates: [] },
    })
    mocks.detail.mockResolvedValue(value)
    const view = render(value); await flushPromises()
    expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.unsupported')
    expect(view.text()).toContain('intelligenceMonitor.fingerprint.skipped')
    expect(view.text()).toContain('2026-12-22')
    expect(view.text()).not.toContain('07:32:45')
    expect(view.find('[data-testid="fingerprint-samples"]').exists()).toBe(false)
  })

  it.each(['shared_profile', 'low_confidence', 'insufficient_samples', 'not_model', 'mixed_sources', 'duplicate_samples', 'uncalibrated'] as const)(
    'distinguishes inconclusive checks for %s from model mismatches', async reason => {
      const value = run(1, { fingerprint: { verdict: 'unknown', reason, valid_samples: 1 } })
      mocks.detail.mockResolvedValue(value)
      const view = render(value); await flushPromises()
      expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.' + (reason === 'shared_profile' ? 'shared' : 'unknown'))
      expect(view.get('[data-testid="fingerprint-reason"]').text()).toBe('intelligenceMonitor.fingerprint.reasons.' + reason)
      expect(view.text()).not.toContain('intelligenceMonitor.fingerprint.mismatch')
    },
  )

  it('shows a completed run from polling while detail loads and skips unchanged rows', async () => {
    const running = run(1, { status: 'running', fingerprint: undefined })
    mocks.detail.mockResolvedValue(running)
    const view = render(running); await flushPromises()
    expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.running')
    const pending = deferred<IntelligenceRun>()
    mocks.detail.mockReturnValueOnce(pending.promise)
    const completed = run(1, { finished_at: '2026-09-27T01:02:00Z' })
    await view.setProps({ run: completed })
    expect(view.get('[data-testid="fingerprint-verdict"]').text()).toBe('intelligenceMonitor.fingerprint.match')
    pending.resolve(completed); await flushPromises()
    expect(mocks.detail).toHaveBeenCalledTimes(2)
    await view.setProps({ run: { ...completed } }); await flushPromises()
    expect(mocks.detail).toHaveBeenCalledTimes(2)
  })

  it('aborts the previous request and ignores a late reply after switching records', async () => {
    const old = deferred<IntelligenceRun>()
    mocks.detail.mockReturnValueOnce(old.promise)
    const view = render()
    const oldSignal = mocks.detail.mock.calls[0]![1] as AbortSignal
    const queued = run(2, { status: 'pending', fingerprint: undefined })
    mocks.detail.mockResolvedValue(queued)
    await view.setProps({ run: queued }); await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    old.resolve(mismatch); await flushPromises()
    expect(view.text()).toContain('intelligenceMonitor.fingerprint.pending')
    expect(view.text()).not.toContain('test-v1')
  })

  it.each([{ id: 2 }, { plan_id: 8 }, { test_kind: 'pelican' }] as const)('rejects a mismatched detail %o and supports retry', async fields => {
    mocks.detail.mockResolvedValueOnce(run(1, { ...fields, fingerprint_detail: evidence }))
    const view = render(); await flushPromises()
    expect(view.get('[role="alert"]').text()).toBeTruthy()
    expect(view.text()).not.toContain('test-v1')
    mocks.detail.mockResolvedValueOnce(mismatch)
    await view.get('button').trigger('click'); await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.text()).toContain('test-v1')
  })

  it.each(['close', 'unmount'] as const)('aborts on %s and ignores late replies', async event => {
    const response = deferred<IntelligenceRun>(); mocks.detail.mockReturnValueOnce(response.promise)
    const view = render(); const signal = mocks.detail.mock.calls[0]![1] as AbortSignal
    if (event === 'close') view.getComponent({ name: 'BaseDialog' }).vm.$emit('close')
    else { view.unmount(); wrapper = undefined }
    expect(signal.aborted).toBe(true)
    response.resolve(mismatch); await flushPromises()
    if (event === 'close') { expect(view.emitted('close')).toEqual([[]]); expect(view.text()).not.toContain('test-v1') }
    expect(mocks.detail).toHaveBeenCalledTimes(1)
  })
})
