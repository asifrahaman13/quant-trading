package core_test

import (
	"testing"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestDefaultPatternConfig(t *testing.T) {
	cfg := core.DefaultPatternConfig()

	if !cfg.CHOCHEnabled {
		t.Error("DefaultPatternConfig().CHOCHEnabled = false, want true")
	}
	if cfg.CHOCHTimeframe != "5m" {
		t.Errorf("DefaultPatternConfig().CHOCHTimeframe = %s, want 5m", cfg.CHOCHTimeframe)
	}
	if cfg.CHOCHCandles != 50 {
		t.Errorf("DefaultPatternConfig().CHOCHCandles = %d, want 50", cfg.CHOCHCandles)
	}
	if !cfg.OrderBlockEnabled {
		t.Error("DefaultPatternConfig().OrderBlockEnabled = false, want true")
	}
	if cfg.OrderBlockMinCandles != 3 {
		t.Errorf("DefaultPatternConfig().OrderBlockMinCandles = %d, want 3", cfg.OrderBlockMinCandles)
	}
	if cfg.FVGEnabled {
		t.Error("DefaultPatternConfig().FVGEnabled = true, want false")
	}
	if cfg.TouchAndGoEnabled {
		t.Error("DefaultPatternConfig().TouchAndGoEnabled = true, want false")
	}
	if cfg.SLBufferPercent != 0.002 {
		t.Errorf("DefaultPatternConfig().SLBufferPercent = %f, want 0.002", cfg.SLBufferPercent)
	}
}

func TestDetectCHOCHPattern_Disabled(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.CHOCHEnabled = false

	candles := createTestCandles(50)
	chochCandles := createTestCandles(50)

	result := core.DetectCHOCHPattern(candles, models.DirectionBullish, 100, 110, models.DirectionBullish, chochCandles, cfg)

	if result != nil {
		t.Error("DetectCHOCHPattern with disabled config should return nil")
	}
}

func TestDetectCHOCHPattern_InsufficientCandles(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.CHOCHAnalysisCandles = 25

	candles := createTestCandles(10)
	chochCandles := createTestCandles(10)

	result := core.DetectCHOCHPattern(candles, models.DirectionBullish, 100, 110, models.DirectionBullish, chochCandles, cfg)

	if result != nil {
		t.Error("DetectCHOCHPattern with insufficient candles should return nil")
	}
}

func TestDetectCHOCHRaw_BullishHTF(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.CHOCHAnalysisCandles = 15
	cfg.CHOCHSwingLookback = 2
	cfg.CHOCHMaxAgeCandles = 10

	candles := createSwingCandles()

	result := core.DetectCHOCHRaw(candles, models.DirectionBullish, cfg, "TEST")
	_ = result
}

func TestDetectOrderBlockPattern_Disabled(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.OrderBlockEnabled = false

	candles := createTestCandles(50)

	result := core.DetectOrderBlockPattern(candles, models.DirectionBullish, 100, 110, cfg, nil)

	if result != nil {
		t.Error("DetectOrderBlockPattern with disabled config should return nil")
	}
}

func TestDetectOrderBlockPattern_InsufficientCandles(t *testing.T) {
	cfg := core.DefaultPatternConfig()

	candles := createTestCandles(5)

	result := core.DetectOrderBlockPattern(candles, models.DirectionBullish, 100, 110, cfg, nil)

	if result != nil {
		t.Error("DetectOrderBlockPattern with insufficient candles should return nil")
	}
}

func TestDetectFVGPattern_Disabled(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.FVGEnabled = false

	candles := createTestCandles(50)

	result := core.DetectFVGPattern(candles, models.DirectionBullish, 100, 110, cfg, nil, "TEST")

	if result != nil {
		t.Error("DetectFVGPattern with disabled config should return nil")
	}
}

func TestDetectFVGPattern_InsufficientCandles(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.FVGEnabled = true

	candles := createTestCandles(5)

	result := core.DetectFVGPattern(candles, models.DirectionBullish, 100, 110, cfg, nil, "TEST")

	if result != nil {
		t.Error("DetectFVGPattern with insufficient candles should return nil")
	}
}

func TestDetectTouchAndGoPattern_Disabled(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.TouchAndGoEnabled = false

	candles := createTestCandles(50)

	result := core.DetectTouchAndGoPattern(candles, core.DirectionLong, 100, 110, cfg)

	if result != nil {
		t.Error("DetectTouchAndGoPattern with disabled config should return nil")
	}
}

func TestDetectTouchAndGoPattern_InsufficientCandles(t *testing.T) {
	cfg := core.DefaultPatternConfig()
	cfg.TouchAndGoEnabled = true
	cfg.TouchAndGoLookback = 4
	cfg.TouchAndGoRespectLookback = 10

	candles := createTestCandles(10)

	result := core.DetectTouchAndGoPattern(candles, core.DirectionLong, 100, 110, cfg)

	if result != nil {
		t.Error("DetectTouchAndGoPattern with insufficient candles should return nil")
	}
}

func TestPatternTypeConstants(t *testing.T) {
	if core.PatternCHOCH != models.PatternCHOCH {
		t.Errorf("PatternCHOCH = %s, want %s", core.PatternCHOCH, models.PatternCHOCH)
	}
	if core.PatternOrderBlock != models.PatternOrderBlock {
		t.Errorf("PatternOrderBlock = %s, want %s", core.PatternOrderBlock, models.PatternOrderBlock)
	}
	if core.PatternFVG != models.PatternFVG {
		t.Errorf("PatternFVG = %s, want %s", core.PatternFVG, models.PatternFVG)
	}
	if core.PatternTouchAndGo != models.PatternTouchAndGo {
		t.Errorf("PatternTouchAndGo = %s, want %s", core.PatternTouchAndGo, models.PatternTouchAndGo)
	}
}

func TestDirectionConstants(t *testing.T) {
	if core.DirectionLong != models.DirectionLong {
		t.Errorf("DirectionLong = %s, want %s", core.DirectionLong, models.DirectionLong)
	}
	if core.DirectionShort != models.DirectionShort {
		t.Errorf("DirectionShort = %s, want %s", core.DirectionShort, models.DirectionShort)
	}
}

// Benchmark tests
func BenchmarkDetectCHOCHRaw(b *testing.B) {
	candles := createTestCandles(100)
	cfg := core.DefaultPatternConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectCHOCHRaw(candles, models.DirectionBullish, cfg, "TEST")
	}
}

func BenchmarkDetectOrderBlockPattern(b *testing.B) {
	candles := createTestCandles(100)
	cfg := core.DefaultPatternConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectOrderBlockPattern(candles, models.DirectionBullish, 100, 110, cfg, nil)
	}
}
