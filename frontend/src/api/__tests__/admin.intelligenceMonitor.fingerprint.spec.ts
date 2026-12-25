import { beforeEach, describe, expect, it, vi } from 'vitest'
const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: client }))
import { intelligenceMonitorAPI } from '@/api/admin/intelligenceMonitor'
beforeEach(() => { vi.resetAllMocks(); client.post.mockResolvedValue({ data: { id: 12, test_kind: 'fingerprint' } }); client.get.mockResolvedValue({ data: { items: [] } }) })

describe('fingerprint API contract', () => {
  it('saves an explicit fingerprint-only selection without triggering a manual run', async () => {
    const settings = { pelican_enabled: false, fingerprint_enabled: true, enabled: true, fingerprint_interval_seconds: 300 }
    client.put.mockResolvedValue({ data: { id: 4, ...settings } })
    await expect(intelligenceMonitorAPI.update(4, settings)).resolves.toMatchObject(settings)
    expect(client.put).toHaveBeenCalledWith('/admin/intelligence-monitors/plans/4', settings)
    expect(client.post).not.toHaveBeenCalled()
  })
  it('uses a separate explicit manual-run endpoint', async () => {
    await expect(intelligenceMonitorAPI.runFingerprint(4)).resolves.toEqual({ id: 12, test_kind: 'fingerprint' })
    expect(client.post).toHaveBeenCalledWith('/admin/intelligence-monitors/plans/4/fingerprint/run')
  })
  it('preserves the existing pelican history request and adds a fingerprint filter only when requested', async () => {
    const signal = new AbortController().signal
    await intelligenceMonitorAPI.runs(4, 1, signal)
    await intelligenceMonitorAPI.runs(4, 2, signal, 'fingerprint')
    expect(client.get).toHaveBeenNthCalledWith(1, '/admin/intelligence-monitors/runs', { params: { plan_id: 4, page: 1, page_size: 12 }, signal })
    expect(client.get).toHaveBeenNthCalledWith(2, '/admin/intelligence-monitors/runs', { params: { plan_id: 4, page: 2, page_size: 12, test_kind: 'fingerprint' }, signal })
  })
  it('sends explicit opt-in or opt-out without running a generation', async () => {
    client.put.mockResolvedValue({ data: { id: 4, fingerprint_enabled: false } })
    await intelligenceMonitorAPI.update(4, { fingerprint_enabled: true })
    await intelligenceMonitorAPI.update(4, { fingerprint_enabled: false })
    expect(client.put).toHaveBeenNthCalledWith(1, '/admin/intelligence-monitors/plans/4', { fingerprint_enabled: true })
    expect(client.put).toHaveBeenNthCalledWith(2, '/admin/intelligence-monitors/plans/4', { fingerprint_enabled: false })
    expect(client.post).not.toHaveBeenCalled()
  })
})
