import type { UserSupportedModelPricing } from '@/api/channels'
import { BILLING_MODE_PER_REQUEST, BILLING_MODE_VIDEO } from '@/constants/channel'
import { getVideoEndpointSpec } from '@/features/video-studio/capabilities'
import { isVideoReferenceTier, perVideoResolutions } from '@/utils/pricing'

export interface ReferenceVideoPrice {
  resolution: string
  generation: number | null
  referenceRate: number | null
}

// These models bill reference seconds at the generation rate. Other video
// models can accept references without charging for their duration.
const sameRateModels = new Set([
  'happywan-seconds', 'seedance-2.5', 'seedance-2.6', 'pixverse-v7', 'muse2', 'happywanJM',
])

// Pair by resolution, never by the position of an interval in the price card.
export function referenceVideoPrices(model: string, pricing?: UserSupportedModelPricing | null): ReferenceVideoPrice[] {
  if (!pricing) return []
  const normalized = model.trim().toLowerCase()
  const id = normalized === 'happywanjm' ? 'happywanJM' : normalized
  const sameRate = pricing.billing_mode === BILLING_MODE_VIDEO && sameRateModels.has(id)
  const separateRate = pricing.billing_mode === BILLING_MODE_PER_REQUEST &&
    pricing.intervals.some(iv => isVideoReferenceTier(id, iv.tier_label))
  if (!sameRate && !separateRate) return []

  const resolutions = sameRate ? getVideoEndpointSpec(id)?.resolutions : perVideoResolutions[id]
  if (!resolutions) return []

  const prices = new Map<string, number>()
  for (const { tier_label, per_request_price } of pricing.intervals) {
    const label = tier_label?.trim().toLowerCase()
    if (label && per_request_price != null) prices.set(label, per_request_price)
  }
  return resolutions.flatMap(resolution => {
    const generation = prices.get(resolution) ?? pricing.per_request_price ?? null
    // A fixed generation price must never become a reference surcharge.
    const referenceRate = sameRate ? generation : prices.get('reference-' + resolution) ?? null
    return generation == null && referenceRate == null ? [] : [{ resolution, generation, referenceRate }]
  })
}
