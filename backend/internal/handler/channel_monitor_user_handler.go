package handler

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ChannelMonitorUserHandler 渠道监控用户只读 handler。
type ChannelMonitorUserHandler struct {
	monitorService *service.ChannelMonitorService
	settingService *service.SettingService
}

// NewChannelMonitorUserHandler 创建 handler。
// settingService 用于每次请求前读取功能开关；关闭时 List/GetStatus 直接返回空/404。
func NewChannelMonitorUserHandler(
	monitorService *service.ChannelMonitorService,
	settingService *service.SettingService,
) *ChannelMonitorUserHandler {
	return &ChannelMonitorUserHandler{
		monitorService: monitorService,
		settingService: settingService,
	}
}

// featureEnabled 返回当前渠道监控功能是否开启。
// settingService 为 nil（测试场景）视为启用。
func (h *ChannelMonitorUserHandler) featureEnabled(c *gin.Context) bool {
	if h.settingService == nil {
		return true
	}
	runtime := h.settingService.GetChannelMonitorRuntime(c.Request.Context())
	return runtime.Enabled && runtime.Mode == service.ChannelMonitorModeV1
}

// quotaVisible 返回用户端是否展示配额/余额快照（channel_monitor_show_quota，
// fail-closed：未配置/非 "true" 一律视为关闭）。settingService 为 nil 时 fail-closed。
func (h *ChannelMonitorUserHandler) quotaVisible(c *gin.Context) bool {
	if h.settingService == nil {
		return false
	}
	return h.settingService.GetChannelMonitorRuntime(c.Request.Context()).ShowQuota
}

// --- Response ---

type channelMonitorUserListItem struct {
	ID                    int64                             `json:"id"`
	IntervalSeconds       int                               `json:"interval_seconds"`
	JitterSeconds         int                               `json:"jitter_seconds"`
	LastCheckedAt         *time.Time                        `json:"last_checked_at"`
	Name                  string                            `json:"name"`
	Provider              string                            `json:"provider"`
	GroupName             string                            `json:"group_name"`
	GroupRateMultiplier   *float64                          `json:"group_rate_multiplier"`
	GroupCacheRate        *float64                          `json:"group_cache_rate"`
	GroupBillingMode      string                            `json:"group_billing_mode,omitempty"`
	PrimaryModel          string                            `json:"primary_model"`
	PrimaryStatus         string                            `json:"primary_status"`
	PrimaryLatencyMs      *int                              `json:"primary_latency_ms"`
	PrimaryPingLatencyMs  *int                              `json:"primary_ping_latency_ms"`
	Availability7d        float64                           `json:"availability_7d"`
	Availability7dHasData bool                              `json:"availability_7d_has_data"`
	ExtraModels           []channelMonitorUserExtraModel    `json:"extra_models"`
	Timeline              []channelMonitorUserTimelinePoint `json:"timeline"`
	// LatestQuota 主模型最近配额快照；channel_monitor_show_quota=false 时
	// 由 userMonitorViewToItem 的调用方传入 false 剥离（服务端脱敏，非仅前端隐藏）。
	LatestQuota *domain.MonitorQuotaSnapshot `json:"latest_quota,omitempty"`
}

type channelMonitorUserExtraModel struct {
	dto.ChannelMonitorExtraModelStatus
	*channelMonitorModelHistory
}

// 仅 Gemini 附加模型需要独立卡片。没有可用率样本时保留 null，区分 0%。
type channelMonitorModelHistory struct {
	Availability7d *float64                          `json:"availability_7d"`
	Timeline       []channelMonitorUserTimelinePoint `json:"timeline"`
}

// channelMonitorUserTimelinePoint 最近一次检测的 timeline 点。
// 仅用于用户视图 list 响应，admin 视图不使用。
type channelMonitorUserTimelinePoint struct {
	Status        string `json:"status"`
	LatencyMs     *int   `json:"latency_ms"`
	PingLatencyMs *int   `json:"ping_latency_ms"`
	CheckedAt     string `json:"checked_at"`
}

type channelMonitorUserDetailResponse struct {
	ID        int64                         `json:"id"`
	Name      string                        `json:"name"`
	Provider  string                        `json:"provider"`
	GroupName string                        `json:"group_name"`
	Models    []channelMonitorUserModelStat `json:"models"`
}

type channelMonitorUserModelStat struct {
	Model                  string  `json:"model"`
	LatestStatus           string  `json:"latest_status"`
	LatestLatencyMs        *int    `json:"latest_latency_ms"`
	Availability7d         float64 `json:"availability_7d"`
	Availability15d        float64 `json:"availability_15d"`
	Availability30d        float64 `json:"availability_30d"`
	Availability7dHasData  bool    `json:"availability_7d_has_data"`
	Availability15dHasData bool    `json:"availability_15d_has_data"`
	Availability30dHasData bool    `json:"availability_30d_has_data"`
	AvgLatency7dMs         *int    `json:"avg_latency_7d_ms"`
}

func userMonitorTimeline(points []service.UserMonitorTimelinePoint) []channelMonitorUserTimelinePoint {
	timeline := make([]channelMonitorUserTimelinePoint, 0, len(points))
	for _, p := range points {
		timeline = append(timeline, channelMonitorUserTimelinePoint{
			Status:        p.Status,
			LatencyMs:     p.LatencyMs,
			PingLatencyMs: p.PingLatencyMs,
			CheckedAt:     p.CheckedAt.UTC().Format(time.RFC3339),
		})
	}
	return timeline
}

func userMonitorViewToItem(v *service.UserMonitorView, includeQuota bool) channelMonitorUserListItem {
	extras := make([]channelMonitorUserExtraModel, 0, len(v.ExtraModels))
	for _, e := range v.ExtraModels {
		extra := channelMonitorUserExtraModel{ChannelMonitorExtraModelStatus: dto.ChannelMonitorExtraModelStatus{
			Model: e.Model, Status: e.Status, LatencyMs: e.LatencyMs,
		}}
		if v.Provider == service.MonitorProviderGemini {
			extra.channelMonitorModelHistory = &channelMonitorModelHistory{
				Availability7d: e.Availability7d,
				Timeline:       userMonitorTimeline(e.Timeline),
			}
		}
		extras = append(extras, extra)
	}
	item := channelMonitorUserListItem{
		ID:                    v.ID,
		IntervalSeconds:       v.IntervalSeconds,
		JitterSeconds:         v.JitterSeconds,
		LastCheckedAt:         v.LastCheckedAt,
		Name:                  v.Name,
		Provider:              v.Provider,
		GroupName:             v.GroupName,
		GroupRateMultiplier:   v.GroupRateMultiplier,
		GroupCacheRate:        v.GroupCacheRate,
		GroupBillingMode:      v.GroupBillingMode,
		PrimaryModel:          v.PrimaryModel,
		PrimaryStatus:         v.PrimaryStatus,
		PrimaryLatencyMs:      v.PrimaryLatencyMs,
		PrimaryPingLatencyMs:  v.PrimaryPingLatencyMs,
		Availability7d:        v.Availability7d,
		Availability7dHasData: v.Availability7dHasData,
		ExtraModels:           extras,
		Timeline:              userMonitorTimeline(v.Timeline),
	}
	if includeQuota {
		item.LatestQuota = v.LatestQuota
	}
	return item
}

func userMonitorDetailToResponse(d *service.UserMonitorDetail) *channelMonitorUserDetailResponse {
	models := make([]channelMonitorUserModelStat, 0, len(d.Models))
	for _, m := range d.Models {
		models = append(models, channelMonitorUserModelStat{
			Model:                  m.Model,
			LatestStatus:           m.LatestStatus,
			LatestLatencyMs:        m.LatestLatencyMs,
			Availability7d:         m.Availability7d,
			Availability15d:        m.Availability15d,
			Availability30d:        m.Availability30d,
			Availability7dHasData:  m.Availability7dHasData,
			Availability15dHasData: m.Availability15dHasData,
			Availability30dHasData: m.Availability30dHasData,
			AvgLatency7dMs:         m.AvgLatency7dMs,
		})
	}
	return &channelMonitorUserDetailResponse{
		ID:        d.ID,
		Name:      d.Name,
		Provider:  d.Provider,
		GroupName: d.GroupName,
		Models:    models,
	}
}

// --- Handlers ---

// List GET /api/v1/channel-monitors
func (h *ChannelMonitorUserHandler) List(c *gin.Context) {
	if !h.featureEnabled(c) {
		response.Success(c, gin.H{"items": []channelMonitorUserListItem{}, "display_order": service.DefaultChannelMonitorDisplayOrder()})
		return
	}
	views, displayOrder, err := h.monitorService.ListUserViewWithDisplayOrder(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	includeQuota := h.quotaVisible(c)
	items := make([]channelMonitorUserListItem, 0, len(views))
	for _, v := range views {
		items = append(items, userMonitorViewToItem(v, includeQuota))
	}
	response.Success(c, gin.H{"items": items, "display_order": displayOrder})
}

// GetStatus GET /api/v1/channel-monitors/:id/status
func (h *ChannelMonitorUserHandler) GetStatus(c *gin.Context) {
	if !h.featureEnabled(c) {
		response.ErrorFrom(c, service.ErrChannelMonitorNotFound)
		return
	}
	// 复用 admin.ParseChannelMonitorID 保持错误码与日志一致。
	id, ok := admin.ParseChannelMonitorID(c)
	if !ok {
		return
	}
	detail, err := h.monitorService.GetUserDetail(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, userMonitorDetailToResponse(detail))
}
