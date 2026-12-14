// @vitest-environment node
import { afterEach, describe, expect, it, vi } from 'vitest'
import { downloadLayerArchive, imageExtension } from '../downloads'

afterEach(() => { vi.unstubAllGlobals() })

describe('layer downloads', () => {
  it('keeps all original bytes and numbers the background before transparent layers', async () => {
    const calls = vi.fn()
      .mockResolvedValueOnce(new Response(new Uint8Array([255, 216, 255, 7]), { headers: { 'Content-Type': 'image/jpeg' } }))
      .mockResolvedValueOnce(new Response(new Uint8Array([137, 80, 78, 71, 8])))
    vi.stubGlobal('fetch', calls)
    const archive = await downloadLayerArchive([
      { url: 'https://cdn.example/bg?signature=abc' }, { url: 'https://cdn.example/fg', mimeType: 'image/png' },
    ])
    const bytes = new Uint8Array(await archive.arrayBuffer())
    const text = new TextDecoder().decode(bytes)
    expect(text).toContain('00-background.jpg')
    expect(text).toContain('01-layer.png')
    expect(text.indexOf('00-background.jpg')).toBeLessThan(text.indexOf('01-layer.png'))
    expect(text).not.toContain('signature')
    expect([...bytes.slice(0, 4)]).toEqual([80, 75, 3, 4])
    expect(bytes.join(',')).toContain('255,216,255,7')
    expect(bytes.join(',')).toContain('137,80,78,71,8')
    expect(calls.mock.calls[0][1].credentials).toBe('omit')
    expect(imageExtension('image/svg+xml')).toBe('svg')
  })

  it('rejects a partial archive if a layer is unavailable', async () => {
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce(new Response('layer1'))
      .mockResolvedValueOnce(new Response('expired', { status: 403 })))
    await expect(downloadLayerArchive([{ url: 'one' }, { url: 'two' }])).rejects.toThrow()
  })
})
