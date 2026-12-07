import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import type { UpstreamCacheStats } from '@/api/admin/upstreamCenter'
import zh from '@/i18n/locales/zh/upstreamCenter'
import UpstreamCacheMetric from './UpstreamCacheMetric.vue'
import { dateTime } from './format'

const base: UpstreamCacheStats = {
  window_minutes: 15, request_count: 4, reported_count: 3,
  prompt_tokens: 800, cache_read_tokens: 200,
  last_reported_at: '2026-12-07T06:42:00Z', as_of: '2026-12-07T06:44:30Z',
}
function render(stats?: UpstreamCacheStats | null) {
  return mount(UpstreamCacheMetric, { props: { stats }, global: {
    plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
  } })
}
describe('upstream group cache rate', () => {
  it('uses only reported token sums and explains the sample coverage and timestamps', () => {
    const view = render(base)
    expect(view.get('[data-testid="upstream-cache-rate"]').text()).toBe('25%')
    expect(view.text()).toContain('近 15 分钟缓存率')
    const detail = view.attributes('title')
    expect(detail).toContain('包含所有模型')
    expect(detail).toContain('缓存读取 200 / 总输入 800 Token')
    expect(detail).toContain('3 / 4 次业务请求')
    expect(detail).toContain(dateTime(base.last_reported_at))
    expect(detail).toContain(dateTime(base.as_of))
  })

  it.each([
    [null, '—', '暂不可用'],
    [{ ...base, request_count: 0, reported_count: 0, prompt_tokens: 0, cache_read_tokens: 0 }, '无调用', '无业务调用'],
    [{ ...base, reported_count: 0, prompt_tokens: 0, cache_read_tokens: 0 }, '未上报', '无请求上报缓存数据'],
    [{ ...base, prompt_tokens: 0, cache_read_tokens: 0 }, '无输入', '总数为零'],
    [{ ...base, cache_read_tokens: 0 }, '0%', '缓存读取 0'],
    [{ ...base, cache_read_tokens: 900 }, '—', '暂不可用'],
  ] as const)('distinguishes missing data from a measured zero', (stats, display, message) => {
    const view = render(stats)
    expect(view.get('[data-testid="upstream-cache-rate"]').text()).toBe(display)
    expect(view.attributes('title')).toContain(message)
  })
})
