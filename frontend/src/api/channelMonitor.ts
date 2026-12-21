/**
 * User-facing Channel Monitor API endpoints
 * Read-only views for end users to inspect channel availability/status.
 */

import { apiClient } from './client'
import type { MonitorQuotaSnapshot, Provider, MonitorStatus } from './admin/channelMonitor'

export type { Provider, MonitorStatus } from './admin/channelMonitor'

export type MonitorDisplayGroup = 'openai' | 'anthropic' | 'other'

export interface MonitorDisplayOrder {
  group_order: MonitorDisplayGroup[]
  monitor_order: number[]
}

export interface UserMonitorExtraModel {
  model: string
  status: MonitorStatus
  latency_ms: number | null
  availability_7d?: number | null
  timeline?: MonitorTimelinePoint[]
}

export interface MonitorTimelinePoint {
  status: MonitorStatus
  latency_ms: number | null
  ping_latency_ms: number | null
  checked_at: string
}

export interface UserMonitorView {
  id: number
  name: string
  provider: Provider
  group_name: string
  /** Current default multiplier of the matching platform/group. */
  group_rate_multiplier?: number | null
  /** Input token share read from cache, in [0, 1]. Sparse groups use 24h instead of 90m. */
  group_cache_rate?: number | null
  group_billing_mode?: 'per_request' | 'token' | 'image' | 'video' | 'mixed'
  primary_model: string
  primary_status: MonitorStatus
  primary_latency_ms: number | null
  primary_ping_latency_ms: number | null
  availability_7d: number
  availability_7d_has_data?: boolean
  extra_models: UserMonitorExtraModel[]
  timeline: MonitorTimelinePoint[]
  interval_seconds?: number
  jitter_seconds?: number
  last_checked_at?: string | null
  /**
   * 主模型最近配额快照。仅当系统开启 channel_monitor_show_quota 时
   * 服务端才会下发（关闭时服务端已剥离，前端 flag 仅作纵深防御）。
   */
  latest_quota?: MonitorQuotaSnapshot | null
}

export interface UserMonitorListResponse {
  items: UserMonitorView[]
  display_order?: MonitorDisplayOrder
}

export interface UserMonitorModelDetail {
  model: string
  latest_status: MonitorStatus
  latest_latency_ms: number | null
  availability_7d: number
  availability_15d: number
  availability_30d: number
  availability_7d_has_data?: boolean
  availability_15d_has_data?: boolean
  availability_30d_has_data?: boolean
  avg_latency_7d_ms: number | null
}

export interface UserMonitorDetail {
  id: number
  name: string
  provider: Provider
  group_name: string
  models: UserMonitorModelDetail[]
}

/**
 * List all monitor views available to the current user.
 */
export async function list(options?: { signal?: AbortSignal }): Promise<UserMonitorListResponse> {
  const { data } = await apiClient.get<UserMonitorListResponse>('/channel-monitors', {
    signal: options?.signal,
  })
  return data
}

/**
 * Get detailed status (multi-window availability + latency) for a single monitor.
 */
export async function status(id: number, options?: { signal?: AbortSignal }): Promise<UserMonitorDetail> {
  const { data } = await apiClient.get<UserMonitorDetail>(`/channel-monitors/${id}/status`, options)
  return data
}

/**
 * Public status-page feed. This endpoint returns the same sanitized monitor
 * view without requiring a user session.
 */
export async function publicList(options?: { signal?: AbortSignal }): Promise<UserMonitorListResponse> {
  const { data } = await apiClient.get<UserMonitorListResponse>('/public/channel-monitors', {
    signal: options?.signal,
  })
  return data
}

export async function publicStatus(id: number): Promise<UserMonitorDetail> {
  const { data } = await apiClient.get<UserMonitorDetail>(`/public/channel-monitors/${id}/status`)
  return data
}

export const channelMonitorUserAPI = {
  list,
  status,
  publicList,
  publicStatus,
}

export default channelMonitorUserAPI
