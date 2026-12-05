//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelModelTimePricingSchedulePreservesConfiguredPeriods(t *testing.T) {
	pricing := &ChannelModelPricing{
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(2e-6),
		TimePricing: &ChannelTimePricing{
			Timezone:     "America/New_York",
			WeekdaysOnly: true,
			Periods: []ChannelTimePricingPeriod{
				{StartTime: "22:00", EndTime: "00:00", Multiplier: 0.5},
				{StartTime: "09:00:01", EndTime: "09:00:02", Multiplier: 1.25},
				{StartTime: "09:00:00", EndTime: "09:00:01", Multiplier: 2},
				{StartTime: "12:00", EndTime: "13:00", Multiplier: 1},
			},
		},
	}

	schedule := ChannelModelTimePricingSchedule(pricing)
	require.Equal(t, &TimePricingSchedule{
		Timezone: "America/New_York", WeekdaysOnly: true,
		Periods: []TimePricingPeriod{
			{StartTime: "09:00:00", EndTime: "09:00:01", Multiplier: 2},
			{StartTime: "09:00:01", EndTime: "09:00:02", Multiplier: 1.25},
			{StartTime: "12:00", EndTime: "13:00", Multiplier: 1},
			{StartTime: "22:00", EndTime: "00:00", Multiplier: 0.5},
		},
	}, schedule)
	require.Equal(t, testPtrFloat64(2e-6), pricing.InputPrice, "base price must remain unadjusted")
	require.Equal(t, "22:00", pricing.TimePricing.Periods[0].StartTime, "source period order must remain unchanged")

	location, err := time.LoadLocation(schedule.Timezone)
	require.NoError(t, err)
	// Both winter and summer use the configured timezone, not the server's offset.
	for _, date := range []time.Time{
		time.Date(2026, time.January, 5, 9, 0, 0, 0, location),
		time.Date(2026, time.July, 6, 9, 0, 0, 0, location),
	} {
		require.Equal(t, schedule.Periods[0].Multiplier, pricing.TimePricing.MultiplierAt(date))
		require.Equal(t, schedule.Periods[1].Multiplier, pricing.TimePricing.MultiplierAt(date.Add(time.Second)))
		require.Equal(t, 1.0, pricing.TimePricing.MultiplierAt(date.Add(2*time.Second)))
		require.Equal(t, 1.0, pricing.TimePricing.MultiplierAt(date.AddDate(0, 0, 5)), "weekends use the base price")
	}
	// Returned periods must not alias the configured channel card.
	schedule.Periods[0].Multiplier = 99
	require.Equal(t, 2.0, pricing.TimePricing.Periods[2].Multiplier)
}

func TestChannelModelTimePricingSchedulePreservesExplicitBaseWindow(t *testing.T) {
	schedule := ChannelModelTimePricingSchedule(&ChannelModelPricing{
		TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
			{StartTime: "09:00", EndTime: "12:00:00", Multiplier: 1},
		}},
	})
	require.Equal(t, &TimePricingSchedule{
		Timezone: "Asia/Shanghai",
		Periods:  []TimePricingPeriod{{StartTime: "09:00", EndTime: "12:00:00", Multiplier: 1}},
	}, schedule)
}

func TestChannelModelTimePricingScheduleOmitsUnsupportedConfigurations(t *testing.T) {
	valid := &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
	}}
	for _, mode := range []BillingMode{"", BillingModeToken} {
		require.NotNil(t, ChannelModelTimePricingSchedule(&ChannelModelPricing{BillingMode: mode, TimePricing: valid}))
	}
	for _, mode := range []BillingMode{BillingModeImage, BillingModePerRequest, BillingModeVideo} {
		require.Nil(t, ChannelModelTimePricingSchedule(&ChannelModelPricing{BillingMode: mode, TimePricing: valid}))
	}
	require.Nil(t, ChannelModelTimePricingSchedule(nil))
	for name, config := range map[string]*ChannelTimePricing{
		"nil":              nil,
		"empty":            {Timezone: "Asia/Shanghai"},
		"invalid timezone": {Timezone: "UTC+8", Periods: valid.Periods},
		"local timezone":   {Timezone: "Local", Periods: valid.Periods},
		"overlapping": {Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
			{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			{StartTime: "11:00", EndTime: "13:00", Multiplier: 3},
		}},
		"unsplit midnight": {Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
			{StartTime: "22:00", EndTime: "02:00", Multiplier: 2},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			require.Nil(t, ChannelModelTimePricingSchedule(&ChannelModelPricing{TimePricing: config}))
		})
	}
}
