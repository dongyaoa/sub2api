<template>
  <BaseDialog :show="show" :title="t(plan ? 'intelligenceMonitor.edit' : oauthOnly ? 'intelligenceMonitor.oauth.add' : localOnly ? 'intelligenceMonitor.local.add' : 'intelligenceMonitor.add')" width="wide" :show-close-button="!saving" :close-on-escape="!saving" @close="close">
    <form id="intelligence-plan-form" class="space-y-5" :inert="saving" @submit.prevent="save">
      <fieldset aria-describedby="intelligence-checks-hint">
        <legend class="input-label">{{ t('intelligenceMonitor.form.checks') }}</legend>
        <div class="grid gap-3 sm:grid-cols-2">
          <div class="check-option" :class="{ 'check-selected': form.pelican_enabled }" data-testid="pelican-option">
            <label for="intelligence-pelican-enabled" class="min-w-0 flex-1 cursor-pointer">
              <span class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('intelligenceMonitor.local.pelican') }}</span>
              <span id="intelligence-pelican-hint" class="mt-1 block text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.form.pelicanHint') }}</span>
            </label>
            <Toggle id="intelligence-pelican-enabled" v-model="form.pelican_enabled" :aria-label="t('intelligenceMonitor.local.pelican')" aria-describedby="intelligence-pelican-hint" />
          </div>
          <div class="check-option" :class="{ 'check-selected': form.fingerprint_enabled }" data-testid="fingerprint-option">
            <label for="intelligence-fingerprint-enabled" class="min-w-0 flex-1 cursor-pointer">
              <span class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('intelligenceMonitor.fingerprint.enabled') }}</span>
              <span id="intelligence-fingerprint-hint" class="mt-1 block text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.enableHint') }}</span>
            </label>
            <Toggle id="intelligence-fingerprint-enabled" v-model="form.fingerprint_enabled" :aria-label="t('intelligenceMonitor.fingerprint.enabled')" aria-describedby="intelligence-fingerprint-hint" />
          </div>
        </div>
        <p id="intelligence-checks-hint" class="mt-2 text-xs" :class="hasCheck ? 'text-gray-500 dark:text-dark-300' : 'text-rose-600 dark:text-rose-400'" :role="hasCheck ? undefined : 'alert'">
          {{ t(hasCheck ? 'intelligenceMonitor.form.checksHint' : 'intelligenceMonitor.form.checkRequired') }}
        </p>
      </fieldset>
      <div v-if="localOnly"><IntelligenceLocalSource v-if="show" ref="localSource" :groups="groups" :groups-loading="groupsLoading" :group-id="form.group_id" :fixed-group-id="batchLocal ? initialLocalGroupId : null" :group-keys-only="batchLocal" :local-key-id="form.local_api_key_id" :saved-key-name="plan?.local_api_key_name" :saved-key-mask="plan?.api_key_masked" :managed-key-ids="managedKeyIds" @select="selectLocalSource"/><p v-if="groupError" role="alert" class="mt-1 text-xs text-rose-500">{{ groupError }}</p></div>
      <div class="rounded-xl border border-gray-100 bg-gray-50 p-4 dark:border-dark-700 dark:bg-dark-900/50">
        <div class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_10rem]">
          <div class="min-w-0">
            <fieldset v-if="batchLocal">
              <legend class="input-label">{{ t('intelligenceMonitor.local.monitorModels') }}</legend>
              <div class="grid grid-cols-1 gap-2 min-[400px]:grid-cols-2" data-testid="local-model-choices">
                <label v-for="option in openAIModelOptions" :key="option.value"
                  class="flex min-w-0 items-center gap-2 rounded-lg border px-2.5 py-2 text-xs font-medium focus-within:ring-2 focus-within:ring-primary-500/40"
                  :class="occupiedLocalModels.has(option.value) ? 'border-gray-100 text-gray-400 dark:border-dark-700' : localSelection.includes(option.value) ? 'cursor-pointer border-primary-300 bg-primary-50 text-primary-700 dark:border-primary-700 dark:bg-primary-500/10 dark:text-primary-300' : 'cursor-pointer border-gray-200 bg-white text-gray-700 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300'">
                  <input type="checkbox" v-model="localSelection" :value="option.value" :data-local-model="option.value"
                    :disabled="saving || occupiedLocalModels.has(option.value)" class="h-3.5 w-3.5 shrink-0 rounded accent-primary-600" />
                  <span class="min-w-0">{{ option.label }}</span>
                  <span v-if="occupiedLocalModels.has(option.value)" class="ml-auto shrink-0 text-[10px]">{{ t('intelligenceMonitor.local.modelExists') }}</span>
                </label>
              </div>
            </fieldset>
            <template v-else>
              <label for="intelligence-model" class="input-label">{{ t('intelligenceMonitor.model') }}</label>
              <Select id="intelligence-model" v-model="form.model" :options="modelOptions" :searchable="anthropic" :creatable="anthropic" :creatable-prefix="t('intelligenceMonitor.form.useModelID')" :disabled="saving" :aria-label="t('intelligenceMonitor.model')" />
            </template>
          </div>
          <div class="min-w-0">
            <label for="intelligence-effort" class="input-label">{{ t('intelligenceMonitor.reasoning') }}</label>
            <Select id="intelligence-effort" v-model="form.reasoning_effort" :options="effortOptions" :searchable="false" :disabled="saving" :aria-label="t('intelligenceMonitor.reasoning')" />
          </div>
        </div>
        <p class="mt-2 text-xs leading-5 text-gray-500">{{ t(batchLocal ? 'intelligenceMonitor.local.multiHint' : anthropic ? 'intelligenceMonitor.form.claudeModelHint' : 'intelligenceMonitor.form.modelHint') }}</p>
        <p v-if="duplicateSource" role="alert" class="mt-2 text-xs text-rose-500">{{ t(duplicateSource) }}</p>
      </div>
      <div v-if="!oauthOnly"><label for="intelligence-name" class="input-label">{{ t('intelligenceMonitor.form.name') }}</label><input id="intelligence-name" v-model="form.name" class="input" required maxlength="100" :placeholder="t('intelligenceMonitor.form.namePlaceholder')"/></div>
      <div v-if="!oauthOnly && !lockedUpstream && !localOnly"><label class="input-label">{{ t('intelligenceMonitor.form.source') }}</label><div class="grid gap-2" :class="sources.length > 2 ? 'grid-cols-3' : 'grid-cols-2'"><button v-for="source in sources" :key="source.value" type="button" class="flex items-center justify-center gap-2 rounded-xl border px-2 py-3 text-xs font-medium transition-colors" :class="form.source_type === source.value ? 'border-primary-400 bg-primary-50 text-primary-700 dark:border-primary-600 dark:bg-primary-500/10 dark:text-primary-300' : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-300'" :aria-pressed="form.source_type === source.value" @click="form.source_type = source.value"><Icon :name="source.icon" size="sm"/>{{ t(`intelligenceMonitor.source.${source.value}`) }}</button></div></div>
      <div v-if="oauthOnly" class="space-y-3">
        <div class="flex items-center gap-2"><span class="rounded-md bg-violet-50 px-2 py-1 text-xs font-semibold text-violet-600 dark:bg-violet-500/10 dark:text-violet-300">OpenAI OAuth</span><span class="text-xs text-gray-500">{{ t('intelligenceMonitor.oauth.nameHint') }}</span></div>
        <p v-if="lockedOAuth" id="intelligence-oauth-account-label" class="input-label">{{ t('intelligenceMonitor.oauth.account') }}</p>
        <label v-else class="input-label" for="intelligence-oauth-account">{{ t('intelligenceMonitor.oauth.select') }}</label>
        <div class="flex gap-2">
          <div v-if="lockedOAuth" data-testid="intelligence-locked-oauth" role="group" aria-labelledby="intelligence-oauth-account-label" class="flex min-w-0 flex-1 items-center justify-between gap-3 rounded-xl border border-violet-100 bg-violet-50/50 px-3 py-2.5 dark:border-violet-900/50 dark:bg-violet-500/5"><span class="min-w-0 break-words text-sm font-semibold text-gray-900 dark:text-gray-100">{{ lockedAccount?.name || (plan && plan.account_id === oauthAccountId ? plan.name : '') || t(accountsLoading ? 'common.loading' : 'intelligenceMonitor.sourceMissing') }}</span><span class="shrink-0 text-xs tabular-nums text-gray-500">#{{ oauthAccountId }}</span></div>
          <Select v-else id="intelligence-oauth-account" :model-value="form.account_id" class="oauth-account-select min-w-0 flex-1" :class="selectedAccount && 'oauth-account-selected'" :options="accountOptions" :searchable="false" :loading="accountsLoading" :disabled="accountsLoading || saving" :error="Boolean(accountError || accountSelectionError)" :placeholder="t(accountsLoading ? 'common.loading' : 'intelligenceMonitor.oauth.select')" :empty-text="t(accountError ? 'intelligenceMonitor.oauth.loadFailed' : 'intelligenceMonitor.oauth.noAccounts')" :aria-label="t('intelligenceMonitor.oauth.select')" aria-describedby="intelligence-oauth-hint" @update:model-value="selectAccount">
            <template #selected="{ option }"><span class="flex min-w-0 items-center gap-2"><span class="truncate">{{ option?.label || t(accountsLoading ? 'common.loading' : 'intelligenceMonitor.oauth.select') }}</span><span v-if="option" class="shrink-0 text-[10px] font-medium text-emerald-600 dark:text-emerald-300">OAuth</span></span></template>
            <template #option="{ option, selected }"><span class="intelligence-oauth-option -mx-4 -my-2.5 flex min-w-0 flex-1 items-center justify-between gap-3 px-4 py-2.5" :class="selected && 'bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200'"><span class="truncate">{{ option.label }}</span><Icon v-if="selected" name="check" size="sm" class="shrink-0 text-emerald-600 dark:text-emerald-300"/><span v-else class="shrink-0 text-[10px] text-violet-500">OAuth</span></span></template>
          </Select>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="accountsLoading || saving" :aria-label="t('intelligenceMonitor.refresh')" @click="loadAccounts"><Icon name="refresh" size="sm" :class="accountsLoading && 'animate-spin'"/></button>
        </div>
        <p v-if="accountsLoading" role="status" class="text-xs text-gray-500">{{ t(lockedOAuth ? 'common.loading' : 'intelligenceMonitor.oauth.loading') }}</p>
        <p v-else-if="!lockedOAuth && accountsReady && !availableAccounts.length" class="text-xs text-gray-500">{{ t('intelligenceMonitor.oauth.noAccounts') }}</p>
        <p v-if="!lockedOAuth" id="intelligence-oauth-hint" class="text-xs leading-5 text-gray-500">{{ t('intelligenceMonitor.oauth.hint') }}</p><p v-if="accountError || accountSelectionError" role="alert" class="text-xs text-rose-500">{{ accountError || accountSelectionError }}</p>
      </div>
      <div v-else-if="lockedUpstream" data-testid="intelligence-locked-upstream" class="rounded-xl border border-primary-100 bg-primary-50/50 p-4 dark:border-primary-900/50 dark:bg-primary-500/5">
        <div class="mb-3 flex items-center gap-2 text-xs font-medium text-primary-600 dark:text-primary-300"><Icon name="server" size="sm"/>{{ t('intelligenceMonitor.source.upstream') }}</div>
        <div v-if="selectedTarget" class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0 flex-1"><p class="truncate text-xs text-gray-500 dark:text-dark-300">{{ selectedSupplier?.name }}</p><p class="mt-1 break-words text-sm font-semibold text-gray-900 dark:text-gray-100">{{ selectedTarget.name }}</p><p class="mt-1 truncate text-xs text-gray-500 dark:text-dark-400">{{ domain(selectedTarget.endpoint) }}</p></div>
          <div class="shrink-0 text-right"><p class="text-[11px] text-gray-500 dark:text-dark-400">{{ t('intelligenceMonitor.rate') }}</p><p class="mt-1 text-sm font-semibold tabular-nums" :class="selectedTarget.balance?.billing?.stale ? 'text-amber-600 dark:text-amber-400' : 'text-primary-600 dark:text-primary-300'">{{ upstreamRate(selectedTarget.id) }}</p><p class="mt-1 text-[10px] text-gray-500 dark:text-dark-400">{{ t('intelligenceMonitor.autoRate') }}</p></div>
        </div>
        <p v-else role="status" class="text-sm text-amber-600 dark:text-amber-400">{{ t('intelligenceMonitor.sourceMissing') }}</p>
      </div>
      <div v-else-if="form.source_type === 'upstream'">
        <label for="intelligence-upstream" class="input-label">{{ t('intelligenceMonitor.form.selectUpstream') }}</label>
        <Select id="intelligence-upstream" :model-value="form.upstream_target_id" :options="upstreamOptions" :searchable="false" :placeholder="t('intelligenceMonitor.form.selectUpstream')" :aria-label="t('intelligenceMonitor.form.selectUpstream')" @update:model-value="selectUpstream">
          <template #selected="{ option }">
            <span v-if="option" class="flex min-w-0 items-center gap-2"><span class="max-w-[35%] truncate text-xs text-gray-500 dark:text-dark-300">{{ option.supplierName }}</span><span class="text-gray-300 dark:text-dark-500">/</span><span class="min-w-0 truncate font-medium">{{ option.groupName }}</span><span class="ml-auto shrink-0 rounded-md bg-primary-50 px-2 py-0.5 text-xs font-semibold text-primary-700 dark:bg-primary-500/10 dark:text-primary-300">{{ option.rate }}</span></span>
            <span v-else>{{ t('intelligenceMonitor.form.selectUpstream') }}</span>
          </template>
          <template #option="{ option, selected }">
            <span v-if="option.kind === 'group'" class="intelligence-supplier-heading -mx-4 -my-2.5 flex min-w-0 flex-1 items-center gap-2.5 border-y border-primary-100/70 bg-primary-50/70 px-4 py-3 normal-case tracking-normal dark:border-primary-900/50 dark:bg-primary-950/40">
              <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-white text-primary-600 shadow-sm dark:bg-primary-900/60 dark:text-primary-300"><Icon name="server" size="sm"/></span><span class="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">{{ option.label }}</span><span v-if="option.website" class="ml-auto max-w-[40%] truncate text-[11px] font-normal text-gray-500 dark:text-dark-400">{{ option.website }}</span>
            </span>
            <span v-else class="intelligence-upstream-option -mx-4 -my-2.5 flex min-w-0 flex-1 items-center gap-3 py-3 pl-7 pr-4" :class="selected && 'bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200'">
              <span aria-hidden="true" class="h-3.5 w-3 shrink-0 rounded-bl border-b border-l border-gray-300 dark:border-dark-500"/><span class="min-w-0 flex-1 truncate font-medium">{{ option.groupName }}</span><span class="shrink-0 rounded-md bg-gray-100 px-2 py-0.5 text-xs font-semibold tabular-nums text-primary-700 dark:bg-dark-700 dark:text-primary-300">{{ option.rate }}</span><Icon v-if="selected" name="check" size="sm" class="shrink-0 text-emerald-600 dark:text-emerald-300"/>
            </span>
          </template>
        </Select>
        <div v-if="selectedTarget" class="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500"><span class="truncate">{{ domain(selectedTarget.endpoint) }}</span><span :class="selectedTarget.balance?.billing?.stale ? 'text-amber-600' : 'text-primary-600'">{{ t('intelligenceMonitor.rate') }} {{ upstreamRate(selectedTarget.id) }} · {{ t('intelligenceMonitor.autoRate') }}</span></div>
      </div>
      <div v-else-if="form.source_type === 'local_group' && !localOnly"><IntelligenceLocalSource v-if="show" ref="localSource" :groups="groups" :groups-loading="groupsLoading" :group-id="form.group_id" :local-key-id="form.local_api_key_id" :saved-key-name="plan?.local_api_key_name" :saved-key-mask="plan?.api_key_masked" :managed-key-ids="managedKeyIds" @select="selectLocalSource"/><p v-if="groupError" role="alert" class="mt-1 text-xs text-rose-500">{{ groupError }}</p></div>
      <template v-else-if="form.source_type === 'external'">
        <div class="grid gap-4 sm:grid-cols-2"><div><label for="intelligence-endpoint" class="input-label">{{ t('intelligenceMonitor.form.endpoint') }}</label><input id="intelligence-endpoint" v-model="form.endpoint" class="input" type="url" placeholder="https://api.example.com" required/></div><div><label for="intelligence-key" class="input-label">{{ t('intelligenceMonitor.form.key') }}</label><input id="intelligence-key" v-model="form.api_key" class="input" type="password" autocomplete="new-password" :required="!plan || plan.source_type !== 'external'" :placeholder="plan?.source_type === 'external' ? t('intelligenceMonitor.form.keepKey') : 'sk-…'"/></div></div>
        <div class="grid gap-3 sm:grid-cols-3"><div><label for="intelligence-supplier-note" class="input-label">{{ t('intelligenceMonitor.form.supplierNote') }}</label><input id="intelligence-supplier-note" v-model="form.supplier_note" class="input" maxlength="200" :placeholder="t('intelligenceMonitor.form.supplierPlaceholder')"/></div><div><label for="intelligence-group-note" class="input-label">{{ t('intelligenceMonitor.form.groupNote') }}</label><input id="intelligence-group-note" v-model="form.group_note" class="input" maxlength="200" :placeholder="t('intelligenceMonitor.form.groupPlaceholder')"/></div><div><label for="intelligence-rate-note" class="input-label">{{ t('intelligenceMonitor.form.rateNote') }}</label><input id="intelligence-rate-note" v-model="form.rate_note" class="input" maxlength="200" :placeholder="t('intelligenceMonitor.form.ratePlaceholder')"/></div></div>
      </template>
      <IntelligencePromptSettings v-if="showPromptSettings" ref="promptSettings" v-model:custom-prompt="form.custom_prompt" v-model:channel-prompts="form.channel_prompts" :group-id="form.group_id" :allow-channels="form.source_type === 'local_group'" :disabled="saving" />
      <div class="grid gap-4" :class="!oauthOnly && 'sm:grid-cols-2'">
        <div v-if="!oauthOnly"><label for="intelligence-api-mode" class="input-label">{{ t('intelligenceMonitor.form.protocol') }}</label><Select id="intelligence-api-mode" v-model="form.api_mode" :options="protocolOptions" :disabled="saving || protocolOptions.length === 1" :searchable="false" :aria-label="t('intelligenceMonitor.form.protocol')"/></div>
        <fieldset><legend class="input-label">{{ t('intelligenceMonitor.form.timeout') }}</legend><div class="grid gap-2" :class="timeoutOptions.length > 3 ? 'grid-cols-2' : 'grid-cols-3'"><button v-for="seconds in timeoutOptions" :key="seconds" type="button" class="duration-choice" :class="form.timeout_seconds === seconds && 'duration-choice-selected'" :data-timeout="seconds" :aria-pressed="form.timeout_seconds === seconds" @click="form.timeout_seconds = seconds">{{ durationLabel(seconds) }}</button></div><p class="mt-2 text-xs leading-5 text-gray-500">{{ t('intelligenceMonitor.form.timeoutHint') }}</p></fieldset>
      </div>
      <div class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
        <div class="flex items-center justify-between gap-4"><div><label for="intelligence-enabled" class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('intelligenceMonitor.form.enabled') }}</label><p class="mt-1 text-xs leading-5 text-gray-500">{{ t('intelligenceMonitor.form.scheduleHint') }}</p></div><Toggle id="intelligence-enabled" v-model="form.enabled"/></div>
        <fieldset v-if="form.enabled && form.pelican_enabled" class="mt-4">
          <legend class="input-label">{{ t('intelligenceMonitor.form.interval') }}</legend>
          <div class="grid grid-cols-3 gap-2">
            <button v-for="seconds in intervals" :key="seconds" type="button" class="duration-choice"
              :class="form.interval_seconds === seconds && 'duration-choice-selected'"
              :data-interval="seconds" :aria-pressed="form.interval_seconds === seconds"
              @click="form.interval_seconds = seconds">{{ durationLabel(seconds) }}</button>
          </div>
          <p v-if="plan && !intervals.includes(form.interval_seconds)" class="mt-2 text-xs text-gray-500" data-testid="legacy-interval">
            {{ t('intelligenceMonitor.form.legacyInterval', { interval: durationLabel(form.interval_seconds) }) }}
          </p>
        </fieldset>
        <fieldset v-if="form.enabled && form.fingerprint_enabled" class="mt-4">
          <legend class="input-label">{{ t('intelligenceMonitor.fingerprint.interval') }}</legend>
          <div class="grid grid-cols-2 gap-2 min-[420px]:grid-cols-4">
            <button v-for="seconds in fingerprintIntervals" :key="seconds" type="button" class="duration-choice"
              :class="form.fingerprint_interval_seconds === seconds && 'duration-choice-selected'"
              :data-fingerprint-interval="seconds" :aria-pressed="form.fingerprint_interval_seconds === seconds"
              @click="form.fingerprint_interval_seconds = seconds">{{ durationLabel(seconds) }}</button>
          </div>
          <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('intelligenceMonitor.fingerprint.intervalHint') }}</p>
        </fieldset>
      </div>
      <div><label for="intelligence-notes" class="input-label">{{ t('intelligenceMonitor.notes') }}</label><textarea id="intelligence-notes" v-model="form.notes" class="input min-h-[76px]" maxlength="2000" :placeholder="t('intelligenceMonitor.form.notesPlaceholder')"/></div>
      <details v-if="form.pelican_enabled && form.source_type === 'openai_oauth'" class="rounded-lg bg-gray-50 p-3 dark:bg-dark-900/50"><summary class="cursor-pointer text-xs font-medium text-gray-500">{{ t('intelligenceMonitor.prompt') }}</summary><p class="mt-2 text-xs leading-6 text-gray-600 dark:text-dark-300">{{ PELICAN_PROMPT }}</p></details>
      <p v-if="batchNotice" role="status" class="rounded-lg bg-emerald-50 p-3 text-xs text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300">{{ batchNotice }}</p>
      <p v-if="error" role="alert" class="whitespace-pre-line rounded-lg bg-rose-50 p-3 text-sm text-rose-600 dark:bg-rose-500/10 dark:text-rose-400">{{ error }}</p>
    </form>
    <template #footer><div class="flex justify-end gap-3"><button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button><button type="submit" form="intelligence-plan-form" class="btn btn-primary" :disabled="saving || !hasCheck || Boolean(duplicateSource) || (batchLocal && !pendingModels.length) || (oauthOnly && (accountsLoading || !accountsReady || (lockedOAuth && Boolean(accountSelectionError))))">{{ saving ? t('intelligenceMonitor.form.saving') : batchLocal && pendingModels.length ? t('intelligenceMonitor.local.saveModels', { count: pendingModels.length }) : t('intelligenceMonitor.form.save') }}</button></div></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { intelligenceMonitorAPI, PELICAN_MODEL, PELICAN_PROMPT, type IntelligencePlan, type IntelligencePlanInput, type IntelligenceSource } from '@/api/admin/intelligenceMonitor'
import { DEFAULT_CLAUDE_PELICAN_MODEL, DEFAULT_PELICAN_REASONING_EFFORT, PELICAN_REASONING_EFFORTS, PELICAN_MODELS, claudePelicanOptions, isClaudePelicanModel, isOpenAIPelicanModel, pelicanModelLabel, supportsPelicanProtocol } from '@/utils/pelicanModels'
import type { UpstreamOverview } from '@/api/admin/upstreamCenter'
import { getAll } from '@/api/admin/groups'
import type { AdminGroup, AccountListItem } from '@/types'
import { getById as getAccount, list as listAccounts } from '@/api/admin/accounts'
import { extractApiErrorCode, extractApiErrorMessage, extractApiErrorMetadata } from '@/utils/apiError'
import { isValidUpstreamEndpoint, upstreamEndpointErrorKey } from './upstreamEndpoint'
import { intelligenceRateLabel } from './intelligencePreview'
import { domain } from './format'
import IntelligenceLocalSource from './IntelligenceLocalSource.vue'
import IntelligencePromptSettings from './IntelligencePromptSettings.vue'
const props = defineProps<{ show: boolean; plan: IntelligencePlan | null; overview: UpstreamOverview | null; oauthOnly?: boolean; oauthAccountId?: number; localOnly?: boolean; initialLocalGroupId?: number | null; managedKeyIds?: number[]; monitoredAccountIds?: number[]; monitoredPlans?: IntelligencePlan[]; initialModel?: string; upstreamTargetId?: number }>()
const emit = defineEmits<{ close: []; saved: [plan?: IntelligencePlan]; batchProgress: [] }>()
const { t } = useI18n()
const lockedUpstream = computed(() => props.upstreamTargetId !== undefined)
const oauthOnly = computed(() => Boolean(props.oauthOnly && !lockedUpstream.value))
const lockedOAuth = computed(() => oauthOnly.value && props.oauthAccountId !== undefined)
const localOnly = computed(() => Boolean(props.localOnly && !lockedUpstream.value && !oauthOnly.value))
const batchLocal = computed(() => localOnly.value && !props.plan)
const localSource = ref<InstanceType<typeof IntelligenceLocalSource> | null>(null)
const promptSettings = ref<InstanceType<typeof IntelligencePromptSettings> | null>(null)
const fingerprintIntervals = [180, 300, 600, 900]
const sources = computed<{value:IntelligenceSource;icon:'server'|'link'|'grid'}[]>(() => [{ value:'upstream',icon:'server' }, ...(props.plan?.source_type === 'local_group' ? [{ value:'local_group' as const,icon:'grid' as const }] : []),{ value:'external',icon:'link' }])
const defaultInterval = 20 * 60
const intervals = [5 * 60, 10 * 60, defaultInterval]
const timeoutOptions = computed(() => {
  const presets = [300, 600, 900]
  const saved = props.plan?.timeout_seconds
  return saved !== undefined && Number.isInteger(saved) && saved >= 180 && saved <= 900 && !presets.includes(saved)
    ? [...presets, saved].sort((a, b) => a - b)
    : presets
})
const openAIModelOptions = PELICAN_MODELS.map(option => ({ ...option }))
const effortOptions = PELICAN_REASONING_EFFORTS.map(value => ({ value, label: value }))
const messagesOption = { value: 'messages', label: 'Anthropic Messages' }
const openAIProtocolOptions = [{ value: 'responses', label: 'Responses' }, { value: 'chat_completions', label: 'Chat Completions' }]
const defaults = (): IntelligencePlanInput & { model: string; pelican_enabled: boolean; fingerprint_enabled: boolean; interval_seconds: number; fingerprint_interval_seconds: number } => ({
  name: '', model: props.initialModel || PELICAN_MODEL,
  source_type: oauthOnly.value ? 'openai_oauth' : localOnly.value ? 'local_group' : 'upstream',
  account_id: null, endpoint: '', api_key: '', upstream_target_id: null, group_id: null, local_api_key_id: null,
  supplier_note: '', group_note: '', rate_note: '', notes: '', custom_prompt: '', channel_prompts: [], api_mode: 'responses',
  enabled: true, pelican_enabled: true, fingerprint_enabled: false,
  fingerprint_interval_seconds: 180, interval_seconds: defaultInterval, timeout_seconds: 600,
})
const form = reactive(defaults()), groups = ref<AdminGroup[]>([]), saving = ref(false), error = ref(''), groupError = ref(''), groupsLoading = ref(false)
const hasCheck = computed(() => form.pelican_enabled || form.fingerprint_enabled)
const showPromptSettings = computed(() => form.pelican_enabled && form.source_type !== 'openai_oauth')
const localSelection = ref<string[]>([])
const confirmedModels = ref<string[]>([])
const batchNotice = ref('')
const occupiedLocalModels = computed(() => new Set([
  ...(props.monitoredPlans || []).filter(plan => plan.source_type === 'local_group' && plan.group_id === form.group_id).map(plan => plan.model || PELICAN_MODEL),
  ...confirmedModels.value,
]))
const pendingModels = computed(() => localSelection.value.filter(model => !occupiedLocalModels.value.has(model)))
function chooseInitialModels() {
  const available = openAIModelOptions.filter(option => !occupiedLocalModels.value.has(option.value))
  const kept = localSelection.value.filter(model => available.some(option => option.value === model))
  localSelection.value = kept.length ? kept : available.length ? [available[0]!.value] : []
}
const eligibleSuppliers = computed(() => (props.overview?.suppliers || []).map(supplier => ({ ...supplier, targets: supplier.targets.filter(target => supportsPelicanProtocol(target.provider)) })).filter(supplier => supplier.targets.length))
// Account monitoring can reuse an existing independent target without moving it.
const eligibleTargets = computed(() => [...eligibleSuppliers.value.flatMap(supplier => supplier.targets), ...(props.overview?.monitors || []).filter(target => supportsPelicanProtocol(target.provider))])
const selectedTarget = computed(() => eligibleTargets.value.find(target => target.id === form.upstream_target_id))
const anthropic = computed(() => {
  if (oauthOnly.value || localOnly.value) return false
  if (form.source_type === 'upstream' && selectedTarget.value) return selectedTarget.value.provider === 'anthropic'
  return (form.source_type === 'external' || form.source_type === 'upstream') && form.api_mode === 'messages'
})
const modelOptions = computed(() => anthropic.value
  ? claudePelicanOptions(form.source_type === 'upstream' ? selectedTarget.value?.models : undefined)
  : openAIModelOptions)
const protocolOptions = computed(() => {
  if (form.source_type === 'external') return [...openAIProtocolOptions, messagesOption]
  return anthropic.value ? [messagesOption] : openAIProtocolOptions
})
function syncModelProtocol() {
  if (anthropic.value) {
    form.api_mode = 'messages'
    if (!isClaudePelicanModel(form.model)) form.model = DEFAULT_CLAUDE_PELICAN_MODEL
  } else {
    if (form.api_mode === 'messages') form.api_mode = 'responses'
    if (!isOpenAIPelicanModel(form.model)) form.model = PELICAN_MODEL
  }
}
watch([() => form.source_type, () => selectedTarget.value?.provider, () => form.api_mode], syncModelProtocol)
const selectedSupplier = computed(() => eligibleSuppliers.value.find(supplier => supplier.targets.some(target => target.id === form.upstream_target_id)))
function upstreamRate(id:number) { const billing = eligibleTargets.value.find(target=>target.id===id)?.balance?.billing; return intelligenceRateLabel(billing as unknown as Record<string,unknown>) || t('intelligenceMonitor.rateUnknown') }
const upstreamOptions = computed<SelectOption[]>(() => eligibleSuppliers.value.flatMap(supplier => [
  { value: `supplier-${supplier.id}`, label: supplier.name, kind: 'group', disabled: true, website: supplier.website ? domain(supplier.website) : '' },
  ...supplier.targets.map(target => ({ value: target.id, label: `${target.name} · ${upstreamRate(target.id)}`, groupName: target.name, supplierName: supplier.name, rate: upstreamRate(target.id) }))
]))
function selectUpstream(value: string | number | boolean | null) {
  const target = eligibleSuppliers.value.flatMap(supplier => supplier.targets).find(item => item.id === value)
  if (!target || target.id === form.upstream_target_id) return
  form.upstream_target_id = target.id
  form.name = target.name
  error.value = ''
}
function selectLocalSource(value: { groupId: number | null; keyId: number | null; name?: string }) {
  const changedGroup = form.group_id !== value.groupId
  form.group_id = value.groupId
  form.local_api_key_id = value.keyId
  if (changedGroup) {
    form.channel_prompts = []
    confirmedModels.value = []
    batchNotice.value = ''
    if (batchLocal.value) chooseInitialModels()
  }
  if (value.name && (changedGroup || !form.name.trim())) form.name = value.name
  error.value = ''
}
function durationLabel(seconds: number) {
  return seconds % 3600 === 0 ? t('intelligenceMonitor.hours', { count: seconds / 3600 })
    : seconds % 60 === 0 ? t('intelligenceMonitor.minutes', { count: seconds / 60 })
      : t('intelligenceMonitor.seconds', { count: seconds })
}
const oauthAccounts = ref<AccountListItem[]>([]), accountsLoading = ref(false), accountsReady = ref(false), accountError = ref(''), accountSelectionError = ref('')
const sameModelPlans = computed(() => (props.monitoredPlans || []).filter(plan => plan.id !== props.plan?.id && (plan.model || PELICAN_MODEL) === form.model))
const monitoredAccounts = computed(() => {
  const occupied = new Set(props.monitoredPlans !== undefined
    ? sameModelPlans.value.filter(plan => plan.source_type === 'openai_oauth').flatMap(plan => plan.account_id ? [plan.account_id] : [])
    : (props.monitoredAccountIds || []).filter(id => id !== props.plan?.account_id))
  // Legacy duplicate plans can still update their settings without changing bindings.
  if (props.plan?.source_type === 'openai_oauth' && (props.plan.model || PELICAN_MODEL) === form.model && props.plan.account_id) occupied.delete(props.plan.account_id)
  return occupied
})
const duplicateSource = computed(() => {
  if (batchLocal.value) return ''
  const saved = props.plan
  if (saved?.source_type === form.source_type && (saved.model || PELICAN_MODEL) === form.model) {
    if (form.source_type === 'upstream' && saved.upstream_target_id === form.upstream_target_id) return ''
    if (form.source_type === 'local_group' && saved.group_id === form.group_id) return ''
  }
  if (form.source_type === 'openai_oauth' && form.account_id && monitoredAccounts.value.has(form.account_id)) return 'intelligenceMonitor.oauth.alreadyAdded'
  if (form.source_type === 'upstream' && form.upstream_target_id && sameModelPlans.value.some(plan => plan.source_type === 'upstream' && plan.upstream_target_id === form.upstream_target_id)) return 'intelligenceMonitor.groupMonitor.alreadyExists'
  if (form.source_type === 'local_group' && form.group_id && sameModelPlans.value.some(plan => plan.source_type === 'local_group' && plan.group_id === form.group_id)) return 'intelligenceMonitor.local.alreadyAdded'
  return ''
})
const availableAccounts = computed(() => oauthAccounts.value.filter(account => !monitoredAccounts.value.has(account.id)))
const accountOptions = computed(() => availableAccounts.value.map(account => ({ value: account.id, label: account.name })))
const selectedAccount = computed(() => availableAccounts.value.find(account => account.id === form.account_id))
const lockedAccount = computed(() => oauthAccounts.value.find(account => account.id === props.oauthAccountId))
watch(monitoredAccounts, occupied => {
  if (!props.show || !oauthOnly.value || !form.account_id) return
  if (lockedOAuth.value) {
    accountSelectionError.value = occupied.has(form.account_id) ? t('intelligenceMonitor.oauth.alreadyAdded') : !lockedAccount.value || !eligibleAccount(lockedAccount.value) ? t('intelligenceMonitor.oauth.unavailable') : ''
    return
  }
  if (!occupied.has(form.account_id)) return
  form.account_id = null
  form.name = ''
  accountSelectionError.value = t('intelligenceMonitor.oauth.alreadyAdded')
})
let accountController: AbortController | undefined
function eligibleAccount(account: AccountListItem): boolean {
  const now = Date.now()
  return account.platform === 'openai' && account.type === 'oauth' && account.status === 'active' && account.schedulable === true
    && account.parent_account_id == null && account.extra?.synthetic_ui_test !== true
    && ![account.rate_limit_reset_at, account.temp_unschedulable_until, account.overload_until].some(value => value && new Date(value).getTime() > now)
    && !(account.auto_pause_on_expired && account.expires_at != null && account.expires_at * 1000 <= now)
}
function selectAccount(value: string | number | boolean | null) {
  if (lockedOAuth.value) return
  const account = availableAccounts.value.find(item => item.id === value && eligibleAccount(item))
  form.account_id = account?.id ?? null
  form.name = account?.name ?? ''
  accountSelectionError.value = account ? '' : t('intelligenceMonitor.oauth.unavailable')
  error.value = ''
}
async function loadAccounts() {
  accountController?.abort()
  const current = new AbortController(); accountController = current; accountsLoading.value = true; accountsReady.value = false; accountError.value = ''
  try {
    if (lockedOAuth.value) {
      const id = props.oauthAccountId!
      if (!Number.isSafeInteger(id) || id <= 0) {
        oauthAccounts.value = []; accountsReady.value = true; accountSelectionError.value = t('intelligenceMonitor.oauth.unavailable')
        return
      }
      const account = await getAccount(id)
      if (current.signal.aborted) return
      oauthAccounts.value = account.id === id ? [account] : []
      accountsReady.value = true
      form.name = lockedAccount.value?.name || ''
      accountSelectionError.value = monitoredAccounts.value.has(id)
        ? t('intelligenceMonitor.oauth.alreadyAdded')
        : !lockedAccount.value || !eligibleAccount(lockedAccount.value) ? t('intelligenceMonitor.oauth.unavailable') : ''
      return
    }
    const accounts = new Map<number, AccountListItem>()
    let page = 1
    while (!current.signal.aborted) {
      const result = await listAccounts(page, 100, { platform: 'openai', type: 'oauth', status: 'active', lite: '1' }, { signal: current.signal })
      if (current.signal.aborted) return
      for (const account of result.items) accounts.set(account.id, account)
      const pages = result.pages || Math.ceil(result.total / (result.page_size || 100))
      if (page >= pages) break
      if (!result.items.length) throw new Error('Incomplete account list')
      page++
    }
    if (current.signal.aborted) return
    oauthAccounts.value = [...accounts.values()].filter(eligibleAccount)
    accountsReady.value = true
    if (form.account_id) {
      const account = availableAccounts.value.find(item => item.id === form.account_id)
      if (account) { form.name = account.name; accountSelectionError.value = '' }
      else { form.account_id = null; form.name = ''; accountSelectionError.value = t('intelligenceMonitor.oauth.unavailable') }
    }
  } catch { if (!current.signal.aborted) { oauthAccounts.value = []; accountError.value = t('intelligenceMonitor.oauth.loadFailed') } }
  finally { if (!current.signal.aborted) accountsLoading.value = false }
}
let generation = 0
function cancelLoading() { generation++; accountController?.abort(); accountsLoading.value = false; groupsLoading.value = false }
function close() { if (!saving.value) { cancelLoading(); emit('close') } }
watch([() => props.show, () => props.upstreamTargetId, () => props.plan?.id, () => props.initialLocalGroupId, () => props.localOnly, () => props.oauthOnly, () => props.oauthAccountId], async ([show]) => {
  cancelLoading()
  if (!show) return
  const current = generation
  Object.assign(form, defaults(), props.plan ? { ...props.plan, api_key:'' } : {})
  form.model = props.plan?.model || form.model || PELICAN_MODEL
  form.reasoning_effort = props.plan?.reasoning_effort || DEFAULT_PELICAN_REASONING_EFFORT
  form.pelican_enabled = props.plan?.pelican_enabled ?? true
  form.fingerprint_enabled = Boolean(props.plan?.fingerprint_enabled)
  form.fingerprint_interval_seconds = fingerprintIntervals.includes(props.plan?.fingerprint_interval_seconds ?? 180) ? props.plan?.fingerprint_interval_seconds ?? 180 : 180
  // Existing managed keys remain automatic; explicit administrator keys retain their binding.
  form.local_api_key_id = props.plan?.local_api_key_managed ? null : props.plan?.local_api_key_id ?? null
  if (localOnly.value) { form.source_type = 'local_group'; form.account_id = null; form.upstream_target_id = null }
  confirmedModels.value = []
  batchNotice.value = ''
  localSelection.value = [form.model]
  if (batchLocal.value) {
    form.group_id = props.initialLocalGroupId ?? null
    chooseInitialModels()
  }
  if (lockedOAuth.value) { form.source_type = 'openai_oauth'; form.account_id = props.oauthAccountId; form.upstream_target_id = null; form.group_id = null; form.local_api_key_id = null }
  if (lockedUpstream.value) {
    form.source_type = 'upstream'
    form.upstream_target_id = props.upstreamTargetId
    form.account_id = null
    form.group_id = null
    if (!props.plan) form.name = selectedTarget.value?.name || ''
  }
  syncModelProtocol()
  error.value = ''; groupError.value = ''; accountError.value = ''; accountSelectionError.value = ''
  oauthAccounts.value = []; accountsReady.value = false; groups.value = []
  if (lockedUpstream.value) return
  if (oauthOnly.value) { await loadAccounts(); return }
  groupsLoading.value = true
  try {
    const result = await getAll()
    if (current !== generation) return
    groups.value = result.filter(group => ['openai','composite'].includes(group.platform))
    if (batchLocal.value && props.initialLocalGroupId && !form.name.trim()) {
      form.name = groups.value.find(group => group.id === props.initialLocalGroupId)?.name || ''
    }
  }
  catch { if (current === generation) groupError.value = t('intelligenceMonitor.form.loadGroupsFailed') }
  finally { if (current === generation) groupsLoading.value = false }
}, { immediate: true })
async function save() {
  if (saving.value || !hasCheck.value) return
  error.value = ''
  if (duplicateSource.value || (batchLocal.value && !pendingModels.value.length)) return
  if (lockedUpstream.value) {
    form.source_type = 'upstream'
    form.upstream_target_id = props.upstreamTargetId
    if (!selectedTarget.value) { error.value = t('intelligenceMonitor.sourceMissing'); return }
  }
  if (anthropic.value ? !isClaudePelicanModel(form.model) : !isOpenAIPelicanModel(form.model)) {
    error.value = t(anthropic.value ? 'intelligenceMonitor.form.validClaudeModel' : 'intelligenceMonitor.form.validModel')
    return
  }
  if (oauthOnly.value && (accountsLoading.value || !accountsReady.value)) return
  if (lockedOAuth.value) {
    form.source_type = 'openai_oauth'
    form.account_id = props.oauthAccountId
    if (props.plan && (props.plan.source_type !== 'openai_oauth' || props.plan.account_id !== props.oauthAccountId)) { error.value = t('intelligenceMonitor.sourceMissing'); return }
    if (accountSelectionError.value) return
  }
  if (localOnly.value) form.source_type = 'local_group'
  if (form.source_type === 'local_group' && !localSource.value?.validate()) return
  if (showPromptSettings.value && !promptSettings.value?.validate()) return
  if (!oauthOnly.value && !form.name.trim()) { error.value=t('intelligenceMonitor.form.requiredName'); return }
  if ((oauthOnly.value && !form.account_id) || (form.source_type==='upstream' && !form.upstream_target_id) || (form.source_type==='local_group' && !form.group_id)) { error.value=t('intelligenceMonitor.form.requiredSource'); return }
  if (oauthOnly.value && (!selectedAccount.value || !eligibleAccount(selectedAccount.value))) {
    if (!lockedOAuth.value) { form.account_id = null; form.name = '' }
    accountSelectionError.value = t('intelligenceMonitor.oauth.unavailable')
    return
  }
  if (form.source_type==='external') {
    if (!isValidUpstreamEndpoint(form.endpoint)) { error.value=t('intelligenceMonitor.form.validEndpoint'); return }
    if (!form.api_key?.trim() && (!props.plan || props.plan.source_type !== 'external')) { error.value=t('intelligenceMonitor.form.requiredKey'); return }
  }
  saving.value=true
  const input: IntelligencePlanInput = {
    name: oauthOnly.value ? '' : form.name.trim(), model: form.model, reasoning_effort: form.reasoning_effort,
    source_type: oauthOnly.value ? 'openai_oauth' : form.source_type, account_id: oauthOnly.value ? form.account_id : null,
    endpoint: form.source_type === 'external' ? form.endpoint?.trim() : undefined,
    api_key: form.source_type === 'external' ? form.api_key?.trim() || undefined : undefined,
    upstream_target_id: form.source_type === 'upstream' ? form.upstream_target_id : null,
    group_id: form.source_type === 'local_group' ? form.group_id : null,
    local_api_key_id: form.source_type === 'local_group' ? form.local_api_key_id ?? null : undefined,
    supplier_note: form.supplier_note.trim(), group_note: form.group_note.trim(), rate_note: form.rate_note.trim(), notes: form.notes.trim(),
    api_mode: oauthOnly.value ? 'responses' : form.api_mode, enabled: form.enabled, timeout_seconds: form.timeout_seconds,
    pelican_enabled: form.pelican_enabled, fingerprint_enabled: form.fingerprint_enabled,
    fingerprint_interval_seconds: form.fingerprint_interval_seconds,
  }
  if (form.pelican_enabled) input.interval_seconds = form.interval_seconds
  if (showPromptSettings.value) input.custom_prompt = form.custom_prompt?.trim() || ''
  if (showPromptSettings.value && form.source_type === 'local_group') {
    input.channel_prompts = (form.channel_prompts || []).filter(item => item.prompt.trim()).map(item => ({ account_id: item.account_id, prompt: item.prompt.trim() }))
  }
  try {
    if (batchLocal.value) {
      await saveLocalModels(input)
    } else {
      const saved = props.plan ? await intelligenceMonitorAPI.update(props.plan.id,input) : await intelligenceMonitorAPI.create(input)
      emit('saved', saved)
      emit('close')
    }
  } catch (err) {
    error.value = saveErrorLabel(err)
    const code = extractApiErrorCode(err)
    if (oauthOnly.value && (extractApiErrorMetadata(err)?.field === 'account_id' || code === 'INTELLIGENCE_OAUTH_UNAVAILABLE' || code === 'INTELLIGENCE_OAUTH_COOLING_DOWN')) void loadAccounts()
  } finally { saving.value=false }
}

async function saveLocalModels(input: IntelligencePlanInput) {
  const requested = [...pendingModels.value]
  const confirmed: string[] = []
  const failures: string[] = []
  let last: IntelligencePlan | undefined
  const session = generation
  for (const model of requested) {
    // Closing the tab or changing the source stops any not-yet-submitted writes.
    if (session !== generation) return
    try {
      last = await intelligenceMonitorAPI.create({ ...input, model })
      confirmed.push(model)
    } catch (cause) {
      if (session !== generation) return
      if (extractApiErrorCode(cause) === 'INTELLIGENCE_LOCAL_PLAN_EXISTS') {
        confirmedModels.value = [...confirmedModels.value, model]
      }
      failures.push(requested.length > 1 ? pelicanModelLabel(model) + ' · ' + saveErrorLabel(cause) : saveErrorLabel(cause))
    }
  }
  if (session !== generation) return
  if (!failures.length) {
    emit('saved', last)
    emit('close')
    return
  }
  confirmedModels.value = [...new Set([...confirmedModels.value, ...confirmed])]
  localSelection.value = pendingModels.value
  if (confirmed.length) {
    batchNotice.value = t('intelligenceMonitor.local.modelsSaved', { models: confirmed.map(pelicanModelLabel).join(' · ') })
  }
  error.value = failures.join('\n')
  emit('batchProgress')
}
function saveErrorLabel(err: unknown) {
  const metadata = extractApiErrorMetadata(err)
  const detail = metadata?.detail
  const detailText = typeof detail === 'string' ? detail.trim() : ''
  const code = extractApiErrorCode(err)
  const endpointError = upstreamEndpointErrorKey(err)
  return endpointError ? t(endpointError) : code === 'INTELLIGENCE_OAUTH_PLAN_EXISTS'
    ? t('intelligenceMonitor.oauth.alreadyAdded')
    : code === 'INTELLIGENCE_OAUTH_COOLING_DOWN'
    ? t('intelligenceMonitor.oauth.cooldownHint')
    : code === 'INTELLIGENCE_OAUTH_UNAVAILABLE'
    ? t('intelligenceMonitor.oauth.unavailable')
    : code === 'INTELLIGENCE_UPSTREAM_PLAN_EXISTS'
    ? t('intelligenceMonitor.groupMonitor.alreadyExists')
    : code === 'INTELLIGENCE_LOCAL_PLAN_EXISTS'
    ? t('intelligenceMonitor.local.alreadyAdded')
    : metadata?.field === 'pelican_enabled'
    ? t('intelligenceMonitor.form.checkRequired')
    : metadata?.field === 'reasoning_effort'
    ? t('intelligenceMonitor.form.validEffort')
    : metadata?.field === 'custom_prompt'
    ? t('intelligenceMonitor.promptSettings.invalidPrompt')
    : metadata?.field === 'channel_prompts'
    ? t(detailText.includes('no longer belongs') ? 'intelligenceMonitor.promptSettings.unavailable' : detailText.includes('64000') || detailText.includes('at most 200') ? 'intelligenceMonitor.promptSettings.tooMany' : 'intelligenceMonitor.promptSettings.invalidChannels')
    : /selected account must support.*model without remapping/.test(detailText)
    ? t('intelligenceMonitor.oauth.fixedModelRequired', { model: form.model })
    : detailText === 'the selected OAuth account is disabled, paused, expired, rate limited or cooling down'
      ? t('intelligenceMonitor.oauth.unavailable')
    : detailText || extractApiErrorMessage(err,t('intelligenceMonitor.saveFailed'))
}
onBeforeUnmount(cancelLoading)
</script>
<style scoped>
.check-option { @apply flex items-start justify-between gap-3 rounded-xl border border-gray-200 p-3.5 transition-colors dark:border-dark-700; }
.check-selected { @apply border-primary-300 bg-primary-50/50 dark:border-primary-700 dark:bg-primary-500/10; }
.duration-choice { @apply rounded-lg border border-gray-200 bg-white px-3 py-2.5 text-xs font-medium text-gray-600 transition-colors hover:border-gray-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500/30 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300 dark:hover:border-dark-500; }
.duration-choice-selected { @apply border-emerald-300 bg-emerald-50 text-emerald-800 hover:border-emerald-400 dark:border-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300; }
.oauth-account-selected :deep(.select-trigger) { @apply border-emerald-300 bg-emerald-50 text-emerald-800 hover:border-emerald-400 focus:border-emerald-500 focus:ring-emerald-500/30 dark:border-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-200; }
.oauth-account-selected :deep(.select-trigger-open) { @apply border-emerald-500 ring-emerald-500/30; }
</style>
