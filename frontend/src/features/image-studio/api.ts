import { buildGatewayUrl } from '@/api/url'
import type {
  GenerateImageRequest,
  ImageGenerationResult,
  ImageModelsResponse,
  ImageModelPricing,
  ImageStudioError,
  ImageTask,
} from './types'

export type ExternalRequestFailureKind = 'invalid-url' | 'connection-interrupted' | 'network' | 'api'

export function classifyExternalRequestFailure(
  error: unknown,
  elapsedMs: number,
  hasSuccessfulRequest: boolean,
): ExternalRequestFailureKind {
  const message = (error as Error)?.message || ''
  if (/Base URL|Invalid URL/i.test(message)) return 'invalid-url'
  if (error instanceof TypeError) {
    return hasSuccessfulRequest || elapsedMs >= 15_000
      ? 'connection-interrupted'
      : 'network'
  }
  return 'api'
}

async function parseImageStudioError(response: Response): Promise<ImageStudioError> {
  let message = response.statusText || `HTTP ${response.status}`
  let code: string | number = response.status
  try {
    const body = await response.json()
    message = body?.error?.message || body?.message || message
    code = body?.error?.code || body?.error?.type || body?.code || code
  } catch {
    // Keep the HTTP fallback when the response is not JSON.
  }
  const error = new Error(message) as ImageStudioError
  error.code = code
  error.status = response.status
  error.requestId = response.headers.get('X-Request-Id') || ''
  return error
}

function authHeaders(apiKey: string, extra?: HeadersInit): HeadersInit {
  return {
    Authorization: `Bearer ${apiKey}`,
    ...extra,
  }
}

export function normalizeExternalBaseUrl(value: string): string {
  const parsed = new URL(value.trim())
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error('Base URL must use http or https')
  }
  if (parsed.username || parsed.password) {
    throw new Error('Base URL must not contain credentials')
  }
  parsed.search = ''
  parsed.hash = ''
  return parsed.toString().replace(/\/$/, '')
}

export async function generateExternalImages(
  baseUrl: string,
  apiKey: string,
  payload: GenerateImageRequest,
  signal?: AbortSignal,
): Promise<ImageGenerationResult> {
  const endpoint = `${normalizeExternalBaseUrl(baseUrl)}/images/generations`
  const response = await fetch(endpoint, {
    method: 'POST',
    headers: authHeaders(apiKey.trim(), {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    }),
    body: JSON.stringify(payload),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}

export function buildImageEditForm(files: File | readonly File[], payload: GenerateImageRequest): FormData {
  const form = new FormData()
  const sourceFiles = Array.isArray(files) ? files : [files]
  if (payload.mask_edit && (sourceFiles.length !== 2 || payload.image_urls?.length)) {
    throw new Error('Mask editing requires one base image and one mask')
  }
  sourceFiles.forEach((file, index) => form.append(payload.mask_edit && index === 1 ? 'mask' : 'image', file, file.name))
  payload.image_urls?.forEach(url => form.append('image_url', url))
  if (payload.layer) form.append('layer', 'true')
  if (payload.layer_max_count != null) form.append('layer_max_count', String(payload.layer_max_count))
  if (payload.task) form.append('task', payload.task)
  form.append('model', payload.model)
  form.append('prompt', payload.prompt)
  form.append('n', String(payload.n))
  if (payload.size) form.append('size', payload.size)
  if (payload.background) form.append('background', payload.background)
  if (payload.output_format) form.append('output_format', payload.output_format)
  if (payload.output_format === 'gif') {
    if (payload.frame_size) form.append('frame_size', payload.frame_size)
    if (payload.frame_count != null) form.append('frame_count', String(payload.frame_count))
    if (payload.frame_duration_ms != null) form.append('frame_duration_ms', String(payload.frame_duration_ms))
  }
  if (payload.quality) form.append('quality', payload.quality)
  if (payload.aspect_ratio) form.append('aspect_ratio', payload.aspect_ratio)
  if (payload.resolution) form.append('resolution', payload.resolution)
  return form
}

export async function generateExternalImageEdit(
  baseUrl: string,
  apiKey: string,
  files: File | readonly File[],
  payload: GenerateImageRequest,
  signal?: AbortSignal,
): Promise<ImageGenerationResult> {
  const endpoint = normalizeExternalBaseUrl(baseUrl) + '/images/edits'
  const response = await fetch(endpoint, {
    method: 'POST',
    headers: authHeaders(apiKey.trim(), { Accept: 'application/json' }),
    body: buildImageEditForm(files, payload),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}
export async function listImageModels(apiKey: string, signal?: AbortSignal): Promise<ImageModelsResponse> {
  const response = await fetch(buildGatewayUrl('/v1/models?image_studio=1'), {
    headers: authHeaders(apiKey),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}

export async function getImageModelPricing(
  apiKey: string,
  model: string,
  signal?: AbortSignal,
): Promise<ImageModelPricing> {
  const query = new URLSearchParams({ model })
  const response = await fetch(buildGatewayUrl(`/v1/images/pricing?${query.toString()}`), {
    headers: authHeaders(apiKey),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}

export async function submitImageTask(
  apiKey: string,
  payload: GenerateImageRequest,
  signal?: AbortSignal,
): Promise<ImageTask> {
  const response = await fetch(buildGatewayUrl('/v1/images/generations/async'), {
    method: 'POST',
    headers: authHeaders(apiKey, { 'Content-Type': 'application/json' }),
    body: JSON.stringify(payload),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}

export async function submitImageEditTask(
  apiKey: string,
  files: File | readonly File[],
  payload: GenerateImageRequest,
  signal?: AbortSignal,
): Promise<ImageTask> {
  const response = await fetch(buildGatewayUrl('/v1/images/edits/async'), {
    method: 'POST',
    headers: authHeaders(apiKey, { Accept: 'application/json' }),
    body: buildImageEditForm(files, payload),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}
export async function getImageTask(
  apiKey: string,
  taskId: string,
  signal?: AbortSignal,
): Promise<ImageTask> {
  const response = await fetch(
    buildGatewayUrl(`/v1/images/tasks/${encodeURIComponent(taskId)}`),
    { headers: authHeaders(apiKey), signal },
  )
  if (!response.ok) throw await parseImageStudioError(response)
  return response.json()
}

export async function listImageTasks(
  apiKey: string,
  limit = 10,
  signal?: AbortSignal,
): Promise<{ tasks: ImageTask[]; retentionDays: number }> {
  const params = new URLSearchParams({ limit: String(limit) })
  const response = await fetch(buildGatewayUrl(`/v1/images/tasks?${params.toString()}`), {
    headers: authHeaders(apiKey),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
  const body = await response.json() as { data?: ImageTask[]; retention_days?: number }
  return {
    tasks: Array.isArray(body.data) ? body.data : [],
    retentionDays: Math.max(1, Number(body.retention_days) || 7),
  }
}

export async function clearImageTasks(apiKey: string, signal?: AbortSignal): Promise<void> {
  const response = await fetch(buildGatewayUrl('/v1/images/tasks'), {
    method: 'DELETE',
    headers: authHeaders(apiKey),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
}

export async function deleteImageTask(apiKey: string, taskId: string, signal?: AbortSignal): Promise<void> {
  const response = await fetch(buildGatewayUrl(`/v1/images/tasks/${encodeURIComponent(taskId)}`), {
    method: 'DELETE',
    headers: authHeaders(apiKey),
    signal,
  })
  if (!response.ok) throw await parseImageStudioError(response)
}

export interface StudioImage {
  url: string
  mimeType?: string
  revisedPrompt?: string
}

function imageMimeType(url?: string, b64?: string, mime?: string, format?: string): string | undefined {
  // Some providers ignore the requested format. Trust the returned file, not the request.
  if (b64?.startsWith('R0lGODlh') || b64?.startsWith('R0lGODdh')) return 'image/gif'
  if (b64?.startsWith('iVBORw0KGgo')) return 'image/png'
  if (b64?.startsWith('/9j/')) return 'image/jpeg'
  if (b64?.startsWith('UklGR') && b64.startsWith('RUJQ', 12)) return 'image/webp'
  const dataType = url?.match(/^data:(image\/[\w+.-]+)[;,]/i)?.[1]
  if (dataType) return dataType.toLowerCase()
  if (mime?.toLowerCase().startsWith('image/')) return mime.toLowerCase().split(';')[0]
  const extension = url?.split(/[?#]/, 1)[0].match(/\.(png|gif|jpe?g|webp|svg)$/i)?.[1]
  const type = (extension || format)?.toLowerCase()
  if (type === 'svg') return 'image/svg+xml'
  if (type === 'jpg') return 'image/jpeg'
  if (type && ['png', 'gif', 'jpeg', 'webp'].includes(type)) return 'image/' + type
}

export function extractTaskImageData(task: ImageTask): StudioImage[] {
  const result = task.result
  const data = Array.isArray(result?.data) ? result.data : []
  const images = data.flatMap((item) => {
    const encoded = item?.b64_json?.trim()
    const source = item?.url?.trim() || (encoded?.startsWith('data:image/') ? encoded : undefined)
    const b64 = source ? undefined : encoded
    const mimeType = imageMimeType(source, b64, item?.mime_type, item?.output_format || result?.output_format)
    const url = source || (b64 ? `data:${mimeType || 'image/png'};base64,${b64}` : '')
    return url ? [{ url, mimeType, revisedPrompt: item.revised_prompt?.trim() || undefined }] : []
  })
  if (images.length > 0) return images
  const fallback = task.image_url?.trim() || result?.image_url?.trim()
  return fallback ? [{ url: fallback, mimeType: imageMimeType(fallback, undefined, undefined, result?.output_format) }] : []
}
