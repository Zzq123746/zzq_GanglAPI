package service

import (
	"strings"
	"time"
)

// HomeOfficialPricing returns the standard public API rates for the models
// featured on the homepage. Only the exact, reviewed entries in the built-in
// table qualify. The runtime billing catalog can include reseller prices and
// operator overrides.
func (s *ModelPlazaService) HomeOfficialPricing(modelName string) *PlazaOfficialPricing {
	return s.homeOfficialPricingAt(modelName, time.Now())
}

func (s *ModelPlazaService) homeOfficialPricingAt(modelName string, at time.Time) *PlazaOfficialPricing {
	if s == nil || s.billingService == nil {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(modelName))
	base := s.billingService.fallbackPrices[name]
	if base == nil {
		return nil
	}
	price := *base
	switch name {
	case "gpt-6-astra", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-luna",
		"claude-opus-5-5", "claude-sonnet-5-5":
		// The input, output and cached-input fields are all published for these models.
	case "gpt-5.6-sol":
		// https://developers.openai.com/api/docs/models/gpt-5.6-sol.md
		price.LongContextInputThreshold = 272_000
		price.LongContextInputMultiplier = 2
		price.LongContextOutputMultiplier = 1.5
		if at.Before(time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)) {
			price.InputPricePerToken = 4e-6
			price.OutputPricePerToken = 20e-6
			price.CacheReadPricePerToken = 0.4e-6
		}
	case "gemini-4-carbon":
		// https://aistudio.google.com/docs/models/gemini-4-carbon#pricing
		// The catalog now contains the regular rates; preserve the historical
		// promotion explicitly instead of depending on the old catalog defaults.
		if at.Before(time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)) {
			price.InputPricePerToken = 2e-6
			price.OutputPricePerToken = 10e-6
			price.CacheReadPricePerToken = 0.1e-6
		}
	default:
		return nil
	}
	quote := &PlazaOfficialPricing{
		InputPrice: &price.InputPricePerToken, OutputPrice: &price.OutputPricePerToken,
		CacheReadPrice: &price.CacheReadPricePerToken,
	}
	if price.LongContextInputThreshold > 0 {
		longInput := price.InputPricePerToken * price.LongContextInputMultiplier
		longOutput := price.OutputPricePerToken * price.LongContextOutputMultiplier
		longCache := price.CacheReadPricePerToken * price.LongContextInputMultiplier
		tiers := []ContextPricingTier{
			{MaxTokens: &price.LongContextInputThreshold, Input: quote.InputPrice, Output: quote.OutputPrice, CacheRead: quote.CacheReadPrice},
			{MinTokens: price.LongContextInputThreshold, Input: &longInput, Output: &longOutput, CacheRead: &longCache},
		}
		applyContextTierLabels(tiers, contextBreakpointPlan{})
		quote.Intervals = plazaIntervalsFromTiers(tiers)
	}
	return quote
}
