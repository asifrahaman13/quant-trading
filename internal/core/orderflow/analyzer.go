// Package orderflow provides algorithms for analyzing orderflow data.
// These algorithms detect reversal patterns based on buy/sell volume at each price level.
package orderflow

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog/log"
)

// Analyzer runs all orderflow algorithms and combines signals.
type Analyzer struct {
	cfg      Config
	provider interfaces.OrderflowDataProvider
}

// NewAnalyzer creates a new orderflow analyzer with the given config.
func NewAnalyzer(cfg Config) *Analyzer {
	return &Analyzer{cfg: cfg}
}

// NewAnalyzerWithProvider creates a new orderflow analyzer with a custom data provider.
func NewAnalyzerWithProvider(cfg Config, provider interfaces.OrderflowDataProvider) *Analyzer {
	return &Analyzer{
		cfg:      cfg,
		provider: provider,
	}
}

// SetProvider sets the orderflow data provider.
func (a *Analyzer) SetProvider(provider interfaces.OrderflowDataProvider) {
	a.provider = provider
}

// FetchFootprintCandles fetches footprint candles using the configured provider.
// If no provider is set, returns an error.
func (a *Analyzer) FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]models.FootprintCandle, error) {
	if a.provider == nil {
		return nil, fmt.Errorf("no orderflow data provider configured")
	}
	return a.provider.FetchFootprintCandles(ctx, symbol, timeframe, limit, endTime)
}

// checkDeltaIntensity checks if the current candle has sufficient delta intensity.
// Delta intensity = |delta| / volume * 100 (as percentage)
// High intensity means one side is clearly dominating.
func (a *Analyzer) checkDeltaIntensity(candle models.FootprintCandle) bool {
	if a.cfg.MinDeltaIntensityPct <= 0 {
		return true // No intensity check required
	}

	volume := candle.TotalVolume()
	if volume == 0 {
		return false
	}

	intensity := math.Abs(candle.Delta) / volume * 100
	return intensity >= a.cfg.MinDeltaIntensityPct
}

// Analyze runs all enabled algorithms and returns a combined signal.
// If ANY pattern is detected on the last 2 candles, it returns a valid signal.
// Max age = 2 candles (current forming candle + previous closed candle)
func (a *Analyzer) Analyze(candles []models.FootprintCandle, atr float64) *models.CombinedOrderflowSignal {
	if !a.cfg.Enabled || len(candles) < 2 {
		return nil
	}

	var signals []models.OrderflowSignal

	// Get timestamps for max age check (last 2 candles)
	currentCandle := candles[len(candles)-1]
	prevCandle := candles[len(candles)-2]
	minValidTime := prevCandle.Timestamp // Pattern must be on current or previous candle

	// Check delta intensity on current candle
	hasIntensity := a.checkDeltaIntensity(currentCandle)

	// Helper to check if signal is recent enough (max 2 candles old)
	isRecentSignal := func(sig *models.OrderflowSignal) bool {
		if sig == nil {
			return false
		}
		// Signal timestamp must be >= previous candle's timestamp
		return !sig.Timestamp.Before(minValidTime)
	}

	// Run Delta Divergence first (highest priority professional signal)
	if sig := DetectDeltaDivergence(candles, atr, a.cfg.DeltaDivergence); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	// Run each algorithm - only accept signals from last 2 candles
	// Apply delta intensity filter to algorithms that benefit from it
	if hasIntensity {
		if sig := DetectDeltaExhaustion(candles, atr, a.cfg.DeltaExhaustion); isRecentSignal(sig) {
			signals = append(signals, *sig)
			log.Debug().
				Str("algorithm", string(sig.Algorithm)).
				Str("direction", sig.Direction.String()).
				Str("description", sig.Description).
				Time("signal_time", sig.Timestamp).
				Time("current_candle", currentCandle.Timestamp).
				Msg("Orderflow pattern detected")
		}
	}

	if sig := DetectAbsorption(candles, atr, a.cfg.Absorption); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if hasIntensity {
		if sig := DetectImbalanceFlip(candles, a.cfg.ImbalanceFlip); isRecentSignal(sig) {
			signals = append(signals, *sig)
			log.Debug().
				Str("algorithm", string(sig.Algorithm)).
				Str("direction", sig.Direction.String()).
				Str("description", sig.Description).
				Time("signal_time", sig.Timestamp).
				Time("current_candle", currentCandle.Timestamp).
				Msg("Orderflow pattern detected")
		}
	}

	if sig := DetectVolumeSpikeNoProgress(candles, atr, a.cfg.VolumeSpikeNoProgress); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := DetectStackedImbalanceFailure(candles, atr, a.cfg.StackedImbalanceFailure); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if len(signals) == 0 {
		return &models.CombinedOrderflowSignal{
			Direction:    models.OrderflowDirectionNone,
			TotalScore:   0,
			Signals:      nil,
			IsValid:      false,
			Confirmation: "No orderflow patterns detected",
		}
	}

	// Combine signals - any pattern found = valid signal
	return a.combineSignals(signals)
}

// combineSignals combines multiple signals into a single result.
// No scoring - if any signal matches a direction, that direction is valid.
func (a *Analyzer) combineSignals(signals []models.OrderflowSignal) *models.CombinedOrderflowSignal {
	// Count signals by direction
	var longSignals []models.OrderflowSignal
	var shortSignals []models.OrderflowSignal

	for _, sig := range signals {
		switch sig.Direction {
		case models.OrderflowDirectionLong:
			longSignals = append(longSignals, sig)
		case models.OrderflowDirectionShort:
			shortSignals = append(shortSignals, sig)
		}
	}

	// Determine direction based on which has more signals
	// If tied, use the first signal's direction
	var direction models.OrderflowDirection
	var confirmation string

	if len(longSignals) > len(shortSignals) {
		direction = models.OrderflowDirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > len(longSignals) {
		direction = models.OrderflowDirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else if len(longSignals) > 0 {
		// Tied - use first signal
		direction = models.OrderflowDirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > 0 {
		direction = models.OrderflowDirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else {
		direction = models.OrderflowDirectionNone
		confirmation = "No directional patterns"
	}

	return &models.CombinedOrderflowSignal{
		Direction:    direction,
		TotalScore:   float64(len(signals)), // Just count of patterns for logging
		Signals:      signals,
		IsValid:      direction != models.OrderflowDirectionNone,
		Confirmation: confirmation,
	}
}

// AnalyzeWithDirection checks if orderflow pattern matches HTF direction.
// Pattern is only valid if it aligns with the HTF direction.
func (a *Analyzer) AnalyzeWithDirection(candles []models.FootprintCandle, atr float64, expectedDirection models.OrderflowDirection) *models.CombinedOrderflowSignal {
	result := a.Analyze(candles, atr)
	if result == nil {
		return nil
	}

	// Direction MUST match HTF - no exceptions
	if expectedDirection != models.OrderflowDirectionNone && result.Direction != models.OrderflowDirectionNone {
		if result.Direction != expectedDirection {
			result.IsValid = false
			result.Confirmation = fmt.Sprintf("Pattern %s contradicts HTF direction %s - rejected", result.Direction, expectedDirection)
		} else {
			result.Confirmation = fmt.Sprintf("Pattern %s confirms HTF direction", result.Direction)
		}
	}

	return result
}

// CalculateATR calculates ATR from footprint candles.
func CalculateATR(candles []models.FootprintCandle, period int) float64 {
	if len(candles) < period {
		period = len(candles)
	}
	if period == 0 {
		return 0
	}

	var sum float64
	for i := len(candles) - period; i < len(candles); i++ {
		c := candles[i]
		tr := c.High - c.Low
		if i > 0 {
			prevClose := candles[i-1].Close
			highLowTR := c.High - c.Low
			highPrevTR := c.High - prevClose
			if highPrevTR < 0 {
				highPrevTR = -highPrevTR
			}
			lowPrevTR := c.Low - prevClose
			if lowPrevTR < 0 {
				lowPrevTR = -lowPrevTR
			}
			tr = highLowTR
			if highPrevTR > tr {
				tr = highPrevTR
			}
			if lowPrevTR > tr {
				tr = lowPrevTR
			}
		}
		sum += tr
	}

	return sum / float64(period)
}
