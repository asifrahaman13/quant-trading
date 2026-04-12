package execution_test

import (
	"testing"
)

// =============================================================================
// Position Sizing Tests
// =============================================================================
// These tests verify the position sizing logic that ensures max risk per trade
// is properly enforced based on account equity and stop loss distance.
//
// Formula:
//   - Risk Amount = Account Equity × Max Risk Per Trade %
//   - Scale Factor = min(1, Max Risk % / SL Distance %)
//   - Position Size (USDT) = Account Equity × Scale Factor
//   - Position Size (USDT) = min(Position Size, Account Equity × Max Position %)
//
// The position size is calculated such that if the stop loss is hit,
// the maximum loss equals the configured max risk percentage of account equity.

// PositionSizeInput represents the inputs for position sizing calculation
type PositionSizeInput struct {
	AccountEquity  float64
	EntryPrice     float64
	StopLossPrice  float64
	MaxRiskPct     float64
	MaxPositionPct float64
}

// PositionSizeResult represents the expected outputs
type PositionSizeResult struct {
	SLDistancePct    float64
	ScaleFactor      float64
	PositionSizeUSDT float64
	PositionSizeBase float64
	MaxLossUSDT      float64
	MaxLossPct       float64
}

// calculatePositionSize implements the position sizing logic for testing
func calculatePositionSize(input PositionSizeInput) PositionSizeResult {
	// Calculate SL distance as percentage
	slDistance := abs(input.EntryPrice - input.StopLossPrice)
	slDistancePct := (slDistance / input.EntryPrice) * 100.0

	// Calculate scale factor
	scaleFactor := 1.0
	if slDistancePct > input.MaxRiskPct {
		scaleFactor = input.MaxRiskPct / slDistancePct
	}

	// Calculate position size in USDT
	positionSizeUSDT := input.AccountEquity * scaleFactor

	// Cap to max position percentage
	maxPositionUSDT := input.AccountEquity * input.MaxPositionPct
	if positionSizeUSDT > maxPositionUSDT {
		positionSizeUSDT = maxPositionUSDT
	}

	// Calculate position size in base currency
	positionSizeBase := positionSizeUSDT / input.EntryPrice

	// Calculate max loss if SL is hit
	maxLossUSDT := positionSizeUSDT * (slDistancePct / 100.0)
	maxLossPct := (maxLossUSDT / input.AccountEquity) * 100.0

	return PositionSizeResult{
		SLDistancePct:    slDistancePct,
		ScaleFactor:      scaleFactor,
		PositionSizeUSDT: positionSizeUSDT,
		PositionSizeBase: positionSizeBase,
		MaxLossUSDT:      maxLossUSDT,
		MaxLossPct:       maxLossPct,
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// almostEqual checks if two floats are approximately equal
func almostEqual(a, b, tolerance float64) bool {
	diff := abs(a - b)
	return diff <= tolerance
}

// =============================================================================
// Test Cases: SL Distance > Max Risk (Position Scaled Down)
// =============================================================================

func TestPositionSizing_SLDistanceGreaterThanMaxRisk(t *testing.T) {
	tests := []struct {
		name               string
		input              PositionSizeInput
		expectedMaxLossPct float64
	}{
		{
			name: "2% SL with 1% max risk - should scale to 50%",
			input: PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     50000.0,
				StopLossPrice:  49000.0, // 2% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 1.0,
		},
		{
			name: "5% SL with 1% max risk - should scale to 20%",
			input: PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     100.0,
				StopLossPrice:  95.0, // 5% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 1.0,
		},
		{
			name: "10% SL with 2% max risk - should scale to 20%",
			input: PositionSizeInput{
				AccountEquity:  5000.0,
				EntryPrice:     200.0,
				StopLossPrice:  180.0, // 10% SL distance
				MaxRiskPct:     2.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 2.0,
		},
		{
			name: "3% SL with 1% max risk - should scale to 33%",
			input: PositionSizeInput{
				AccountEquity:  15000.0,
				EntryPrice:     1000.0,
				StopLossPrice:  970.0, // 3% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := calculatePositionSize(tt.input)

			// Verify max loss percentage equals max risk percentage
			if !almostEqual(result.MaxLossPct, tt.expectedMaxLossPct, 0.01) {
				t.Errorf("Max loss %% = %.4f, expected %.4f", result.MaxLossPct, tt.expectedMaxLossPct)
			}

			// Verify scale factor is less than 1
			if result.ScaleFactor >= 1.0 {
				t.Errorf("Scale factor = %.4f, expected < 1.0 when SL distance > max risk", result.ScaleFactor)
			}

			// Verify position size is scaled down
			expectedScaleFactor := tt.input.MaxRiskPct / result.SLDistancePct
			if !almostEqual(result.ScaleFactor, expectedScaleFactor, 0.0001) {
				t.Errorf("Scale factor = %.4f, expected %.4f", result.ScaleFactor, expectedScaleFactor)
			}
		})
	}
}

// =============================================================================
// Test Cases: SL Distance <= Max Risk (Full Position, May Be Capped)
// =============================================================================

func TestPositionSizing_SLDistanceLessThanMaxRisk(t *testing.T) {
	tests := []struct {
		name         string
		input        PositionSizeInput
		expectCapped bool
	}{
		{
			name: "0.5% SL with 1% max risk - full position capped at 95%",
			input: PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     100.0,
				StopLossPrice:  99.5, // 0.5% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectCapped: true,
		},
		{
			name: "0.8% SL with 1% max risk - full position capped at 95%",
			input: PositionSizeInput{
				AccountEquity:  5000.0,
				EntryPrice:     50.0,
				StopLossPrice:  49.6, // 0.8% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectCapped: true,
		},
		{
			name: "1% SL with 1% max risk - exactly at threshold",
			input: PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     100.0,
				StopLossPrice:  99.0, // 1% SL distance
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectCapped: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := calculatePositionSize(tt.input)

			// Verify scale factor is 1.0 (not scaled down)
			if result.ScaleFactor != 1.0 {
				t.Errorf("Scale factor = %.4f, expected 1.0 when SL distance <= max risk", result.ScaleFactor)
			}

			// Verify position is capped at max position percentage
			if tt.expectCapped {
				expectedPositionUSDT := tt.input.AccountEquity * tt.input.MaxPositionPct
				if !almostEqual(result.PositionSizeUSDT, expectedPositionUSDT, 0.01) {
					t.Errorf("Position size = %.2f, expected %.2f (capped)", result.PositionSizeUSDT, expectedPositionUSDT)
				}
			}

			// Verify max loss is less than max risk (since position is capped)
			if result.MaxLossPct > tt.input.MaxRiskPct {
				t.Errorf("Max loss %% = %.4f, should be <= max risk %% %.4f", result.MaxLossPct, tt.input.MaxRiskPct)
			}
		})
	}
}

// =============================================================================
// Test Cases: Edge Cases
// =============================================================================

func TestPositionSizing_EdgeCases(t *testing.T) {
	t.Run("Very small account", func(t *testing.T) {
		input := PositionSizeInput{
			AccountEquity:  100.0,
			EntryPrice:     50000.0,
			StopLossPrice:  49000.0, // 2% SL
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Max loss should still be 1%
		if !almostEqual(result.MaxLossPct, 1.0, 0.01) {
			t.Errorf("Max loss %% = %.4f, expected 1.0", result.MaxLossPct)
		}

		// Position size should be $50 (50% of $100)
		if !almostEqual(result.PositionSizeUSDT, 50.0, 0.01) {
			t.Errorf("Position size = %.2f, expected 50.0", result.PositionSizeUSDT)
		}
	})

	t.Run("Very large account", func(t *testing.T) {
		input := PositionSizeInput{
			AccountEquity:  1000000.0,
			EntryPrice:     50000.0,
			StopLossPrice:  47500.0, // 5% SL
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Max loss should still be 1%
		if !almostEqual(result.MaxLossPct, 1.0, 0.01) {
			t.Errorf("Max loss %% = %.4f, expected 1.0", result.MaxLossPct)
		}

		// Scale factor should be 0.2 (1% / 5%)
		if !almostEqual(result.ScaleFactor, 0.2, 0.0001) {
			t.Errorf("Scale factor = %.4f, expected 0.2", result.ScaleFactor)
		}
	})

	t.Run("Very tight stop loss", func(t *testing.T) {
		input := PositionSizeInput{
			AccountEquity:  10000.0,
			EntryPrice:     100.0,
			StopLossPrice:  99.9, // 0.1% SL
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Scale factor should be 1.0 (not scaled down)
		if result.ScaleFactor != 1.0 {
			t.Errorf("Scale factor = %.4f, expected 1.0", result.ScaleFactor)
		}

		// Position should be capped at 95%
		expectedPosition := 10000.0 * 0.95
		if !almostEqual(result.PositionSizeUSDT, expectedPosition, 0.01) {
			t.Errorf("Position size = %.2f, expected %.2f", result.PositionSizeUSDT, expectedPosition)
		}

		// Max loss should be very small (0.1% of 95% = 0.095%)
		expectedMaxLoss := 0.1 * 0.95
		if !almostEqual(result.MaxLossPct, expectedMaxLoss, 0.01) {
			t.Errorf("Max loss %% = %.4f, expected %.4f", result.MaxLossPct, expectedMaxLoss)
		}
	})

	t.Run("Very wide stop loss", func(t *testing.T) {
		input := PositionSizeInput{
			AccountEquity:  10000.0,
			EntryPrice:     100.0,
			StopLossPrice:  80.0, // 20% SL
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Scale factor should be 0.05 (1% / 20%)
		if !almostEqual(result.ScaleFactor, 0.05, 0.0001) {
			t.Errorf("Scale factor = %.4f, expected 0.05", result.ScaleFactor)
		}

		// Position should be 5% of equity
		expectedPosition := 10000.0 * 0.05
		if !almostEqual(result.PositionSizeUSDT, expectedPosition, 0.01) {
			t.Errorf("Position size = %.2f, expected %.2f", result.PositionSizeUSDT, expectedPosition)
		}

		// Max loss should be 1%
		if !almostEqual(result.MaxLossPct, 1.0, 0.01) {
			t.Errorf("Max loss %% = %.4f, expected 1.0", result.MaxLossPct)
		}
	})
}

// =============================================================================
// Test Cases: Short Positions
// =============================================================================

func TestPositionSizing_ShortPositions(t *testing.T) {
	tests := []struct {
		name               string
		input              PositionSizeInput
		expectedMaxLossPct float64
	}{
		{
			name: "Short with 2% SL above entry",
			input: PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     100.0,
				StopLossPrice:  102.0, // 2% above entry
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 1.0,
		},
		{
			name: "Short with 5% SL above entry",
			input: PositionSizeInput{
				AccountEquity:  5000.0,
				EntryPrice:     200.0,
				StopLossPrice:  210.0, // 5% above entry
				MaxRiskPct:     1.0,
				MaxPositionPct: 0.95,
			},
			expectedMaxLossPct: 1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := calculatePositionSize(tt.input)

			// Verify max loss percentage equals max risk percentage
			if !almostEqual(result.MaxLossPct, tt.expectedMaxLossPct, 0.01) {
				t.Errorf("Max loss %% = %.4f, expected %.4f", result.MaxLossPct, tt.expectedMaxLossPct)
			}
		})
	}
}

// =============================================================================
// Test Cases: Different Max Risk Percentages
// =============================================================================

func TestPositionSizing_DifferentMaxRiskPct(t *testing.T) {
	tests := []struct {
		name       string
		maxRiskPct float64
		slPct      float64
	}{
		{"0.5% max risk with 2% SL", 0.5, 2.0},
		{"1% max risk with 3% SL", 1.0, 3.0},
		{"2% max risk with 5% SL", 2.0, 5.0},
		{"3% max risk with 10% SL", 3.0, 10.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entryPrice := 100.0
			slPrice := entryPrice * (1 - tt.slPct/100.0)

			input := PositionSizeInput{
				AccountEquity:  10000.0,
				EntryPrice:     entryPrice,
				StopLossPrice:  slPrice,
				MaxRiskPct:     tt.maxRiskPct,
				MaxPositionPct: 0.95,
			}
			result := calculatePositionSize(input)

			// Verify max loss equals configured max risk
			if !almostEqual(result.MaxLossPct, tt.maxRiskPct, 0.01) {
				t.Errorf("Max loss %% = %.4f, expected %.4f", result.MaxLossPct, tt.maxRiskPct)
			}

			// Verify scale factor
			expectedScaleFactor := tt.maxRiskPct / tt.slPct
			if !almostEqual(result.ScaleFactor, expectedScaleFactor, 0.0001) {
				t.Errorf("Scale factor = %.4f, expected %.4f", result.ScaleFactor, expectedScaleFactor)
			}
		})
	}
}

// =============================================================================
// Test Cases: Real-World Scenarios from Logs
// =============================================================================

func TestPositionSizing_RealWorldScenarios(t *testing.T) {
	t.Run("INJUSDT from logs", func(t *testing.T) {
		// From actual log: account_equity=107.89, entry_price=2.937, sl_distance_pct=2.86%
		input := PositionSizeInput{
			AccountEquity:  107.89,
			EntryPrice:     2.937,
			StopLossPrice:  2.937 * (1 + 0.0286), // 2.86% SL distance
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Expected scale factor: 1% / 2.86% ≈ 0.35
		expectedScaleFactor := 1.0 / 2.86
		if !almostEqual(result.ScaleFactor, expectedScaleFactor, 0.01) {
			t.Errorf("Scale factor = %.4f, expected ~%.4f", result.ScaleFactor, expectedScaleFactor)
		}

		// Max loss should be ~1%
		if !almostEqual(result.MaxLossPct, 1.0, 0.05) {
			t.Errorf("Max loss %% = %.4f, expected ~1.0", result.MaxLossPct)
		}
	})

	t.Run("RIFUSDT from logs - tight SL", func(t *testing.T) {
		// From actual log: account_equity=107.89, entry_price=0.03513, sl_distance_pct=0.78%
		input := PositionSizeInput{
			AccountEquity:  107.89,
			EntryPrice:     0.03513,
			StopLossPrice:  0.03513 * (1 + 0.0078), // 0.78% SL distance
			MaxRiskPct:     1.0,
			MaxPositionPct: 0.95,
		}
		result := calculatePositionSize(input)

		// Scale factor should be 1.0 (SL < max risk)
		if result.ScaleFactor != 1.0 {
			t.Errorf("Scale factor = %.4f, expected 1.0", result.ScaleFactor)
		}

		// Position should be capped at 95%
		expectedPosition := 107.89 * 0.95
		if !almostEqual(result.PositionSizeUSDT, expectedPosition, 0.01) {
			t.Errorf("Position size = %.2f, expected %.2f", result.PositionSizeUSDT, expectedPosition)
		}

		// Max loss should be less than 1% (0.78% * 0.95 ≈ 0.74%)
		if result.MaxLossPct > 1.0 {
			t.Errorf("Max loss %% = %.4f, should be < 1.0", result.MaxLossPct)
		}
	})
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkPositionSizing(b *testing.B) {
	input := PositionSizeInput{
		AccountEquity:  10000.0,
		EntryPrice:     50000.0,
		StopLossPrice:  49000.0,
		MaxRiskPct:     1.0,
		MaxPositionPct: 0.95,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		calculatePositionSize(input)
	}
}
