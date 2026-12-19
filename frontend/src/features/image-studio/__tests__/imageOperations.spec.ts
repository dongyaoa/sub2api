import { describe, expect, it } from 'vitest'
import { buildImageEditForm, extractTaskImageData } from '../api'
import {
  buildGenerateImageRequest, defaultGif, getAspectRatioOptions, getGPTImageOutputs, getImageModes,
  getResolutionOptions, normalizeStudioSelection, validGifSettings,
} from '../capabilities'
import { estimateImageCost, getImagePriceTiers } from '../pricing'
import type { ImageCapabilities, ImageModelPricing, ImageTask } from '../types'

const profile: ImageCapabilities = {
  resolutions: ['1K', '2K', '4K', '8K'], aspect_ratios: ['1:1', '4:5', '5:4', '21:9', '8:1'],
  max_layers: 6, svg_layering: true, mask_editing: true,
}
const input = {
  platform: 'gemini', model: 'custom-art', prompt: 'sunset', profile,
  ratio: '8:1', resolution: '8K', quantity: 1, quality: 'auto',
} as const

describe('GPT image outputs', () => {
  const gpt = {
    platform: 'openai', model: 'gpt-image-2.6-flare', prompt: 'A waving sunflower',
    ratio: '3:2', resolution: '2K', quantity: 3, quality: 'high',
  } as const

  it('prefers catalog flags for aliases and gates fallback settings by platform and model', () => {
    expect(getGPTImageOutputs('openai', 'custom-art', { transparent_background: true, gif: true })).toEqual({ background: true, gif: true })
    expect(getGPTImageOutputs('openai', gpt.model, {})).toEqual({ background: false, gif: false })
    expect(getGPTImageOutputs('gemini', gpt.model, { gif: true })).toEqual({ background: false, gif: false })
    expect(getGPTImageOutputs('openai', 'gpt-image-2')).toEqual({ background: false, gif: false })
    expect(getGPTImageOutputs('openai', 'gpt-image-2.5-sunburst')).toEqual({ background: true, gif: false })
    expect(getGPTImageOutputs('openai', 'gpt-image-2.6')).toEqual({ background: true, gif: true })
  })

  it('keeps background and animation settings off unsupported requests', () => {
    const req = buildGenerateImageRequest({ ...gpt, model: 'gpt-image-2', background: 'transparent', gif: defaultGif })
    expect(req).toEqual({ model: 'gpt-image-2', prompt: gpt.prompt, size: '1536x1024', n: 3, quality: 'high' })
    const png = buildGenerateImageRequest({ ...gpt, model: 'gpt-image-2.5', background: 'transparent', gif: defaultGif })
    expect(png).toEqual({ model: 'gpt-image-2.5', prompt: gpt.prompt, size: '1536x1024', n: 1, quality: 'high', background: 'transparent', output_format: 'png' })
    const form = buildImageEditForm([], png)
    expect(form.get('background')).toBe('transparent')
    expect(form.get('output_format')).toBe('png')
    expect(form.has('frame_size')).toBe(false)
  })

  it('submits frame settings without still dimensions in JSON and multipart', () => {
    const req = buildGenerateImageRequest({ ...gpt, background: 'transparent', gif: defaultGif })
    expect(req).toEqual({ model: gpt.model, prompt: gpt.prompt, n: 1, quality: 'high',
      background: 'transparent', output_format: 'gif', frame_size: '576x1024', frame_count: 8, frame_duration_ms: 2000 })
    const form = buildImageEditForm([new File(['source'], 'source.png')], req)
    for (const [key, value] of Object.entries(req)) expect(form.get(key)).toBe(String(value))
    for (const key of ['size', 'aspect_ratio', 'resolution']) expect(form.has(key)).toBe(false)
  })

  it.each([['512x512', 16], ['960x960', 9], ['1024x576', 12], ['576x1024', 12]] as const)(
    'enforces frame limits for %s', (frame_size, limit) => {
      const gif = { ...defaultGif, frame_size, frame_count: limit }
      expect(validGifSettings(gif)).toBe(true)
      for (const frame_count of [1, 2.5, limit + 1]) expect(validGifSettings({ ...gif, frame_count })).toBe(false)
      for (const frame_duration_ms of [0, -1, 1.5]) expect(validGifSettings({ ...gif, frame_duration_ms })).toBe(false)
    },
  )

  it('recognizes both GIF headers and URL results while retaining a fallback PNG', () => {
    const items = extractTaskImageData({ result: { output_format: 'gif', data: [
      { b64_json: 'R0lGODlhAQAB' }, { b64_json: 'R0lGODdhAQAB' }, { b64_json: 'iVBORw0KGgoAAA' },
      { url: 'https://cdn.example/image.png?sig=secret' }, { url: 'https://cdn.example/result' },
      { b64_json: 'data:image/gif;base64,R0lGODlhAQAB' }, { b64_json: 'UklGRiIAAABXRUJQVlA4' },
    ] } } as ImageTask)
    expect(items[0].url).toBe('data:image/gif;base64,R0lGODlhAQAB')
    expect(items[5].url).toBe(items[0].url)
    expect(items.map(item => item.mimeType)).toEqual(['image/gif', 'image/gif', 'image/png', 'image/png', 'image/gif', 'image/gif', 'image/webp'])
    expect(extractTaskImageData({ image_url: 'https://cdn.example/image.GIF?sig=test' } as ImageTask)[0].mimeType).toBe('image/gif')
  })
})

describe('native image capabilities in the shared studio', () => {
  it('follows capabilities even for aliases and keeps unrelated models unchanged', () => {
    expect(getImageModes(undefined, true)).toEqual(['standard'])
    expect(getImageModes(profile, false)).toEqual(['standard', 'layers', 'svg'])
    expect(getImageModes(profile, true)).toContain('mask')
    expect(getResolutionOptions('gemini', false, profile, 'layers')).toContain('8K')
    expect(getAspectRatioOptions('gemini', profile).map(item => item.value)).toEqual(profile.aspect_ratios)
    for (const platform of ['grok', 'openai'] as const) {
      expect(getResolutionOptions(platform, true, profile)).not.toContain('8K')
      expect(getAspectRatioOptions(platform, profile).map(item => item.value)).not.toContain('8:1')
    }
    expect(getResolutionOptions('gemini')).not.toContain('8K')
    expect(normalizeStudioSelection('gemini', '1:1', '1K', false, {
      resolutions: ['8K'], aspect_ratios: ['1:1'],
    }).resolution).toBe('8K')
  })

  it('uses one call and separate target count for PNG layers in JSON and multipart', () => {
    const req = buildGenerateImageRequest({ ...input, mode: 'layers', layerCount: 6, imageUrls: ['https://example.com/art.png'] })
    expect(req).toEqual({ model: 'custom-art', prompt: 'sunset', n: 1, resolution: '8k', size: '8K',
      aspect_ratio: '8:1', layer: true, layer_max_count: 6, image_urls: ['https://example.com/art.png'] })
    const form = buildImageEditForm([], req)
    expect(form.get('image_url')).toBe('https://example.com/art.png')
    expect(form.get('layer')).toBe('true')
    expect(form.get('layer_max_count')).toBe('6')
    expect(form.get('n')).toBe('1')
    expect(form.get('mask')).toBeNull()
    const auto = buildGenerateImageRequest({ ...input, mode: 'layers', matchSource: true })
    expect(buildImageEditForm([], auto).has('aspect_ratio')).toBe(false)
    expect(() => buildGenerateImageRequest({ ...input, mode: 'layers', profile: undefined })).toThrow()
  })

  it('sends one mask separately from the base and lets the provider match aspect ratio', () => {
    const req = buildGenerateImageRequest({ ...input, mode: 'mask', resolution: '4K' })
    expect(req.aspect_ratio).toBeUndefined()
    expect(req.mask_edit).toBe(true)
    expect(getResolutionOptions('gemini', false, profile, 'mask')).not.toContain('8K')
    const base = new File(['base'], 'base.jpg')
    const mask = new File(['mask'], 'mask.png')
    const form = buildImageEditForm([base, mask], req)
    expect(form.getAll('image')).toHaveLength(1)
    expect((form.get('mask') as File).name).toBe('mask.png')
    expect(form.has('aspect_ratio')).toBe(false)
    expect(() => buildImageEditForm([base], req)).toThrow()
  })

  it('keeps SVG files and raster previews distinguishable independently of part order', () => {
    const req = buildGenerateImageRequest({ ...input, mode: 'svg', resolution: '2K' })
    expect(getResolutionOptions('gemini', false, profile, 'svg')).not.toContain('8K')
    expect(req.task).toBe('SVG_LAYERING')
    expect(req.layer).toBeUndefined()
    expect(buildImageEditForm([], req).get('task')).toBe('SVG_LAYERING')
    const items = extractTaskImageData({ result: { data: [
      { mime_type: 'image/png', url: 'https://test/preview' },
      { mime_type: 'image/svg+xml', b64_json: 'PHN2Zy8+' },
    ] } } as ImageTask)
    expect(items[0].mimeType).toBe('image/png')
    expect(items[1].url).toBe('data:image/svg+xml;base64,PHN2Zy8+')
  })

  it('uses only quoted unit prices, including zero and missing tiers', () => {
    const pricing = { tiers: { '8K': { base_price: 0.4, unit_price: 0.2 }, '2K': { base_price: 0, unit_price: 0 } } } as ImageModelPricing
    expect(getImagePriceTiers(pricing).map(item => item.tier)).toEqual(['2K', '8K'])
    expect(estimateImageCost(pricing, '8K', 6)).toBeCloseTo(1.2)
    expect(estimateImageCost(pricing, '4K', 2)).toBeNull()
    expect(estimateImageCost(pricing, '2K', 2)).toBe(0)
  })
})
