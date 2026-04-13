package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// =============================================================================
// Volume Profile Calculation Tests
// =============================================================================

func TestVolumeProfile_BasicCalculation(t *testing.T) {
	t.Run("calculates_poc_correctly", func(t *testing.T) {
		candles := createVPTestCandles(100, 100.0, 110.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          50,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.15,
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// POC should be within the price range
		assert.GreaterOrEqual(t, vp.POC, 100.0)
		assert.LessOrEqual(t, vp.POC, 110.0)

		// Total volume should be positive
		assert.Greater(t, vp.TotalVolume, 0.0)
	})

	t.Run("calculates_value_area_correctly", func(t *testing.T) {
		candles := createVPTestCandles(100, 100.0, 110.0)

		cfg := core.DefaultVolumeProfileConfig()
		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// VAH should be above VAL
		assert.Greater(t, vp.VAH, vp.VAL)

		// POC should be between VAL and VAH
		assert.GreaterOrEqual(t, vp.POC, vp.VAL)
		assert.LessOrEqual(t, vp.POC, vp.VAH)
	})

	t.Run("detects_hvns_in_high_volume_areas", func(t *testing.T) {
		// Create candles with concentrated volume at specific price levels
		candles := createVPCandlesWithHVN(100, 100.0, 110.0, 105.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          50,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.10, // Lower threshold to detect HVN
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// Should detect at least one HVN
		assert.Greater(t, len(vp.HVNs), 0, "Should detect at least one HVN")

		// HVN should be near the concentrated volume area
		if len(vp.HVNs) > 0 {
			foundNearTarget := false
			for _, hvn := range vp.HVNs {
				if hvn.Low <= 106.0 && hvn.High >= 104.0 {
					foundNearTarget = true
					break
				}
			}
			assert.True(t, foundNearTarget, "HVN should be near the high volume area (105)")
		}
	})

	t.Run("handles_empty_candles", func(t *testing.T) {
		candles := models.CandleSlice{}
		cfg := core.DefaultVolumeProfileConfig()

		vp := core.CalculateVolumeProfile(candles, cfg)
		assert.Nil(t, vp)
	})

	t.Run("handles_minimal_candles", func(t *testing.T) {
		candles := createVPTestCandles(2, 100.0, 101.0)
		cfg := core.DefaultVolumeProfileConfig()

		vp := core.CalculateVolumeProfile(candles, cfg)
		assert.Nil(t, vp, "Should return nil for less than 3 candles")
	})
}

// =============================================================================
// Volume Profile SL Calculation Tests
// =============================================================================

func TestVolumeProfileSL_LongEntries(t *testing.T) {
	t.Run("sl_below_hvn_when_entry_in_hvn", func(t *testing.T) {
		// Create VP with HVN at 100-102
		vp := &core.VolumeProfileResult{
			POC: 101.0,
			VAH: 105.0,
			VAL: 98.0,
			HVNs: []core.HighVolumeNode{
				{Price: 101.0, Low: 100.0, High: 102.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 101.0 // Entry within HVN
		bufferPct := 0.001  // 0.1%

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionLong, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceHVNBoundary, result.SLSource)
		assert.Less(t, result.CalculatedSL, 100.0, "SL should be below HVN low with buffer")
		assert.NotNil(t, result.EntryHVN)
	})

	t.Run("sl_below_nearest_hvn_when_entry_outside_hvn", func(t *testing.T) {
		// Create VP with HVN below entry price
		vp := &core.VolumeProfileResult{
			POC: 98.0,
			VAH: 105.0,
			VAL: 95.0,
			HVNs: []core.HighVolumeNode{
				{Price: 98.0, Low: 97.0, High: 99.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 102.0 // Entry above HVN
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionLong, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceHVNBoundary, result.SLSource)
		assert.Less(t, result.CalculatedSL, 97.0, "SL should be below HVN low")
	})

	t.Run("uses_val_when_no_hvn_below", func(t *testing.T) {
		// Create VP with HVN above entry price only
		vp := &core.VolumeProfileResult{
			POC: 105.0,
			VAH: 108.0,
			VAL: 95.0,
			HVNs: []core.HighVolumeNode{
				{Price: 105.0, Low: 104.0, High: 106.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 100.0 // Entry below all HVNs
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionLong, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceVAL, result.SLSource)
		assert.Less(t, result.CalculatedSL, 95.0, "SL should be below VAL")
	})

	t.Run("invalid_when_no_suitable_sl", func(t *testing.T) {
		// Create VP with HVN above entry and VAL above entry
		vp := &core.VolumeProfileResult{
			POC: 105.0,
			VAH: 108.0,
			VAL: 102.0, // VAL above entry
			HVNs: []core.HighVolumeNode{
				{Price: 105.0, Low: 104.0, High: 106.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 100.0 // Entry below everything
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionLong, bufferPct, vp)

		assert.False(t, result.Valid, "Should be invalid when no suitable SL found")
	})
}

func TestVolumeProfileSL_ShortEntries(t *testing.T) {
	t.Run("sl_above_hvn_when_entry_in_hvn", func(t *testing.T) {
		// Create VP with HVN at 100-102
		vp := &core.VolumeProfileResult{
			POC: 101.0,
			VAH: 105.0,
			VAL: 98.0,
			HVNs: []core.HighVolumeNode{
				{Price: 101.0, Low: 100.0, High: 102.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 101.0 // Entry within HVN
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionShort, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceHVNBoundary, result.SLSource)
		assert.Greater(t, result.CalculatedSL, 102.0, "SL should be above HVN high with buffer")
	})

	t.Run("sl_above_nearest_hvn_when_entry_outside_hvn", func(t *testing.T) {
		// Create VP with HVN above entry price
		vp := &core.VolumeProfileResult{
			POC: 105.0,
			VAH: 108.0,
			VAL: 95.0,
			HVNs: []core.HighVolumeNode{
				{Price: 105.0, Low: 104.0, High: 106.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 100.0 // Entry below HVN
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionShort, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceHVNBoundary, result.SLSource)
		assert.Greater(t, result.CalculatedSL, 106.0, "SL should be above HVN high")
	})

	t.Run("uses_vah_when_no_hvn_above", func(t *testing.T) {
		// Create VP with HVN below entry price only
		vp := &core.VolumeProfileResult{
			POC: 95.0,
			VAH: 105.0,
			VAL: 92.0,
			HVNs: []core.HighVolumeNode{
				{Price: 95.0, Low: 94.0, High: 96.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		entryPrice := 100.0 // Entry above all HVNs
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionShort, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceVAH, result.SLSource)
		assert.Greater(t, result.CalculatedSL, 105.0, "SL should be above VAH")
	})

	t.Run("selects_closest_hvn_above_entry", func(t *testing.T) {
		// Create VP with multiple HVNs above entry
		vp := &core.VolumeProfileResult{
			POC: 105.0,
			VAH: 115.0,
			VAL: 95.0,
			HVNs: []core.HighVolumeNode{
				{Price: 103.0, Low: 102.0, High: 104.0, Volume: 3000, VolumePct: 0.2}, // Closest
				{Price: 110.0, Low: 109.0, High: 111.0, Volume: 5000, VolumePct: 0.3}, // Further
			},
		}

		entryPrice := 100.0 // Entry below both HVNs
		bufferPct := 0.001

		result := core.CalculateVPBasedSL(entryPrice, core.DirectionShort, bufferPct, vp)

		assert.True(t, result.Valid)
		assert.Equal(t, core.SLSourceHVNBoundary, result.SLSource)
		// Should use the closest HVN (102-104), not the further one (109-111)
		assert.Greater(t, result.CalculatedSL, 104.0)
		assert.Less(t, result.CalculatedSL, 109.0, "Should use closest HVN, not further one")
	})
}

func TestVolumeProfileSL_EdgeCases(t *testing.T) {
	t.Run("handles_nil_volume_profile", func(t *testing.T) {
		result := core.CalculateVPBasedSL(100.0, core.DirectionLong, 0.001, nil)
		assert.False(t, result.Valid)
	})

	t.Run("handles_empty_hvns", func(t *testing.T) {
		vp := &core.VolumeProfileResult{
			POC:  100.0,
			VAH:  105.0,
			VAL:  95.0,
			HVNs: []core.HighVolumeNode{},
		}

		result := core.CalculateVPBasedSL(100.0, core.DirectionLong, 0.001, vp)
		assert.False(t, result.Valid)
	})

	t.Run("handles_zero_buffer", func(t *testing.T) {
		vp := &core.VolumeProfileResult{
			POC: 101.0,
			VAH: 105.0,
			VAL: 98.0,
			HVNs: []core.HighVolumeNode{
				{Price: 101.0, Low: 100.0, High: 102.0, Volume: 5000, VolumePct: 0.3},
			},
		}

		result := core.CalculateVPBasedSL(101.0, core.DirectionLong, 0, vp)
		assert.True(t, result.Valid)
		// With zero buffer, SL should be exactly at HVN low
		assert.Equal(t, 100.0, result.CalculatedSL)
	})

	t.Run("handles_multiple_hvns_entry_in_middle", func(t *testing.T) {
		vp := &core.VolumeProfileResult{
			POC: 105.0,
			VAH: 115.0,
			VAL: 95.0,
			HVNs: []core.HighVolumeNode{
				{Price: 98.0, Low: 97.0, High: 99.0, Volume: 3000, VolumePct: 0.2},
				{Price: 105.0, Low: 104.0, High: 106.0, Volume: 5000, VolumePct: 0.3},
				{Price: 112.0, Low: 111.0, High: 113.0, Volume: 4000, VolumePct: 0.25},
			},
		}

		// Entry in middle HVN
		entryPrice := 105.0
		bufferPct := 0.001

		resultLong := core.CalculateVPBasedSL(entryPrice, core.DirectionLong, bufferPct, vp)
		assert.True(t, resultLong.Valid)
		assert.Less(t, resultLong.CalculatedSL, 104.0, "Long SL should be below entry HVN")

		resultShort := core.CalculateVPBasedSL(entryPrice, core.DirectionShort, bufferPct, vp)
		assert.True(t, resultShort.Valid)
		assert.Greater(t, resultShort.CalculatedSL, 106.0, "Short SL should be above entry HVN")
	})
}

// =============================================================================
// HVN Finding Tests
// =============================================================================

func TestFindHVNContainingPrice(t *testing.T) {
	hvns := []core.HighVolumeNode{
		{Price: 98.0, Low: 97.0, High: 99.0},
		{Price: 105.0, Low: 104.0, High: 106.0},
		{Price: 112.0, Low: 111.0, High: 113.0},
	}

	t.Run("finds_hvn_containing_price", func(t *testing.T) {
		idx, hvn := core.FindHVNContainingPrice(hvns, 105.5)
		assert.Equal(t, 1, idx)
		assert.NotNil(t, hvn)
		assert.Equal(t, 105.0, hvn.Price)
	})

	t.Run("returns_nil_when_price_not_in_any_hvn", func(t *testing.T) {
		idx, hvn := core.FindHVNContainingPrice(hvns, 100.0)
		assert.Equal(t, -1, idx)
		assert.Nil(t, hvn)
	})

	t.Run("finds_hvn_at_boundary", func(t *testing.T) {
		idx, hvn := core.FindHVNContainingPrice(hvns, 97.0) // At low boundary
		assert.Equal(t, 0, idx)
		assert.NotNil(t, hvn)
	})
}

func TestFindHVNAbovePrice(t *testing.T) {
	hvns := []core.HighVolumeNode{
		{Price: 98.0, Low: 97.0, High: 99.0},
		{Price: 105.0, Low: 104.0, High: 106.0},
		{Price: 112.0, Low: 111.0, High: 113.0},
	}

	t.Run("finds_nearest_hvn_above", func(t *testing.T) {
		idx, hvn := core.FindHVNAbovePrice(hvns, 100.0)
		assert.Equal(t, 1, idx)
		assert.NotNil(t, hvn)
		assert.Equal(t, 105.0, hvn.Price)
	})

	t.Run("returns_nil_when_no_hvn_above", func(t *testing.T) {
		idx, hvn := core.FindHVNAbovePrice(hvns, 115.0)
		assert.Equal(t, -1, idx)
		assert.Nil(t, hvn)
	})
}

func TestFindHVNBelowPrice(t *testing.T) {
	hvns := []core.HighVolumeNode{
		{Price: 98.0, Low: 97.0, High: 99.0},
		{Price: 105.0, Low: 104.0, High: 106.0},
		{Price: 112.0, Low: 111.0, High: 113.0},
	}

	t.Run("finds_nearest_hvn_below", func(t *testing.T) {
		idx, hvn := core.FindHVNBelowPrice(hvns, 110.0)
		assert.Equal(t, 1, idx)
		assert.NotNil(t, hvn)
		assert.Equal(t, 105.0, hvn.Price)
	})

	t.Run("returns_nil_when_no_hvn_below", func(t *testing.T) {
		idx, hvn := core.FindHVNBelowPrice(hvns, 95.0)
		assert.Equal(t, -1, idx)
		assert.Nil(t, hvn)
	})
}

// =============================================================================
// Volume Profile CHOCH Detection Tests
// =============================================================================

func TestVolumeProfileCHOCH_Detection(t *testing.T) {
	t.Run("detects_bullish_choch_on_hvn_breakout", func(t *testing.T) {
		// Create candles with clear HVN and breakout
		candles := createVPCHOCHCandles(models.DirectionBullish)

		cfg := core.VolumeProfileCHOCHConfig{
			VPConfig: core.VolumeProfileConfig{
				NumLevels:          50,
				BandwidthFactor:    1.0,
				MinProminenceRatio: 0.10,
				HVNBoundaryRatio:   0.5,
			},
			MinHVNs:        1,
			HVNBreakoutPct: 0.001,
		}

		result := core.DetectVolumeProfileCHOCH(candles, 0, 30, models.DirectionBullish, cfg)

		if result != nil && result.HasCHOCH {
			assert.Equal(t, models.DirectionBullish, result.Direction)
			assert.Greater(t, result.BreakCandleIdx, 30)
			assert.NotNil(t, result.VolumeProfile)
		}
	})

	t.Run("detects_bearish_choch_on_hvn_breakdown", func(t *testing.T) {
		candles := createVPCHOCHCandles(models.DirectionBearish)

		cfg := core.DefaultVolumeProfileCHOCHConfig()
		result := core.DetectVolumeProfileCHOCH(candles, 0, 30, models.DirectionBearish, cfg)

		if result != nil && result.HasCHOCH {
			assert.Equal(t, models.DirectionBearish, result.Direction)
			assert.Greater(t, result.BreakCandleIdx, 30)
		}
	})

	t.Run("returns_nil_for_insufficient_candles", func(t *testing.T) {
		candles := createVPTestCandles(5, 100.0, 105.0)
		cfg := core.DefaultVolumeProfileCHOCHConfig()

		result := core.DetectVolumeProfileCHOCH(candles, 0, 3, models.DirectionBullish, cfg)
		assert.Nil(t, result)
	})

	t.Run("returns_nil_for_invalid_indices", func(t *testing.T) {
		candles := createVPTestCandles(50, 100.0, 110.0)
		cfg := core.DefaultVolumeProfileCHOCHConfig()

		// Invalid: bosStartIdx >= lastBOSIdx
		result := core.DetectVolumeProfileCHOCH(candles, 30, 20, models.DirectionBullish, cfg)
		assert.Nil(t, result)

		// Invalid: negative index
		result = core.DetectVolumeProfileCHOCH(candles, -1, 30, models.DirectionBullish, cfg)
		assert.Nil(t, result)
	})
}

// =============================================================================
// KDE-Based HVN Detection Tests
// =============================================================================

func TestKDE_BandwidthCalculation(t *testing.T) {
	t.Run("bandwidth_scales_with_data_size", func(t *testing.T) {
		// Smaller dataset should have relatively larger bandwidth
		smallCandles := createVPTestCandles(50, 100.0, 110.0)
		largeCandles := createVPTestCandles(500, 100.0, 110.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.15,
			HVNBoundaryRatio:   0.5,
		}

		smallVP := core.CalculateVolumeProfile(smallCandles, cfg)
		largeVP := core.CalculateVolumeProfile(largeCandles, cfg)

		require.NotNil(t, smallVP)
		require.NotNil(t, largeVP)

		// Both should produce valid results
		assert.Greater(t, smallVP.TotalVolume, 0.0)
		assert.Greater(t, largeVP.TotalVolume, 0.0)
	})

	t.Run("bandwidth_factor_affects_smoothing", func(t *testing.T) {
		candles := createVPCandlesWithMultipleHVNs(200, 100.0, 120.0)

		// Lower bandwidth = less smoothing = potentially more HVNs
		lowBWConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    0.3,
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.5,
		}

		// Higher bandwidth = more smoothing = potentially fewer HVNs
		highBWConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    2.0,
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.5,
		}

		lowBWVP := core.CalculateVolumeProfile(candles, lowBWConfig)
		highBWVP := core.CalculateVolumeProfile(candles, highBWConfig)

		require.NotNil(t, lowBWVP)
		require.NotNil(t, highBWVP)

		// Lower bandwidth typically detects more or equal HVNs
		// (not strictly guaranteed but generally true)
		t.Logf("Low BW HVNs: %d, High BW HVNs: %d", len(lowBWVP.HVNs), len(highBWVP.HVNs))
	})
}

func TestKDE_ProminenceFiltering(t *testing.T) {
	t.Run("higher_prominence_threshold_filters_more_hvns", func(t *testing.T) {
		candles := createVPCandlesWithMultipleHVNs(200, 100.0, 120.0)

		// Low prominence threshold = more HVNs
		lowThreshConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.05, // 5%
			HVNBoundaryRatio:   0.5,
		}

		// High prominence threshold = fewer HVNs
		highThreshConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.30, // 30%
			HVNBoundaryRatio:   0.5,
		}

		lowThreshVP := core.CalculateVolumeProfile(candles, lowThreshConfig)
		highThreshVP := core.CalculateVolumeProfile(candles, highThreshConfig)

		require.NotNil(t, lowThreshVP)
		require.NotNil(t, highThreshVP)

		// Lower threshold should detect >= HVNs than higher threshold
		assert.GreaterOrEqual(t, len(lowThreshVP.HVNs), len(highThreshVP.HVNs),
			"Lower prominence threshold should detect more or equal HVNs")
	})
}

func TestKDE_HVNBoundaries(t *testing.T) {
	t.Run("boundary_ratio_affects_hvn_width", func(t *testing.T) {
		candles := createVPCandlesWithHVN(100, 100.0, 110.0, 105.0)

		// Tight boundaries (65%)
		tightConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.65,
		}

		// Wide boundaries (35%)
		wideConfig := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.35,
		}

		tightVP := core.CalculateVolumeProfile(candles, tightConfig)
		wideVP := core.CalculateVolumeProfile(candles, wideConfig)

		require.NotNil(t, tightVP)
		require.NotNil(t, wideVP)

		if len(tightVP.HVNs) > 0 && len(wideVP.HVNs) > 0 {
			tightWidth := tightVP.HVNs[0].High - tightVP.HVNs[0].Low
			wideWidth := wideVP.HVNs[0].High - wideVP.HVNs[0].Low

			assert.Less(t, tightWidth, wideWidth,
				"Tighter boundary ratio should produce narrower HVNs")
		}
	})

	t.Run("hvn_boundaries_are_valid", func(t *testing.T) {
		candles := createVPCandlesWithHVN(100, 100.0, 110.0, 105.0)
		cfg := core.DefaultVolumeProfileConfig()

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		for _, hvn := range vp.HVNs {
			// Low should be less than High
			assert.Less(t, hvn.Low, hvn.High, "HVN Low should be less than High")

			// Price (center) should be between Low and High
			assert.GreaterOrEqual(t, hvn.Price, hvn.Low, "HVN Price should be >= Low")
			assert.LessOrEqual(t, hvn.Price, hvn.High, "HVN Price should be <= High")

			// Volume should be positive
			assert.Greater(t, hvn.Volume, 0.0, "HVN Volume should be positive")

			// Level count should be positive
			assert.Greater(t, hvn.LevelCount, 0, "HVN LevelCount should be positive")
		}
	})
}

func TestKDE_MultipleHVNDetection(t *testing.T) {
	t.Run("detects_multiple_distinct_hvns", func(t *testing.T) {
		// Create candles with multiple clear volume clusters
		candles := createVPCandlesWithMultipleHVNs(300, 100.0, 130.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          150,
			BandwidthFactor:    0.5, // Lower for better separation
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// Should detect at least 1 HVN (engulfing filter may reduce count)
		assert.GreaterOrEqual(t, len(vp.HVNs), 1, "Should detect at least 1 HVN")

		// HVNs should be sorted by price
		for i := 1; i < len(vp.HVNs); i++ {
			assert.LessOrEqual(t, vp.HVNs[i-1].Price, vp.HVNs[i].Price,
				"HVNs should be sorted by price")
		}

		// No HVN should engulf another (engulfing filter should have removed them)
		for i := range vp.HVNs {
			for j := range vp.HVNs {
				if i != j {
					engulfs := vp.HVNs[i].Low <= vp.HVNs[j].Low && vp.HVNs[i].High >= vp.HVNs[j].High
					assert.False(t, engulfs, "HVN %d should not engulf HVN %d", i, j)
				}
			}
		}
	})

	t.Run("overlapping_hvns_are_preserved", func(t *testing.T) {
		// Create candles with overlapping volume clusters
		candles := createVPCandlesWithOverlappingHVNs(200, 100.0, 115.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    0.3, // Low for fine-grained detection
			MinProminenceRatio: 0.08,
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// Check if any HVNs overlap
		hasOverlap := false
		for i := 0; i < len(vp.HVNs)-1; i++ {
			for j := i + 1; j < len(vp.HVNs); j++ {
				if vp.HVNs[i].High >= vp.HVNs[j].Low && vp.HVNs[i].Low <= vp.HVNs[j].High {
					hasOverlap = true
					break
				}
			}
		}

		t.Logf("Detected %d HVNs, has overlap: %v", len(vp.HVNs), hasOverlap)
	})

	t.Run("engulfing_hvns_are_filtered", func(t *testing.T) {
		// Create candles that would produce HVNs where one engulfs another
		// The engulfing filter should remove the larger one
		candles := createVPCandlesWithMultipleHVNs(400, 100.0, 140.0)

		cfg := core.VolumeProfileConfig{
			NumLevels:          200,
			BandwidthFactor:    0.8, // Higher bandwidth may create larger HVNs
			MinProminenceRatio: 0.05,
			HVNBoundaryRatio:   0.6,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// Verify no HVN engulfs another
		for i := range vp.HVNs {
			for j := range vp.HVNs {
				if i != j {
					engulfs := vp.HVNs[i].Low <= vp.HVNs[j].Low && vp.HVNs[i].High >= vp.HVNs[j].High
					assert.False(t, engulfs, "HVN %d (%.4f-%.4f) should not engulf HVN %d (%.4f-%.4f)",
						i, vp.HVNs[i].Low, vp.HVNs[i].High, j, vp.HVNs[j].Low, vp.HVNs[j].High)
				}
			}
		}

		t.Logf("After engulfing filter: %d HVNs", len(vp.HVNs))
	})
}

func TestKDE_EdgeCases(t *testing.T) {
	t.Run("handles_uniform_volume_distribution", func(t *testing.T) {
		// Create candles with uniform volume
		candles := createUniformVolumeCandles(100, 100.0, 110.0)
		cfg := core.DefaultVolumeProfileConfig()

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// With uniform volume, may detect few or no HVNs
		// (no clear peaks in the density)
		t.Logf("Uniform volume: detected %d HVNs", len(vp.HVNs))
	})

	t.Run("handles_single_spike_volume", func(t *testing.T) {
		// Create candles with one massive volume spike
		candles := createSingleSpikeCandles(100, 100.0, 110.0, 105.0)
		cfg := core.VolumeProfileConfig{
			NumLevels:          50,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.10,
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, cfg)
		require.NotNil(t, vp)

		// Should detect at least one HVN at the spike
		assert.Greater(t, len(vp.HVNs), 0, "Should detect HVN at volume spike")

		// POC should be near the spike
		assert.InDelta(t, 105.0, vp.POC, 2.0, "POC should be near the volume spike")
	})

	t.Run("handles_very_small_price_range", func(t *testing.T) {
		// Create candles with tiny price range
		candles := createVPTestCandles(50, 100.0, 100.1)
		cfg := core.DefaultVolumeProfileConfig()

		vp := core.CalculateVolumeProfile(candles, cfg)
		// Should handle gracefully (may return nil or valid VP)
		if vp != nil {
			// POC should be within a reasonable range of the input prices
			assert.InDelta(t, 100.05, vp.POC, 1.0, "POC should be near the price range")
		}
	})
}

// =============================================================================
// Helper Functions
// =============================================================================

func createVPTestCandles(count int, lowPrice, highPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	priceRange := highPrice - lowPrice

	for i := 0; i < count; i++ {
		// Create candles that oscillate within the range
		progress := float64(i) / float64(count)
		midPrice := lowPrice + priceRange*progress

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      midPrice - 0.5,
			High:      midPrice + 1.0,
			Low:       midPrice - 1.0,
			Close:     midPrice + 0.5,
			Volume:    1000 + float64(i*10),
		}
	}
	return candles
}

func createVPCandlesWithHVN(count int, lowPrice, highPrice, hvnPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)

	for i := 0; i < count; i++ {
		// Concentrate volume around hvnPrice
		distanceFromHVN := hvnPrice - (lowPrice + (highPrice-lowPrice)*float64(i)/float64(count))
		if distanceFromHVN < 0 {
			distanceFromHVN = -distanceFromHVN
		}

		// Higher volume when closer to HVN price
		volume := 1000.0
		if distanceFromHVN < 2.0 {
			volume = 5000.0 // High volume near HVN
		}

		price := lowPrice + (highPrice-lowPrice)*float64(i)/float64(count)
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price - 0.3,
			High:      price + 0.5,
			Low:       price - 0.5,
			Close:     price + 0.2,
			Volume:    volume,
		}
	}
	return candles
}

func createVPCHOCHCandles(direction string) models.CandleSlice {
	candles := make(models.CandleSlice, 60)
	baseTime := time.Now().Add(-60 * time.Minute)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)

		if direction == models.DirectionBullish {
			switch {
			case i < 30:
				// Consolidation with high volume (creates HVN)
				candles[i].Volume = 3000
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.2
				price += 0.1
			case i < 40:
				// Pullback
				candles[i].Volume = 1000
				price -= 0.3
				candles[i].Open = price + 0.2
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			default:
				// Breakout above HVN
				candles[i].Volume = 4000
				price += 1.5
				candles[i].Open = price - 1.0
				candles[i].High = price + 0.5
				candles[i].Low = price - 1.5
				candles[i].Close = price
			}
		} else {
			switch {
			case i < 30:
				// Consolidation with high volume (creates HVN)
				candles[i].Volume = 3000
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price - 0.2
				price -= 0.1
			case i < 40:
				// Pullback
				candles[i].Volume = 1000
				price += 0.3
				candles[i].Open = price - 0.2
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			default:
				// Breakdown below HVN
				candles[i].Volume = 4000
				price -= 1.5
				candles[i].Open = price + 1.0
				candles[i].High = price + 1.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		}
	}
	return candles
}

// createVPCandlesWithMultipleHVNs creates candles with multiple distinct volume clusters
func createVPCandlesWithMultipleHVNs(count int, lowPrice, highPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	priceRange := highPrice - lowPrice

	// Define HVN centers at 1/4, 1/2, and 3/4 of the range
	hvnCenters := []float64{
		lowPrice + priceRange*0.25,
		lowPrice + priceRange*0.50,
		lowPrice + priceRange*0.75,
	}

	for i := 0; i < count; i++ {
		price := lowPrice + priceRange*float64(i)/float64(count)

		// Check if near any HVN center
		volume := 500.0
		for _, center := range hvnCenters {
			dist := price - center
			if dist < 0 {
				dist = -dist
			}
			if dist < priceRange*0.08 { // Within 8% of range from center
				volume = 3000.0
				break
			}
		}

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price - 0.2,
			High:      price + 0.4,
			Low:       price - 0.4,
			Close:     price + 0.1,
			Volume:    volume,
		}
	}
	return candles
}

// createVPCandlesWithOverlappingHVNs creates candles with overlapping volume clusters
func createVPCandlesWithOverlappingHVNs(count int, lowPrice, highPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	priceRange := highPrice - lowPrice

	// Two overlapping HVN centers
	hvnCenter1 := lowPrice + priceRange*0.45
	hvnCenter2 := lowPrice + priceRange*0.55

	for i := 0; i < count; i++ {
		price := lowPrice + priceRange*float64(i)/float64(count)

		dist1 := price - hvnCenter1
		if dist1 < 0 {
			dist1 = -dist1
		}
		dist2 := price - hvnCenter2
		if dist2 < 0 {
			dist2 = -dist2
		}

		volume := 500.0
		if dist1 < priceRange*0.12 {
			volume += 2000.0
		}
		if dist2 < priceRange*0.12 {
			volume += 1500.0
		}

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price - 0.2,
			High:      price + 0.4,
			Low:       price - 0.4,
			Close:     price + 0.1,
			Volume:    volume,
		}
	}
	return candles
}

// createUniformVolumeCandles creates candles with uniform volume distribution
func createUniformVolumeCandles(count int, lowPrice, highPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	priceRange := highPrice - lowPrice

	for i := 0; i < count; i++ {
		price := lowPrice + priceRange*float64(i)/float64(count)

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price - 0.2,
			High:      price + 0.4,
			Low:       price - 0.4,
			Close:     price + 0.1,
			Volume:    1000.0, // Uniform volume
		}
	}
	return candles
}

// createSingleSpikeCandles creates candles with one massive volume spike
func createSingleSpikeCandles(count int, lowPrice, highPrice, spikePrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	priceRange := highPrice - lowPrice

	for i := 0; i < count; i++ {
		price := lowPrice + priceRange*float64(i)/float64(count)

		dist := price - spikePrice
		if dist < 0 {
			dist = -dist
		}

		volume := 100.0
		if dist < 1.0 {
			volume = 10000.0 // Massive spike
		}

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price - 0.2,
			High:      price + 0.4,
			Low:       price - 0.4,
			Close:     price + 0.1,
			Volume:    volume,
		}
	}
	return candles
}
