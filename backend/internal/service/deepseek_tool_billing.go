package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
)

// DeepSeekToolUsage is measured for a successful tool request. Units are calls
// for search/fetch, pages for OCR, billable characters for TTS and rounded-up
// seconds for ASR.
type DeepSeekToolUsage struct {
	Tool  string
	Units float64
}

type deepSeekToolTariff struct {
	unit           string
	unitsPerCharge float64
	price          float64
}

// These are list prices in USD before the user's or group's rate multiplier.
var deepSeekToolTariffs = map[string]deepSeekToolTariff{
	"search": {unit: "calls", unitsPerCharge: 1, price: 0.005},
	"fetch":  {unit: "calls", unitsPerCharge: 1, price: 0.005},
	"ocr":    {unit: "pages", unitsPerCharge: 1, price: 0.0015},
	"tts":    {unit: "characters", unitsPerCharge: 1e6, price: 300},
	"asr":    {unit: "seconds", unitsPerCharge: 3600, price: 0.78},
}

func (u DeepSeekToolUsage) billingUnits() float64 {
	return u.Units / deepSeekToolTariffs[u.Tool].unitsPerCharge
}

func (u DeepSeekToolUsage) billingTier() string {
	return deepSeekToolTariffs[u.Tool].unit + "=" + strconv.FormatFloat(u.Units, 'g', -1, 64)
}

func (s *BillingService) calculateDeepSeekToolCost(ctx context.Context, resolver *ModelPricingResolver, apiKey *APIKey, usage *DeepSeekToolUsage, multiplier float64) (*CostBreakdown, error) {
	if usage == nil {
		return nil, fmt.Errorf("missing DeepSeek tool usage")
	}
	tariff, ok := deepSeekToolTariffs[usage.Tool]
	if usage.Units == 0 && (usage.Tool == "search" || usage.Tool == "fetch" || usage.Tool == "ocr") {
		// A well-formed but empty result is returned without a tool charge.
		return &CostBreakdown{BillingMode: string(BillingModePerRequest)}, nil
	}
	if !ok || !validCost(usage.Units) || math.Trunc(usage.Units) != usage.Units ||
		((usage.Tool == "search" || usage.Tool == "fetch") && usage.Units != 1) {
		return nil, fmt.Errorf("invalid usage for DeepSeek tool %q: %g", usage.Tool, usage.Units)
	}
	model := "deepseek-tools-" + usage.Tool
	resolved := &ResolvedPricing{Mode: BillingModePerRequest, DefaultPerRequestPrice: tariff.price}
	if apiKey != nil {
		card := matchGroupModelPricing(apiKey.Group, model)
		if (card == nil || card.BillingMode != BillingModePerRequest) && apiKey.GroupID != nil && resolver != nil {
			card = resolver.lookupChannelPricingNormalized(ctx, *apiKey.GroupID, model)
		}
		if card != nil && card.BillingMode == BillingModePerRequest {
			resolved.RequestTiers = card.Intervals
			if card.PerRequestPrice != nil {
				resolved.DefaultPerRequestPrice = *card.PerRequestPrice
			}
		}
	}
	breakdown, err := s.calculatePerRequestCost(resolved, CostInput{
		UsageUnits: usage.billingUnits(), SizeTier: usage.Tool, RateMultiplier: math.Max(0, multiplier),
	})
	if err != nil {
		return nil, err
	}
	if breakdown.TotalCost < 0 || math.IsInf(breakdown.TotalCost, 0) || math.IsNaN(breakdown.TotalCost) ||
		math.IsInf(breakdown.ActualCost, 0) || math.IsNaN(breakdown.ActualCost) {
		return nil, fmt.Errorf("invalid price for DeepSeek tool %q", usage.Tool)
	}
	breakdown.BillingMode = string(BillingModePerRequest)
	return breakdown, nil
}
