import type { StudioImage } from './api'

export function imageExtension(mime?: string): string {
  switch (mime?.split(';')[0]) {
    case 'image/jpeg': return 'jpg'
    case 'image/webp': return 'webp'
    case 'image/gif': return 'gif'
    case 'image/svg+xml': return 'svg'
    default: return 'png'
  }
}

// Consume the original files sequentially. Re-encoding through a canvas would
// change JPEGs, discard metadata, and allocate full-size bitmaps for 8K layers.
export async function downloadLayerArchive(images: StudioImage[], signal?: AbortSignal): Promise<Blob> {
  const { downloadZip } = await import('client-zip')
  async function* files() {
    for (const [index, image] of images.entries()) {
      const input = await fetch(image.url, { signal, credentials: 'omit', referrerPolicy: 'no-referrer' })
      if (!input.ok || !input.body) throw new Error('Layer unavailable')
      const ext = imageExtension(image.mimeType || input.headers.get('Content-Type') || undefined)
      const name = index === 0 ? '00-background' : String(index).padStart(2, '0') + '-layer'
      yield { input, name: name + '.' + ext }
    }
  }
  return downloadZip(files()).blob()
}
