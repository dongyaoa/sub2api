<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { OpenAIEndpointCapability } from '@/types'
import { normalizeOpenAIEndpointCapabilities, openAIVideoProtocols } from '@/utils/openaiEndpointCapabilities'
import { isCustomOpenAIBaseUrl } from './openaiServiceTierBilling'

const props = defineProps<{ baseUrl: string }>()
const capabilities = defineModel<OpenAIEndpointCapability[]>({ required: true })
const { t } = useI18n()

// The gateway takes the protocol from known hosts. A custom relay needs
// exactly one optional override, independent of its text and embedding flags.
const host = computed(() => {
  try {
    return new URL(props.baseUrl).hostname.toLowerCase().replace(/\.$/, '')
  } catch {
    return ''
  }
})
const detected = computed(() => {
  switch (host.value) {
    case 'api.haoji.io': case 'haoji.io': return 'Haoji'
    case 'api.across.fyi': case 'across.fyi': return 'Across'
    default: return ''
  }
})
const custom = computed(() => isCustomOpenAIBaseUrl(props.baseUrl) && !detected.value && !['api.yy2img.ai', 'ai-proxy.niaotv.art'].includes(host.value))

const protocol = computed({
  get: () => openAIVideoProtocols.find(value => capabilities.value.includes(value)) || '',
  set: (next: string) => {
    const retained = capabilities.value.filter(value => !openAIVideoProtocols.some(protocol => protocol === value))
    capabilities.value = normalizeOpenAIEndpointCapabilities([...retained, next])
  },
})

// A partially typed URL must not discard the selected protocol.
watch(host, value => {
  if (value && !custom.value && protocol.value) protocol.value = ''
})
</script>

<template>
  <div v-if="custom">
    <label class="input-label">
      {{ t('admin.accounts.openai.videoProtocol') }}
      <select v-model="protocol" class="input mt-1 font-normal" data-testid="openai-video-protocol">
        <option value="">{{ t('admin.accounts.openai.videoProtocolAuto') }}</option>
        <option value="haoji_video">Haoji</option>
        <option value="across_video">Across</option>
      </select>
    </label>
    <p class="input-hint">{{ t('admin.accounts.openai.videoProtocolHint') }}</p>
  </div>
  <p v-else-if="detected" class="input-hint" data-testid="openai-video-protocol-detected">
    {{ t('admin.accounts.openai.videoProtocolDetected', { provider: detected }) }}
  </p>
</template>
