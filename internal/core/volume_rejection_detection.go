package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// VolumeRejectionConfig holds configuration for volume rejection detection.
type VolumeRejectionConfig struct {
	RejectionVolumeMult    float64 // Volume multiplier for rejection candle (2.0 = 2x avg)
	RejectionMinWickPct    float64 // Min wick % for rejection candle (0.30 = 30%)
	ConfirmationVolumeMult float64 // Volume multiplier for confirmation candle (1.5 = 1.5x avg)
	ConfirmationMinBodyPct float64 // Min body % for confirmation candle (0.80 = 80%)
	ConfirmationLookback   int     // Max candles to look for confirmation after rejection
	VolumeAvgPeriod        int     // Number of candles to calculate average volume
	MaxAgeCandles          int     // Max age of pattern from current candle
}

// DetectVolumeRejection detects volume rejection patterns with confirmation.
//
// Bearish Volume Rejection (in bearish HTF market):
//  1. Find a candle with 2x+ average volume AND upper wick > 30% of candle range (rejection at top)
//  2. Within next 5 candles, find a red candle with:
//     - Volume >= 1.5x average
//     - Body >= 80% of candle range (strong momentum, little wick)
//
// Bullish Volume Rejection (in bullish HTF market):
//  1. Find a candle with 2x+ average volume AND lower wick > 30% of candle range (rejection at bottom)
//  2. Within next 5 candles, find a green candle with:
//     - Volume >= 1.5x average
//     - Body >= 80% of candle range (strong momentum, little wick)
func DetectVolumeRejection(candles models.CandleSlice, htfDirection string, cfg VolumeRejectionConfig) models.VolumeRejectionResult {
	result := models.VolumeRejectionResult{
		Found: false,
	}

	minCandles := cfg.VolumeAvgPeriod + cfg.ConfirmationLookback + cfg.MaxAgeCandles + 1
	if len(candles) < minCandles {
		return result
	}

	// Calculate average volume over the configured period
	avgVolume := calculateAverageVolume(candles, cfg.VolumeAvgPeriod)
	if avgVolume <= 0 {
		return result
	}
	result.AverageVolume = avgVolume

	// Determine which direction to look for based on HTF direction
	// In bearish market: look for bearish rejection (upper wick rejection -> short)
	// In bullish market: look for bullish rejection (lower wick rejection -> long)
	lookForBearish := htfDirection == models.DirectionBearish || htfDirection == models.TradeSideShort
	lookForBullish := htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong

	if !lookForBearish && !lookForBullish {
		return result
	}

	// Search for rejection candle starting from recent candles
	// We need to find patterns within maxAgeCandles from the current (last) candle
	lastIdx := len(candles) - 1
	searchStartIdx := lastIdx - cfg.MaxAgeCandles
	if searchStartIdx < cfg.VolumeAvgPeriod {
		searchStartIdx = cfg.VolumeAvgPeriod
	}

	// Use ALL candles to determine if rejection candle is at extreme point
	// This ensures we catch the actual top/bottom of the entire move
	extremeLookback := lastIdx // All candles from start to rejection candle

	// Search from most recent backwards to find the freshest pattern
	for rejIdx := lastIdx; rejIdx >= searchStartIdx; rejIdx-- {
		rejCandle := candles[rejIdx]
		candleRange := rejCandle.High - rejCandle.Low
		if candleRange <= 0 {
			continue
		}

		// Check if this candle has high volume (>= rejection_volume_mult * avg)
		if rejCandle.Volume < avgVolume*cfg.RejectionVolumeMult {
			continue
		}

		// Calculate wick percentages
		upperWick := rejCandle.High - max(rejCandle.Open, rejCandle.Close)
		lowerWick := min(rejCandle.Open, rejCandle.Close) - rejCandle.Low
		upperWickPct := upperWick / candleRange
		lowerWickPct := lowerWick / candleRange

		var isRejectionCandle bool
		var direction string

		if lookForBearish && upperWickPct >= cfg.RejectionMinWickPct {
			// Bearish rejection: upper wick >= 30% (rejection at top)
			// Validate: rejection candle must be the HIGHEST point among ALL candles
			if isHighestInRange(candles, rejIdx, extremeLookback) {
				isRejectionCandle = true
				direction = models.DirectionBearish
			}
		} else if lookForBullish && lowerWickPct >= cfg.RejectionMinWickPct {
			// Bullish rejection: lower wick >= 30% (rejection at bottom)
			// Validate: rejection candle must be the LOWEST point among ALL candles
			if isLowestInRange(candles, rejIdx, extremeLookback) {
				isRejectionCandle = true
				direction = models.DirectionBullish
			}
		}

		if !isRejectionCandle {
			continue
		}

		// Found a rejection candle, now look for confirmation within next N candles
		confirmEndIdx := rejIdx + cfg.ConfirmationLookback
		if confirmEndIdx > lastIdx {
			confirmEndIdx = lastIdx
		}

		for confIdx := rejIdx + 1; confIdx <= confirmEndIdx; confIdx++ {
			confCandle := candles[confIdx]
			confRange := confCandle.High - confCandle.Low
			if confRange <= 0 {
				continue
			}

			// Check volume requirement
			if confCandle.Volume < avgVolume*cfg.ConfirmationVolumeMult {
				continue
			}

			// Calculate body percentage
			body := abs(confCandle.Close - confCandle.Open)
			bodyPct := body / confRange

			// Check body requirement (>= 80%)
			if bodyPct < cfg.ConfirmationMinBodyPct {
				continue
			}

			// Check candle color matches direction
			isBullishCandle := confCandle.Close > confCandle.Open
			isBearishCandle := confCandle.Close < confCandle.Open

			if direction == models.DirectionBearish && !isBearishCandle {
				continue
			}
			if direction == models.DirectionBullish && !isBullishCandle {
				continue
			}

			// Found valid confirmation candle!
			result.Found = true
			result.Direction = direction

			// Rejection candle info
			result.RejectionCandleIdx = rejIdx
			result.RejectionCandleTime = rejCandle.Timestamp.Unix()
			result.RejectionHigh = rejCandle.High
			result.RejectionLow = rejCandle.Low
			result.RejectionOpen = rejCandle.Open
			result.RejectionClose = rejCandle.Close
			result.RejectionVolume = rejCandle.Volume
			if direction == models.DirectionBearish {
				result.RejectionWickPct = upperWickPct
			} else {
				result.RejectionWickPct = lowerWickPct
			}

			// Confirmation candle info
			result.ConfirmationCandleIdx = confIdx
			result.ConfirmationCandleTime = confCandle.Timestamp.Unix()
			result.ConfirmationHigh = confCandle.High
			result.ConfirmationLow = confCandle.Low
			result.ConfirmationOpen = confCandle.Open
			result.ConfirmationClose = confCandle.Close
			result.ConfirmationVolume = confCandle.Volume
			result.ConfirmationBodyPct = bodyPct

			// Trade levels
			result.EntryPrice = confCandle.Close

			// Stop loss: beyond the rejection candle's wick
			if direction == models.DirectionBearish {
				// Short trade: SL above rejection high
				result.StopLoss = rejCandle.High
			} else {
				// Long trade: SL below rejection low
				result.StopLoss = rejCandle.Low
			}

			// Total candles for age calculation
			result.TotalCandles = len(candles)

			return result
		}
	}

	return result
}

// DetectVolumeRejectionInZone detects volume rejection patterns where the rejection
// candle's wick touches the specified liquidation zone.
//
// For Bearish (resistance zone):
//   - Upper wick must touch or exceed zone low (rejection at resistance)
//
// For Bullish (support zone):
//   - Lower wick must touch or go below zone high (rejection at support)
func DetectVolumeRejectionInZone(candles models.CandleSlice, htfDirection string, cfg VolumeRejectionConfig, zoneLow, zoneHigh float64) models.VolumeRejectionResult {
	result := models.VolumeRejectionResult{
		Found: false,
	}

	minCandles := cfg.VolumeAvgPeriod + cfg.ConfirmationLookback + cfg.MaxAgeCandles + 1
	if len(candles) < minCandles {
		return result
	}

	// Calculate average volume over the configured period
	avgVolume := calculateAverageVolume(candles, cfg.VolumeAvgPeriod)
	if avgVolume <= 0 {
		return result
	}
	result.AverageVolume = avgVolume

	// Determine which direction to look for based on HTF direction
	// In bearish market: look for bearish rejection (upper wick rejection at resistance -> short)
	// In bullish market: look for bullish rejection (lower wick rejection at support -> long)
	lookForBearish := htfDirection == models.DirectionBearish || htfDirection == models.TradeSideShort
	lookForBullish := htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong

	if !lookForBearish && !lookForBullish {
		return result
	}

	// Search for rejection candle starting from recent candles
	lastIdx := len(candles) - 1
	searchStartIdx := lastIdx - cfg.MaxAgeCandles
	if searchStartIdx < cfg.VolumeAvgPeriod {
		searchStartIdx = cfg.VolumeAvgPeriod
	}

	// Use ALL candles to determine if rejection candle is at extreme point
	// This ensures we catch the actual top/bottom of the entire move
	extremeLookback := lastIdx // All candles from start to rejection candle

	// Search from most recent backwards to find the freshest pattern
	for rejIdx := lastIdx; rejIdx >= searchStartIdx; rejIdx-- {
		rejCandle := candles[rejIdx]
		candleRange := rejCandle.High - rejCandle.Low
		if candleRange <= 0 {
			continue
		}

		// Check if this candle has high volume (>= rejection_volume_mult * avg)
		if rejCandle.Volume < avgVolume*cfg.RejectionVolumeMult {
			continue
		}

		// Calculate wick percentages
		upperWick := rejCandle.High - max(rejCandle.Open, rejCandle.Close)
		lowerWick := min(rejCandle.Open, rejCandle.Close) - rejCandle.Low
		upperWickPct := upperWick / candleRange
		lowerWickPct := lowerWick / candleRange

		var isRejectionCandle bool
		var touchesZone bool
		var direction string

		if lookForBearish && upperWickPct >= cfg.RejectionMinWickPct {
			// Bearish rejection: upper wick >= 30% (rejection at top)
			// Check if upper wick touches the resistance zone
			// The high of the candle should be >= zone low (touching or inside the zone)
			touchesZone = rejCandle.High >= zoneLow
			if touchesZone {
				// Validate: rejection candle must be the HIGHEST point among ALL candles
				isHighest := isHighestInRange(candles, rejIdx, extremeLookback)
				if isHighest {
					isRejectionCandle = true
					direction = models.DirectionBearish
				}
			}
		} else if lookForBullish && lowerWickPct >= cfg.RejectionMinWickPct {
			// Bullish rejection: lower wick >= 30% (rejection at bottom)
			// Check if lower wick touches the support zone
			// The low of the candle should be <= zone high (touching or inside the zone)
			touchesZone = rejCandle.Low <= zoneHigh
			if touchesZone {
				// Validate: rejection candle must be the LOWEST point among ALL candles
				isLowest := isLowestInRange(candles, rejIdx, extremeLookback)
				if isLowest {
					isRejectionCandle = true
					direction = models.DirectionBullish
				}
			}
		}

		if !isRejectionCandle {
			continue
		}

		// Found a rejection candle that touches the zone, now look for confirmation
		confirmEndIdx := rejIdx + cfg.ConfirmationLookback
		if confirmEndIdx > lastIdx {
			confirmEndIdx = lastIdx
		}

		for confIdx := rejIdx + 1; confIdx <= confirmEndIdx; confIdx++ {
			confCandle := candles[confIdx]
			confRange := confCandle.High - confCandle.Low
			if confRange <= 0 {
				continue
			}

			// Check volume requirement
			if confCandle.Volume < avgVolume*cfg.ConfirmationVolumeMult {
				continue
			}

			// Calculate body percentage
			body := abs(confCandle.Close - confCandle.Open)
			bodyPct := body / confRange

			// Check body requirement (>= 80%)
			if bodyPct < cfg.ConfirmationMinBodyPct {
				continue
			}

			// Check candle color matches direction
			isBullishCandle := confCandle.Close > confCandle.Open
			isBearishCandle := confCandle.Close < confCandle.Open

			if direction == models.DirectionBearish && !isBearishCandle {
				continue
			}
			if direction == models.DirectionBullish && !isBullishCandle {
				continue
			}

			// Found valid confirmation candle!
			result.Found = true
			result.Direction = direction

			// Rejection candle info
			result.RejectionCandleIdx = rejIdx
			result.RejectionCandleTime = rejCandle.Timestamp.Unix()
			result.RejectionHigh = rejCandle.High
			result.RejectionLow = rejCandle.Low
			result.RejectionOpen = rejCandle.Open
			result.RejectionClose = rejCandle.Close
			result.RejectionVolume = rejCandle.Volume
			if direction == models.DirectionBearish {
				result.RejectionWickPct = upperWickPct
			} else {
				result.RejectionWickPct = lowerWickPct
			}

			// Confirmation candle info
			result.ConfirmationCandleIdx = confIdx
			result.ConfirmationCandleTime = confCandle.Timestamp.Unix()
			result.ConfirmationHigh = confCandle.High
			result.ConfirmationLow = confCandle.Low
			result.ConfirmationOpen = confCandle.Open
			result.ConfirmationClose = confCandle.Close
			result.ConfirmationVolume = confCandle.Volume
			result.ConfirmationBodyPct = bodyPct

			// Trade levels
			result.EntryPrice = confCandle.Close

			// Stop loss: beyond the rejection candle's wick
			if direction == models.DirectionBearish {
				// Short trade: SL above rejection high
				result.StopLoss = rejCandle.High
			} else {
				// Long trade: SL below rejection low
				result.StopLoss = rejCandle.Low
			}

			// Total candles for age calculation
			result.TotalCandles = len(candles)

			return result
		}
	}

	return result
}

// calculateAverageVolume calculates the average volume over the last N candles
// excluding the most recent candle (to avoid including current candle in average)
func calculateAverageVolume(candles models.CandleSlice, period int) float64 {
	if len(candles) < period+1 {
		return 0
	}

	var totalVolume float64
	startIdx := len(candles) - period - 1
	endIdx := len(candles) - 1

	for i := startIdx; i < endIdx; i++ {
		totalVolume += candles[i].Volume
	}

	return totalVolume / float64(period)
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// isHighestInRange checks if the candle at idx has the highest HIGH among ALL candles.
// This validates that the rejection candle is at the absolute highest point.
func isHighestInRange(candles models.CandleSlice, idx int, _ int) bool {
	if idx < 0 || idx >= len(candles) {
		return false
	}

	targetHigh := candles[idx].High

	// Check ALL candles in the dataset
	for i := 0; i < len(candles); i++ {
		if i == idx {
			continue // Skip the target candle itself
		}
		if candles[i].High > targetHigh {
			return false
		}
	}

	return true
}

// isLowestInRange checks if the candle at idx has the lowest LOW among ALL candles.
// This validates that the rejection candle is at the absolute lowest point.
func isLowestInRange(candles models.CandleSlice, idx int, _ int) bool {
	if idx < 0 || idx >= len(candles) {
		return false
	}

	targetLow := candles[idx].Low

	// Check ALL candles in the dataset
	for i := 0; i < len(candles); i++ {
		if i == idx {
			continue // Skip the target candle itself
		}
		if candles[i].Low < targetLow {
			return false
		}
	}

	return true
}
