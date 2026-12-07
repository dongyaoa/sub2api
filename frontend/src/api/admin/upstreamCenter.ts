import { apiClient } from '../client'

export type UpstreamWindow = '24h' | '7d' | '30d'
export type UpstreamStatus = 'operational' | 'degraded' | 'failed' | 'error' | 'unknown'
export type UpstreamProvider = 'openai' | 'anthropic' | 'gemini'
export interface UpstreamAccountCandidate { id: number; name: string; platform: UpstreamProvider; endpoint: string }
export type UpstreamOrderInput =
  | { scope: 'suppliers' | 'monitors'; ids: number[] }
  | { scope: 'groups'; supplier_id: number; ids: number[] }

export interface UpstreamHistoryRecord {
  id: number
  target_id: number
  model: string
  status: UpstreamStatus
  latency_ms: number | null
  ping_latency_ms: number | null
  http_status: number | null
  message: string
  checked_at: string
  cost: number | null
  cost_source: 'unknown' | 'estimated' | 'reported'
}

export interface UpstreamModelStatistics {
  model: string
  status: UpstreamStatus
  availability: number | null
  availability_7d: number | null
  latest_latency_ms: number | null
  avg_latency_ms: number | null
  p95_latency_ms: number | null
  sample_count: number
  success_count: number
  last_checked_at: string | null
  timeline: UpstreamHistoryRecord[]
}

/** Local business requests attributed to one upstream Key group, across models. */
export interface UpstreamCacheStats {
  window_minutes: number
  request_count: number
  reported_count: number
  prompt_tokens: number
  cache_read_tokens: number
  last_reported_at: string | null
  as_of?: string | null
}

export interface UpstreamBalanceSnapshot {
  target_id: number
  wallet_ref: string
  kind: 'wallet' | 'key_quota' | 'subscription' | 'unsupported' | 'unknown'
  balance: number | null
  quota_remaining: number | null
  unlimited_quota?: boolean
  today_used: number | null
  day_used?: number | null
  day_start?: string | null
  day_end?: string | null
  day_synced_at?: string | null
  key_day_cache?: { input_tokens: number; cache_creation_tokens: number; cache_read_tokens: number; observed_at: string } | null
  total_used: number | null
  currency: string
  status: 'ok' | 'error' | 'unsupported' | 'pending'
  synced_at: string | null
  last_attempt_at?: string | null
  currency_source?: 'reported' | 'sub2api_default' | 'newapi_status'
  usage_sync_status?: 'synced' | 'pending' | 'failed'
  error: string
  billing?: UpstreamBillingSnapshot | null
}

export interface UpstreamBillingSnapshot {
  group_id: number | null
  group_name: string | null
  group_rate_multiplier: number | null
  user_rate_multiplier: number | null
  resolved_rate_multiplier: number | null
  effective_rate_multiplier: number | null
  billing_scope: 'token'
  source: 'sub2api_billing' | 'sub2api_usage' | 'newapi_token' | 'newapi_account' | 'newapi_pricing' | 'unknown'
  provider?: 'newapi'
  status: 'ok' | 'error' | 'unsupported' | 'pending'
  stale: boolean
  synced_at: string | null
  last_attempt_at: string | null
  observed_at: string | null
  error: string
}

export interface UpstreamFinanceSummary {
  revenue: number
  business_cost: number | null
  monitor_cost: number | null
  profit: number | null
  request_count: number
  total_tokens: number | null
  unknown_token_requests: number
  account_billed: number
  cost_source: 'reported' | 'unknown' | 'estimated' | 'mixed'
  currency: string
  from: string
  to: string
  remote_used: number | null
  remote_synced_at: string | null
  remote_stale?: boolean
  remote_raw_used?: number | null
  conversion_applied?: boolean
  cost_partial?: boolean
  history_sync_pending?: number
  known_key_count?: number
  missing_key_count?: number
  archived_key_count?: number
  inactive_key_count?: number
  reconciliation_delta: number | null
  unpriced_monitor_count: number
}


export interface UpstreamTargetInput {
  supplier_id: number | null
  name: string
  provider: UpstreamProvider
  api_mode: 'chat_completions' | 'responses' | 'responses_stream'
  endpoint: string
  api_key?: string
  newapi_user_id?: number
  newapi_access_token?: string
  source_account_id?: number
  source_target_id?: number | null
  models: string[]
  enabled: boolean
  interval_seconds: number
  timeout_seconds: number
  degraded_threshold_ms: number
  account_ids: number[]
  wallet_ref: string
  notes: string
}

export interface UpstreamTarget extends Omit<UpstreamTargetInput, 'api_key' | 'source_account_id' | 'newapi_access_token'> {
  id: number
  api_key_masked: string
  newapi_access_token_configured?: boolean
  newapi_credentials_inherited?: boolean
  created_at: string
  updated_at: string
  last_checked_at: string | null
  next_check_at: string | null
  statistics: UpstreamModelStatistics[]
  cache_stats?: UpstreamCacheStats | null
  balance: UpstreamBalanceSnapshot | null
  finance: UpstreamFinanceSummary
}

export interface UpstreamSupplierInput { name: string; website: string; notes: string; recharge_ratio?: number | null; newapi_user_id?: number; newapi_access_token?: string; newapi_api_base?: string }
export interface UpstreamSupplier extends Omit<UpstreamSupplierInput, 'newapi_access_token'> {
  id: number
  created_at: string
  updated_at: string
  targets: UpstreamTarget[]
  finance: UpstreamFinanceSummary
  wallets: UpstreamBalanceSnapshot[]
  newapi_access_token_configured?: boolean
  newapi_legacy_conflict?: boolean
}
export interface UpstreamOverview {
  suppliers: UpstreamSupplier[]
  monitors: UpstreamTarget[]
  summary: UpstreamFinanceSummary
}
export interface AccountUpstreamMonitor {
  account_id: number
  account_name: string
  provider: UpstreamProvider
  pelican_supported: boolean
  target: UpstreamTarget | null
  supplier: UpstreamSupplier | null
}
export interface UpstreamFinanceRow {
  id: number
  created_at: string
  target_id: number
  target_name: string
  supplier_id: number | null
  supplier_name: string
  account_id: number | null
  group_id: number | null
  model: string
  request_id: string
  revenue: number
  business_cost: number | null
  profit: number | null
  billing_type: number
}
export interface UpstreamPage<T> { items: T[]; total: number; page: number; page_size: number }
export interface UpstreamFinancePage extends UpstreamPage<UpstreamFinanceRow> { summary: UpstreamFinanceSummary }
export interface UpstreamPageQuery { page?: number; page_size?: number; from?: string; to?: string }
export interface UpstreamCleanupResult {
  history_deleted: number
  balance_deleted: number
  billing_deleted: number
  has_more: boolean
}
export interface UpstreamStoragePolicyInput {
  enabled: boolean
  history_retention_days: number
  snapshot_retention_days: number
}
export interface UpstreamStoragePolicy extends UpstreamStoragePolicyInput {
  last_cleanup_at: string | null
  last_result: UpstreamCleanupResult | null
}
export type UpstreamArchiveKind = 'supplier' | 'target' | 'intelligence'
export interface UpstreamArchiveItem {
  kind: UpstreamArchiveKind
  id: number
  name: string
  deleted_at: string
  source_type: string
  supplier_name: string
}
export interface UpstreamPurgeInput { kind: UpstreamArchiveKind; id: number; confirm_name: string }
export interface UpstreamPurgeArchivesResult {
  deleted_count: number
  remaining_count: number
  busy_count: number
  has_more: boolean
  next_cursor: string
}
export interface UpstreamRestoreInput { kind: UpstreamArchiveKind; id: number }
export interface UpstreamRestoreResult { suppliers_restored: number; targets_restored: number; bindings_restored: number; plans_restored?: number; requires_configuration?: boolean }
const base = '/admin/upstream-center'

export const upstreamCenterAPI = {
  async supplierAccounts(id: number, query: { page?: number; page_size?: number; search?: string } = {}, signal?: AbortSignal): Promise<UpstreamPage<UpstreamAccountCandidate>> {
    return (await apiClient.get<UpstreamPage<UpstreamAccountCandidate>>(`${base}/suppliers/${id}/accounts`, { params: query, signal })).data
  },
  async accountMonitor(id: number, signal?: AbortSignal): Promise<AccountUpstreamMonitor> {
    return (await apiClient.get<AccountUpstreamMonitor>(`${base}/accounts/${id}/monitor`, { signal })).data
  },
  async ensureAccountMonitor(id: number, signal?: AbortSignal): Promise<AccountUpstreamMonitor> {
    return (await apiClient.post<AccountUpstreamMonitor>(`${base}/accounts/${id}/monitor`, undefined, { signal })).data
  },
  async storage(signal?: AbortSignal): Promise<UpstreamStoragePolicy> {
    return (await apiClient.get<UpstreamStoragePolicy>(`${base}/storage`, { signal })).data
  },
  async updateStorage(input: UpstreamStoragePolicyInput): Promise<UpstreamStoragePolicy> {
    return (await apiClient.put<UpstreamStoragePolicy>(`${base}/storage`, input)).data
  },
  async cleanupStorage(): Promise<UpstreamCleanupResult> {
    return (await apiClient.post<UpstreamCleanupResult>(`${base}/storage/cleanup`, undefined, { timeout: 60000 })).data
  },
  async archives(signal?: AbortSignal): Promise<{ items: UpstreamArchiveItem[]; total: number }> {
    return (await apiClient.get<{ items: UpstreamArchiveItem[]; total: number }>(`${base}/storage/archives`, { signal })).data
  },
  async purge(input: UpstreamPurgeInput): Promise<void> {
    await apiClient.post(`${base}/storage/purge`, input, { timeout: 60000 })
  },
  async purgeArchives(cursor?: string): Promise<UpstreamPurgeArchivesResult> {
    return (await apiClient.post<UpstreamPurgeArchivesResult>(`${base}/storage/purge-archives`, cursor ? { cursor } : {}, { timeout: 60000 })).data
  },
  async restore(input: UpstreamRestoreInput): Promise<UpstreamRestoreResult> {
    return (await apiClient.post<UpstreamRestoreResult>(`${base}/storage/restore`, input, { timeout: 60000 })).data
  },
  async reorder(input: UpstreamOrderInput): Promise<void> {
    await apiClient.put(`${base}/order`, input)
  },
  async overview(window: UpstreamWindow = '24h', signal?: AbortSignal): Promise<UpstreamOverview> {
    return (await apiClient.get<UpstreamOverview>(`${base}/overview`, { params: { window }, signal })).data
  },
  async createSupplier(input: UpstreamSupplierInput): Promise<UpstreamSupplier> {
    return (await apiClient.post<UpstreamSupplier>(`${base}/suppliers`, input)).data
  },
  async updateSupplier(id: number, input: UpstreamSupplierInput): Promise<UpstreamSupplier> {
    return (await apiClient.put<UpstreamSupplier>(`${base}/suppliers/${id}`, input)).data
  },
  async deleteSupplier(id: number): Promise<void> { await apiClient.delete(`${base}/suppliers/${id}`) },
  async createTarget(input: UpstreamTargetInput): Promise<UpstreamTarget> {
    return (await apiClient.post<UpstreamTarget>(`${base}/targets`, input)).data
  },
  async updateTarget(id: number, input: Partial<UpstreamTargetInput>): Promise<UpstreamTarget> {
    return (await apiClient.put<UpstreamTarget>(`${base}/targets/${id}`, input)).data
  },
  async deleteTarget(id: number): Promise<void> { await apiClient.delete(`${base}/targets/${id}`) },
  async run(id: number): Promise<UpstreamHistoryRecord[]> {
    return (await apiClient.post<UpstreamHistoryRecord[]>(`${base}/targets/${id}/run`, undefined, { timeout: 420000 })).data
  },
  async syncBalance(id: number): Promise<UpstreamBalanceSnapshot> {
    return (await apiClient.post<UpstreamBalanceSnapshot>(`${base}/targets/${id}/sync-balance`, undefined, { timeout: 60000 })).data
  },
  async forceSync(id: number): Promise<UpstreamBalanceSnapshot> {
    return (await apiClient.post<UpstreamBalanceSnapshot>(`${base}/targets/${id}/force-sync`, undefined, { timeout: 60000 })).data
  },
  async models(input: { target_id?: number; account_id?: number; source_target_id?: number; provider: UpstreamProvider; endpoint: string; api_key?: string }): Promise<string[]> {
    return (await apiClient.post<{ models: string[] }>(`${base}/models`, input, { timeout: 60000 })).data.models
  },
  async history(id: number, params: UpstreamPageQuery & { model?: string }, signal?: AbortSignal): Promise<UpstreamPage<UpstreamHistoryRecord>> {
    return (await apiClient.get<UpstreamPage<UpstreamHistoryRecord>>(`${base}/targets/${id}/history`, { params, signal })).data
  },
  async finance(params: UpstreamPageQuery & { supplier_id?: number; target_id?: number }, signal?: AbortSignal): Promise<UpstreamFinancePage> {
    return (await apiClient.get<UpstreamFinancePage>(`${base}/finance`, { params, signal })).data
  },
  async financeSummary(params: { supplier_id?: number; target_id?: number }, signal?: AbortSignal): Promise<UpstreamFinanceSummary> {
    return (await apiClient.get<UpstreamFinanceSummary>(`${base}/finance/summary`, { params, signal })).data
  },
}
