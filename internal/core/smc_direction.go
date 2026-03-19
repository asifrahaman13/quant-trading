// Package core implements the pure SMC market structure algorithm for direction detection.
package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// SMCDirectionConfig holds configuration for SMC direction analysis.
type SMCDirectionConfig struct {
	SwingLookback int // Lookback for swing point detection (default: 5)
	MinSwings     int // Minimum swings required to establish direction (default: 2)
	MaxAgeCandles int // Maximum age of structure events to consider (0 = no limit)
	DebugEnabled  bool
}

// DefaultSMCDirectionConfig returns default configuration.
func DefaultSMCDirectionConfig() SMCDirectionConfig {
	return SMCDirectionConfig{
		SwingLookback: 5,
		MinSwings:     2,
		MaxAgeCandles: 0,
		DebugEnabled:  false,
	}
}

// SMCStructureEvent represents a BOS or CHOCH event in the market structure.
type SMCStructureEvent struct {
	Type           string  // models.StructureEventBOS or models.StructureEventCHOCH
	Direction      string  // Direction AFTER this event (bullish/bearish)
	SwingType      string  // models.SwingTypeHigh or models.SwingTypeLow - which swing was broken
	SwingPrice     float64 // Price of the broken swing
	SwingIndex     int     // Index of the broken swing candle
	BreakPrice     float64 // Price at which the break occurred
	BreakIndex     int     // Index of the break candle
	BreakTimestamp int64   // Timestamp of the break
}

// SMCDirectionResult contains the result of pure SMC direction analysis.
type SMCDirectionResult struct {
	Direction         string                 // Current market direction (bullish/bearish/unknown)
	PreviousDirection string                 // Direction before the latest event
	StructureEvents   []SMCStructureEvent    // All BOS/CHOCH events detected
	LatestEvent       *SMCStructureEvent     // Most recent structure event
	SwingHighs        []models.SwingPoint    // All swing highs detected
	SwingLows         []models.SwingPoint    // All swing lows detected
	BOSLevels         []models.BOSLevel      // BOS levels for downstream use
	InternalLevels    []models.InternalLevel // Internal levels between BOS
	HasCHOCH          bool                   // Whether a CHOCH was detected
	CHOCHFrom         string                 // Direction before CHOCH
	CHOCHTo           string                 // Direction after CHOCH
}

// AnalyzePureSMCDirection implements the pure SMC market structure algorithm.
// Algorithm:
// 1. Start with "unknown" direction
// 2. Find first two swing points to establish initial direction
// 3. Track BOS (continuation) and CHOCH (reversal) events
// 4. BOS breaking swing LOW = bearish (continuation in downtrend)
// 5. BOS breaking swing HIGH = bullish (continuation in uptrend)
// 6. CHOCH = direction flip (break of internal structure)
func AnalyzePureSMCDirection(candles CandleSlice, cfg SMCDirectionConfig) SMCDirectionResult {
	result := SMCDirectionResult{
		Direction:         models.DirectionUnknown,
		PreviousDirection: models.DirectionUnknown,
		StructureEvents:   []SMCStructureEvent{},
		SwingHighs:        []models.SwingPoint{},
		SwingLows:         []models.SwingPoint{},
		BOSLevels:         []models.BOSLevel{},
		InternalLevels:    []models.InternalLevel{},
	}

	if len(candles) < 30 {
		return result
	}

	// Step 1: Find all swing points
	swingCfg := models.SwingConfig{
		Lookback: cfg.SwingLookback,
	}
	swingHighs, swingLows := FindSwingPoints(candles, swingCfg)

	result.SwingHighs = swingHighs
	result.SwingLows = swingLows

	if len(swingHighs) < cfg.MinSwings || len(swingLows) < cfg.MinSwings {
		return result
	}

	// Step 2: Merge and sort all swings by index to process chronologically
	type swingPoint struct {
		index     int
		price     float64
		swingType string // models.SwingTypeHigh or models.SwingTypeLow
	}

	var allSwings []swingPoint
	for _, sh := range swingHighs {
		allSwings = append(allSwings, swingPoint{index: sh.Index, price: sh.Price, swingType: models.SwingTypeHigh})
	}
	for _, sl := range swingLows {
		allSwings = append(allSwings, swingPoint{index: sl.Index, price: sl.Price, swingType: models.SwingTypeLow})
	}

	// Sort by index (chronological order)
	for i := 0; i < len(allSwings)-1; i++ {
		for j := i + 1; j < len(allSwings); j++ {
			if allSwings[j].index < allSwings[i].index {
				allSwings[i], allSwings[j] = allSwings[j], allSwings[i]
			}
		}
	}

	if len(allSwings) < 2 {
		return result
	}

	// Step 3: Establish initial direction from first two swings
	// If first swing is HIGH followed by LOW -> bearish start
	// If first swing is LOW followed by HIGH -> bullish start
	currentDirection := models.DirectionUnknown

	// Find the first significant swing pair
	var lastSwingHigh *swingPoint
	var lastSwingLow *swingPoint

	for i := 0; i < len(allSwings); i++ {
		sw := allSwings[i]
		if sw.swingType == models.SwingTypeHigh {
			if lastSwingHigh == nil {
				lastSwingHigh = &allSwings[i]
			}
		} else {
			if lastSwingLow == nil {
				lastSwingLow = &allSwings[i]
			}
		}

		// Once we have both, determine initial direction
		if lastSwingHigh != nil && lastSwingLow != nil {
			if lastSwingHigh.index < lastSwingLow.index {
				// High came first, then low -> bearish structure starting
				currentDirection = models.DirectionBearish
			} else {
				// Low came first, then high -> bullish structure starting
				currentDirection = models.DirectionBullish
			}
			break
		}
	}

	if currentDirection == models.DirectionUnknown {
		return result
	}

	result.Direction = currentDirection
	result.PreviousDirection = currentDirection

	// Step 4: Process all swings to detect BOS and CHOCH
	// Track the "protected" swing levels
	var protectedHigh *swingPoint // In bearish: the swing high that shouldn't be broken
	var protectedLow *swingPoint  // In bullish: the swing low that shouldn't be broken

	// Initialize protected levels based on initial direction
	if currentDirection == models.DirectionBearish {
		protectedHigh = lastSwingHigh
	} else {
		protectedLow = lastSwingLow
	}

	// Track the latest swing of each type for BOS detection
	latestSwingHigh := lastSwingHigh
	latestSwingLow := lastSwingLow

	// Process remaining swings and candles for structure breaks
	startIdx := 0
	if lastSwingHigh != nil && lastSwingLow != nil {
		if lastSwingHigh.index > lastSwingLow.index {
			startIdx = lastSwingHigh.index + 1
		} else {
			startIdx = lastSwingLow.index + 1
		}
	}

	// Iterate through candles after initial structure is established
	for i := startIdx; i < len(candles); i++ {
		candle := candles[i]

		// Check for structure breaks based on current direction
		if currentDirection == models.DirectionBearish {
			// In bearish: look for BOS (break of swing low) or CHOCH (break of swing high)

			// BOS: Price closes below the latest swing low -> bearish continuation
			if latestSwingLow != nil && candle.Close < latestSwingLow.price {
				event := SMCStructureEvent{
					Type:           models.StructureEventBOS,
					Direction:      models.DirectionBearish,
					SwingType:      models.SwingTypeLow,
					SwingPrice:     latestSwingLow.price,
					SwingIndex:     latestSwingLow.index,
					BreakPrice:     candle.Close,
					BreakIndex:     i,
					BreakTimestamp: candle.Timestamp.Unix(),
				}
				result.StructureEvents = append(result.StructureEvents, event)
				result.BOSLevels = append(result.BOSLevels, models.BOSLevel{
					Index:     i,
					Price:     latestSwingLow.price,
					BOSPrice:  candle.Close,
					Timestamp: candle.Timestamp.Unix(),
				})

				// Update protected high to the swing high before this BOS
				if latestSwingHigh != nil {
					protectedHigh = latestSwingHigh
				}

				// Find new swing low after this BOS
				for j := i + 1; j < len(allSwings); j++ {
					if allSwings[j].swingType == models.SwingTypeLow && allSwings[j].index > i {
						latestSwingLow = &allSwings[j]
						break
					}
				}
			}

			// CHOCH: Price closes above the protected swing high -> flip to bullish
			if protectedHigh != nil && candle.Close > protectedHigh.price {
				previousDir := currentDirection
				currentDirection = models.DirectionBullish

				event := SMCStructureEvent{
					Type:           models.StructureEventCHOCH,
					Direction:      models.DirectionBullish,
					SwingType:      models.SwingTypeHigh,
					SwingPrice:     protectedHigh.price,
					SwingIndex:     protectedHigh.index,
					BreakPrice:     candle.Close,
					BreakIndex:     i,
					BreakTimestamp: candle.Timestamp.Unix(),
				}
				result.StructureEvents = append(result.StructureEvents, event)
				result.HasCHOCH = true
				result.CHOCHFrom = previousDir
				result.CHOCHTo = currentDirection

				// After CHOCH, update protected levels for new direction
				protectedLow = latestSwingLow
				protectedHigh = nil

				// Find new swing high after CHOCH
				for j := 0; j < len(allSwings); j++ {
					if allSwings[j].swingType == models.SwingTypeHigh && allSwings[j].index > i {
						latestSwingHigh = &allSwings[j]
						break
					}
				}
			}

		} else if currentDirection == models.DirectionBullish {
			// In bullish: look for BOS (break of swing high) or CHOCH (break of swing low)

			// BOS: Price closes above the latest swing high -> bullish continuation
			if latestSwingHigh != nil && candle.Close > latestSwingHigh.price {
				event := SMCStructureEvent{
					Type:           models.StructureEventBOS,
					Direction:      models.DirectionBullish,
					SwingType:      models.SwingTypeHigh,
					SwingPrice:     latestSwingHigh.price,
					SwingIndex:     latestSwingHigh.index,
					BreakPrice:     candle.Close,
					BreakIndex:     i,
					BreakTimestamp: candle.Timestamp.Unix(),
				}
				result.StructureEvents = append(result.StructureEvents, event)
				result.BOSLevels = append(result.BOSLevels, models.BOSLevel{
					Index:     i,
					Price:     latestSwingHigh.price,
					BOSPrice:  candle.Close,
					Timestamp: candle.Timestamp.Unix(),
				})

				// Update protected low to the swing low before this BOS
				if latestSwingLow != nil {
					protectedLow = latestSwingLow
				}

				// Find new swing high after this BOS
				for j := 0; j < len(allSwings); j++ {
					if allSwings[j].swingType == models.SwingTypeHigh && allSwings[j].index > i {
						latestSwingHigh = &allSwings[j]
						break
					}
				}
			}

			// CHOCH: Price closes below the protected swing low -> flip to bearish
			if protectedLow != nil && candle.Close < protectedLow.price {
				previousDir := currentDirection
				currentDirection = models.DirectionBearish

				event := SMCStructureEvent{
					Type:           models.StructureEventCHOCH,
					Direction:      models.DirectionBearish,
					SwingType:      models.SwingTypeLow,
					SwingPrice:     protectedLow.price,
					SwingIndex:     protectedLow.index,
					BreakPrice:     candle.Close,
					BreakIndex:     i,
					BreakTimestamp: candle.Timestamp.Unix(),
				}
				result.StructureEvents = append(result.StructureEvents, event)
				result.HasCHOCH = true
				result.CHOCHFrom = previousDir
				result.CHOCHTo = currentDirection

				// After CHOCH, update protected levels for new direction
				protectedHigh = latestSwingHigh
				protectedLow = nil

				// Find new swing low after CHOCH
				for j := 0; j < len(allSwings); j++ {
					if allSwings[j].swingType == models.SwingTypeLow && allSwings[j].index > i {
						latestSwingLow = &allSwings[j]
						break
					}
				}
			}
		}

		// Update latest swings as we encounter new ones
		for _, sw := range allSwings {
			if sw.index == i {
				if sw.swingType == models.SwingTypeHigh {
					latestSwingHigh = &sw
				} else {
					latestSwingLow = &sw
				}
			}
		}
	}

	// Set final direction and latest event
	result.Direction = currentDirection
	if len(result.StructureEvents) > 0 {
		lastEvent := result.StructureEvents[len(result.StructureEvents)-1]
		result.LatestEvent = &lastEvent

		// Set previous direction based on the event before the latest
		if len(result.StructureEvents) > 1 {
			result.PreviousDirection = result.StructureEvents[len(result.StructureEvents)-2].Direction
		}
	}

	// Calculate internal levels between consecutive BOS
	for i := 0; i < len(result.BOSLevels)-1; i++ {
		priorBOS := result.BOSLevels[i]
		nextBOS := result.BOSLevels[i+1]

		if nextBOS.Index-priorBOS.Index >= 2 {
			// Find internal level between these BOS
			// For bearish BOS chain: find highest high (internal high)
			// For bullish BOS chain: find lowest low (internal low)

			// Determine direction from the BOS events
			var internalPrice float64
			var internalIdx int

			// Check if this is a bearish or bullish BOS chain
			isBearish := false
			for _, event := range result.StructureEvents {
				if event.BreakIndex == priorBOS.Index && event.SwingType == models.SwingTypeLow {
					isBearish = true
					break
				}
			}

			if isBearish {
				// Find highest high between BOS (internal high for bearish)
				internalPrice = candles[priorBOS.Index+1].High
				internalIdx = priorBOS.Index + 1
				for j := priorBOS.Index + 1; j < nextBOS.Index; j++ {
					if candles[j].High > internalPrice {
						internalPrice = candles[j].High
						internalIdx = j
					}
				}
			} else {
				// Find lowest low between BOS (internal low for bullish)
				internalPrice = candles[priorBOS.Index+1].Low
				internalIdx = priorBOS.Index + 1
				for j := priorBOS.Index + 1; j < nextBOS.Index; j++ {
					if candles[j].Low < internalPrice {
						internalPrice = candles[j].Low
						internalIdx = j
					}
				}
			}

			result.InternalLevels = append(result.InternalLevels, models.InternalLevel{
				Price:     internalPrice,
				Index:     internalIdx,
				Timestamp: candles[internalIdx].Timestamp.Unix(),
				FromBOS:   i,
				ToBOS:     i + 1,
			})
		}
	}

	return result
}
