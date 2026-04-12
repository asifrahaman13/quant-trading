package execution_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// =============================================================================
// Risk Management Tests
// =============================================================================

// RiskConfig represents risk management configuration
type RiskConfig struct {
	MaxRiskPct       float64 // Maximum risk per trade (e.g., 1.0 = 1%)
	MaxPositionPct   float64 // Maximum position size as % of equity
	MinRRRatio       float64 // Minimum risk-reward ratio
	MaxSLDistancePct float64 // Maximum SL distance percentage
	MaxTPMultiplier  float64 // Maximum TP as multiple of SL
	MaxTPRawPct      float64 // Maximum TP as raw percentage
	SLBufferPct      float64 // Buffer to add to SL
	VPSLBufferPct    float64 // Buffer for VP-based SL
}

// DefaultRiskConfig returns default risk configuration
func DefaultRiskConfig() RiskConfig {
	return RiskConfig{
		MaxRiskPct:       1.0,
		MaxPositionPct:   0.95,
		MinRRRatio:       3.0,
		MaxSLDistancePct: 5.0,
		MaxTPMultiplier:  5.5,
		MaxTPRawPct:      5.5,
		SLBufferPct:      0.002,
		VPSLBufferPct:    0.001,
	}
}

// TradeSetup represents a potential trade
type TradeSetup struct {
	Symbol     string
	Direction  string
	EntryPrice float64
	RawSL      float64
	RawTP      float64
}

// TradeValidationResult represents the result of trade validation
type TradeValidationResult struct {
	Valid           bool
	FinalSL         float64
	FinalTP         float64
	SLDistancePct   float64
	TPDistancePct   float64
	RRRatio         float64
	RejectionReason string
	TPCapped        bool
}

// ValidateTrade validates a trade setup against risk parameters
func ValidateTrade(setup TradeSetup, cfg RiskConfig) TradeValidationResult {
	result := TradeValidationResult{Valid: true}

	isLong := setup.Direction == "long"

	// Calculate SL with buffer
	if isLong {
		result.FinalSL = setup.RawSL * (1 - cfg.SLBufferPct)
	} else {
		result.FinalSL = setup.RawSL * (1 + cfg.SLBufferPct)
	}

	// Calculate SL distance
	if isLong {
		result.SLDistancePct = ((setup.EntryPrice - result.FinalSL) / setup.EntryPrice) * 100
	} else {
		result.SLDistancePct = ((result.FinalSL - setup.EntryPrice) / setup.EntryPrice) * 100
	}

	// Validate SL distance
	if result.SLDistancePct > cfg.MaxSLDistancePct {
		result.Valid = false
		result.RejectionReason = "SL distance exceeds maximum"
		return result
	}

	if result.SLDistancePct <= 0 {
		result.Valid = false
		result.RejectionReason = "Invalid SL distance"
		return result
	}

	// Calculate max TP distance
	slDistance := math.Abs(setup.EntryPrice - result.FinalSL)
	maxTPFromMultiplier := cfg.MaxTPMultiplier * slDistance
	maxTPFromRawPct := setup.EntryPrice * (cfg.MaxTPRawPct / 100.0)
	maxTPDistance := math.Max(maxTPFromMultiplier, maxTPFromRawPct)

	// Calculate raw TP distance
	var rawTPDistance float64
	if isLong {
		rawTPDistance = setup.RawTP - setup.EntryPrice
	} else {
		rawTPDistance = setup.EntryPrice - setup.RawTP
	}

	// Apply TP capping if needed
	if rawTPDistance > maxTPDistance {
		result.TPCapped = true
		if isLong {
			result.FinalTP = setup.EntryPrice + maxTPDistance
		} else {
			result.FinalTP = setup.EntryPrice - maxTPDistance
		}
	} else {
		result.FinalTP = setup.RawTP
	}

	// Calculate final TP distance
	if isLong {
		result.TPDistancePct = ((result.FinalTP - setup.EntryPrice) / setup.EntryPrice) * 100
	} else {
		result.TPDistancePct = ((setup.EntryPrice - result.FinalTP) / setup.EntryPrice) * 100
	}

	// Calculate RR ratio
	tpDistance := math.Abs(result.FinalTP - setup.EntryPrice)
	result.RRRatio = tpDistance / slDistance

	// Validate RR ratio
	if result.RRRatio < cfg.MinRRRatio {
		result.Valid = false
		result.RejectionReason = "RR ratio below minimum"
		return result
	}

	return result
}

// =============================================================================
// SL Buffer Tests
// =============================================================================

func TestRiskManagement_SLBuffer(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("long_sl_buffer_applied_correctly", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      98.0,
			RawTP:      110.0,
		}

		result := ValidateTrade(setup, cfg)

		// SL should be below raw SL by buffer amount
		expectedSL := 98.0 * (1 - cfg.SLBufferPct)
		assert.InDelta(t, expectedSL, result.FinalSL, 0.01)
		assert.Less(t, result.FinalSL, setup.RawSL)
	})

	t.Run("short_sl_buffer_applied_correctly", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "short",
			EntryPrice: 100.0,
			RawSL:      102.0,
			RawTP:      90.0,
		}

		result := ValidateTrade(setup, cfg)

		// SL should be above raw SL by buffer amount
		expectedSL := 102.0 * (1 + cfg.SLBufferPct)
		assert.InDelta(t, expectedSL, result.FinalSL, 0.01)
		assert.Greater(t, result.FinalSL, setup.RawSL)
	})
}

// =============================================================================
// TP Capping Tests
// =============================================================================

func TestRiskManagement_TPCapping(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("tp_not_capped_when_within_limits", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      98.0,
			RawTP:      108.0, // 8% TP - within limits and good RR
		}

		result := ValidateTrade(setup, cfg)

		// With SL buffer, SL becomes 98 * 0.998 = 97.804
		// SL distance = 100 - 97.804 = 2.196
		// Max TP = max(5.5 * 2.196, 5.5) = max(12.078, 5.5) = 12.078
		// TP distance = 8, which is less than 12.078, so not capped
		// RR = 8 / 2.196 = 3.64, which is > 3.0 min RR
		assert.True(t, result.Valid, "Trade should be valid. Rejection reason: %s", result.RejectionReason)
		// TP of 8% is within the max TP limit, so it should not be capped
		assert.False(t, result.TPCapped, "TP of 8%% should not be capped when max is ~12%%")
		assert.Equal(t, setup.RawTP, result.FinalTP)
	})

	t.Run("tp_capped_when_exceeds_multiplier", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      99.0,  // 1% SL
			RawTP:      120.0, // 20% TP - exceeds 5.5x
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		assert.True(t, result.TPCapped)
		assert.Less(t, result.FinalTP, setup.RawTP)

		// Max TP should be max(5.5 * SL_distance, 5.5% of entry)
		// SL distance after buffer = 100 - (99 * 0.998) = 1.198
		// 5.5 * 1.198 = 6.589
		// 5.5% of 100 = 5.5
		// max(6.589, 5.5) = 6.589
		// So TP = 100 + 6.589 = 106.589
		assert.InDelta(t, 106.59, result.FinalTP, 0.5)
	})

	t.Run("tp_uses_raw_pct_when_larger", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      99.9,  // 0.1% SL
			RawTP:      120.0, // 20% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.TPCapped)

		// Max TP should be max(5.5 * 0.1%, 5.5%) = 5.5%
		// Since 5.5% > 0.55%, raw pct wins
		expectedMaxTP := 100.0 + (100.0 * 0.055)
		assert.InDelta(t, expectedMaxTP, result.FinalTP, 0.5)
	})

	t.Run("short_tp_capped_correctly", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "short",
			EntryPrice: 100.0,
			RawSL:      101.0, // 1% SL
			RawTP:      80.0,  // 20% TP - exceeds limits
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.TPCapped)
		assert.Greater(t, result.FinalTP, setup.RawTP)

		// Max TP should be based on SL distance after buffer
		// SL after buffer = 101 * 1.002 = 101.202
		// SL distance = 101.202 - 100 = 1.202
		// 5.5 * 1.202 = 6.611
		// 5.5% of 100 = 5.5
		// max(6.611, 5.5) = 6.611
		// TP = 100 - 6.611 = 93.389
		assert.InDelta(t, 93.4, result.FinalTP, 0.5)
	})
}

// =============================================================================
// RR Ratio Validation Tests
// =============================================================================

func TestRiskManagement_RRRatioValidation(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("rejects_trade_with_low_rr", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      98.0,
			RawTP:      102.0, // Only 1:1 RR
		}

		result := ValidateTrade(setup, cfg)

		assert.False(t, result.Valid)
		assert.Equal(t, "RR ratio below minimum", result.RejectionReason)
		assert.Less(t, result.RRRatio, cfg.MinRRRatio)
	})

	t.Run("accepts_trade_with_good_rr", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      98.0,
			RawTP:      108.0, // 4:1 RR
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		assert.GreaterOrEqual(t, result.RRRatio, cfg.MinRRRatio)
	})

	t.Run("accepts_trade_at_minimum_rr", func(t *testing.T) {
		// With SL buffer, we need to account for the adjusted SL
		// SL after buffer = 97 * 0.998 = 96.806
		// SL distance = 100 - 96.806 = 3.194
		// For 3:1 RR, TP distance = 3.194 * 3 = 9.582
		// TP = 100 + 9.582 = 109.582
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      97.0,
			RawTP:      110.0, // ~3:1 RR after buffer
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		assert.GreaterOrEqual(t, result.RRRatio, 3.0)
	})
}

// =============================================================================
// SL Distance Validation Tests
// =============================================================================

func TestRiskManagement_SLDistanceValidation(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("rejects_trade_with_wide_sl", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      90.0, // 10% SL - exceeds 5% max
			RawTP:      150.0,
		}

		result := ValidateTrade(setup, cfg)

		assert.False(t, result.Valid)
		assert.Equal(t, "SL distance exceeds maximum", result.RejectionReason)
	})

	t.Run("accepts_trade_with_tight_sl", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      97.0, // 3% SL - within 5% max
			RawTP:      115.0,
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		assert.LessOrEqual(t, result.SLDistancePct, cfg.MaxSLDistancePct)
	})

	t.Run("rejects_invalid_sl_direction", func(t *testing.T) {
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      105.0, // SL above entry for long - invalid
			RawTP:      110.0,
		}

		result := ValidateTrade(setup, cfg)

		assert.False(t, result.Valid)
		assert.Equal(t, "Invalid SL distance", result.RejectionReason)
	})
}

// =============================================================================
// Combined Scenario Tests
// =============================================================================

func TestRiskManagement_CombinedScenarios(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("realistic_btc_long_trade", func(t *testing.T) {
		setup := TradeSetup{
			Symbol:     "BTCUSDT",
			Direction:  "long",
			EntryPrice: 50000.0,
			RawSL:      49000.0, // 2% SL
			RawTP:      56000.0, // 12% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		// SL distance after buffer is slightly more than 2%
		assert.InDelta(t, 2.2, result.SLDistancePct, 0.3)
		// TP of 12% may or may not be capped depending on SL distance
		// Max TP = max(5.5 * 2.2%, 5.5%) = max(12.1%, 5.5%) = 12.1%
		// Since 12% < 12.1%, it should NOT be capped
		t.Logf("TP capped: %v, Final TP: %.2f, SL distance: %.2f%%", result.TPCapped, result.FinalTP, result.SLDistancePct)
	})

	t.Run("realistic_eth_short_trade", func(t *testing.T) {
		setup := TradeSetup{
			Symbol:     "ETHUSDT",
			Direction:  "short",
			EntryPrice: 3000.0,
			RawSL:      3060.0, // 2% SL
			RawTP:      2700.0, // 10% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		// SL distance after buffer is slightly more than 2%
		assert.InDelta(t, 2.2, result.SLDistancePct, 0.3)
		// TP of 10% may or may not be capped
		t.Logf("TP capped: %v, Final TP: %.2f, SL distance: %.2f%%", result.TPCapped, result.FinalTP, result.SLDistancePct)
	})

	t.Run("tight_sl_high_rr_trade", func(t *testing.T) {
		setup := TradeSetup{
			Symbol:     "SOLUSDT",
			Direction:  "long",
			EntryPrice: 150.0,
			RawSL:      148.5, // 1% SL
			RawTP:      165.0, // 10% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		// SL distance after buffer is slightly more than 1%
		assert.InDelta(t, 1.2, result.SLDistancePct, 0.3)
		assert.True(t, result.TPCapped)
	})
}

// =============================================================================
// Edge Case Tests
// =============================================================================

func TestRiskManagement_EdgeCases(t *testing.T) {
	cfg := DefaultRiskConfig()

	t.Run("very_small_price_asset", func(t *testing.T) {
		setup := TradeSetup{
			Symbol:     "SHIBUSDT",
			Direction:  "long",
			EntryPrice: 0.00001,
			RawSL:      0.0000098, // 2% SL
			RawTP:      0.0000115, // 15% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		// SL distance after buffer is slightly more than 2%
		assert.InDelta(t, 2.2, result.SLDistancePct, 0.5)
	})

	t.Run("very_large_price_asset", func(t *testing.T) {
		setup := TradeSetup{
			Symbol:     "BTCUSDT",
			Direction:  "long",
			EntryPrice: 100000.0,
			RawSL:      98000.0,  // 2% SL
			RawTP:      115000.0, // 15% TP
		}

		result := ValidateTrade(setup, cfg)

		assert.True(t, result.Valid)
		// SL distance after buffer is slightly more than 2%
		assert.InDelta(t, 2.2, result.SLDistancePct, 0.3)
		assert.True(t, result.TPCapped)
	})

	t.Run("sl_at_exact_max_distance", func(t *testing.T) {
		// With buffer, 5% raw SL becomes ~5.2% after buffer
		// So we need to use a slightly smaller raw SL
		setup := TradeSetup{
			Direction:  "long",
			EntryPrice: 100.0,
			RawSL:      95.2, // ~4.8% raw SL, becomes ~5% after buffer
			RawTP:      130.0,
		}

		result := ValidateTrade(setup, cfg)

		// Should be valid since SL is at max, not exceeding
		assert.True(t, result.Valid)
	})
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkTradeValidation(b *testing.B) {
	cfg := DefaultRiskConfig()
	setup := TradeSetup{
		Direction:  "long",
		EntryPrice: 50000.0,
		RawSL:      49000.0,
		RawTP:      56000.0,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ValidateTrade(setup, cfg)
	}
}
