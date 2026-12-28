import { isVideoGenerationModel, isVideo15Model } from '@/features/video-studio/capabilities'
import type {
  GenerateImageRequest,
  GifSettings,
  ImageAspectRatio,
  ImageBackground,
  ImageCapabilities,
  ImageMode,
  ImageTaskOptions,
  ImageModel,
  ImageQuality,
  ImageResolutionTier,
  ImageStudioPlatform,
} from './types'

export interface StudioOption<T extends string> {
  value: T
  label: string
}

export const MAX_SOURCE_IMAGE_MB = 30
export const MAX_SOURCE_IMAGE_BYTES = MAX_SOURCE_IMAGE_MB * 1024 * 1024

const OPENAI_RATIOS: StudioOption<ImageAspectRatio>[] = [
  { value: '1:1', label: '1:1' },
  { value: '3:2', label: '3:2' },
  { value: '2:3', label: '2:3' },
  { value: '16:9', label: '16:9' },
  { value: '9:16', label: '9:16' },
  { value: '4:3', label: '4:3' },
  { value: '3:4', label: '3:4' },
  { value: '21:9', label: '21:9' },
]

const GROK_RATIOS: StudioOption<ImageAspectRatio>[] = [
  { value: '1:1', label: '1:1' },
  { value: '16:9', label: '16:9' },
  { value: '9:16', label: '9:16' },
  { value: '4:3', label: '4:3' },
  { value: '3:4', label: '3:4' },
  { value: '3:2', label: '3:2' },
  { value: '2:3', label: '2:3' },
]

const OPENAI_RESOLUTIONS: ImageResolutionTier[] = ['1K', '2K']
const OPENAI_RESOLUTIONS_WITH_4K: ImageResolutionTier[] = ['1K', '2K', '4K']
const GROK_RESOLUTIONS: ImageResolutionTier[] = ['1K', '2K']
const GEMINI_RESOLUTIONS: ImageResolutionTier[] = ['1K', '2K', '4K']

const OPENAI_2K_SIZES: Partial<Record<ImageAspectRatio, string>> = {
  '1:1': '1024x1024',
  '3:2': '1536x1024',
  '2:3': '1024x1536',
  '16:9': '2048x1152',
  '9:16': '1152x2048',
  '4:3': '1536x1152',
  '3:4': '1152x1536',
  '21:9': '1792x768',
}

const OPENAI_4K_SIZES: Partial<Record<ImageAspectRatio, string>> = {
  '1:1': '2880x2880',
  '3:2': '3456x2304',
  '2:3': '2304x3456',
  '16:9': '3840x2160',
  '9:16': '2160x3840',
  '4:3': '3072x2304',
  '3:4': '2304x3072',
  '21:9': '3584x1536',
}

export function isImageStudioPlatform(platform: string | undefined): platform is ImageStudioPlatform {
  return platform === 'openai' || platform === 'gemini' || platform === 'grok'
}

export function isImageGenerationModel(platform: ImageStudioPlatform, modelId: string): boolean {
  const id = modelId.trim().toLowerCase()
  if (isVideoOnlyModel(id)) return false
  if (platform === 'openai') return id.startsWith('gpt-image-')
  if (platform === 'gemini') return /(?:image|imagen|nano[-_ ]?banana)/i.test(id)
  return id === 'grok-imagine-image' || id === 'grok-imagine-image-quality' || id === 'grok-imagine-image-2.0'
}

function isVideoOnlyModel(modelId: string): boolean {
  const id = modelId.trim().toLowerCase().replace(/^models\//, '')
  return isVideoGenerationModel(id) || isVideo15Model(id)
    || /(?:^|[-_/. ])(?:videos?|veo|sora|seedance|t2v|i2v)(?=$|[-_/. ]|\d)/.test(id)
}

export function filterImageModels(platform: ImageStudioPlatform, models: ImageModel[]): ImageModel[] {
  const seen = new Set<string>()
  return models.filter((model) => {
    const id = model.id?.trim()
    if (!id || seen.has(id.toLowerCase())) return false
    // Older gateways may label per-request video pricing as image capability.
    if (model.video_generation === true || isVideoOnlyModel(id)) return false
    if (model.image_generation === false || (model.image_generation !== true && !isImageGenerationModel(platform, id))) return false
    seen.add(id.toLowerCase())
    return true
  })
}

export function getImageModes(profile: ImageCapabilities | undefined, editing: boolean): ImageMode[] {
  const modes: ImageMode[] = ['standard']
  if (profile?.max_layers) modes.push('layers')
  if (profile?.svg_layering) modes.push('svg')
  if (editing && profile?.mask_editing) modes.push('mask')
  return modes
}

export function getGPTImageOutputs(platform: ImageStudioPlatform, model: string, profile?: ImageCapabilities) {
  if (platform !== 'openai') return { background: false, gif: false }
  if (profile) return { background: !!profile.transparent_background, gif: !!profile.gif }
  // Older catalogs have no output flags. Only recognize known model families.
  const version = /^gpt-image-2\.([56])(?:-flare|-sunburst)?$/i.exec(model.trim())?.[1]
  return { background: !!version, gif: version === '6' }
}

export const gifFrameLimits: Record<string, number> = {
  '576x1024': 12, '1024x576': 12, '512x512': 16, '960x960': 9,
}
export const defaultGif: GifSettings = { frame_size: '576x1024', frame_count: 8, frame_duration_ms: 2000 }

export function validGifSettings({ frame_size, frame_count, frame_duration_ms }: GifSettings): boolean {
  return Number.isInteger(frame_count) && frame_count >= 2 && frame_count <= gifFrameLimits[frame_size]
    && Number.isSafeInteger(frame_duration_ms) && frame_duration_ms > 0
}

export function imageModeOf(options: ImageTaskOptions): ImageMode {
  if (options.mask_edit) return 'mask'
  if (options.task === 'SVG_LAYERING') return 'svg'
  return options.layer ? 'layers' : 'standard'
}

export function getAspectRatioOptions(platform: ImageStudioPlatform, profile?: ImageCapabilities): StudioOption<ImageAspectRatio>[] {
  if (platform === 'gemini' && profile?.aspect_ratios?.length) return profile.aspect_ratios.map(value => ({ value, label: value }))
  return platform === 'openai' ? OPENAI_RATIOS : GROK_RATIOS
}

export function getResolutionOptions(
  platform: ImageStudioPlatform,
  allowOpenAI4K = false,
  profile?: ImageCapabilities,
  mode: ImageMode = 'standard',
): ImageResolutionTier[] {
  if (platform === 'openai') return allowOpenAI4K ? OPENAI_RESOLUTIONS_WITH_4K : OPENAI_RESOLUTIONS
  if (platform === 'gemini' && profile?.resolutions?.length) {
    return mode === 'svg' || mode === 'mask' ? profile.resolutions.filter(tier => tier !== '8K') : profile.resolutions
  }
  return platform === 'gemini' ? GEMINI_RESOLUTIONS : GROK_RESOLUTIONS
}

export function supportsImageEditing(platform: ImageStudioPlatform): boolean {
  return platform === 'openai' || platform === 'gemini' || platform === 'grok'
}

export function getMaxImageQuantity(platform: ImageStudioPlatform): number {
  return platform === 'gemini' ? 1 : 4
}

export function getMaxSourceImageQuantity(platform: ImageStudioPlatform = 'openai'): number {
  return platform === 'gemini' ? 14 : 10
}

export function getPreferredImageModel(platform: ImageStudioPlatform): string {
  if (platform === 'openai') return 'gpt-image-2'
  if (platform === 'gemini') return 'gemini-3.1-flash-image'
  return 'grok-imagine-image'
}

export function normalizeStudioSelection(
  platform: ImageStudioPlatform,
  ratio: ImageAspectRatio,
  resolution: ImageResolutionTier,
  allowOpenAI4K = false,
  profile?: ImageCapabilities,
  mode: ImageMode = 'standard',
): { ratio: ImageAspectRatio; resolution: ImageResolutionTier } {
  const ratios = getAspectRatioOptions(platform, profile).map((option) => option.value)
  const resolutions = getResolutionOptions(platform, allowOpenAI4K, profile, mode)
  const normalizedRatio = ratios.includes(ratio) ? ratio : '1:1'
  const normalizedResolution = resolutions.includes(resolution) ? resolution : resolutions[0]
  if (platform === 'openai') {
    if (normalizedResolution === '1K') return { ratio: '1:1', resolution: '1K' }
    if (normalizedResolution === '4K') {
      return { ratio: normalizedRatio, resolution: '4K' }
    }
    return {
      ratio: normalizedRatio === '1:1' ? '3:2' : normalizedRatio,
      resolution: '2K',
    }
  }
  return { ratio: normalizedRatio, resolution: normalizedResolution }
}

export function getOpenAIImageSize(
  ratio: ImageAspectRatio,
  resolution: ImageResolutionTier,
): string {
  if (resolution === '4K') return OPENAI_4K_SIZES[ratio] ?? '2880x2880'
  if (resolution === '1K') return '1024x1024'
  return OPENAI_2K_SIZES[ratio] ?? '1024x1024'
}

export function getPreviewAspectRatio(ratio: ImageAspectRatio): string {
  return ratio.replace(':', ' / ')
}

export function buildGenerateImageRequest(input: {
  platform: ImageStudioPlatform
  model: string
  prompt: string
  quantity: number
  ratio: ImageAspectRatio
  resolution: ImageResolutionTier
  quality: ImageQuality
  background?: ImageBackground
  gif?: GifSettings
  allowOpenAI4K?: boolean
  profile?: ImageCapabilities
  mode?: ImageMode
  layerCount?: number
  imageUrls?: string[]
  matchSource?: boolean
}): GenerateImageRequest {
  const profile = input.platform === 'gemini' ? input.profile : undefined
  const mode = input.mode ?? 'standard'
  if (!getImageModes(profile, true).includes(mode)) throw new Error('Unsupported image operation')
  const normalized = normalizeStudioSelection(
    input.platform,
    input.ratio,
    input.resolution,
    input.allowOpenAI4K,
    profile,
    mode,
  )
  const base: GenerateImageRequest = {
    model: input.model.trim(),
    prompt: input.prompt.trim(),
    n: Math.min(getMaxImageQuantity(input.platform), Math.max(1, Math.round(input.quantity))),
  }

  if (input.platform === 'openai') {
    const outputs = getGPTImageOutputs(input.platform, input.model, input.profile)
    base.quality = input.quality
    if (outputs.background && input.background && input.background !== 'auto') base.background = input.background
    if (outputs.gif && input.gif) {
      if (!validGifSettings(input.gif)) throw new Error('Invalid GIF settings')
      return { ...base, n: 1, output_format: 'gif', ...input.gif }
    }
    if (base.background === 'transparent') {
      base.output_format = 'png'
      base.n = 1
    }
    base.size = getOpenAIImageSize(normalized.ratio, normalized.resolution)
    return base
  }

  base.size = normalized.resolution
  if (mode !== 'mask' && !(profile && input.matchSource)) base.aspect_ratio = normalized.ratio
  if (mode === 'layers' && profile?.max_layers) {
    base.layer = true
    base.layer_max_count = Math.min(profile.max_layers, Math.max(2, Math.round(input.layerCount ?? 4)))
  }
  if (mode === 'svg') base.task = 'SVG_LAYERING'
  if (mode === 'mask') base.mask_edit = true
  if (profile && mode !== 'mask' && input.imageUrls?.length) base.image_urls = [...input.imageUrls]
  base.resolution = normalized.resolution.toLowerCase()
  return base
}
