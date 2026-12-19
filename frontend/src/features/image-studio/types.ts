import type { GroupPlatform } from '@/types'

export type ImageStudioPlatform = Extract<GroupPlatform, 'openai' | 'gemini' | 'grok'>
export type StudioOperation = 'generate' | 'edit'
export const imageResolutionTiers = ['1K', '2K', '4K', '8K'] as const
export type ImageResolutionTier = typeof imageResolutionTiers[number]
export type ImageQuality = 'auto' | 'low' | 'medium' | 'high'
export type ImageBackground = 'auto' | 'opaque' | 'transparent'
export type ImageOutputFormat = 'png' | 'gif'
export const imageAspectRatios = ['1:1', '3:2', '2:3', '16:9', '9:16', '4:3', '3:4', '21:9', '4:5', '5:4', '8:1'] as const
export type ImageAspectRatio = typeof imageAspectRatios[number]
export type ImageMode = 'standard' | 'layers' | 'svg' | 'mask'

export interface ImageCapabilities {
  resolutions?: ImageResolutionTier[]
  aspect_ratios?: ImageAspectRatio[]
  transparent_background?: boolean
  gif?: boolean
  max_layers?: number
  svg_layering?: boolean
  mask_editing?: boolean
}

export interface ImageModel {
  id: string
  object?: string
  display_name?: string
  image_generation?: boolean
  video_generation?: boolean
  image_capabilities?: ImageCapabilities
}

export interface ImageModelsResponse {
  object: string
  data: ImageModel[]
}

export interface ImageModelPricing {
  model: string
  billing_mode: string
  pricing_source: string
  rate_multiplier: number
  openai4k_allowed: boolean
  tiers: Partial<Record<ImageResolutionTier, { base_price: number; unit_price: number }>> | null
}

export interface GifSettings {
  frame_size: string
  frame_count: number
  frame_duration_ms: number
}

export interface ImageTaskOptions extends Partial<GifSettings> {
  background?: ImageBackground
  output_format?: ImageOutputFormat
  layer?: boolean
  layer_max_count?: number
  task?: 'SVG_LAYERING'
  mask_edit?: boolean
}

export interface GenerateImageRequest extends ImageTaskOptions {
  model: string
  prompt: string
  n: number
  size?: string
  quality?: ImageQuality
  aspect_ratio?: ImageAspectRatio
  resolution?: string
  image_urls?: string[]
}

export interface ImageGenerationData {
  mime_type?: string
  output_format?: string
  url?: string
  b64_json?: string
  revised_prompt?: string
}

export interface ImageGenerationResult {
  created?: number
  output_format?: string
  data?: ImageGenerationData[]
  image_url?: string
}

export type ImageTaskStatus = 'processing' | 'completed' | 'failed'

export interface ImageTaskMetadata extends ImageTaskOptions {
  group_id?: number
  group_name?: string
  operation?: StudioOperation
  model?: string
  prompt?: string
  quantity?: number
  size?: string
  quality?: string
  aspect_ratio?: ImageAspectRatio
  resolution?: ImageResolutionTier
}

export interface ImageTask {
  id: string
  task_id: string
  object: string
  status: ImageTaskStatus
  http_status?: number
  image_url?: string
  result?: ImageGenerationResult
  error?: unknown
  created_at: number
  completed_at?: number
  expires_at: number
  metadata?: ImageTaskMetadata
}

export interface ImageStudioError extends Error {
  code?: string | number
  status?: number
  requestId?: string
}

export interface StoredImageTask {
  taskId: string
  apiKeyId: number
  operation?: StudioOperation
  request: GenerateImageRequest
  platform: ImageStudioPlatform
  ratio: ImageAspectRatio
  resolution: ImageResolutionTier
  startedAt: number
}
