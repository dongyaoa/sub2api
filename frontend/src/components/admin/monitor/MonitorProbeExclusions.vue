<template>
  <details
    ref="panel"
    data-testid="monitor-probe-exclusions"
    class="rounded-lg border border-gray-200 p-3 dark:border-dark-700"
    @toggle="loadIfKnown"
  >
    <summary class="cursor-pointer text-sm font-medium text-gray-700 dark:text-gray-300">
      {{ t('admin.channelMonitor.exclusions.title') }}
      <span v-if="rules.length" class="ml-1 text-primary-600 dark:text-primary-400">({{ rules.length }})</span>
    </summary>
    <div class="mt-2 space-y-3 text-xs text-gray-500 dark:text-gray-400">
      <p>{{ t('admin.channelMonitor.exclusions.hint') }}</p>
      <div class="flex items-center justify-between gap-2">
        <span v-if="loading" role="status">{{ t('common.loading') }}</span>
        <span v-else-if="failed" class="text-amber-600">{{ t('admin.channelMonitor.exclusions.failed') }}</span>
        <span v-else-if="group?.group_id" class="break-all font-medium text-gray-800 dark:text-gray-200">
          {{ t('admin.channelMonitor.exclusions.group', { name: group.group_name }) }}
        </span>
        <span v-else-if="group">{{ t('admin.channelMonitor.exclusions.unbound') }}</span>
        <span v-else-if="!apiKey && !monitorId">{{ t('admin.channelMonitor.exclusions.keyHint') }}</span>
        <button
          v-if="apiKey || monitorId"
          type="button"
          class="shrink-0 font-medium text-primary-600 hover:underline disabled:opacity-50 dark:text-primary-400"
          :disabled="loading"
          @click="load"
        >
          {{ group ? t('common.refresh') : t('admin.channelMonitor.exclusions.load') }}
        </button>
      </div>
      <Select
        v-if="options.length"
        :model-value="null"
        :options="options"
        :aria-label="t('admin.channelMonitor.exclusions.add')"
        :placeholder="t('admin.channelMonitor.exclusions.add')"
        @update:model-value="add"
      />
      <p v-else-if="group?.group_id && !group.accounts.length">{{ t('admin.channelMonitor.exclusions.empty') }}</p>
      <div v-for="rule in rules" :key="rule.account_id" class="space-y-2 border-t border-gray-100 pt-2 dark:border-dark-700">
        <div class="flex items-center justify-between gap-2">
          <span class="break-all text-sm font-medium text-gray-800 dark:text-gray-200">
            {{ names.get(rule.account_id) }} #{{ rule.account_id }}
          </span>
          <button type="button" class="shrink-0 text-red-500 hover:underline" @click="rules = rules.filter(r => r !== rule)">
            {{ t('common.remove') }}
          </button>
        </div>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="model in ['', ...availableModels]"
            :key="model"
            type="button"
            :aria-pressed="model ? rule.models.includes(model) : !rule.models.length"
            :disabled="rule.models.length === 1 && rule.models[0] === model"
            class="break-all rounded-md border border-gray-200 px-2 py-1 hover:border-primary-400 aria-pressed:border-primary-500 aria-pressed:bg-primary-50 aria-pressed:text-primary-700 dark:border-dark-600 dark:aria-pressed:bg-primary-500/15 dark:aria-pressed:text-primary-300"
            @click="toggle(rule, model)"
          >
            {{ model || t('admin.channelMonitor.exclusions.all') }}
          </button>
        </div>
        <p v-if="ruleError(rule)" class="text-amber-600 dark:text-amber-400">{{ ruleError(rule) }}</p>
      </div>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { ProbeAccountGroup, ProbeExclusion } from '@/api/admin/channelMonitor'
import Select from '@/components/common/Select.vue'

const props = defineProps<{ monitorId?: number; apiKey: string; pickedKey: boolean; models: string[] }>()
const rules = defineModel<ProbeExclusion[]>({ required: true })
const { t } = useI18n()
const panel = ref<HTMLDetailsElement>()
const group = ref<ProbeAccountGroup>()
const loading = ref(false)
const failed = ref(false)
let request: AbortController | undefined

const availableModels = computed(() => [...new Set(props.models.map(m => m.trim()).filter(Boolean))])
const names = computed(() => new Map(group.value?.accounts.map(a => [a.account_id, a.name])))
const options = computed(() => {
  const used = new Set(rules.value.map(r => r.account_id))
  return (group.value?.accounts ?? [])
    .filter(a => !used.has(a.account_id))
    .map(a => ({ value: a.account_id, label: `${a.name} (#${a.account_id}) · ${a.platform}` }))
})

// 仅自动查询已保存的监控或从「使用我的 Key」选中的本站密钥。手填密钥需主动加载。
function loadIfKnown() {
  if (panel.value?.open && !group.value && !loading.value && (!props.apiKey || props.pickedKey)) void load()
}

watch(() => props.apiKey, () => {
  request?.abort()
  loading.value = false
  failed.value = false
  group.value = undefined
  loadIfKnown()
})
onBeforeUnmount(() => request?.abort())

async function load() {
  if (loading.value || (!props.apiKey && !props.monitorId)) return
  request = new AbortController()
  const { signal } = request
  loading.value = true
  failed.value = false
  try {
    const source = props.apiKey ? { api_key: props.apiKey } : { monitor_id: props.monitorId! }
    const data = await adminAPI.channelMonitor.getProbeAccounts(source, signal)
    if (!signal.aborted) group.value = data
  } catch {
    if (!signal.aborted) failed.value = true
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

function add(id: unknown) {
  if (typeof id === 'number' && options.value.some(o => o.value === id)) {
    rules.value = [...rules.value, { account_id: id, models: [] }]
  }
}

function toggle(rule: ProbeExclusion, model: string) {
  // 只有「全部模型」能主动将范围切换为全部。最后一个指定模型不能直接取消。
  const selected = new Set(rule.models.filter(m => availableModels.value.includes(m)))
  if (!model) selected.clear()
  else if (selected.has(model) && selected.size > 1) selected.delete(model)
  else selected.add(model)
  rules.value = rules.value.map(r => r === rule ? { ...r, models: [...selected] } : r)
}

function ruleError(rule: ProbeExclusion) {
  if (group.value && !names.value.has(rule.account_id)) return t('admin.channelMonitor.exclusions.missing')
  const missing = rule.models.filter(m => !availableModels.value.includes(m))
  if (missing.length) return t('admin.channelMonitor.exclusions.changed', { models: missing.join(', ') })
}

function validate() {
  if (!rules.value.length) return
  const error = props.apiKey && !group.value
    ? t('admin.channelMonitor.exclusions.reload')
    : rules.value.map(ruleError).find(Boolean)
  if (error && panel.value) panel.value.open = true
  return error
}

defineExpose({ validate })
</script>
