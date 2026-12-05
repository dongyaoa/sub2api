import { apiClient } from './client'
import type { UserAvailableChannel } from './channels'

export interface DeepSeekToolTariff {
  tool: 'search' | 'fetch' | 'ocr' | 'tts' | 'asr'
  endpoint: string
  unit: 'calls' | 'pages' | 'characters' | 'seconds'
  units_per_charge: number
  price: number
}

// Explicit channel pricing only; no mapping-only models or global-price fallback.
// Group visibility is filtered by the server, independently of Available Channels.
export async function getCatalog(): Promise<UserAvailableChannel[]> {
  const { data } = await apiClient.get<UserAvailableChannel[]>('/model-square/catalog')
  return data
}

export async function getDeepSeekToolTariffs(): Promise<DeepSeekToolTariff[]> {
  const { data } = await apiClient.get<DeepSeekToolTariff[]>('/model-square/deepseek-tools')
  return data
}

export default { getCatalog, getDeepSeekToolTariffs }
