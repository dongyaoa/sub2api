<template>
  <div class="video-comparison">
    <div class="comparison-border">
      <table :aria-label="t('modelSquare.comparisonTitle')">
        <caption v-if="perSecond && modelName.trim().toLowerCase() === 'seedance-2.5'">
          {{ t('modelSquare.seedanceReferenceNote') }}
        </caption>
        <thead>
          <tr>
            <th scope="col">
              {{ t('modelSquare.resolution') }}
              <span v-if="multiplierLabel" class="rate-pill">×{{ multiplierLabel }}</span>
            </th>
            <th scope="col" class="generation-price">{{ t('modelSquare.generationPrice') }}</th>
            <th scope="col">{{ t('modelSquare.withReference') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.resolution">
            <th scope="row"><span class="resolution">{{ row.resolution }}</span></th>
            <td class="generation-price">
              <template v-if="row.generation != null">
                <strong>{{ formatPrice(row.generation) }}</strong><span class="price-unit">{{ t(perSecond ? 'modelSquare.referenceUnit' : 'modelSquare.perVideo') }}</span>
                <s v-if="originalPrice">{{ originalPrice(row.generation) }}</s>
              </template>
              <span v-else class="unpriced">{{ t('modelSquare.noPricing') }}</span>
            </td>
            <td>
              <template v-if="row.referenceRate != null">
                <span class="plus">+</span><strong>{{ formatPrice(row.referenceRate) }}</strong><span class="price-unit">{{ t('modelSquare.referenceUnit') }}</span>
                <s v-if="originalPrice">{{ originalPrice(row.referenceRate) }}</s>
              </template>
              <span v-else class="unpriced">{{ t('modelSquare.noPricing') }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import modelSquareMessages from '@/i18n/modelSquare'
import type { ReferenceVideoPrice } from './referenceVideoPricing'

defineProps<{
  rows: ReferenceVideoPrice[]
  perSecond: boolean
  modelName: string
  formatPrice: (value: number) => string
  originalPrice?: (value: number) => string
  multiplierLabel?: string
}>()
const { t } = useI18n({ useScope: 'local', messages: modelSquareMessages })
</script>

<style scoped>
.video-comparison {
  --accent: var(--price-brand, var(--plaza-accent, #16a34a));
  --ink: color-mix(in srgb, var(--accent) 78%, #0f172a);
  --tint: color-mix(in srgb, var(--accent) 6%, white);
  --line: #e8ebee;
  --muted: #64748b;
  --paper: #fff;
  --soft: #f6f7f8;
  container: comparison / inline-size;
  min-width: 0;
  color: #111827;
  font-size: 12px;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
}

:global(.dark .video-comparison) {
  --ink: color-mix(in srgb, var(--accent) 55%, #f8fafc);
  --tint: color-mix(in srgb, var(--accent) 10%, #111c2e);
  --line: #334155;
  --muted: #a5b4c6;
  --paper: #0f172a;
  --soft: #1e293b;
  color: #f8fafc;
}

.comparison-border {
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: 13px;
  background: var(--paper);
}
table {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
  text-align: center;
  overflow-wrap: anywhere;
}
caption {
  caption-side: bottom;
  padding: 8px 10px;
  border-top: 1px solid var(--line);
  color: var(--muted);
  font-size: 11px;
  text-align: left;
}
th, td {
  padding: 13px 4px;
  vertical-align: middle;
  text-align: center;
}
thead th {
  padding-block: 8px;
  background: var(--soft);
  color: var(--muted);
  font-weight: 500;
}
th:first-child { width: 23%; }
.generation-price {
  background: var(--tint);
  color: var(--ink);
}
th.generation-price { font-weight: 600; }
tbody tr { border-top: 1px solid var(--line); }
.resolution, .rate-pill {
  display: inline-block;
  padding: 3px 6px;
  border-radius: 6px;
  background: var(--soft);
  font-size: 11px;
  font-weight: 600;
}
strong {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.02em;
}
.plus { margin-right: 2px; font-size: 15px; font-weight: 600; }
.price-unit, .unpriced, s {
  font-size: 11px;
  color: var(--muted);
}
.price-unit { margin-left: 3px; }
s { display: block; margin-top: 2px; }
.rate-pill { display: block; width: fit-content; max-width: 100%; margin: 2px auto 0; color: var(--ink); background: var(--tint); }
@container comparison (max-width: 295px) {
  th, td { padding-inline: 2px; }
  thead th { font-size: 11px; }
  .resolution { padding-inline: 3px; }
  strong { font-size: 14px; }
}
</style>
