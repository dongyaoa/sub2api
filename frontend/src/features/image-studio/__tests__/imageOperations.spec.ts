import { describe, expect, it } from 'vitest'
import { buildImageEditForm, extractTaskImageData } from '../api'
import { buildGenerateImageRequest, getAspectRatioOptions, getImageModes, getResolutionOptions, normalizeStudioSelection } from '../capabilities'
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
