import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import QueueTaskLookup from '../QueueTaskLookup.vue'
import zh from '@/i18n/locales/zh/admin/videoGenerations'
import type { VideoSubmissionDiagnostic } from '@/api/admin/videoGenerations'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))
const id = 'video_yy_e1567ab4-946c-4b96-849a-f3766c4207ba'
const record: VideoSubmissionDiagnostic = {
  id, model: 'seedance-2.5', account_id: 17, state: 'failed', billing_state: 'needs_review',
  created_at: '2026-12-03T12:00:00Z', submission_started: true, error_code: 'submission_unknown',
}
function page() {
  return mount(QueueTaskLookup, {
    global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })] },
  })
}
async function submit(wrapper: ReturnType<typeof page>, value: string) {
  await wrapper.get('input').setValue(value)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
}
describe('local queue task diagnostics', () => {
  beforeEach(() => { get.mockReset() })

  it('requires an explicit lookup with a complete local YY id', async () => {
    const wrapper = page()
    expect(get).not.toHaveBeenCalled()
    await submit(wrapper, 'video_yy_e156')
    expect(get).not.toHaveBeenCalled()
    expect(wrapper.get('input').attributes('aria-invalid')).toBe('true')
    await wrapper.get('input').setValue(id)
    expect(get).not.toHaveBeenCalled()
    get.mockResolvedValue({ data: {
      ...record, submission_http_status: 200, submission_diagnostic: 'task_id_missing',
      submission_started_at: '2026-12-03T12:00:03Z', upstream_id: 'remote-task-1',
      api_key: 'secret-should-never-be-rendered', prompt: 'private prompt',
    } })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(1)
    expect(get.mock.calls[0][0]).toBe('/admin/usage/video-generations/queue/' + id)
    expect(wrapper.text()).toContain('上游响应缺少任务 ID')
    expect(wrapper.text()).toContain('200')
    expect(wrapper.text()).toContain('remote-task-1')
    expect(wrapper.text()).toContain('待人工核对')
    expect(wrapper.text()).not.toContain('secret-should-never-be-rendered')
    expect(wrapper.text()).not.toContain('private prompt')
  })

  it('shows missing legacy evidence without attributing the failure to transport', async () => {
    get.mockResolvedValue({ data: record })
    const wrapper = page()
    await submit(wrapper, id)
    expect(wrapper.text()).toContain('此版本未记录上游响应')
    expect(wrapper.text()).not.toContain('连接上游服务失败')
    expect(wrapper.text()).not.toContain('上游提交 HTTP 状态')
    expect(wrapper.text()).toContain('submission_unknown')
  })

  it('distinguishes a rejected submission request ID from an upstream generation task ID', async () => {
    get.mockResolvedValue({ data: {
      ...record, billing_state: 'not_charged', error_code: 'video_submission_rejected',
      submission_http_status: 400, submission_error_code: 'operation_mismatch',
      submission_trace_id: 'request-test-001'
    } })
    const wrapper = page()
    await submit(wrapper, id)
    expect(wrapper.text()).toContain('上游建单错误码')
    expect(wrapper.text()).toContain('operation_mismatch')
    expect(wrapper.text()).toContain('上游建单请求号')
    expect(wrapper.text()).toContain('request-test-001')
    expect(wrapper.text()).not.toContain('此版本未记录上游响应')
  })

  it('keeps uncertainty for a worker interruption before the submission was checkpointed', async () => {
    get.mockResolvedValue({ data: { ...record, submission_diagnostic: 'uncheckpointed_submission' } })
    const wrapper = page()
    await submit(wrapper, id)
    expect(wrapper.text()).toContain('无法确认请求是否已经发出')
    expect(wrapper.text()).not.toContain('此版本未记录上游响应')
  })

  it('discards stale replies after the operator changes the id, without re-querying', async () => {
    let finish!: (response: unknown) => void
    get.mockImplementation(() => new Promise(resolve => { finish = resolve }))
    const wrapper = page()
    await submit(wrapper, id)
    await wrapper.get('input').setValue('video_yy_')
    expect(get.mock.calls[0][1].signal.aborted).toBe(true)
    finish({ data: record })
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).not.toContain('submission_unknown')
  })

  it('shows a neutral not-found response without displaying a raw service error', async () => {
    get.mockRejectedValue({ status: 404, message: 'private internal details' })
    const wrapper = page()
    await submit(wrapper, id)
    expect(wrapper.get('[role="status"]').text()).toContain('未找到这个任务 ID')
    expect(wrapper.text()).not.toContain('private internal details')
  })
})
