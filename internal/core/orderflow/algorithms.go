// Package orderflow provides algorithms for analyzing orderflow data.
package orderflow

import (
	"fmt"
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// DetectDeltaDivergence detects delta divergence patterns.
// Delta divergence is the #1 professional signal - when price and delta disagree, delta wins.
//
// Bullish divergence (at bottom):
//   - Price makes LOWER LOW
//   - But cumulative delta makes HIGHER LOW (less selling pressure)
//   - Sellers losing conviction = reversal up
//
// Bearish divergence (at top):
//   - Price makes HIGHER HIGH
//   - But cumulative delta makes LOWER HIGH (less buying pressure)
//   - Buyers losing conviction = reversal down
func DetectDeltaDivergence(candles []models.FootprintCandle, atr float64, cfg DeltaDivergenceConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles {
		return nil
	}

	lookback := candles[len(candles)-cfg.LookbackCandles:]
	minSwing := atr * cfg.MinSwingSize

	// Find swing highs and lows with their cumulative deltas
	type swingPoint struct {
		price float64
		delta float64
		idx   int
	}

	var swingHighs, swingLows []swingPoint
	var cumulativeDelta float64

	for i, c := range lookback {
		cumulativeDelta += c.Delta

		// Check for swing high (higher than neighbors)
		if i >= 2 && i < len(lookback)-2 {
			if c.High > lookback[i-1].High && c.High > lookback[i-2].High &&
				c.High > lookback[i+1].High && c.High > lookback[i+2].High {
				swingHighs = append(swingHighs, swingPoint{c.High, cumulativeDelta, i})
			}
			// Check for swing low (lower than neighbors)
			if c.Low < lookback[i-1].Low && c.Low < lookback[i-2].Low &&
				c.Low < lookback[i+1].Low && c.Low < lookback[i+2].Low {
				swingLows = append(swingLows, swingPoint{c.Low, cumulativeDelta, i})
			}
		}
	}

	// Need at least 2 swing points to detect divergence
	if len(swingHighs) < 2 && len(swingLows) < 2 {
		return nil
	}

	// Check for bearish divergence (higher high in price, lower high in delta)
	if len(swingHighs) >= 2 {
		prev := swingHighs[len(swingHighs)-2]
		curr := swingHighs[len(swingHighs)-1]

		priceDiff := curr.price - prev.price
		deltaDiff := curr.delta - prev.delta

		// Price made higher high but delta made lower high
		if priceDiff > minSwing && deltaDiff < 0 {
			divergencePct := math.Abs(deltaDiff/prev.delta) * 100
			if divergencePct >= cfg.DivergencePct {
				return &models.OrderflowSignal{
					Direction:   models.OrderflowDirectionShort,
					Algorithm:   models.AlgoDeltaDivergence,
					Description: fmt.Sprintf("Bearish delta divergence: price +%.2f but delta -%.1f%% (buyers exhausted)", priceDiff, divergencePct),
					Timestamp:   lookback[len(lookback)-1].Timestamp,
				}
			}
		}
	}

	// Check for bullish divergence (lower low in price, higher low in delta)
	if len(swingLows) >= 2 {
		prev := swingLows[len(swingLows)-2]
		curr := swingLows[len(swingLows)-1]

		priceDiff := curr.price - prev.price
		deltaDiff := curr.delta - prev.delta

		// Price made lower low but delta made higher low
		if priceDiff < -minSwing && deltaDiff > 0 {
			divergencePct := math.Abs(deltaDiff/math.Abs(prev.delta)) * 100
			if divergencePct >= cfg.DivergencePct {
				return &models.OrderflowSignal{
					Direction:   models.OrderflowDirectionLong,
					Algorithm:   models.AlgoDeltaDivergence,
					Description: fmt.Sprintf("Bullish delta divergence: price %.2f but delta +%.1f%% (sellers exhausted)", priceDiff, divergencePct),
					Timestamp:   lookback[len(lookback)-1].Timestamp,
				}
			}
		}
	}

	return nil
}

// DetectDeltaExhaustion detects delta exhaustion patterns with wick analysis.
// Delta exhaustion occurs when aggressive traders push hard but price stops responding.
//
// Bullish reversal (bottom):
//   - Price trending DOWN (lower lows)
//   - Delta strongly NEGATIVE (sellers aggressive)
//   - Price STOPS making new lows (stalls)
//   - Candle closes with small body or bullish
//   - Long lower wick (rejection)
//
// Bearish reversal (top):
//   - Price trending UP (higher highs)
//   - Delta strongly POSITIVE (buyers aggressive)
//   - Price STOPS making new highs (stalls)
//   - Candle closes with small body or bearish
//   - Long upper wick (rejection)
func DetectDeltaExhaustion(candles []models.FootprintCandle, atr float64, cfg DeltaExhaustionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	// Get the most recent candle (signal candle)
	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1 : len(candles)-1]

	// Calculate cumulative delta and price trend over lookback
	var cumulativeDelta float64
	var priceChange float64
	var lowestLow, highestHigh float64

	lowestLow = lookback[0].Low
	highestHigh = lookback[0].High

	for _, c := range lookback {
		cumulativeDelta += c.Delta
		if c.Low < lowestLow {
			lowestLow = c.Low
		}
		if c.High > highestHigh {
			highestHigh = c.High
		}
	}

	priceChange = lookback[len(lookback)-1].Close - lookback[0].Open

	// Calculate total volume for threshold
	var totalVolume float64
	for _, c := range lookback {
		totalVolume += c.TotalVolume()
	}

	// Check delta threshold (as percentage of total volume)
	deltaPercent := 0.0
	if totalVolume > 0 {
		deltaPercent = (cumulativeDelta / totalVolume) * 100
	}

	// Check for price stall (current candle range < ATR * multiplier)
	priceStall := current.Range() < atr*cfg.PriceStallATRMult

	// Check body ratio (small body = indecision)
	smallBody := current.BodyRatio() < cfg.BodyRatioMax

	// Calculate wick ratios for rejection analysis
	candleRange := current.Range()
	var lowerWickRatio, upperWickRatio float64
	if candleRange > 0 {
		lowerWick := math.Min(current.Open, current.Close) - current.Low
		upperWick := current.High - math.Max(current.Open, current.Close)
		lowerWickRatio = lowerWick / candleRange
		upperWickRatio = upperWick / candleRange
	}

	// Detect bullish exhaustion (sellers exhausted at bottom)
	if priceChange < 0 && // Price was going down
		deltaPercent < -cfg.MinDeltaThresholdPct && // Strong negative delta (sellers aggressive)
		current.Low > lowestLow && // Current candle didn't make new low
		(priceStall || smallBody) { // Price stalling

		// Check for rejection wick (long lower wick = buyers stepping in)
		hasRejectionWick := lowerWickRatio >= cfg.MinWickRatio

		if hasRejectionWick || cfg.MinWickRatio == 0 {
			return &models.OrderflowSignal{
				Direction:   models.OrderflowDirectionLong,
				Algorithm:   models.AlgoDeltaExhaustion,
				Description: fmt.Sprintf("Bullish delta exhaustion: delta=%.1f%%, wick=%.0f%%, sellers trapped", deltaPercent, lowerWickRatio*100),
				Timestamp:   current.Timestamp,
			}
		}
	}

	// Detect bearish exhaustion (buyers exhausted at top)
	if priceChange > 0 && // Price was going up
		deltaPercent > cfg.MinDeltaThresholdPct && // Strong positive delta (buyers aggressive)
		current.High < highestHigh && // Current candle didn't make new high
		(priceStall || smallBody) { // Price stalling

		// Check for rejection wick (long upper wick = sellers stepping in)
		hasRejectionWick := upperWickRatio >= cfg.MinWickRatio

		if hasRejectionWick || cfg.MinWickRatio == 0 {
			return &models.OrderflowSignal{
				Direction:   models.OrderflowDirectionShort,
				Algorithm:   models.AlgoDeltaExhaustion,
				Description: fmt.Sprintf("Bearish delta exhaustion: delta=+%.1f%%, wick=%.0f%%, buyers trapped", deltaPercent, upperWickRatio*100),
				Timestamp:   current.Timestamp,
			}
		}
	}

	return nil
}

// DetectAbsorption detects absorption patterns over multiple candles.
// Absorption is one of the strongest reversal signals - large limit orders absorb aggressive market orders.
//
// Bearish absorption (at resistance):
//   - High buy volume (aggressive buyers) over multiple candles
//   - Delta POSITIVE (more buying)
//   - But candles close BEARISH or fail to progress
//   - Large volume at the high of candles
//
// Bullish absorption (at support):
//   - High sell volume (aggressive sellers) over multiple candles
//   - Delta NEGATIVE (more selling)
//   - But candles close BULLISH or fail to progress
//   - Large volume at the low of candles
func DetectAbsorption(candles []models.FootprintCandle, atr float64, cfg AbsorptionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	// Get recent candles for multi-candle absorption check
	minAbsorptionCandles := cfg.MinAbsorptionCandles
	if minAbsorptionCandles < 1 {
		minAbsorptionCandles = 1
	}

	// Ensure we have enough candles
	if len(candles) < cfg.LookbackCandles+minAbsorptionCandles {
		return nil
	}

	lookback := candles[len(candles)-cfg.LookbackCandles-minAbsorptionCandles : len(candles)-minAbsorptionCandles]
	absorptionCandles := candles[len(candles)-minAbsorptionCandles:]

	// Calculate average volume from lookback
	var avgVolume float64
	for _, c := range lookback {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback))

	// Track absorption characteristics across multiple candles
	var totalVolume, totalDelta float64
	var volumeAtHigh, volumeAtLow float64
	var bearishCloses, bullishCloses int
	var priceProgress float64

	for i, c := range absorptionCandles {
		totalVolume += c.TotalVolume()
		totalDelta += c.Delta

		// Calculate volume at extremes
		highLevels := c.GetLevelsInRange(c.High-atr*0.1, c.High)
		lowLevels := c.GetLevelsInRange(c.Low, c.Low+atr*0.1)

		for _, l := range highLevels {
			volumeAtHigh += l.TotalVolume()
		}
		for _, l := range lowLevels {
			volumeAtLow += l.TotalVolume()
		}

		if c.IsBearish() {
			bearishCloses++
		} else if c.IsBullish() {
			bullishCloses++
		}

		if i > 0 {
			priceProgress += c.Close - absorptionCandles[i-1].Close
		}
	}

	// Check for volume spike across absorption candles
	avgAbsorptionVolume := totalVolume / float64(len(absorptionCandles))
	if avgAbsorptionVolume < avgVolume*cfg.MinVolumeMult {
		return nil // Not enough volume
	}

	// Detect bearish absorption (at top)
	// Positive delta (buyers aggressive) but price not progressing up
	if totalDelta > 0 && // Positive delta (buyers aggressive)
		bearishCloses >= minAbsorptionCandles/2 && // Majority bearish closes
		volumeAtHigh/totalVolume >= cfg.MinAbsorptionRatio && // Volume concentrated at high
		priceProgress <= atr*0.2 { // Price not progressing up

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bearish absorption (%d candles): %.0f%% vol at high, delta +%.1f, no progress", len(absorptionCandles), (volumeAtHigh/totalVolume)*100, totalDelta),
			Timestamp:   absorptionCandles[len(absorptionCandles)-1].Timestamp,
		}
	}

	// Detect bullish absorption (at bottom)
	// Negative delta (sellers aggressive) but price not progressing down
	if totalDelta < 0 && // Negative delta (sellers aggressive)
		bullishCloses >= minAbsorptionCandles/2 && // Majority bullish closes
		volumeAtLow/totalVolume >= cfg.MinAbsorptionRatio && // Volume concentrated at low
		priceProgress >= -atr*0.2 { // Price not progressing down

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bullish absorption (%d candles): %.0f%% vol at low, delta %.1f, no progress", len(absorptionCandles), (volumeAtLow/totalVolume)*100, totalDelta),
			Timestamp:   absorptionCandles[len(absorptionCandles)-1].Timestamp,
		}
	}

	return nil
}

// DetectImbalanceFlip detects diagonal imbalance flip patterns at the liquidation zone.
// Uses professional footprint diagonal imbalance method:
// - Buy Imbalance: BuyVol[N] vs SellVol[N+1] (buyers overwhelming sellers above)
// - Sell Imbalance: SellVol[N] vs BuyVol[N-1] (sellers overwhelming buyers below)
//
// SIGNIFICANCE CHECK: Imbalance volume must be >= MinImbalanceVolumeMult * average level volume
// This ensures we only count imbalances that are actually meaningful relative to recent activity.
//
// Bearish flip (at resistance zone):
//   - Previous candles had buy imbalances (buyers aggressive)
//   - Current candle shows DOMINANT sell imbalances (more sell than buy imbalances)
//   - Delta confirms (negative delta for bearish flip)
//   - Sellers stepping in = reversal down
//
// Bullish flip (at support zone):
//   - Previous candles had sell imbalances (sellers aggressive)
//   - Current candle shows DOMINANT buy imbalances (more buy than sell imbalances)
//   - Delta confirms (positive delta for bullish flip)
//   - Buyers stepping in = reversal up
func DetectImbalanceFlip(candles []models.FootprintCandle, cfg ImbalanceFlipConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles {
		return nil
	}

	// Use lookback candles to calculate average level volume for significance
	lookbackCandles := candles[len(candles)-cfg.LookbackCandles:]

	// Calculate average level volume across all lookback candles
	avgLevelVolume := calculateAvgLevelVolume(lookbackCandles)
	if avgLevelVolume == 0 {
		return nil
	}

	// Minimum volume for an imbalance to be SIGNIFICANT
	// Must be >= MinImbalanceVolumeMult * average level volume
	minSignificantVolume := avgLevelVolume * cfg.MinImbalanceVolumeMult
	if minSignificantVolume < 1 {
		minSignificantVolume = avgLevelVolume * 1.5 // Default to 1.5x if not configured
	}

	// Only check last 2 candles (max age = 2)
	current := candles[len(candles)-1]
	previous := candles[len(candles)-2]

	// Count SIGNIFICANT diagonal imbalances in previous candle (establishes the trend)
	prevBuyImb, prevSellImb := countSignificantDiagonalImbalances(previous, cfg.ImbalanceRatio, minSignificantVolume)

	// Count SIGNIFICANT diagonal imbalances in current candle (the flip)
	currBuyImb, currSellImb := countSignificantDiagonalImbalances(current, cfg.ImbalanceRatio, minSignificantVolume)

	// Detect bullish flip: previous had sell imbalances, now buy imbalances DOMINATE
	// Requirements:
	// 1. Previous candle had enough SIGNIFICANT sell imbalances (trend)
	// 2. Current candle has enough SIGNIFICANT buy imbalances (flip)
	// 3. Current buy imbalances > current sell imbalances (dominance)
	// 4. Current delta is positive (buyers winning)
	if prevSellImb >= cfg.MinImbalancesTrend &&
		currBuyImb >= cfg.MinFlipImbalances &&
		currBuyImb > currSellImb && // Buy imbalances must dominate
		current.Delta > 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bullish imbalance flip: %d sell→%d buy (delta +%.0f, minVol=%.0f)", prevSellImb, currBuyImb, current.Delta, minSignificantVolume),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish flip: previous had buy imbalances, now sell imbalances DOMINATE
	// Requirements:
	// 1. Previous candle had enough SIGNIFICANT buy imbalances (trend)
	// 2. Current candle has enough SIGNIFICANT sell imbalances (flip)
	// 3. Current sell imbalances > current buy imbalances (dominance)
	// 4. Current delta is negative (sellers winning)
	if prevBuyImb >= cfg.MinImbalancesTrend &&
		currSellImb >= cfg.MinFlipImbalances &&
		currSellImb > currBuyImb && // Sell imbalances must dominate
		current.Delta < 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bearish imbalance flip: %d buy→%d sell (delta %.0f, minVol=%.0f)", prevBuyImb, currSellImb, current.Delta, minSignificantVolume),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

// DetectVolumeSpikeNoProgress detects volume spike with no price progress.
// When there's a huge volume spike but price barely moves, it indicates absorption.
//
// Pattern:
//   - Huge volume (2x+ average)
//   - Small candle body
//   - Price doesn't progress
//   - Reversal imminent
func DetectVolumeSpikeNoProgress(candles []models.FootprintCandle, atr float64, cfg VolumeSpikeNoProgressConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1 : len(candles)-1]

	// Calculate average volume
	var avgVolume float64
	for _, c := range lookback {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback))

	currentVolume := current.TotalVolume()

	// Check for volume spike
	if currentVolume < avgVolume*cfg.VolumeSpikeMult {
		return nil // Not a volume spike
	}

	// Check for small body (no progress)
	bodySize := current.BodySize()
	candleRange := current.Range()

	if bodySize > atr*cfg.MaxBodyATRRatio {
		return nil // Body too large
	}

	if candleRange > atr*cfg.MaxRangeATRRatio {
		return nil // Range too large
	}

	// Determine direction based on candle close and delta
	// If delta positive but small/bearish candle = bearish reversal
	// If delta negative but small/bullish candle = bullish reversal
	if current.Delta > 0 && (current.IsBearish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bearish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	if current.Delta < 0 && (current.IsBullish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bullish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	return nil // No clear signal
}

// DetectStackedImbalanceFailure detects stacked imbalance failure patterns.
// Stacked imbalances (3+ consecutive levels) are strong signals.
// When price fails to follow through, it's a powerful reversal signal.
//
// SIGNIFICANCE CHECK: Imbalance volume must be >= MinImbalanceVolumeMult * average level volume
// This ensures we only count imbalances that are actually meaningful relative to recent activity.
//
// Bearish failure:
//   - Stacked BUY imbalances appear (bullish signal)
//   - Price does NOT go up
//   - Price goes DOWN instead
//   - Trapped buyers = reversal down
//
// Bullish failure:
//   - Stacked SELL imbalances appear (bearish signal)
//   - Price does NOT go down
//   - Price goes UP instead
//   - Trapped sellers = reversal up
func DetectStackedImbalanceFailure(candles []models.FootprintCandle, atr float64, cfg StackedImbalanceFailureConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.FailureCandles+2 {
		return nil
	}

	// Calculate average level volume from recent candles for significance check
	lookbackStart := len(candles) - cfg.FailureCandles - 10 // Use 10 candles before signal for baseline
	if lookbackStart < 0 {
		lookbackStart = 0
	}
	lookbackCandles := candles[lookbackStart : len(candles)-cfg.FailureCandles]
	avgLevelVolume := calculateAvgLevelVolume(lookbackCandles)

	// Minimum volume for an imbalance to be SIGNIFICANT
	minSignificantVolume := avgLevelVolume * cfg.MinImbalanceVolumeMult
	if minSignificantVolume < 1 && avgLevelVolume > 0 {
		minSignificantVolume = avgLevelVolume * 1.5 // Default to 1.5x if not configured
	}

	// Look at the candle where stacked imbalances appeared
	signalCandle := candles[len(candles)-cfg.FailureCandles-1]
	confirmationCandles := candles[len(candles)-cfg.FailureCandles:]

	// Find SIGNIFICANT stacked imbalances in signal candle
	stackedBuy, stackedSell := findSignificantStackedImbalances(signalCandle, cfg.ImbalanceRatio, cfg.MinStackedLevels, minSignificantVolume)

	if !stackedBuy && !stackedSell {
		return nil // No significant stacked imbalances
	}

	// Calculate price movement after stacked imbalances
	var priceMove float64
	for _, c := range confirmationCandles {
		priceMove += c.Close - c.Open
	}

	// Detect bullish failure (stacked sell imbalances but price went up)
	if stackedSell && priceMove > atr*cfg.FailureATRMult {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoStackedImbalanceFailure,
			Description: fmt.Sprintf("Bullish stacked imbalance failure: sellers trapped, price +%.2f (minVol=%.0f)", priceMove, minSignificantVolume),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
		}
	}

	// Detect bearish failure (stacked buy imbalances but price went down)
	if stackedBuy && priceMove < -atr*cfg.FailureATRMult {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoStackedImbalanceFailure,
			Description: fmt.Sprintf("Bearish stacked imbalance failure: buyers trapped, price %.2f (minVol=%.0f)", priceMove, minSignificantVolume),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
		}
	}

	return nil
}

// calculateAvgLevelVolume calculates the average volume per price level across candles.
// This is used to determine what constitutes a "significant" imbalance.
func calculateAvgLevelVolume(candles []models.FootprintCandle) float64 {
	var totalVolume float64
	var totalLevels int

	for _, c := range candles {
		for _, level := range c.Levels {
			totalVolume += level.TotalVolume()
			totalLevels++
		}
	}

	if totalLevels == 0 {
		return 0
	}
	return totalVolume / float64(totalLevels)
}

// countSignificantDiagonalImbalances counts diagonal imbalances that meet the significance threshold.
// An imbalance is significant if its dominant volume >= minSignificantVolume.
func countSignificantDiagonalImbalances(candle models.FootprintCandle, ratio float64, minSignificantVolume float64) (buyCount, sellCount int) {
	imbalances := candle.GetDiagonalImbalances(ratio, minSignificantVolume)
	for _, imb := range imbalances {
		// Only count if the dominant volume is significant
		if imb.Volume >= minSignificantVolume {
			if imb.IsBuy {
				buyCount++
			} else {
				sellCount++
			}
		}
	}
	return
}

// findSignificantStackedImbalances finds stacked imbalances that meet the significance threshold.
func findSignificantStackedImbalances(candle models.FootprintCandle, ratio float64, minLevels int, minSignificantVolume float64) (stackedBuy, stackedSell bool) {
	if len(candle.Levels) < minLevels {
		return false, false
	}

	// Sort levels by price ascending
	levels := make([]models.PriceLevel, len(candle.Levels))
	copy(levels, candle.Levels)

	// Bubble sort by price
	for i := 0; i < len(levels)-1; i++ {
		for j := 0; j < len(levels)-i-1; j++ {
			if levels[j].Price > levels[j+1].Price {
				levels[j], levels[j+1] = levels[j+1], levels[j]
			}
		}
	}

	// Check for consecutive SIGNIFICANT imbalances (must be adjacent price levels)
	consecutiveBuy := 0
	consecutiveSell := 0
	maxConsecutiveBuy := 0
	maxConsecutiveSell := 0

	for _, level := range levels {
		isBuy, isSell := level.IsImbalance(ratio)

		// Check if the imbalance is significant (dominant volume >= threshold)
		dominantVol := level.BuyVol
		if isSell {
			dominantVol = level.SellVol
		}
		isSignificant := dominantVol >= minSignificantVolume

		if isBuy && isSignificant {
			consecutiveBuy++
			consecutiveSell = 0
			if consecutiveBuy > maxConsecutiveBuy {
				maxConsecutiveBuy = consecutiveBuy
			}
		} else if isSell && isSignificant {
			consecutiveSell++
			consecutiveBuy = 0
			if consecutiveSell > maxConsecutiveSell {
				maxConsecutiveSell = consecutiveSell
			}
		} else {
			consecutiveBuy = 0
			consecutiveSell = 0
		}
	}

	return maxConsecutiveBuy >= minLevels, maxConsecutiveSell >= minLevels
}
