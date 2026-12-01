package service

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestHomeOfficialPricingPublishedRates(t *testing.T) {
	svc := NewModelPlazaService(nil, nil, nil, NewBillingService(&config.Config{}, nil), nil)
	at := time.Date(2026, time.November, 30, 23, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		model                string
		input, output, cache float64 // USD per million tokens
		tiered               bool
	}{
		{"gpt-6-astra", 10, 50, 1, true},
		{"gpt-6.1-sol", 2, 10, 0.10, true},
		{"gpt-6.1-terra", 1, 5, 0.05, true},
		{"gpt-6-luna", 0.10, 0.50, 0.01, true},
		{"gpt-5.6-sol", 4, 20, 0.40, true},
		{"claude-opus-5-5", 4, 20, 0.20, false},
		{"claude-sonnet-5-5", 2, 10, 0.10, false},
		{"gemini-4-carbon", 2, 10, 0.10, false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			quote := svc.homeOfficialPricingAt(tc.model, at)
			require.NotNil(t, quote)
			require.InDelta(t, tc.input, *quote.InputPrice*1e6, 1e-10)
			require.InDelta(t, tc.output, *quote.OutputPrice*1e6, 1e-10)
			require.InDelta(t, tc.cache, *quote.CacheReadPrice*1e6, 1e-10)
			require.Nil(t, quote.CacheWritePrice)
			if !tc.tiered {
				require.Empty(t, quote.Intervals)
				return
			}
			require.Len(t, quote.Intervals, 2)
			short, long := quote.Intervals[0], quote.Intervals[1]
			require.Equal(t, 272_000, *short.MaxTokens)
			require.Equal(t, *short.MaxTokens, long.MinTokens)
			require.Nil(t, long.MaxTokens)
			require.Equal(t, quote.InputPrice, short.InputPrice)
			require.InDelta(t, 2*tc.input, *long.InputPrice*1e6, 1e-10)
			require.InDelta(t, 1.5*tc.output, *long.OutputPrice*1e6, 1e-10)
			require.InDelta(t, 2*tc.cache, *long.CacheReadPrice*1e6, 1e-10)
		})
	}
}

func TestHomeOfficialPricingPromotionEnd(t *testing.T) {
	svc := NewModelPlazaService(nil, nil, nil, NewBillingService(&config.Config{}, nil), nil)
	after := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		model                   string
		afterInput, afterOutput float64
		afterCache, beforeInput float64
	}{
		{"gpt-5.6-sol", 5, 30, 0.5, 4},
		{"gemini-4-carbon", 4, 20, 0.2, 2},
	} {
		t.Run(tc.model, func(t *testing.T) {
			quote := svc.homeOfficialPricingAt(tc.model, after)
			require.InDelta(t, tc.afterInput, *quote.InputPrice*1e6, 1e-10)
			require.InDelta(t, tc.afterOutput, *quote.OutputPrice*1e6, 1e-10)
			require.InDelta(t, tc.afterCache, *quote.CacheReadPrice*1e6, 1e-10)
			before := svc.homeOfficialPricingAt(tc.model, after.Add(-time.Nanosecond))
			require.InDelta(t, tc.beforeInput, *before.InputPrice*1e6, 1e-10)
		})
	}
}

func TestHomeOfficialPricingExcludesOperatorAndResellerRates(t *testing.T) {
	catalog := newPricingServiceWithOverride(t, `{
		"gpt-6-astra": {"input_cost_per_token": 1e-6, "output_cost_per_token": 5e-6},
		"private-card": {"input_cost_per_token": 7e-6, "output_cost_per_token": 9e-6}
	}`)
	data, _, err := catalog.buildPricingData([]byte(`{
		"gpt-6-astra": {"litellm_provider": "openai", "input_cost_per_token": 10e-6, "output_cost_per_token": 50e-6},
		"reseller/gpt-6-astra": {"litellm_provider": "reseller", "input_cost_per_token": 8e-6}
	}`))
	require.NoError(t, err)
	catalog.pricingData = data
	billing := NewBillingService(&config.Config{}, catalog)
	svc := NewModelPlazaService(nil, nil, catalog, billing, nil)
	quote := svc.HomeOfficialPricing("gpt-6-astra")
	require.NotNil(t, quote)
	require.Equal(t, 10e-6, *quote.InputPrice)
	require.Equal(t, 50e-6, *quote.OutputPrice)
	charged, err := billing.GetModelPricing("gpt-6-astra")
	require.NoError(t, err)
	require.Equal(t, 1e-6, charged.InputPricePerToken)
	require.Equal(t, 5e-6, charged.OutputPricePerToken)
	require.True(t, billing.HasIdentifiedTokenPricing("private-card"))
	for _, name := range []string{"private-card", "reseller/gpt-6-astra", "gpt-6-astra-private", "claude-fictitious-model"} {
		require.Nil(t, svc.HomeOfficialPricing(name), name)
	}
}

func TestHomeOfficialPricingExplicitZeroAndAbsentRates(t *testing.T) {
	billing := NewBillingService(&config.Config{}, nil)
	billing.fallbackPrices["gpt-6-astra"].CacheReadPricePerToken = 0
	svc := NewModelPlazaService(nil, nil, nil, billing, nil)
	quote := svc.HomeOfficialPricing("gpt-6-astra")
	require.NotNil(t, quote.CacheReadPrice)
	require.Zero(t, *quote.CacheReadPrice)
	require.NotNil(t, quote.Intervals[1].CacheReadPrice)
	require.Zero(t, *quote.Intervals[1].CacheReadPrice)
	require.Nil(t, quote.CacheWritePrice)
	delete(billing.fallbackPrices, "gpt-6-astra")
	require.Nil(t, svc.HomeOfficialPricing("gpt-6-astra"))
}
