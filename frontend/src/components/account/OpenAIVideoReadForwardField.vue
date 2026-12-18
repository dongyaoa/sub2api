<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { isCustomOpenAIBaseUrl } from './openaiServiceTierBilling'

defineProps<{
  disabled?: boolean
  hideLabel?: boolean
  baseUrl?: string
  responsesUnavailable: boolean
}>()
const enabled = defineModel<boolean>({ required: true })
const { t } = useI18n()
</script>

<template>
  <div :class="{ 'opacity-50': disabled }">
    <div class="flex items-center justify-between gap-4">
      <div>
        <span v-if="!hideLabel" class="input-label mb-0">{{ t('admin.accounts.openai.videoReadForward') }}</span>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.openai.videoReadForwardDesc') }}
        </p>
      </div>
      <Toggle
        v-model="enabled"
        :disabled="disabled"
        :aria-label="t('admin.accounts.openai.videoReadForward')"
        data-testid="openai-video-read-forward-toggle"
      />
    </div>
    <div v-if="enabled && !disabled" class="space-y-1 text-xs text-amber-700 dark:text-amber-300">
      <p v-if="baseUrl !== undefined && !isCustomOpenAIBaseUrl(baseUrl)" class="mt-2">
        {{ t('admin.accounts.openai.videoReadForwardBaseUrlHint') }}
      </p>
      <p v-if="responsesUnavailable" class="mt-2" data-testid="openai-video-read-forward-unavailable">
        {{ t('admin.accounts.openai.videoReadForwardUnavailable') }}
      </p>
    </div>
  </div>
</template>
