import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  clearVideoTasks,
  downloadVideoContent,
  getVideoRequestId,
  getVideoTask,
  getVideoModelPricing,
  listVideoModels,
  listVideoTasks,
  submitVideoTask,
} from '../api'

describe('video studio API', () => {
  it.each([
    ['happywan', 'frames'], ['happywan-seconds', 'frames'], ['seedance-2.5', 'frames'],
    ['seedance-2.6', 'frames'], ['pixverse-v7', 'first'], ['kling-4.5', 'kling'],
    ['seedance-2.0-fast', 'objects'], ['seedance-2.6-flash', 'objects'], ['muse2', 'frames'],
    ['happywanJM', 'references'], ['minimax-h3', 'references'], ['minimax-h3-30s', 'references'],
    ['muse-video-2', 'references'],
  ] as const)('sends %s text and image requests to the same videos endpoint with native fields', async (model, kind) => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: 'video_id' }) })
    vi.stubGlobal('fetch', fetchMock)
    const first = 'https://example.com/first.png'
    const last = 'https://example.com/last.png'
    const resolution = model.startsWith('minimax-') ? '768p' : model === 'kling-4.5' ? '480p' : '720p'
    const base = { model, resolution, prompt: 'Camera pan', aspect_ratio: '16:9' } as const
    const media = {
      frames: { first_frame: { image_url: first }, last_frame: { image_url: last } },
      first: { first_frame: { image_url: first } },
      kling: { image_url: first, last_frame_url: last },
      references: { reference_images: [first, last] },
      objects: { reference_images: [{ image_url: first }, { image_url: last }] },
    }
    await submitVideoTask('site-key', { ...base, duration: 8 })
    await submitVideoTask('site-key', { ...base, duration: 8, first_frame: first, last_frame: last, image_references: [first, last] })
    expect(fetchMock.mock.calls[0]?.[0]).toMatch(/\/v1\/videos$/)
    expect(fetchMock.mock.calls[1]?.[0]).toMatch(/\/v1\/videos$/)
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({ ...base, seconds: 8 })
    expect(JSON.parse(fetchMock.mock.calls[1]?.[1].body)).toEqual({ ...base, seconds: 8, ...media[kind] })
  })

  it('omits an empty muse2 prompt with visual media and sends only the chosen frame or reference inputs', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: 'video_id' }) })
    vi.stubGlobal('fetch', fetchMock)
    const common = { model: 'muse2', resolution: '720p', aspect_ratio: '21:9' } as const
    const image = 'https://example.com/end.png'
    const video = 'https://example.com/clip.mp4'
    const request = { ...common, prompt: '', duration: 10 }
    await submitVideoTask('key', { ...request, last_frame: image })
    await submitVideoTask('key', { ...request, image_references: [image], video_references: [video], keep_clip_sound: true })
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({ ...common, seconds: 10, last_frame: { image_url: image } })
    expect(JSON.parse(fetchMock.mock.calls[1]?.[1].body)).toEqual({
      ...common, seconds: 10, reference_images: [{ image_url: image }], reference_videos: [{ video_url: video }], extra_parameters: { keep_clip_sound: true },
    })
  })

  it('serializes the flash audio-only input as a native array of objects', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: 'video_id' }) })
    vi.stubGlobal('fetch', fetchMock)
    const audio = 'https://example.com/sound.wav'
    const common = { model: 'seedance-2.6-flash', prompt: 'Wave', resolution: '720p', aspect_ratio: '16:9' } as const
    await submitVideoTask('key', { ...common, duration: 5, audio_references: [audio] })
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({ ...common, seconds: 5, reference_audios: [{ audio_url: audio }] })
  })

  it.each(['gemini-omni-flash', 'gemini-omni-1.2-flash'])('creates %s tasks on /v1/videos with the selected ID and parameters', async (model) => {
    const accepted = { id: 'omni-task', status: 'queued' }
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => accepted })
    vi.stubGlobal('fetch', fetchMock)
    const payload = { model, prompt: 'move', resolution: '4k' as const, aspect_ratio: '9:16' as const, image_size: '2160x3840', duration: 15, seed: 7, image_references: ['https://example.com/i.png'], video_references: ['https://example.com/v.mp4'] }
    await expect(submitVideoTask('gemini-key', payload)).resolves.toEqual(accepted)
    expect(fetchMock.mock.calls[0]?.[0]).toMatch(/\/v1\/videos$/)
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual(payload)
    expect(fetchMock.mock.calls[0]?.[1].headers.Authorization).toBe('Bearer gemini-key')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('submits the native Grok video payload', async () => {
    const accepted = { request_id: 'video_123', status: 'pending' }
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: vi.fn().mockResolvedValue(accepted),
    })
    vi.stubGlobal('fetch', fetchMock)

    await expect(submitVideoTask('site-key', {
      model: 'grok-imagine-video',
      prompt: 'camera pushes through the rain',
      resolution: '720p',
      aspect_ratio: '3:2',
      duration: 8,
    })).resolves.toEqual(accepted)

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toMatch(/[/]v1[/]videos[/]generations$/)
    expect(init.method).toBe('POST')
    expect(init.headers).toEqual({
      Authorization: 'Bearer site-key',
      Accept: 'application/json',
      'Content-Type': 'application/json',
    })
    expect(JSON.parse(String(init.body))).toEqual({
      model: 'grok-imagine-video',
      prompt: 'camera pushes through the rain',
      resolution: '720p',
      aspect_ratio: '3:2',
      duration: 8,
    })
  })

  it('uses the same key for status and authenticated content downloads', async () => {
    const mp4 = new Uint8Array([0, 0, 0, 24, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6f, 0x6d])
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({
        ok: true,
        json: vi.fn().mockResolvedValue({ id: 'video_123', status: 'completed' }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        headers: { get: vi.fn((name: string) => name === 'Content-Type' ? 'application/octet-stream' : '') },
        arrayBuffer: vi.fn().mockResolvedValue(mp4.buffer),
      })
    vi.stubGlobal('fetch', fetchMock)

    await expect(getVideoTask('same-key', 'video_123')).resolves.toMatchObject({ status: 'completed' })
    const blob = await downloadVideoContent('same-key', 'video_123')
    expect(blob.type).toBe('video/mp4')
    expect(blob.size).toBe(mp4.byteLength)

    expect(fetchMock.mock.calls[0]?.[0]).toMatch(/[/]v1[/]videos[/]video_123$/)
    expect(fetchMock.mock.calls[0]?.[1]?.headers).toEqual({
      Authorization: 'Bearer same-key',
      Accept: 'application/json',
    })
    expect(fetchMock.mock.calls[1]?.[0]).toMatch(/[/]v1[/]videos[/]video_123[/]content$/)
    expect(fetchMock.mock.calls[1]?.[1]?.headers).toEqual({
      Authorization: 'Bearer same-key',
      Accept: 'video/mp4,video/*;q=0.9,*/*;q=0.8',
    })
  })

  it('rejects a JSON success body instead of creating an unplayable blob', async () => {
    const data = new TextEncoder().encode('{"error":{"message":"video expired"}}')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: { get: vi.fn((name: string) => name === 'Content-Type' ? 'application/json' : '') },
      arrayBuffer: vi.fn().mockResolvedValue(data.buffer),
    }))

    await expect(downloadVideoContent('same-key', 'video_123')).rejects.toThrow('video expired')
  })

  it('lists and clears persisted video tasks with the same API key', async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({
        ok: true,
        json: vi.fn().mockResolvedValue({
          data: [{ id: 'video_123', status: 'completed' }],
          retention_days: 14,
          persistent_history: true,
        }),
      })
      .mockResolvedValueOnce({ ok: true })
    vi.stubGlobal('fetch', fetchMock)

    await expect(listVideoTasks('history-key')).resolves.toEqual({
      tasks: [{ id: 'video_123', status: 'completed' }],
      retentionDays: 14,
      persistentHistory: true,
    })
    await expect(clearVideoTasks('history-key')).resolves.toBeUndefined()

    expect(fetchMock.mock.calls[0]?.[0]).toMatch(/[/]v1[/]videos[/]tasks[?]limit=10$/)
    expect(fetchMock.mock.calls[1]?.[0]).toMatch(/[/]v1[/]videos[/]tasks$/)
    expect(fetchMock.mock.calls[1]?.[1]).toMatchObject({
      method: 'DELETE',
      headers: { Authorization: 'Bearer history-key' },
    })
  })

  it('accepts the known upstream task id fields', () => {
    expect(getVideoRequestId({ request_id: 'request-id' })).toBe('request-id')
    expect(getVideoRequestId({ task_id: 'task-id' })).toBe('task-id')
    expect(getVideoRequestId({ id: 'id' })).toBe('id')
  })

  it('loads the video catalog and model pricing using the selected API key', async () => {
    const quote = { model: 'muse-video', billing_mode: 'per_request', tiers: { auto: { base_price: 1, unit_price: 0.5 } } }
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({ ok: true, json: async () => ({ data: [{ id: 'muse-video' }] }) })
      .mockResolvedValueOnce({ ok: true, json: async () => quote })
    vi.stubGlobal('fetch', fetchMock)
    await listVideoModels('muse-key')
    await expect(getVideoModelPricing('muse-key', 'muse-video')).resolves.toEqual(quote)
    expect(fetchMock.mock.calls[0]?.[0]).toMatch(/\/v1\/models\?video_studio=1$/)
    expect(fetchMock.mock.calls[1]?.[0]).toMatch(/\/v1\/videos\/pricing\?model=muse-video$/)
    expect(fetchMock.mock.calls[1]?.[1].headers).toEqual({ Authorization: 'Bearer muse-key' })
  })
})
