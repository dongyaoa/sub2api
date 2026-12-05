package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListDeepSeekToolTariffs(t *testing.T) {
	want := []DeepSeekToolTariff{
		{Tool: "search", Endpoint: "/v1/tools/search", Unit: "calls", UnitsPerCharge: 1, Price: 0.005},
		{Tool: "fetch", Endpoint: "/v1/tools/fetch", Unit: "calls", UnitsPerCharge: 1, Price: 0.005},
		{Tool: "ocr", Endpoint: "/v1/tools/ocr", Unit: "pages", UnitsPerCharge: 1, Price: 0.0015},
		{Tool: "tts", Endpoint: "/v1/tools/tts", Unit: "characters", UnitsPerCharge: 1e6, Price: 300},
		{Tool: "asr", Endpoint: "/v1/tools/asr", Unit: "seconds", UnitsPerCharge: 3600, Price: 0.78},
	}
	got := ListDeepSeekToolTariffs()
	require.Equal(t, want, got)
	require.Len(t, got, len(deepSeekToolTariffs), "all built-in tariffs must appear in the catalog")

	got[0].Price = 99
	got[0].Tool = "changed"
	require.Equal(t, want, ListDeepSeekToolTariffs(), "returned catalog must not mutate shared billing defaults")
}

func TestDeepSeekToolTariffCatalogMatchesDefaultBilling(t *testing.T) {
	billing := &BillingService{}
	for _, tariff := range ListDeepSeekToolTariffs() {
		t.Run(tariff.Tool, func(t *testing.T) {
			usage := &DeepSeekToolUsage{Tool: tariff.Tool, Units: tariff.UnitsPerCharge}
			cost, err := billing.calculateDeepSeekToolCost(context.Background(), nil, nil, usage, 1)
			require.NoError(t, err)
			require.InDelta(t, tariff.Price, cost.TotalCost, 1e-12)
			require.InDelta(t, tariff.Price, cost.ActualCost, 1e-12)
			require.Equal(t, string(BillingModePerRequest), cost.BillingMode)

			discounted, err := billing.calculateDeepSeekToolCost(context.Background(), nil, nil, usage, 0.3)
			require.NoError(t, err)
			require.InDelta(t, tariff.Price, discounted.TotalCost, 1e-12)
			require.InDelta(t, tariff.Price*0.3, discounted.ActualCost, 1e-12)
		})
	}
}
