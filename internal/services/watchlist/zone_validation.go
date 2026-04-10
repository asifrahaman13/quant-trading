package watchlist

import (
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// validateZoneBounds checks if zone bounds are valid
func validateZoneBounds(poiLow, poiHigh float64) bool {
	return poiLow > 0 && poiHigh > 0 && poiHigh > poiLow
}

// checkZoneInvalidation checks if zone should be invalidated based on price action
func checkZoneInvalidation(
	poiLow, poiHigh float64,
	zoneType string,
	candles models.CandleSlice,
	pcfg models.PatternConfig,
	log *logger.Logger,
	zoneIdx int,
) bool {
	if !pcfg.LiquidityInvalidation.Enabled || len(candles) < 20 {
		return false
	}

	zoneCreatedTime := candles[len(candles)-20].Timestamp
	invalidationResult := core.CheckLiquidityZoneInvalidation(
		poiLow, poiHigh, zoneType, zoneCreatedTime, candles, pcfg.LiquidityInvalidation,
	)

	if invalidationResult.IsInvalidated {
		log.Info().
			Int("zone", zoneIdx+1).
			Str("type", zoneType).
			Float64("low", poiLow).
			Float64("high", poiHigh).
			Str("invalidation_reason", invalidationResult.Reason).
			Str("invalidated_by", invalidationResult.InvalidatedBy).
			Interface("details", invalidationResult.Details).
			Msg("🚫 ZONE INVALIDATED - Skipping")
		return true
	}
	return false
}

// detectVolumeRejectionInZone detects volume rejection pattern within a zone
func detectVolumeRejectionInZone(
	candles models.CandleSlice,
	marketStructure string,
	vrCfg models.VolumeRejectionPatternEntry,
	poiLow, poiHigh float64,
	log *logger.Logger,
	zoneIdx int,
	zoneType string,
) *models.VolumeRejectionResult {
	if vrCfg.Name == "" || vrCfg.RejectionVolumeMult <= 0 {
		return nil
	}

	vrDetectionCfg := core.VolumeRejectionConfig{
		RejectionVolumeMult:    vrCfg.RejectionVolumeMult,
		RejectionMinWickPct:    vrCfg.RejectionMinWickPct,
		ConfirmationVolumeMult: vrCfg.ConfirmationVolumeMult,
		ConfirmationMinBodyPct: vrCfg.ConfirmationMinBodyPct,
		ConfirmationLookback:   vrCfg.ConfirmationLookback,
		VolumeAvgPeriod:        vrCfg.VolumeAvgPeriod,
		MaxAgeCandles:          vrCfg.MaxAgeCandles,
	}

	vrResult := core.DetectVolumeRejectionInZone(candles, marketStructure, vrDetectionCfg, poiLow, poiHigh)
	if vrResult.Found {
		log.Info().
			Int("zone", zoneIdx+1).
			Str("zone_type", zoneType).
			Float64("zone_low", poiLow).
			Float64("zone_high", poiHigh).
			Str("direction", vrResult.Direction).
			Int("rejection_idx", vrResult.RejectionCandleIdx).
			Int("confirmation_idx", vrResult.ConfirmationCandleIdx).
			Float64("rejection_volume", vrResult.RejectionVolume).
			Float64("avg_volume", vrResult.AverageVolume).
			Float64("rejection_wick_pct", vrResult.RejectionWickPct).
			Float64("confirmation_body_pct", vrResult.ConfirmationBodyPct).
			Msg("🔥 VOLUME REJECTION detected in zone")
		return &vrResult
	}
	return nil
}

// validateCHOCHZoneTouch validates if CHOCH extreme swing touches the liquidation zone
func validateCHOCHZoneTouch(
	chochPattern *models.PatternResult,
	poiLow, poiHigh float64,
	patternBias string,
	closedCandles models.CandleSlice,
	log *logger.Logger,
	zoneIdx int,
	zoneType string,
) bool {
	extremeSwingPrice := chochPattern.CHOCHSwingPoint.SwingPrice
	extremeIdx := chochPattern.CHOCHSwingPoint.SwingIndex

	var touchesZone bool
	if patternBias == models.DirectionBearish {
		touchesZone = extremeSwingPrice >= poiLow
	} else {
		touchesZone = extremeSwingPrice <= poiHigh
	}

	if !touchesZone {
		log.Info().
			Int("zone", zoneIdx+1).
			Str("zone_type", zoneType).
			Float64("zone_low", poiLow).
			Float64("zone_high", poiHigh).
			Float64("extreme_swing_price", extremeSwingPrice).
			Str("pattern_bias", patternBias).
			Msg("🚫 CHOCH extreme swing doesn't touch zone - trying next zone")
		return false
	}

	// Check close/recovery rule
	if extremeIdx >= 0 && extremeIdx < len(closedCandles)-1 {
		extremeCandle := closedCandles[extremeIdx]
		nextCandle := closedCandles[extremeIdx+1]

		var closedBeyond bool
		if patternBias == models.DirectionBearish {
			closedBeyond = extremeCandle.Close > poiHigh
		} else {
			closedBeyond = extremeCandle.Close < poiLow
		}

		if closedBeyond {
			var recovered bool
			if patternBias == models.DirectionBearish {
				recovered = nextCandle.Close <= poiHigh && nextCandle.Close >= poiLow
			} else {
				recovered = nextCandle.Close >= poiLow && nextCandle.Close <= poiHigh
			}

			if !recovered {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Float64("extreme_close", extremeCandle.Close).
					Float64("next_close", nextCandle.Close).
					Msg("🚫 CHOCH closed beyond zone and didn't recover - trying next zone")
				return false
			}
			log.Debug().Int("zone", zoneIdx+1).Msg("✅ CHOCH closed beyond zone but next candle recovered")
		}
	}

	log.Debug().
		Int("zone", zoneIdx+1).
		Float64("extreme_swing_price", extremeSwingPrice).
		Msg("✅ CHOCH extreme swing touches zone")
	return true
}

// validatePriceMovement checks if price moved too much after CHOCH break
func validatePriceMovement(
	chochPattern *models.PatternResult,
	closedCandles models.CandleSlice,
	marketPriceValue float64,
	maxPriceMovementPct float64,
	log *logger.Logger,
) bool {
	if maxPriceMovementPct <= 0 {
		return true
	}

	swingPrice := chochPattern.CHOCHSwingPoint.SwingPrice
	breakPrice := chochPattern.PatternCandle.Close
	chochRange := swingPrice - breakPrice
	if chochRange < 0 {
		chochRange = -chochRange
	}

	if chochRange <= 0 {
		return true
	}

	breakCandleIdx := findBreakCandleIndex(closedCandles, chochPattern.PatternCandle.Timestamp)
	if breakCandleIdx < 0 {
		return true
	}

	maxMovement := calculateMaxMovement(closedCandles[breakCandleIdx+1:], breakPrice, marketPriceValue, chochPattern.Direction)
	priceMovementPct := maxMovement / chochRange

	if priceMovementPct > maxPriceMovementPct {
		log.Info().
			Float64("swing_price", swingPrice).
			Float64("break_price", breakPrice).
			Float64("choch_range", chochRange).
			Float64("max_movement", maxMovement).
			Float64("movement_pct", priceMovementPct*100).
			Float64("max_allowed_pct", maxPriceMovementPct*100).
			Msg("⏭️ CHOCH skipped: price moved too much after break")
		return false
	}

	log.Debug().
		Float64("swing_price", swingPrice).
		Float64("break_price", breakPrice).
		Float64("choch_range", chochRange).
		Float64("max_movement", maxMovement).
		Float64("movement_pct", priceMovementPct*100).
		Msg("✅ Price movement within acceptable range")
	return true
}

func findBreakCandleIndex(candles models.CandleSlice, timestamp time.Time) int {
	for i, c := range candles {
		if c.Timestamp.Equal(timestamp) {
			return i
		}
	}
	return -1
}

func calculateMaxMovement(candlesAfterBreak models.CandleSlice, breakPrice, marketPriceValue float64, direction models.TradeDirection) float64 {
	var maxMovement float64
	for _, c := range candlesAfterBreak {
		var movement float64
		if direction == models.DirectionBearish {
			movement = breakPrice - c.Low
		} else {
			movement = c.High - breakPrice
		}
		if movement > maxMovement {
			maxMovement = movement
		}
	}

	var currentMovement float64
	if direction == models.DirectionBearish {
		currentMovement = breakPrice - marketPriceValue
	} else {
		currentMovement = marketPriceValue - breakPrice
	}
	if currentMovement > maxMovement {
		maxMovement = currentMovement
	}
	return maxMovement
}

// validateBOSZoneTouch validates if BOS extreme touches the liquidation zone
func validateBOSZoneTouch(
	bosLevels []models.BOSLevel,
	poiLow, poiHigh float64,
	patternBias string,
	closedCandles models.CandleSlice,
	log *logger.Logger,
	zoneIdx int,
	zoneType string,
) bool {
	if len(bosLevels) < 2 {
		return false
	}

	lastBOS := bosLevels[len(bosLevels)-1]
	var extremePrice float64
	var touchesZone bool

	if patternBias == models.DirectionBearish {
		if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles) {
			extremePrice = closedCandles[lastBOS.Index].High
		} else {
			extremePrice = lastBOS.BOSPrice
		}
		touchesZone = extremePrice >= poiLow
	} else {
		if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles) {
			extremePrice = closedCandles[lastBOS.Index].Low
		} else {
			extremePrice = lastBOS.BOSPrice
		}
		touchesZone = extremePrice <= poiHigh
	}

	if !touchesZone {
		log.Info().
			Int("zone", zoneIdx+1).
			Str("zone_type", zoneType).
			Float64("zone_low", poiLow).
			Float64("zone_high", poiHigh).
			Float64("extreme_price", extremePrice).
			Str("pattern_bias", patternBias).
			Msg("🚫 BOS extreme doesn't touch zone - OB/FVG skipped for this zone")
		return false
	}

	// Check close/recovery rule
	if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles)-1 {
		bosCandle := closedCandles[lastBOS.Index]
		nextCandle := closedCandles[lastBOS.Index+1]

		var closedBeyond bool
		if patternBias == models.DirectionBearish {
			closedBeyond = bosCandle.Close > poiHigh
		} else {
			closedBeyond = bosCandle.Close < poiLow
		}

		if closedBeyond {
			var recovered bool
			if patternBias == models.DirectionBearish {
				recovered = nextCandle.Close <= poiHigh
			} else {
				recovered = nextCandle.Close >= poiLow
			}

			if !recovered {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Float64("bos_close", bosCandle.Close).
					Float64("next_close", nextCandle.Close).
					Str("pattern_bias", patternBias).
					Msg("🚫 BOS closed beyond zone and didn't recover - OB/FVG skipped")
				return false
			}
			log.Debug().
				Int("zone", zoneIdx+1).
				Float64("bos_close", bosCandle.Close).
				Float64("next_close", nextCandle.Close).
				Msg("✅ BOS closed beyond zone but next candle recovered")
		}
	}

	log.Debug().
		Int("zone", zoneIdx+1).
		Float64("extreme_price", extremePrice).
		Float64("zone_low", poiLow).
		Float64("zone_high", poiHigh).
		Str("pattern_bias", patternBias).
		Msg("✅ BOS extreme touches liquidation zone (with recovery check passed)")
	return true
}
