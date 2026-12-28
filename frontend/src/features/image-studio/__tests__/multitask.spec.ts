import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ImageStudioView from '../ImageStudioView.vue'
import type { ImageAspectRatio, ImageTask } from '../types'

const api = vi.hoisted(() => ({
  listKeys: vi.fn(), listModels: vi.fn(), getPricing: vi.fn(), listTasks: vi.fn(),
  submitTask: vi.fn(), submitEdit: vi.fn(), getTask: vi.fn(),
  showError: vi.fn(), showSuccess: vi.fn(),
}))

vi.mock('../access', async (importOriginal) => ({
  ...await importOriginal<typeof import('../access')>(), listEligibleImageKeys: api.listKeys,
}))
vi.mock('../api', () => ({
  listImageModels: api.listModels,
  getImageModelPricing: api.getPricing,
  listImageTasks: api.listTasks,
  submitImageTask: api.submitTask,
  submitImageEditTask: api.submitEdit,
  getImageTask: api.getTask,
  clearImageTasks: vi.fn(), deleteImageTask: vi.fn(),
  extractTaskImageData: (task: ImageTask) => (task.result?.data || []).flatMap((image) => image.url ? [{ url: image.url, mimeType: image.mime_type }] : []),
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: api.showError, showSuccess: api.showSuccess }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 }, isAuthenticated: true }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${Object.values(params).join(' ')}` : key }),
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const keys = [1, 2].map((id) => ({
  id, user_id: 1, name: `Key ${id}`, key: `key-${id}`,
  group: { id, name: `Gemini ${id}`, platform: 'gemini', allow_image_generation: true },
}))

function task(id: string, status: ImageTask['status'] = 'processing'): ImageTask {
  return {
    id, task_id: id, object: 'image.generation.task', status,
    created_at: 1792048980, expires_at: 1792653780,
    ...(status === 'completed' ? { completed_at: 1792049045, result: { data: [{ url: `https://images.example/${id}.png` }] } } : {}),
    metadata: { model: 'gemini-nano-banana-2.1', prompt: id, quantity: 1, resolution: '1K', aspect_ratio: '1:1' },
  }
}

function mountStudio() {
  return mount(ImageStudioView, { global: { stubs: {
    AppLayout: { template: '<main><slot /></main>' },
    MediaStudioHeader: true, Icon: true, RouterLink: true,
    BaseDialog: { props: ['show'], template: '<div v-if="show" data-test="preview-dialog"><slot /><slot name="footer" /></div>' },
    Select: {
      props: ['modelValue', 'options', 'disabled'],
      emits: ['update:modelValue', 'change'],
      template: '<select :disabled="disabled" :value="modelValue" @change="$emit(\'update:modelValue\', options.find(option => String(option.value) === $event.target.value).value); $emit(\'change\')"><option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option></select>',
    },
  } } })
}

beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
  localStorage.clear()
  api.listKeys.mockResolvedValue(keys)
  api.listModels.mockResolvedValue({ object: 'list', data: [{ id: 'gemini-nano-banana-2.1', image_generation: true }] })
  api.getPricing.mockImplementation(async (_key: string, model: string) => ({
    model, billing_mode: 'image', pricing_source: 'channel', rate_multiplier: 1, openai4k_allowed: false,
    tiers: Object.fromEntries(['1K', '2K', '4K'].map((tier) => [tier, { base_price: 0.1, unit_price: 0.1 }])),
  }))
  api.listTasks.mockResolvedValue({ tasks: [], retentionDays: 7 })
})

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('image studio independent tasks', () => {
  it('validates frame controls, estimates one 1K result and resets settings on incompatible models', async () => {
    api.listKeys.mockResolvedValue([{ ...keys[0], group: { ...keys[0].group, platform: 'openai' } }])
    api.listModels.mockResolvedValue({ data: [
      { id: 'gpt-image-2' }, { id: 'gpt-image-2.5-sunburst' },
      { id: 'custom-art', image_generation: true, image_capabilities: { gif: true, transparent_background: true } },
    ] })
    api.getPricing.mockResolvedValue({ billing_mode: 'image', tiers: {
      '1K': { base_price: 0.1, unit_price: 0.1 }, '2K': { base_price: 0.15, unit_price: 0.15 },
    } })
    const completed = task('animation', 'completed')
    completed.result = { data: [{ url: 'https://images.example/clip.gif', mime_type: 'image/gif' }] }
    api.submitTask.mockResolvedValue(completed)
    const wrapper = mountStudio()
    try {
      await flushPromises()
      expect(wrapper.find('[data-background]').exists()).toBe(false)
      await wrapper.get('#image-studio-model').setValue('custom-art')
      await flushPromises()
      await wrapper.get('#image-studio-prompt').setValue('A waving sunflower')
      await wrapper.findAll('button').find(b => b.text() === '2K')!.trigger('click')
      await wrapper.get('[title="imageStudio.increase"]').trigger('click')
      const submit = wrapper.get('button[type="submit"]')
      expect(submit.text()).toContain('$0.3')
      await wrapper.get('[data-background="transparent"]').trigger('click')
      expect(submit.text()).toContain('$0.15')
      await wrapper.get('[data-format="gif"]').trigger('click')
      expect(submit.text()).toContain('$0.1')
      expect(wrapper.find('#image-studio-output-size').exists()).toBe(false)
      const count = wrapper.get('#image-studio-frame-count')
      await count.setValue('13')
      expect(submit.attributes('disabled')).toBeDefined()
      await wrapper.get('#image-studio-frame-size').setValue('960x960')
      expect((count.element as HTMLInputElement).value).toBe('9')
      const duration = wrapper.get('#image-studio-frame-duration')
      await duration.setValue('0')
      expect(submit.attributes('disabled')).toBeDefined()
      await duration.setValue('125')
      expect(submit.attributes('disabled')).toBeUndefined()
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(api.submitTask.mock.calls[0][1]).toEqual({
        model: 'custom-art', prompt: 'A waving sunflower', n: 1, quality: 'auto', background: 'transparent',
        output_format: 'gif', frame_size: '960x960', frame_count: 9, frame_duration_ms: 125,
      })
      expect(wrapper.get('.studio-single-media').classes()).toContain('layer-checkerboard')
      expect(wrapper.get('figcaption').text()).toContain('GIF · 960 × 960')
      await wrapper.get('#image-studio-model').setValue('gpt-image-2.5-sunburst')
      await flushPromises()
      expect(wrapper.find('[data-format]').exists()).toBe(false)
      expect(wrapper.get('[data-background="transparent"]').attributes('aria-pressed')).toBe('true')
      await wrapper.get('#image-studio-model').setValue('gpt-image-2')
      await wrapper.get('#image-studio-model').setValue('custom-art')
      await flushPromises()
      expect(wrapper.get('[data-background="auto"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.get('[data-format="png"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.find('#image-studio-frame-size').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })

  it('restores GIF settings from server history and flags a static fallback', async () => {
    api.listKeys.mockResolvedValue([{ ...keys[0], group: { ...keys[0].group, platform: 'openai' } }])
    api.listModels.mockResolvedValue({ data: [{ id: 'gpt-image-2.6-flare' }] })
    const historical = task('loop', 'completed')
    historical.metadata = { model: 'gpt-image-2.6-flare', prompt: 'loop', output_format: 'gif',
      background: 'transparent', frame_size: '512x512', frame_count: 16, frame_duration_ms: 80 }
    historical.result = { data: [{ url: 'https://images.example/static.png', mime_type: 'image/png' }] }
    api.listTasks.mockResolvedValue({ tasks: [historical], retentionDays: 7 })
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.get('button[title="loop"]').trigger('click')
      expect(wrapper.text()).toContain('imageStudio.gifFallback')
      await wrapper.findAll('button').find(button => button.text() === 'imageStudio.reuseParameters')!.trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-background="transparent"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.get('[data-format="gif"]').attributes('aria-pressed')).toBe('true')
      expect((wrapper.get('#image-studio-frame-size').element as HTMLSelectElement).value).toBe('512x512')
      expect((wrapper.get('#image-studio-frame-count').element as HTMLInputElement).value).toBe('16')
      expect((wrapper.get('#image-studio-frame-duration').element as HTMLInputElement).value).toBe('80')
      expect(api.showError).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('estimates a layer target and renders every received layer even when fewer arrive', async () => {
    const profile = { resolutions: ['1K', '2K', '4K', '8K'], aspect_ratios: ['1:1', '8:1'], max_layers: 6, svg_layering: true, mask_editing: true }
    api.listModels.mockResolvedValue({ data: [{ id: 'gemini-nano-banana-3', image_capabilities: profile }, { id: 'gemini-3-pro-image' }] })
    api.getPricing.mockResolvedValue({ billing_mode: 'image', tiers: {
      '1K': { base_price: 0.1, unit_price: 0.1 }, '8K': { base_price: 0.25, unit_price: 0.25 },
    } })
    const completed = task('layers', 'completed')
    completed.result = { data: ['bg.jpg', 'alpha.png', 'fg.png'].map(name => ({ url: 'https://images.example/' + name })) }
    api.submitTask.mockResolvedValue(completed)
    const wrapper = mountStudio()
    try {
      await flushPromises()
      const button = (text: string) => wrapper.findAll('button').find(button => button.text() === text)!
      await wrapper.get('[data-mode="layers"]').trigger('click')
      await wrapper.get('[data-layer-count="6"]').trigger('click')
      await button('8K').trigger('click')
      await button('8:1').trigger('click')
      await wrapper.get('#image-studio-prompt').setValue('Dawn')
      expect(wrapper.get('button[type="submit"]').text()).toContain('$1.5')
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(api.submitTask).toHaveBeenCalledWith('key-1', expect.objectContaining({
        model: 'gemini-nano-banana-3', layer: true, layer_max_count: 6, n: 1, resolution: '8k', aspect_ratio: '8:1',
      }), expect.any(AbortSignal))
      expect(wrapper.text()).toContain('imageStudio.layerResult 3')
      await button('imageStudio.stackLayers').trigger('click')
      expect(wrapper.findAll('.studio-single-media img')).toHaveLength(3)
      await wrapper.get('button[aria-label="imageStudio.transparentLayer 1"]').trigger('click')
      expect(wrapper.findAll('.studio-single-media img')[1].attributes('style')).toContain('display: none')
      await button('imageStudio.singleLayer').trigger('click')
      await wrapper.get('[data-mode="svg"]').trigger('click')
      expect(button('8K')).toBeUndefined()
      expect(wrapper.find('[data-layer-count]').exists()).toBe(false)
      await wrapper.get('#image-studio-model').setValue('gemini-3-pro-image')
      await flushPromises()
      expect(wrapper.find('[data-mode]').exists()).toBe(false)
      expect(button('8K')).toBeUndefined()
    } finally { wrapper.unmount() }
  })

  it('previews a raster instead of executing a returned SVG and restores SVG mode from history', async () => {
    const profile = { resolutions: ['1K', '2K', '4K', '8K'], aspect_ratios: ['1:1'], svg_layering: true }
    api.listModels.mockResolvedValue({ data: [{ id: 'gemini-nano-banana-3', image_capabilities: profile }] })
    const historical = task('svg-file', 'completed')
    historical.metadata = { ...historical.metadata, model: 'gemini-nano-banana-3', task: 'SVG_LAYERING', resolution: '4K' }
    historical.result = { data: [
      { url: 'https://images.example/layers.svg', mime_type: 'image/svg+xml' },
      { url: 'https://images.example/preview.png', mime_type: 'image/png' },
    ] }
    api.listTasks.mockResolvedValue({ tasks: [historical], retentionDays: 7 })
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.get('button[title="svg-file"]').trigger('click')
      expect(wrapper.get('.studio-single-media img').attributes('src')).toContain('preview.png')
      expect(wrapper.find('img[src*=".svg"]').exists()).toBe(false)
      expect(wrapper.text()).toContain('imageStudio.downloadSvg')
      await wrapper.findAll('button').find(button => button.text() === 'imageStudio.reuseParameters')!.trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-mode="svg"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.get('button[type="submit"]').text()).toContain('$0.2')
    } finally { wrapper.unmount() }
  })

  it('requires a separate mask and does not send a manually selected aspect ratio', async () => {
    const profile = { resolutions: ['1K', '2K', '4K', '8K'], aspect_ratios: ['1:1'], mask_editing: true }
    api.listModels.mockResolvedValue({ data: [{ id: 'gemini-nano-banana-3', image_capabilities: profile }] })
    api.submitEdit.mockResolvedValue(task('mask-result', 'completed'))
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:test')
      static revokeObjectURL = vi.fn()
    })
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.findAll('[role="tab"]').find(tab => tab.text() === 'imageStudio.editMode')!.trigger('click')
      await wrapper.get('[data-mode="mask"]').trigger('click')
      await wrapper.get('#image-studio-prompt').setValue('Blue cup')
      const files = [new File(['base'], 'base.jpg', { type: 'image/jpeg' }), new File(['mask'], 'mask.png', { type: 'image/png' })]
      for (const file of files) Object.defineProperty(file, 'size', { value: 30 * 1024 * 1024 })
      const inputs = wrapper.findAll('input[type="file"]')
      expect(inputs).toHaveLength(2)
      for (const [index, input] of inputs.entries()) {
        expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
        Object.defineProperty(input.element, 'files', { value: [files[index]], configurable: true })
        await input.trigger('change')
      }
      expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(api.submitEdit).toHaveBeenCalledWith('key-1', files, expect.objectContaining({ mask_edit: true }), expect.any(AbortSignal))
      expect(api.submitEdit.mock.calls[0][2]).not.toHaveProperty('aspect_ratio')
    } finally { wrapper.unmount() }
  })

  it('keeps history and polling for a hidden group while selecting an image-capable key', async () => {
    localStorage.setItem('image_studio_last_key_v1:1', '1')
    api.listModels.mockImplementation(async (key: string) => ({ object: 'list', data: key === 'key-1'
      ? [{ id: 'gemini-omni-1.2-flash', image_generation: true }]
      : [{ id: 'gemini-nano-banana-2.1', image_generation: true }],
    }))
    api.listTasks.mockImplementation(async (key: string) => ({ tasks: key === 'key-1'
      ? [task('hidden-history', 'completed'), task('hidden-running')] : [], retentionDays: 7 }))
    api.getTask.mockImplementation(() => new Promise(() => {}))
    const wrapper = mountStudio()
    try {
      await flushPromises()
      const selector = wrapper.find('#image-studio-key')
      expect(selector.findAll('option').map(option => option.attributes('value'))).toEqual(['2'])
      expect((selector.element as HTMLSelectElement).value).toBe('2')
      await vi.waitFor(() => expect(api.getTask).toHaveBeenCalledWith('key-1', 'hidden-running', expect.any(AbortSignal)))
      await wrapper.find('button[title="hidden-history"]').trigger('click')
      expect(wrapper.find('.studio-canvas img[src="https://images.example/hidden-history.png"]').exists()).toBe(true)
      await wrapper.find('.studio-canvas').findAll('button').find(button => button.text() === 'imageStudio.reuseParameters')!.trigger('click')
      expect(api.showError).toHaveBeenCalledWith('imageStudio.reuseKeyUnavailable')
      expect((selector.element as HTMLSelectElement).value).toBe('2')
    } finally { wrapper.unmount() }
  })

  it.each(['1:1', '3:2', '2:3', '16:9', '9:16', '4:3', '3:4', '21:9'] as ImageAspectRatio[])(
    'contains %s result images without letting their intrinsic size drive the canvas layout', async (ratio) => {
      const completed = task('canvas-result', 'completed')
      completed.metadata = { ...completed.metadata, aspect_ratio: ratio, resolution: '4K', quantity: 2 }
      completed.result = { data: [{ url: 'https://images.example/first.png' }, { url: 'https://images.example/second.png' }] }
      api.listTasks.mockImplementation(async (key: string) => ({ tasks: key === 'key-1' ? [completed] : [], retentionDays: 7 }))
      const wrapper = mountStudio()
      try {
        await flushPromises()
        const canvas = wrapper.find('.studio-canvas')
        const idleCanvasClasses = canvas.attributes('class')
        expect(canvas.classes()).not.toContain('flex-1')
        expect(canvas.find(':scope > div').classes()).toEqual(expect.arrayContaining(['h-full', 'min-h-0']))
        await wrapper.find('button[title="canvas-result"]').trigger('click')
        const media = canvas.find('.studio-single-media')
        expect(media.classes()).toEqual(expect.arrayContaining(['relative', 'min-h-0', 'min-w-0', 'overflow-hidden']))
        expect(media.find('img').classes()).toEqual(expect.arrayContaining(['absolute', 'inset-0', 'h-full', 'w-full', 'object-contain']))
        expect(canvas.find('figcaption').classes()).toContain('shrink-0')
        await canvas.find('button[title="imageStudio.nextImage"]').trigger('click')
        expect(media.find('img').attributes('src')).toBe('https://images.example/second.png')
        expect(canvas.attributes('class')).toBe(idleCanvasClasses)
        expect(canvas.attributes('style')).toBeUndefined()
        expect(canvas.find(':scope > div').classes()).toEqual(expect.arrayContaining(['h-full', 'min-h-0']))
      } finally { wrapper.unmount() }
    },
  )

  it.each(['processing', 'completed', 'failed'] as const)('aligns %s status and duration with the timestamp and uses a compact mint new-task button', async (status) => {
    const historical = task('long-prompt-task', status)
    historical.metadata = { ...historical.metadata, prompt: 'A very long image prompt '.repeat(30) }
    api.listTasks.mockImplementation(async (key: string) => ({ tasks: key === 'key-1' ? [historical] : [], retentionDays: 7 }))
    const wrapper = mountStudio()
    try {
      await flushPromises()
      const timestamp = wrapper.find('.studio-history-list time')
      const metadata = wrapper.find('[data-testid="history-meta"]')
      const statusRow = metadata.find('[data-testid="history-status"]')
      expect(metadata.classes()).toEqual(expect.arrayContaining(['col-span-2', 'min-w-0', 'grid-cols-[minmax(0,1fr)_auto]', 'items-center']))
      expect(timestamp.classes()).toEqual(expect.arrayContaining(['justify-self-end', 'whitespace-nowrap']))
      expect(timestamp.classes()).not.toContain('absolute')
      expect(timestamp.element.parentElement).toBe(metadata.element)
      expect(metadata.element.firstElementChild).toBe(statusRow.element)
      expect(statusRow.text()).toContain('imageStudio.historyStatus.' + status)
      expect(statusRow.text()).toContain('imageStudio.duration')
      const historyButton = wrapper.find('button[title="' + historical.metadata.prompt + '"]')
      expect(historyButton.classes()).toContain('row-start-2')
      expect(historyButton.classes()).toContain('min-w-0')
      expect(historyButton.text()).not.toContain('imageStudio.duration')
      expect(wrapper.find('[data-testid="new-task"]').classes()).toEqual(expect.arrayContaining(['h-7', 'bg-emerald-50', 'text-emerald-700', 'text-xs', 'ml-auto']))
    } finally { wrapper.unmount() }
  })

  it('accepts another task while the first is running and keeps completed results attached to their task', async () => {
    const finish = new Map<string, (value: ImageTask) => void>()
    api.submitTask.mockImplementation(async (_key: string, request: { prompt: string }) => task(request.prompt))
    api.getTask.mockImplementation((_key: string, id: string) => new Promise<ImageTask>((resolve) => { finish.set(id, resolve) }))
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.find('#image-studio-prompt').setValue('first-task')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(api.getTask).toHaveBeenCalledWith('key-1', 'first-task', expect.any(AbortSignal))
      expect(wrapper.find('#image-studio-prompt').attributes('disabled')).toBeUndefined()
      expect(wrapper.find('button[type="submit"]').attributes('disabled')).toBeUndefined()

      await wrapper.find('#image-studio-prompt').setValue('second-task')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(api.submitTask).toHaveBeenCalledTimes(2)
      expect(api.getTask).toHaveBeenCalledWith('key-1', 'second-task', expect.any(AbortSignal))

      finish.get('first-task')!(task('first-task', 'completed'))
      await flushPromises()
      expect(wrapper.find('.studio-canvas img[src="https://images.example/first-task.png"]').exists()).toBe(false)
      finish.get('second-task')!(task('second-task', 'completed'))
      await flushPromises()
      expect(wrapper.find('img[src="https://images.example/second-task.png"]').exists()).toBe(true)
      expect(wrapper.text()).toContain('01:05')
    } finally { wrapper.unmount() }
  })

  it('keeps polling the original key when a new task uses another key', async () => {
    const finish = new Map<string, (value: ImageTask) => void>()
    const signals = new Map<string, AbortSignal>()
    api.submitTask.mockImplementation(async (_key: string, request: { prompt: string }) => task(request.prompt))
    api.getTask.mockImplementation((_key: string, id: string, signal: AbortSignal) => {
      signals.set(id, signal)
      return new Promise<ImageTask>((resolve) => { finish.set(id, resolve) })
    })
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.find('#image-studio-prompt').setValue('key-one-task')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      await wrapper.find('#image-studio-key').setValue('2')
      await flushPromises()
      expect(signals.get('key-one-task')?.aborted).toBe(false)
      await wrapper.find('#image-studio-prompt').setValue('key-two-task')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(api.getTask).toHaveBeenCalledWith('key-2', 'key-two-task', expect.any(AbortSignal))
      finish.get('key-one-task')!(task('key-one-task', 'completed'))
      await flushPromises()
      expect(wrapper.find('.studio-canvas img[src="https://images.example/key-one-task.png"]').exists()).toBe(false)
      finish.get('key-two-task')!(task('key-two-task', 'completed'))
      await flushPromises()
      expect(wrapper.find('img[src="https://images.example/key-two-task.png"]').exists()).toBe(true)
      expect(api.showError).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('remembers the last selected key when the workbench is reopened', async () => {
    const first = mountStudio()
    await flushPromises()
    await first.find('#image-studio-key').setValue('2')
    await flushPromises()
    first.unmount()
    const reopened = mountStudio()
    try {
      await flushPromises()
      expect((reopened.find('#image-studio-key').element as HTMLSelectElement).value).toBe('2')
      expect(api.getPricing).toHaveBeenLastCalledWith('key-2', 'gemini-nano-banana-2.1', expect.any(AbortSignal))
    } finally { reopened.unmount() }
  })

  it('can submit multiple image-edit tasks with independent reference-image snapshots', async () => {
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:reference')
      static revokeObjectURL = vi.fn()
    })
    api.submitEdit.mockImplementation(async (_key: string, _files: File[], request: { prompt: string }) => task(request.prompt))
    api.getTask.mockImplementation(() => new Promise<ImageTask>(() => {}))
    const wrapper = mountStudio()
    try {
      await flushPromises()
      const editTab = wrapper.findAll('[role="tab"]').find((tab) => tab.text().includes('imageStudio.editMode'))
      await editTab!.trigger('click')
      const input = wrapper.find('input[type="file"]')
      const firstImage = new File(['first'], 'first.png', { type: 'image/png' })
      const secondImage = new File(['second'], 'second.png', { type: 'image/png' })
      Object.defineProperty(input.element, 'files', { value: [firstImage], configurable: true })
      await input.trigger('change')
      await wrapper.find('#image-studio-prompt').setValue('first-edit')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(wrapper.find('input[type="file"]').attributes('disabled')).toBeUndefined()
      Object.defineProperty(input.element, 'files', { value: [secondImage], configurable: true })
      await input.trigger('change')
      await wrapper.find('#image-studio-prompt').setValue('second-edit')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(api.submitEdit).toHaveBeenCalledTimes(2)
      expect(api.submitEdit.mock.calls[0]?.[1]).toEqual([firstImage])
      expect(api.submitEdit.mock.calls[1]?.[1]).toEqual([firstImage, secondImage])
      expect(api.submitTask).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('previews history metadata and explicitly reuses its prompt or full parameters', async () => {
    const historical = task('historical-task', 'completed')
    historical.metadata = { ...historical.metadata, prompt: 'Saved landscape prompt', quantity: 1, resolution: '4K', aspect_ratio: '16:9' }
    api.listTasks.mockImplementation(async (key: string) => ({ tasks: key === 'key-1' ? [historical] : [], retentionDays: 7 }))
    api.submitTask.mockResolvedValue(task('reused-task'))
    api.getTask.mockImplementation(() => new Promise<ImageTask>(() => {}))
    const wrapper = mountStudio()
    try {
      await flushPromises()
      await wrapper.find('#image-studio-key').setValue('2')
      await flushPromises()
      await wrapper.find('#image-studio-prompt').setValue('Current draft')
      await wrapper.find('button[title="Saved landscape prompt"]').trigger('click')
      expect((wrapper.find('#image-studio-prompt').element as HTMLTextAreaElement).value).toBe('Current draft')
      await wrapper.find('button[title="imageStudio.preview"]').trigger('click')
      const preview = wrapper.find('[data-test="preview-dialog"]')
      expect(preview.text()).toContain('gemini-nano-banana-2.1')
      expect(preview.text()).toContain('Gemini 1')
      expect(preview.text()).toContain('Saved landscape prompt')
      expect(preview.text()).toContain('01:05')
      expect(wrapper.find('.studio-history-list time').text()).toMatch(/^\d{2}-\d{2} \d{2}:\d{2}$/)
      await preview.findAll('button').find(button => button.text() === 'imageStudio.reusePrompt')!.trigger('click')
      expect((wrapper.find('#image-studio-prompt').element as HTMLTextAreaElement).value).toBe('Saved landscape prompt')
      expect((wrapper.find('#image-studio-key').element as HTMLSelectElement).value).toBe('2')

      await wrapper.find('button[title="imageStudio.preview"]').trigger('click')
      await wrapper.find('[data-test="preview-dialog"]').findAll('button').find(button => button.text() === 'imageStudio.reuseParameters')!.trigger('click')
      await flushPromises()
      expect((wrapper.find('#image-studio-key').element as HTMLSelectElement).value).toBe('1')
      await wrapper.find('form').trigger('submit')
      await flushPromises()
      expect(api.submitTask).toHaveBeenCalledWith('key-1', expect.objectContaining({
        model: 'gemini-nano-banana-2.1', prompt: 'Saved landscape prompt', n: 1, size: '4K', resolution: '4k', aspect_ratio: '16:9',
      }), expect.any(AbortSignal))
    } finally { wrapper.unmount() }
  })
})
