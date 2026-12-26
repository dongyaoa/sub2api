import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { ref } from 'vue'
import { createMemoryHistory, createRouter, type RouteLocationRaw, type Router } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import IntegrationDocsView from '../IntegrationDocsView.vue'
import { docCategories } from '../catalog'

const { saveAs, copyToClipboard } = vi.hoisted(() => ({
  saveAs: vi.fn(),
  copyToClipboard: vi.fn().mockResolvedValue(true),
}))

vi.mock('file-saver', () => ({ saveAs }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: ref('zh') }),
}))

const wrappers: VueWrapper[] = []

async function openDocs(location: RouteLocationRaw = '/integration-docs') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/integration-docs', component: { template: '<div />' } }],
  })
  await router.push(location)
  await router.isReady()
  const wrapper = mount(IntegrationDocsView, { global: { plugins: [router], stubs: { Icon: true } } })
  wrappers.push(wrapper)
  return { wrapper, router }
}

async function travelHistory(router: Router, direction: 'back' | 'forward') {
  await new Promise<void>((resolve) => {
    const removeHook = router.afterEach(() => {
      removeHook()
      resolve()
    })
    router[direction]()
  })
  await flushPromises()
}

async function readBlob(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(reader.error)
    reader.readAsText(blob)
  })
}

beforeEach(() => vi.clearAllMocks())
afterEach(() => {
  for (const wrapper of wrappers.splice(0)) wrapper.unmount()
})

describe('Integration docs reading and navigation', () => {
  it('starts with chat documentation, opens all four categories and lets a reader collapse a group', async () => {
    const { wrapper } = await openDocs()
    const groups = wrapper.findAll('button[aria-controls^="docs-category-"]')
    expect(groups).toHaveLength(4)
    expect(groups[0]!.attributes('aria-controls')).toBe('docs-category-chat')
    expect(groups.every(button => button.attributes('aria-expanded') === 'true')).toBe(true)
    expect(wrapper.findAll('.docs-section-link')).toHaveLength(docCategories.reduce((sum, category) => sum + category.sections.length, 0))
    const chat = docCategories.find(category => category.id === 'chat')!
    expect(wrapper.get('#docs-section-title').text()).toBe(chat.sections[0]!.title)
    expect(wrapper.get('.docs-section-link[aria-current="page"]').attributes('href')).toContain('category=chat')

    const videoToggle = wrapper.get('button[aria-controls="docs-category-video"]')
    await videoToggle.trigger('click')
    expect(videoToggle.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('#docs-category-video').attributes('style')).toContain('display: none')
    await videoToggle.trigger('click')
    expect(videoToggle.attributes('aria-expanded')).toBe('true')
  })

  it('navigates chapters with links and restores the selected chapter on browser back and forward', async () => {
    const { wrapper, router } = await openDocs()
    const speech = docCategories.find(category => category.id === 'speech')!
    const target = speech.sections[1]!
    await wrapper.get('#docs-category-speech').findAll('a')[1]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ category: 'speech', section: target.id })
    expect(wrapper.get('#docs-section-title').text()).toBe(target.title)
    expect(wrapper.get('.docs-section-link[aria-current="page"]').text()).toBe(target.title)

    await travelHistory(router, 'back')
    expect(wrapper.get('#docs-section-title').text()).toBe(docCategories[0]!.sections[0]!.title)
    await travelHistory(router, 'forward')
    expect(wrapper.get('#docs-section-title').text()).toBe(target.title)
    expect(wrapper.get('button[aria-controls="docs-category-speech"]').attributes('aria-expanded')).toBe('true')
  })

  it('opens a shared chapter URL and falls back safely for missing or invalid selections', async () => {
    const video = docCategories.find(category => category.id === 'video')!
    const target = video.sections[2]!
    const { wrapper, router } = await openDocs({ path: '/integration-docs', query: { category: 'video', section: target.id } })
    expect(wrapper.get('#docs-section-title').text()).toBe(target.title)

    await router.push({ path: '/integration-docs', query: { category: 'video', section: 'missing-section' } })
    await flushPromises()
    expect(wrapper.get('#docs-section-title').text()).toBe(video.sections[0]!.title)
    await router.push({ path: '/integration-docs', query: { category: ['unknown', 'speech'], section: 'missing' } })
    await flushPromises()
    expect(wrapper.get('#docs-section-title').text()).toBe(docCategories[0]!.sections[0]!.title)
  })

  it.each([
    'yy2img-官网分组视频参数', '官网分组请求字段与示例', '混合视频分组',
    '按秒视频参数', 'seedance-2-5-与-pro-参数', 'muse-视频参数',
  ])('redirects retired video bookmarks to the consolidated chapter (%s)', async (oldId) => {
    const title = '视频分组参数'
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'video', section: oldId } })
    expect(wrapper.get('#docs-section-title').text()).toBe(title)
    expect(wrapper.get('#docs-category-video a[aria-current="page"]').text()).toBe(title)
  })

  it('switches categories from the quick navigation even after an empty search', async () => {
    const { wrapper, router } = await openDocs()
    const input = wrapper.get('input[type="search"]')
    await input.setValue('nonexistent-api-model-xyz')
    await wrapper.get('.docs-category-tabs a[href*="category=video"]').trigger('click')
    await flushPromises()
    const video = docCategories.find(category => category.id === 'video')!
    expect(router.currentRoute.value.query).toEqual({ category: 'video', section: video.sections[0]!.id })
    expect(wrapper.get('#docs-section-title').text()).toBe(video.sections[0]!.title)
    expect((input.element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('#docs-category-video .docs-section-link[aria-current="page"]').text()).toBe(video.sections[0]!.title)
  })

  it('exports the complete category Markdown even when search shows only one chapter', async () => {
    const { wrapper } = await openDocs()
    await wrapper.get('input[type="search"]').setValue('Zubenelgenubi')
    expect(wrapper.findAll('.docs-section-link')).toHaveLength(1)
    expect(wrapper.get('.docs-section-link').text()).toBe('参数与音色')

    await wrapper.get('button[aria-label="导出语音合成 Markdown"]').trigger('click')
    expect(saveAs).toHaveBeenCalledOnce()
    const [blob, filename] = saveAs.mock.calls[0] as [Blob, string]
    const speech = docCategories.find(category => category.id === 'speech')!
    expect(filename).toBe(speech.filename)
    expect(blob.type).toBe('text/markdown;charset=utf-8')
    expect(await readBlob(blob)).toBe(speech.markdown)
  })

  it('exports the chat guide with desktop setup and bearer gateway authentication', async () => {
    const { wrapper } = await openDocs()
    await wrapper.get('button[aria-label="导出对话模型 Markdown"]').trigger('click')
    expect(saveAs).toHaveBeenCalledOnce()
    const [blob, filename] = saveAs.mock.calls[0] as [Blob, string]
    const chat = docCategories.find(category => category.id === 'chat')!
    const markdown = await readBlob(blob)
    expect(filename).toBe(chat.filename)
    expect(markdown).toBe(chat.markdown)
    expect(markdown).toMatch(/^## .*CC-Switch.*Codex/m)
    expect(markdown).toMatch(/^## .*Claude Desktop/m)
    expect(markdown).not.toContain('docs.juheq.cn')
    expect(markdown).toContain('| **Gateway auth scheme** | `bearer` |')
    expect(markdown).not.toContain('Skip login-mode chooser')
  })

  it('links the public video markdown and includes working reference bindings in the export', async () => {
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'video' } })
    expect(wrapper.get('a[href="/docs/video-api.md"]').text()).toContain('Markdown')
    await wrapper.get('button[aria-label="导出视频生成 Markdown"]').trigger('click')
    const [blob] = saveAs.mock.calls[0] as [Blob, string]
    const guide = await readBlob(blob)
    expect(guide).toBe(docCategories.find(category => category.id === 'video')!.markdown)
    expect(guide).not.toMatch(/混合视频分组|按秒视频参数|Seedance 2\.5 与 Pro|Muse 视频参数|magi-2|seedance-2\.5-flash|kling-v4\.0/i)
    expect(guide).not.toMatch(/yy2img|tidegate|niaotv|haoji\.io|across\.fyi|sk-[a-z0-9]{16,}/i)
    expect(guide).toContain('/v1/models/seedance-2.5?video_studio=1')
    expect(guide).toContain('video_capabilities.request_format')
    expect(guide).toContain('reference-720p')
    expect(guide).toContain('/v1/videos/$VIDEO_ID/content')
    for (const match of guide.matchAll(/```json\s*\n([\s\S]*?)\n```/g)) {
      expect(() => JSON.parse(match[1]!)).not.toThrow()
    }
  })

  it('keeps the complete video model catalog and its media formats together with working chapter links', async () => {
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'video', section: '视频分组参数' } })
    expect(wrapper.get('#docs-section-title').text()).toBe('视频分组参数')
    const links = wrapper.findAll('.docs-prose a[href^="#video-"]')
    expect(links.length).toBeGreaterThan(0)
    for (const link of links) expect(wrapper.find(link.attributes('href')!).exists()).toBe(true)

    const examples = wrapper.findAll('pre code').map(node => node.text().trim())
      .filter(code => code.startsWith('{')).map(code => JSON.parse(code))
    expect(new Set(examples.map(example => example.model))).toEqual(new Set([
      'happywan', 'happywan-seconds', 'seedance-2.5', 'seedance-2.6', 'pixverse-v7',
      'seedance-2.0-fast', 'seedance-2.6-flash', 'muse2',
      'kling-4.5', 'happywanJM', 'minimax-h3', 'minimax-h3-30s', 'muse-video-2',
    ]))
    const example = (model: string) => examples.find(body => body.model === model)
    expect(example('happywan').reference_images[0].image_url).toMatch(/^https:\/\//)
    expect(example('happywan-seconds').last_frame.image_url).toMatch(/^https:\/\//)
    expect(example('seedance-2.5').reference_videos[0].video_url).toMatch(/^https:\/\//)
    expect(example('seedance-2.6').resolution).toBe('4k')
    for (const id of ['seedance-2.0-fast', 'seedance-2.6-flash']) {
      expect(example(id)).not.toHaveProperty('first_frame')
      expect(example(id)).not.toHaveProperty('last_frame')
      expect(example(id).reference_audios[0].audio_url).toMatch(/^https:\/\//)
    }
    expect(example('seedance-2.0-fast').reference_images[0].image_url).toMatch(/^https:\/\//)
    expect(example('seedance-2.6-flash')).toMatchObject({ resolution: '720p' })
    expect(example('seedance-2.6-flash')).not.toHaveProperty('reference_images')
    expect(example('muse2').reference_videos[0].video_url).toMatch(/^https:\/\//)
    expect(example('muse2').extra_parameters.keep_clip_sound).toBe(true)
    expect(examples.find(body => body.model === 'muse2' && body.last_frame)).toEqual({
      model: 'muse2', size: '720x1280', last_frame: { image_url: expect.any(String) },
    })
    expect(example('pixverse-v7')).not.toHaveProperty('last_frame')
    expect(example('kling-4.5')).toMatchObject({ resolution: '480p', last_frame_url: expect.any(String) })
    expect(examples.find(body => body.draft_task_id)).toEqual({
      model: 'kling-4.5', resolution: '1080p', draft_task_id: expect.any(String),
    })
    for (const model of ['happywanJM', 'minimax-h3', 'muse-video-2']) {
      expect(example(model).reference_images[0]).toMatch(/^https:\/\//)
    }
    expect(example('minimax-h3')).not.toHaveProperty('reference_videos')
    expect(example('minimax-h3-30s')).toMatchObject({ seconds: 30, resolution: '1088p' })
  })

  it('shows empty search feedback and restores the directory after clearing the search', async () => {
    const { wrapper } = await openDocs()
    const input = wrapper.get('input[type="search"]')
    await input.setValue('nonexistent-api-model-xyz')
    expect(wrapper.findAll('.docs-section-link')).toHaveLength(0)
    expect(wrapper.text()).toContain('没有找到相关内容')
    expect(wrapper.get('#docs-section-title').text()).toBe(docCategories[0]!.sections[0]!.title)
    await input.setValue('')
    expect(wrapper.findAll('button[aria-controls^="docs-category-"]')).toHaveLength(4)
  })

  it('publishes transparent PNG and animated GIF requests with separate frame and image sizes', async () => {
    const category = docCategories.find(item => item.id === 'image')!
    const section = category.sections.find(item => item.title.includes('透明背景'))!
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'image', section: section.id } })
    const snippets = wrapper.findAll('pre code').map(block => block.text())
    const requests = snippets.filter(code => code.includes('/generations/async'))
      .map(code => JSON.parse(code.split("-d '")[1].split("'")[0]))
    expect(requests.find(request => request.background === 'transparent')).toMatchObject({
      model: 'gpt-image-2.5-flare', n: 1, output_format: 'png', size: '1024x1024',
    })
    const gif = requests.find(request => request.output_format === 'gif')
    expect(gif).toMatchObject({
      model: 'gpt-image-2.6-flare', n: 1, frame_size: '512x512', frame_count: 8, frame_duration_ms: 150,
    })
    for (const field of ['size', 'resolution', 'aspect_ratio']) expect(gif).not.toHaveProperty(field)
    expect(snippets.some(code => code.includes('/edits/async') && code.includes('background=transparent'))).toBe(true)
    const fields = category.sections.find(item => item.title === '模型与参数')!.markdown
    expect(fields).toContain('image_capabilities.transparent_background')
    expect(fields).toContain('image_capabilities.gif')
    for (const name of ['background', 'output_format', 'frame_size', 'frame_count', 'frame_duration_ms']) {
      expect(fields).toContain(`| \`${name}\` |`)
    }
  })

  it('publishes distinct Banana 3 native and asynchronous contracts in the image chapter', async () => {
    const category = docCategories.find(item => item.id === 'image')!
    const section = category.sections.find(item => item.title.includes('Banana 3'))!
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'image', section: section.id } })
    expect(wrapper.get('#docs-section-title').text()).toContain('8K')
    const snippets = wrapper.findAll('pre code').map(block => block.text())
    const native = snippets.find(code => code.includes('gemini-nano-banana-3:generateContent') && code.includes('curl'))!
    const request = JSON.parse(native.split("-d '")[1].split("'")[0])
    expect(request.generationConfig.imageConfig).toMatchObject({ imageSize: '8K', layer: true, layer_max_count: 3 })
    expect(request.response_format).toBe('url')
    expect(snippets.some(code => code.includes('mask=@mask.png') && code.includes('/edits/async'))).toBe(true)
    expect(snippets.some(code => code.includes('SVG_LAYERING') && code.includes('/generations/async'))).toBe(true)
    expect(section.markdown).toContain('image/svg+xml')
    expect(section.markdown).toContain('BASE_IMAGE')
    expect(section.markdown).not.toContain('yy2img')
  })

  it('copies the complete original code without language labels or button text', async () => {
    const { wrapper } = await openDocs({ path: '/integration-docs', query: { category: 'image' } })
    const codeBlock = wrapper.get('.docs-code-block')
    const original = codeBlock.get('pre code').element.textContent!
    expect(original).toContain('\n')
    await codeBlock.get('button').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledOnce()
    expect(copyToClipboard).toHaveBeenCalledWith(original)
  })
})
