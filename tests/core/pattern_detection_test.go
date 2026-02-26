package core_test

import (
	"testing"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

// testPatternConfig returns a pattern config with all required values set for testing
func testPatternConfig() models.PatternConfig {
	return models.PatternConfig{
		CHOCHEnabled:                          true,
		CHOCHTimeframe:                        "5m",
		CHOCHCandles:                          50,
		CHOCHAnalysisCandles:                  25,
		CHOCHSwingLookback:                    2,
		CHOCHRequireLiquidationZoneTouch:      true,
		CHOCHMaxAgeCandles:                    5,
		CHOCHConfirmationEnabled:              true,
		CHOCHConfirmationLookback:             5,
		CHOCHConfirmationRequiredCount:        3,
		CHOCHEntryLevelPct:                    0.35,
		OrderBlockEnabled:                     true,
		OrderBlockRequireLiquidationZoneTouch: false,
		OrderBlockEntryLevelPct:               0.50,
		OrderBlockMinImpulsive:                2,
		OrderBlockMaxLookback:                 30,
		OrderBlockDisplacementMult:            1.5,
		OrderBlockMaxOppositeInMove:           1,
		FVGEnabled:                            false,
		FVGRequireLiquidationZoneTouch:        false,
		FVGEntryLevelPct:                      0.10,
		FVGMinGapATRPct:                       0.30,
		SLBufferPercent:                       0.002,
		LiquidityInvalidation: models.LiquidityInvalidationConfig{
			Enabled:                 true,
			CloseBeyondEnabled:      true,
			SwingRetracementEnabled: true,
			SwingRetracementPct:     0.60,
		},
	}
}

func TestDetectCHOCHPattern_Disabled(t *testing.T) {
	cfg := testPatternConfig()
	cfg.CHOCHEnabled = false

	candles := createTestCandles(50)
	chochCandles := createTestCandles(50)

	result := core.DetectCHOCHPattern(candles, models.DirectionBullish, 100, 110, models.DirectionBullish, chochCandles, cfg)

	if result != nil {
		t.Error("DetectCHOCHPattern with disabled config should return nil")
	}
}

func TestDetectCHOCHPattern_InsufficientCandles(t *testing.T) {
	cfg := testPatternConfig()
	cfg.CHOCHAnalysisCandles = 25

	candles := createTestCandles(10)
	chochCandles := createTestCandles(10)

	result := core.DetectCHOCHPattern(candles, models.DirectionBullish, 100, 110, models.DirectionBullish, chochCandles, cfg)

	if result != nil {
		t.Error("DetectCHOCHPattern with insufficient candles should return nil")
	}
}

func TestDetectCHOCHRaw_BullishHTF(t *testing.T) {
	cfg := testPatternConfig()
	cfg.CHOCHAnalysisCandles = 15
	cfg.CHOCHSwingLookback = 2
	cfg.CHOCHMaxAgeCandles = 10

	candles := createSwingCandles()

	result := core.DetectCHOCHRaw(candles, models.DirectionBullish, cfg, "TEST")
	_ = result
}

func TestDetectOrderBlockPattern_Disabled(t *testing.T) {
	cfg := testPatternConfig()
	cfg.OrderBlockEnabled = false

	candles := createTestCandles(50)

	results := core.DetectAllOrderBlockPatterns(candles, models.DirectionBullish, 100, 110, cfg, nil)

	if len(results) != 0 {
		t.Error("DetectAllOrderBlockPatterns with disabled config should return empty")
	}
}

func TestDetectOrderBlockPattern_InsufficientCandles(t *testing.T) {
	cfg := testPatternConfig()

	candles := createTestCandles(5)

	results := core.DetectAllOrderBlockPatterns(candles, models.DirectionBullish, 100, 110, cfg, nil)

	if len(results) != 0 {
		t.Error("DetectAllOrderBlockPatterns with insufficient candles should return empty")
	}
}

func TestDetectFVGPattern_Disabled(t *testing.T) {
	cfg := testPatternConfig()
	cfg.FVGEnabled = false

	candles := createTestCandles(50)

	results := core.DetectAllFVGPatterns(candles, models.DirectionBullish, 100, 110, cfg, nil, "TEST")

	if len(results) != 0 {
		t.Error("DetectAllFVGPatterns with disabled config should return empty")
	}
}

func TestDetectFVGPattern_InsufficientCandles(t *testing.T) {
	cfg := testPatternConfig()
	cfg.FVGEnabled = true

	candles := createTestCandles(5)

	results := core.DetectAllFVGPatterns(candles, models.DirectionBullish, 100, 110, cfg, nil, "TEST")

	if len(results) != 0 {
		t.Error("DetectAllFVGPatterns with insufficient candles should return empty")
	}
}

// Benchmark tests
func BenchmarkDetectCHOCHRaw(b *testing.B) {
	candles := createTestCandles(100)
	cfg := testPatternConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectCHOCHRaw(candles, models.DirectionBullish, cfg, "TEST")
	}
}

func BenchmarkDetectOrderBlockPattern(b *testing.B) {
	candles := createTestCandles(100)
	cfg := testPatternConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectAllOrderBlockPatterns(candles, models.DirectionBullish, 100, 110, cfg, nil)
	}
}
