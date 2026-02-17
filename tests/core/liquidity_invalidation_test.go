package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestDefaultLiquidityInvalidationConfig(t *testing.T) {
	cfg := core.DefaultLiquidityInvalidationConfig()

	if !cfg.Enabled {
		t.Error("DefaultLiquidityInvalidationConfig().Enabled = false, want true")
	}
	if !cfg.CloseBeyondEnabled {
		t.Error("DefaultLiquidityInvalidationConfig().CloseBeyondEnabled = false, want true")
	}
	if !cfg.SwingRetracementEnabled {
		t.Error("DefaultLiquidityInvalidationConfig().SwingRetracementEnabled = false, want true")
	}
	if cfg.SwingRetracementPct != 0.60 {
		t.Errorf("DefaultLiquidityInvalidationConfig().SwingRetracementPct = %f, want 0.60", cfg.SwingRetracementPct)
	}
}

func TestCheckLiquidityZoneInvalidation_Disabled(t *testing.T) {
	cfg := core.LiquidityInvalidationConfig{Enabled: false}
	candles := createTestCandles(10)
	zoneCreatedTime := time.Now().Add(-1 * time.Hour)

	result := core.CheckLiquidityZoneInvalidation(100, 110, models.ZoneTypeResistance, zoneCreatedTime, candles, cfg)

	if result.IsInvalidated {
		t.Error("CheckLiquidityZoneInvalidation with disabled config should not invalidate")
	}
}

func TestCheckLiquidityZoneInvalidation_NoSubsequentCandles(t *testing.T) {
	cfg := core.DefaultLiquidityInvalidationConfig()
	candles := createTestCandles(10)
	zoneCreatedTime := time.Now().Add(1 * time.Hour)

	result := core.CheckLiquidityZoneInvalidation(100, 110, models.ZoneTypeResistance, zoneCreatedTime, candles, cfg)

	if result.IsInvalidated {
		t.Error("CheckLiquidityZoneInvalidation with no subsequent candles should not invalidate")
	}
}

func TestCheckLiquidityZoneInvalidation_CloseBeyond_Resistance(t *testing.T) {
	baseTime := time.Now()
	cfg := core.LiquidityInvalidationConfig{
		Enabled:            true,
		CloseBeyondEnabled: true,
	}

	zoneLow := 100.0
	zoneHigh := 110.0
	zoneCreatedTime := baseTime

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 108, High: 115, Low: 105, Close: 112, Volume: 1000},
	}

	result := core.CheckLiquidityZoneInvalidation(zoneLow, zoneHigh, models.ZoneTypeResistance, zoneCreatedTime, candles, cfg)

	if !result.IsInvalidated {
		t.Error("Resistance zone should be invalidated when candle closes above")
	}
	if result.Reason != "candle closed above resistance zone" {
		t.Errorf("Reason = %s, want 'candle closed above resistance zone'", result.Reason)
	}
}

func TestCheckLiquidityZoneInvalidation_CloseBeyond_Support(t *testing.T) {
	baseTime := time.Now()
	cfg := core.LiquidityInvalidationConfig{
		Enabled:            true,
		CloseBeyondEnabled: true,
	}

	zoneLow := 100.0
	zoneHigh := 110.0
	zoneCreatedTime := baseTime

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 102, High: 105, Low: 95, Close: 98, Volume: 1000},
	}

	result := core.CheckLiquidityZoneInvalidation(zoneLow, zoneHigh, models.ZoneTypeSupport, zoneCreatedTime, candles, cfg)

	if !result.IsInvalidated {
		t.Error("Support zone should be invalidated when candle closes below")
	}
	if result.Reason != "candle closed below support zone" {
		t.Errorf("Reason = %s, want 'candle closed below support zone'", result.Reason)
	}
}

func TestCheckLiquidityZoneInvalidation_CloseBeyond_NotInvalidated(t *testing.T) {
	baseTime := time.Now()
	cfg := core.LiquidityInvalidationConfig{
		Enabled:            true,
		CloseBeyondEnabled: true,
	}

	zoneLow := 100.0
	zoneHigh := 110.0
	zoneCreatedTime := baseTime

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 105, High: 112, Low: 103, Close: 108, Volume: 1000},
	}

	result := core.CheckLiquidityZoneInvalidation(zoneLow, zoneHigh, models.ZoneTypeResistance, zoneCreatedTime, candles, cfg)

	if result.IsInvalidated {
		t.Error("Resistance zone should not be invalidated when candle closes within zone")
	}
}

func TestCheckLiquidityZoneInvalidation_ResultDetails(t *testing.T) {
	baseTime := time.Now()
	cfg := core.LiquidityInvalidationConfig{
		Enabled:            true,
		CloseBeyondEnabled: true,
	}

	zoneLow := 100.0
	zoneHigh := 110.0
	zoneCreatedTime := baseTime

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 108, High: 115, Low: 105, Close: 112, Volume: 1000},
	}

	result := core.CheckLiquidityZoneInvalidation(zoneLow, zoneHigh, models.ZoneTypeResistance, zoneCreatedTime, candles, cfg)

	if result.Details == nil {
		t.Fatal("Result details should not be nil")
	}

	if result.Details["rule"] != "close_beyond" {
		t.Errorf("Details rule = %v, want 'close_beyond'", result.Details["rule"])
	}
	if result.Details["zone_low"] != zoneLow {
		t.Errorf("Details zone_low = %v, want %f", result.Details["zone_low"], zoneLow)
	}
	if result.Details["zone_high"] != zoneHigh {
		t.Errorf("Details zone_high = %v, want %f", result.Details["zone_high"], zoneHigh)
	}
}

// Benchmark tests
func BenchmarkCheckLiquidityZoneInvalidation(b *testing.B) {
	baseTime := time.Now()
	cfg := core.DefaultLiquidityInvalidationConfig()

	candles := make(models.CandleSlice, 100)
	for i := 0; i < 100; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      100 + float64(i),
			High:      105 + float64(i),
			Low:       95 + float64(i),
			Close:     102 + float64(i),
			Volume:    1000,
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.CheckLiquidityZoneInvalidation(100, 110, models.ZoneTypeResistance, baseTime, candles, cfg)
	}
}
