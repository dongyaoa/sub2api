import type { OpenAIEndpointCapability } from '@/types'

const defaults: OpenAIEndpointCapability[] = ['chat_completions', 'embeddings']
export const openAIVideoProtocols = ['haoji_video', 'across_video'] as const
const available: OpenAIEndpointCapability[] = [...defaults, 'seedance', 'seedance_queue', 'yy2_official_video', 'yy2_common_video', ...openAIVideoProtocols]

export function normalizeOpenAIEndpointCapabilities(values: readonly unknown[]): OpenAIEndpointCapability[] {
  const selected = available.filter(value => values.includes(value))
  return selected.length ? selected : [...defaults]
}

export function hasDefaultOpenAIEndpointCapabilities(values: readonly OpenAIEndpointCapability[]): boolean {
  return values.length === defaults.length && defaults.every(value => values.includes(value))
}
