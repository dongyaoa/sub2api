package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// 渠道监控聚合层：把 latest + availability 拼成 admin/user 视图所需的 summary / detail。
// 所有方法都遵守"失败仅日志，返回零值"的原则，避免 N+1 查询失败拖垮列表渲染。

// BatchMonitorStatusSummary 批量聚合多个监控的 latest + 7d 可用率（admin/user list 用，消除 N+1）。
// 失败时返回空 map，错误仅日志，不影响列表渲染。
//
// 参数：
//   - ids: 要聚合的 monitor ID 列表
//   - primaryByID: monitor ID -> primary model（用于读 7d 可用率与 latest 状态）
//   - extrasByID: monitor ID -> extra models 列表（用于读 latest 状态填充 ExtraModels）
func (s *ChannelMonitorService) BatchMonitorStatusSummary(
	ctx context.Context,
	ids []int64,
	primaryByID map[int64]string,
	extrasByID map[int64][]string,
) map[int64]MonitorStatusSummary {
	if len(ids) == 0 {
		return map[int64]MonitorStatusSummary{}
	}
	return s.batchSummaries(ctx, ids, primaryByID, extrasByID, s.batchLatest(ctx, ids))
}

func (s *ChannelMonitorService) batchSummaries(
	ctx context.Context,
	ids []int64,
	primaryByID map[int64]string,
	extrasByID map[int64][]string,
	latestMap map[int64][]*ChannelMonitorLatest,
) map[int64]MonitorStatusSummary {
	out := make(map[int64]MonitorStatusSummary, len(ids))
	availMap, err := s.repo.ComputeAvailabilityForMonitors(ctx, ids, monitorAvailability7Days)
	if err != nil {
		slog.Warn("channel_monitor: batch compute availability failed", "error", err)
		availMap = map[int64][]*ChannelMonitorAvailability{}
	}

	for _, id := range ids {
		out[id] = buildStatusSummary(
			indexLatestByModel(latestMap[id]),
			indexAvailabilityByModel(availMap[id]),
			primaryByID[id],
			extrasByID[id],
		)
	}
	return out
}

// ListUserView 用户只读视图：列出所有 enabled 监控的概览。
// 使用批量聚合接口避免 N+1：
//
//	1 次查 monitors；
//	1 次批量 latest（含 ping_latency_ms）；
//	1 次批量 7d availability；
//	1 次批量 timeline（主模型及 Gemini 附加模型各最近 N 条）；
//	仅在新版展示缓存率时批量查询（短期共享）。
func (s *ChannelMonitorService) ListUserView(ctx context.Context) ([]*UserMonitorView, error) {
	views, _, err := s.ListUserViewWithDisplayOrder(ctx)
	return views, err
}

func (s *ChannelMonitorService) listUserView(ctx context.Context, includeCacheRate bool) ([]*UserMonitorView, error) {
	monitors, err := s.repo.ListEnabled(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled monitors: %w", err)
	}
	if len(monitors) == 0 {
		return []*UserMonitorView{}, nil
	}
	s.hydrateMonitorGroupsFromAPIKeys(ctx, monitors)

	ids, primaryByID, extrasByID := collectMonitorIndexes(monitors)
	latestMap := s.batchLatest(ctx, ids)
	summaries := s.batchSummaries(ctx, ids, primaryByID, extrasByID, latestMap)
	timelineMap := s.batchTimeline(ctx, monitors)
	var rates map[int64]float64
	if includeCacheRate {
		rates = s.monitorGroupCacheRates(ctx, monitors)
	}

	views := make([]*UserMonitorView, 0, len(monitors))
	for _, m := range monitors {
		primaryLatest := pickLatest(latestMap[m.ID], m.PrimaryModel)
		history := timelineMap[m.ID]
		view := buildUserViewFromSummary(m, summaries[m.ID], primaryLatest, history[m.PrimaryModel])
		if rate, ok := rates[m.ResolvedGroupID]; ok {
			view.GroupCacheRate = &rate
		}
		if m.Provider == MonitorProviderGemini {
			view.GroupBillingMode = monitorGroupBillingMode(m)
			for i := range view.ExtraModels {
				extra := &view.ExtraModels[i]
				extra.Timeline = buildTimelinePoints(history[extra.Model])
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// Only report a common mode when the group has explicit prices for every
// monitored model. Unmatched channel or built-in prices are not guessed.
func monitorGroupBillingMode(m *ChannelMonitor) string {
	group := &Group{ModelPricing: m.GroupModelPricing}
	var mode BillingMode
	for _, name := range append([]string{m.PrimaryModel}, m.ExtraModels...) {
		pricing := matchGroupModelPricing(group, name)
		if pricing == nil || pricing.BillingMode == "" || !pricing.BillingMode.IsValid() {
			return ""
		}
		if mode != "" && pricing.BillingMode != mode {
			return "mixed"
		}
		mode = pricing.BillingMode
	}
	return string(mode)
}

// The public list refreshes frequently. Reuse just the most recent group set
// and coalesce simultaneous reads, including empty results. New group IDs
// immediately invalidate the snapshot.
func (s *ChannelMonitorService) monitorGroupCacheRates(ctx context.Context, monitors []*ChannelMonitor) map[int64]float64 {
	ids := make([]int64, 0, len(monitors))
	for _, m := range monitors {
		if m.ResolvedGroupID > 0 {
			ids = append(ids, m.ResolvedGroupID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	c := &s.groupCache
	c.Lock()
	defer c.Unlock()
	if time.Now().Before(c.expires) && slices.Equal(ids, c.ids) {
		return c.rates
	}
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	rates, err := s.repo.GroupCacheRates(queryCtx, ids)
	if err != nil {
		if ctx.Err() == nil {
			// Avoid queuing repeated slow queries on every status page request.
			c.ids, c.rates, c.expires = ids, rates, time.Now().Add(10*time.Second)
			slog.Warn("channel_monitor: group cache rates unavailable", "error", err)
		}
		return rates
	}
	c.ids, c.rates, c.expires = ids, rates, time.Now().Add(time.Minute)
	return rates
}

// hydrateMonitorGroupsFromAPIKeys resolves the real group behind locally-issued
// keys in one batch. The repository may already have populated a rate from the
// optional group_name; key resolution wins because it also covers existing
// monitors whose group_name is empty and follows later key rebindings.
func (s *ChannelMonitorService) hydrateMonitorGroupsFromAPIKeys(ctx context.Context, monitors []*ChannelMonitor) {
	if s == nil || s.encryptor == nil || s.apiKeyGroupResolver == nil {
		return
	}
	monitorsByKey := make(map[string][]*ChannelMonitor, len(monitors))
	keys := make([]string, 0, len(monitors))
	for _, monitor := range monitors {
		s.decryptInPlace(monitor)
		if monitor == nil || monitor.APIKeyDecryptFailed || strings.TrimSpace(monitor.APIKey) == "" {
			continue
		}
		if _, exists := monitorsByKey[monitor.APIKey]; !exists {
			keys = append(keys, monitor.APIKey)
		}
		monitorsByKey[monitor.APIKey] = append(monitorsByKey[monitor.APIKey], monitor)
	}
	if len(keys) == 0 {
		return
	}
	groupsByKey, err := s.apiKeyGroupResolver.ResolveByKeys(ctx, keys)
	if err != nil {
		slog.Warn("channel_monitor: resolve live groups from api keys failed", "error", err)
		return
	}
	for key, group := range groupsByKey {
		for _, monitor := range monitorsByKey[key] {
			rate := group.RateMultiplier
			monitor.ResolvedGroupID = group.ID
			monitor.GroupModelPricing = group.ModelPricing
			monitor.GroupName = group.Name
			monitor.GroupRateMultiplier = &rate
		}
	}
}

// collectMonitorIndexes 把 monitors 列表按 ID 展开为聚合查询所需的三个索引结构。
func collectMonitorIndexes(monitors []*ChannelMonitor) ([]int64, map[int64]string, map[int64][]string) {
	ids := make([]int64, 0, len(monitors))
	primaryByID := make(map[int64]string, len(monitors))
	extrasByID := make(map[int64][]string, len(monitors))
	for _, m := range monitors {
		ids = append(ids, m.ID)
		primaryByID[m.ID] = m.PrimaryModel
		extrasByID[m.ID] = m.ExtraModels
	}
	return ids, primaryByID, extrasByID
}

// batchLatest 批量取 latest per model，失败仅日志（与现有 BatchMonitorStatusSummary 一致，不阻断列表渲染）。
func (s *ChannelMonitorService) batchLatest(ctx context.Context, ids []int64) map[int64][]*ChannelMonitorLatest {
	latestMap, err := s.repo.ListLatestForMonitorIDs(ctx, ids)
	if err != nil {
		slog.Warn("channel_monitor: batch latest failed", "error", err)
		return map[int64][]*ChannelMonitorLatest{}
	}
	return latestMap
}

func (s *ChannelMonitorService) batchTimeline(ctx context.Context, monitors []*ChannelMonitor) ChannelMonitorTimelines {
	models := make(map[int64][]string, len(monitors))
	for _, m := range monitors {
		models[m.ID] = []string{m.PrimaryModel}
		if m.Provider == MonitorProviderGemini {
			models[m.ID] = append(models[m.ID], m.ExtraModels...)
		}
	}
	timelineMap, err := s.repo.ListRecentHistoryForMonitors(ctx, models, monitorTimelineMaxPoints)
	if err != nil {
		slog.Warn("channel_monitor: user view batch timeline failed", "error", err)
		return nil
	}
	return timelineMap
}

// pickLatest 从 latest 切片中挑出指定 model 对应项，未命中返回 nil。
func pickLatest(rows []*ChannelMonitorLatest, model string) *ChannelMonitorLatest {
	if model == "" {
		return nil
	}
	for _, r := range rows {
		if r.Model == model {
			return r
		}
	}
	return nil
}

// GetUserDetail 用户只读视图：单个监控详情（每个模型 7d/15d/30d 可用率与平均延迟）。
// 不暴露 api_key。
func (s *ChannelMonitorService) GetUserDetail(ctx context.Context, id int64) (*UserMonitorDetail, error) {
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !m.Enabled {
		return nil, ErrChannelMonitorNotFound
	}

	latest, err := s.repo.ListLatestPerModel(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list latest per model: %w", err)
	}
	availMap, err := s.collectAvailabilityWindows(ctx, id)
	if err != nil {
		return nil, err
	}

	models := mergeModelDetails(m, latest, availMap)
	return &UserMonitorDetail{
		ID:        m.ID,
		Name:      m.Name,
		Provider:  m.Provider,
		GroupName: m.GroupName,
		Models:    models,
	}, nil
}

// collectAvailabilityWindows 一次性查询 7/15/30 天三个窗口，按模型组织。
func (s *ChannelMonitorService) collectAvailabilityWindows(ctx context.Context, monitorID int64) (map[int]map[string]*ChannelMonitorAvailability, error) {
	out := make(map[int]map[string]*ChannelMonitorAvailability, 3)
	windows := []int{monitorAvailability7Days, monitorAvailability15Days, monitorAvailability30Days}
	for _, w := range windows {
		rows, err := s.repo.ComputeAvailability(ctx, monitorID, w)
		if err != nil {
			return nil, fmt.Errorf("compute availability %dd: %w", w, err)
		}
		out[w] = indexAvailabilityByModel(rows)
	}
	return out, nil
}

// ---------- 纯函数 helper（无 IO，可在 batch / 单 monitor / detail 路径复用）----------

// indexLatestByModel 把 latest 切片按 model 索引（小工具，避免在 hot path 重复写）。
func indexLatestByModel(rows []*ChannelMonitorLatest) map[string]*ChannelMonitorLatest {
	m := make(map[string]*ChannelMonitorLatest, len(rows))
	for _, r := range rows {
		m[r.Model] = r
	}
	return m
}

// indexAvailabilityByModel 把 availability 切片按 model 索引。
func indexAvailabilityByModel(rows []*ChannelMonitorAvailability) map[string]*ChannelMonitorAvailability {
	m := make(map[string]*ChannelMonitorAvailability, len(rows))
	for _, r := range rows {
		m[r.Model] = r
	}
	return m
}

// buildStatusSummary 由 latest + availability 字典构造 MonitorStatusSummary。
// 不做任何 IO，纯组装，便于在 batch 与单 monitor 路径复用。
func buildStatusSummary(
	latestByModel map[string]*ChannelMonitorLatest,
	availByModel map[string]*ChannelMonitorAvailability,
	primary string,
	extras []string,
) MonitorStatusSummary {
	summary := MonitorStatusSummary{ExtraModels: make([]ExtraModelStatus, 0, len(extras))}
	if primary != "" {
		if l, ok := latestByModel[primary]; ok {
			summary.PrimaryStatus = l.Status
			summary.PrimaryLatencyMs = l.LatencyMs
			// 配额快照只挂主模型行（quota 模式唯一行 / quota_probe 的主行）。
			summary.LatestQuota = l.Quota
		}
		if a, ok := availByModel[primary]; ok {
			summary.Availability7d = a.AvailabilityPct
			summary.Availability7dHasData = a.TotalChecks > 0
		}
	}
	for _, model := range extras {
		entry := ExtraModelStatus{Model: model}
		if a, ok := availByModel[model]; ok && a.TotalChecks > 0 {
			entry.Availability7d = &a.AvailabilityPct
		}
		if l, ok := latestByModel[model]; ok {
			entry.Status = l.Status
			entry.LatencyMs = l.LatencyMs
		}
		summary.ExtraModels = append(summary.ExtraModels, entry)
	}
	return summary
}

// buildUserViewFromSummary 用预聚合好的 MonitorStatusSummary + 主模型 latest + timeline 装填 UserMonitorView（无 IO）。
// primaryLatest 可能为 nil（该监控尚无历史）；timelineEntries 可能为空。
func buildUserViewFromSummary(
	m *ChannelMonitor,
	summary MonitorStatusSummary,
	primaryLatest *ChannelMonitorLatest,
	timelineEntries []*ChannelMonitorHistoryEntry,
) *UserMonitorView {
	view := &UserMonitorView{
		ID:                    m.ID,
		IntervalSeconds:       m.IntervalSeconds,
		JitterSeconds:         m.JitterSeconds,
		Name:                  m.Name,
		Provider:              m.Provider,
		GroupName:             m.GroupName,
		GroupRateMultiplier:   m.GroupRateMultiplier,
		PrimaryModel:          m.PrimaryModel,
		PrimaryStatus:         summary.PrimaryStatus,
		PrimaryLatencyMs:      summary.PrimaryLatencyMs,
		Availability7d:        summary.Availability7d,
		Availability7dHasData: summary.Availability7dHasData,
		ExtraModels:           summary.ExtraModels,
		Timeline:              buildTimelinePoints(timelineEntries),
	}
	if primaryLatest != nil {
		checkedAt := primaryLatest.CheckedAt
		if !checkedAt.IsZero() {
			view.LastCheckedAt = &checkedAt
		}
		view.PrimaryPingLatencyMs = primaryLatest.PingLatencyMs
		view.LatestQuota = primaryLatest.Quota
	}
	return view
}

// buildTimelinePoints 把 history entry 裁剪为 timeline 点（去除 message/ID/Model，减小响应体）。
func buildTimelinePoints(entries []*ChannelMonitorHistoryEntry) []UserMonitorTimelinePoint {
	if len(entries) > monitorTimelineMaxPoints {
		entries = entries[:monitorTimelineMaxPoints]
	}
	out := make([]UserMonitorTimelinePoint, 0, len(entries))
	for _, e := range entries {
		out = append(out, UserMonitorTimelinePoint{
			Status:        e.Status,
			LatencyMs:     e.LatencyMs,
			PingLatencyMs: e.PingLatencyMs,
			CheckedAt:     e.CheckedAt,
		})
	}
	return out
}

// mergeModelDetails 合并 latest + availability 三个窗口为 ModelDetail 列表。
// 复用 indexLatestByModel，避免在多处重复写 build map 逻辑。
func mergeModelDetails(
	m *ChannelMonitor,
	latest []*ChannelMonitorLatest,
	availMap map[int]map[string]*ChannelMonitorAvailability,
) []ModelDetail {
	all := append([]string{m.PrimaryModel}, m.ExtraModels...)
	latestByModel := indexLatestByModel(latest)
	out := make([]ModelDetail, 0, len(all))
	for _, model := range all {
		d := ModelDetail{Model: model}
		if l, ok := latestByModel[model]; ok {
			d.LatestStatus = l.Status
			d.LatestLatencyMs = l.LatencyMs
		}
		if a, ok := availMap[monitorAvailability7Days][model]; ok {
			d.Availability7d = a.AvailabilityPct
			d.Availability7dHasData = a.TotalChecks > 0
			d.AvgLatency7dMs = a.AvgLatencyMs
		}
		if a, ok := availMap[monitorAvailability15Days][model]; ok {
			d.Availability15d = a.AvailabilityPct
			d.Availability15dHasData = a.TotalChecks > 0
		}
		if a, ok := availMap[monitorAvailability30Days][model]; ok {
			d.Availability30d = a.AvailabilityPct
			d.Availability30dHasData = a.TotalChecks > 0
		}
		out = append(out, d)
	}
	return out
}
