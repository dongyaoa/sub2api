package service

import (
	"context"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const ChannelMonitorProbeExclusionsMetadataKey = "sub2api:probe_exclusions"

var ErrChannelMonitorInvalidExclusions = infraerrors.BadRequest(
	"CHANNEL_MONITOR_INVALID_EXCLUSIONS", "check probe exclusions against the local API key group and monitored models",
)

// Models must be explicit: [] means every model, including future additions.
type MonitorProbeExclusion struct {
	AccountID int64    `json:"account_id"`
	Models    []string `json:"models"`
}

type MonitorProbeAccount struct {
	AccountID int64  `json:"account_id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
}

type MonitorProbeGroup struct {
	KeyID     int64                 `json:"-"`
	GroupID   int64                 `json:"group_id"`
	GroupName string                `json:"group_name"`
	Accounts  []MonitorProbeAccount `json:"accounts"`
}

func (s *ChannelMonitorService) ProbeAccounts(ctx context.Context, monitorID int64, key string) (*MonitorProbeGroup, error) {
	if strings.TrimSpace(key) == "" && monitorID > 0 {
		m, err := s.Get(ctx, monitorID)
		if err != nil {
			return nil, err
		}
		if m.APIKeyDecryptFailed {
			return nil, ErrChannelMonitorAPIKeyDecryptFailed
		}
		key = m.APIKey
	}
	if strings.TrimSpace(key) == "" {
		return nil, ErrChannelMonitorMissingAPIKey
	}
	return s.repo.ResolveProbeGroup(ctx, strings.TrimSpace(key))
}

func cloneProbeExclusions(rules []MonitorProbeExclusion) []MonitorProbeExclusion {
	out := slices.Clone(rules)
	for i := range out {
		out[i].Models = slices.Clone(out[i].Models)
	}
	return out
}

// Resolve the actual key binding, never the optional display name or quota account.
func (s *ChannelMonitorService) setProbeExclusions(ctx context.Context, m *ChannelMonitor, rules []MonitorProbeExclusion, plainKey string) error {
	if len(rules) == 0 {
		m.ProbeExclusions, m.ProbeExclusionGroupID, m.ProbeExclusionsInvalid = nil, 0, false
		return nil
	}
	if m.CheckMode == MonitorCheckModeQuota {
		return ErrChannelMonitorInvalidExclusions
	}
	if plainKey == "" {
		var err error
		plainKey, err = s.encryptor.Decrypt(m.APIKey)
		if err != nil {
			return ErrChannelMonitorAPIKeyDecryptFailed
		}
	}
	group, err := s.ProbeAccounts(ctx, 0, plainKey)
	if err != nil {
		return err
	}
	available := group.accountIDs()
	if group.GroupID <= 0 || len(rules) > len(available) {
		return ErrChannelMonitorInvalidExclusions
	}
	rules = cloneProbeExclusions(rules)
	for i, rule := range rules {
		if !available[rule.AccountID] || rule.Models == nil {
			return ErrChannelMonitorInvalidExclusions
		}
		delete(available, rule.AccountID) // reject duplicate accounts
		for _, model := range rule.Models {
			model = strings.TrimSpace(model)
			if model == "" || (model != m.PrimaryModel && !slices.Contains(m.ExtraModels, model)) {
				return ErrChannelMonitorInvalidExclusions
			}
		}
		rules[i].Models = normalizeModels(rule.Models)
	}
	m.ProbeExclusions, m.ProbeExclusionGroupID, m.ProbeExclusionsInvalid = rules, group.GroupID, false
	return nil
}

func (s *ChannelMonitorService) probeGroupForCheck(ctx context.Context, m *ChannelMonitor) (*MonitorProbeGroup, error) {
	if m.ProbeExclusionsInvalid {
		return nil, ErrChannelMonitorInvalidExclusions
	}
	if len(m.ProbeExclusions) == 0 {
		return nil, nil
	}
	group, err := s.ProbeAccounts(ctx, 0, m.APIKey)
	if err != nil {
		return nil, err
	}
	// A moved key must not silently carry filters across groups.
	if group.KeyID <= 0 || group.GroupID != m.ProbeExclusionGroupID {
		return nil, ErrChannelMonitorInvalidExclusions
	}
	return group, nil
}

func (g *MonitorProbeGroup) accountIDs() map[int64]bool {
	ids := make(map[int64]bool, len(g.Accounts))
	for _, account := range g.Accounts {
		ids[account.AccountID] = true
	}
	return ids
}

func (g *MonitorProbeGroup) excludedAccounts(m *ChannelMonitor, model string) []int64 {
	// A replacement body can override the configured model. Gemini uses the URL.
	if m.BodyOverrideMode == MonitorBodyOverrideModeReplace && m.Provider != MonitorProviderGemini {
		if actual := strings.TrimSpace(stringFromAny(m.BodyOverride["model"])); actual != "" {
			model = actual
		}
	}
	members := g.accountIDs()
	var ids []int64
	for _, rule := range m.ProbeExclusions {
		if members[rule.AccountID] && (len(rule.Models) == 0 || slices.Contains(rule.Models, model)) {
			ids = append(ids, rule.AccountID)
		}
	}
	return ids
}
