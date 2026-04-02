// Package orderflow provides algorithms for analyzing orderflow data from Binance aggTrades.
// These algorithms detect reversal patterns based on buy/sell volume at each price level.
package orderflow

import (
	"math"
	"time"
)

// FootprintCandle represents a candle with orderflow data at each price level.
type FootprintCandle struct {
	Timestamp  time.Time
	Open       float64
	High       float64
	Low        float64
	Close      float64
	BuyVolume  float64
	SellVolume float64
	Delta      float64 // BuyVolume - SellVolume
	Levels     []PriceLevel
}

// PriceLevel represents volume data at a specific price level within a candle.
type PriceLevel struct {
	Price     float64
	BuyVol    float64
	SellVol   float64
	BuyCount  int
	SellCount int
	Delta     float64 // BuyVol - SellVol
}

// Signal represents an orderflow signal with direction and strength.
type Signal struct {
	Direction   Direction
	Algorithm   AlgorithmType
	Strength    float64 // 0.0 to 1.0
	Weight      float64 // Algorithm weight for combined scoring
	Description string
	Timestamp   time.Time
}

// Direction represents trade direction.
type Direction int

const (
	DirectionNone Direction = iota
	DirectionLong
	DirectionShort
)

func (d Direction) String() string {
	switch d {
	case DirectionLong:
		return "LONG"
	case DirectionShort:
		return "SHORT"
	default:
		return "NONE"
	}
}

// AlgorithmType identifies which algorithm generated a signal.
type AlgorithmType string

const (
	AlgoDeltaExhaustion         AlgorithmType = "delta_exhaustion"
	AlgoAbsorption              AlgorithmType = "absorption"
	AlgoImbalanceFlip           AlgorithmType = "imbalance_flip"
	AlgoVolumeSpikeNoProgress   AlgorithmType = "volume_spike_no_progress"
	AlgoStackedImbalanceFailure AlgorithmType = "stacked_imbalance_failure"
)

// CombinedSignal represents the combined result from all algorithms.
type CombinedSignal struct {
	Direction    Direction
	TotalScore   float64
	Signals      []Signal
	IsValid      bool
	Confirmation string
}

// Config holds configuration for all orderflow algorithms.
type Config struct {
	Enabled               bool    `yaml:"enabled"`
	ConfirmationMode      string  `yaml:"confirmation_mode"` // required, boost, filter, independent
	LookbackCandles       int     `yaml:"lookback_candles"`
	MinCombinedScore      float64 `yaml:"min_combined_score"`
	RequireMultipleSignal bool    `yaml:"require_multiple_signals"`

	DeltaExhaustion         DeltaExhaustionConfig         `yaml:"delta_exhaustion"`
	Absorption              AbsorptionConfig              `yaml:"absorption"`
	ImbalanceFlip           ImbalanceFlipConfig           `yaml:"imbalance_flip"`
	VolumeSpikeNoProgress   VolumeSpikeNoProgressConfig   `yaml:"volume_spike_no_progress"`
	StackedImbalanceFailure StackedImbalanceFailureConfig `yaml:"stacked_imbalance_failure"`
}

// DeltaExhaustionConfig holds config for delta exhaustion algorithm.
type DeltaExhaustionConfig struct {
	Enabled              bool    `yaml:"enabled"`
	AggressiveEntry      bool    `yaml:"aggressive_entry"`
	LookbackCandles      int     `yaml:"lookback_candles"`
	MinDeltaThresholdPct float64 `yaml:"min_delta_threshold_pct"`
	PriceStallATRMult    float64 `yaml:"price_stall_atr_mult"`
	BodyRatioMax         float64 `yaml:"body_ratio_max"`
	Weight               float64 `yaml:"weight"`
}

// AbsorptionConfig holds config for absorption algorithm.
type AbsorptionConfig struct {
	Enabled               bool    `yaml:"enabled"`
	AggressiveEntry       bool    `yaml:"aggressive_entry"`
	LookbackCandles       int     `yaml:"lookback_candles"`
	MinVolumeMult         float64 `yaml:"min_volume_mult"`
	AbsorptionZoneTicks   int     `yaml:"absorption_zone_ticks"`
	MinAbsorptionRatio    float64 `yaml:"min_absorption_ratio"`
	OppositeCloseRequired bool    `yaml:"opposite_close_required"`
	Weight                float64 `yaml:"weight"`
}

// ImbalanceFlipConfig holds config for imbalance flip algorithm.
type ImbalanceFlipConfig struct {
	Enabled                bool    `yaml:"enabled"`
	AggressiveEntry        bool    `yaml:"aggressive_entry"`
	LookbackCandles        int     `yaml:"lookback_candles"`
	ImbalanceRatio         float64 `yaml:"imbalance_ratio"`
	MinImbalancesTrend     int     `yaml:"min_imbalances_trend"`
	MinFlipImbalances      int     `yaml:"min_flip_imbalances"`
	StackedImbalanceLevels int     `yaml:"stacked_imbalance_levels"`
	Weight                 float64 `yaml:"weight"`
}

// VolumeSpikeNoProgressConfig holds config for volume spike no progress algorithm.
type VolumeSpikeNoProgressConfig struct {
	Enabled          bool    `yaml:"enabled"`
	AggressiveEntry  bool    `yaml:"aggressive_entry"`
	LookbackCandles  int     `yaml:"lookback_candles"`
	VolumeSpikeMult  float64 `yaml:"volume_spike_mult"`
	MaxBodyATRRatio  float64 `yaml:"max_body_atr_ratio"`
	MaxRangeATRRatio float64 `yaml:"max_range_atr_ratio"`
	Weight           float64 `yaml:"weight"`
}

// StackedImbalanceFailureConfig holds config for stacked imbalance failure algorithm.
type StackedImbalanceFailureConfig struct {
	Enabled          bool    `yaml:"enabled"`
	AggressiveEntry  bool    `yaml:"aggressive_entry"`
	MinStackedLevels int     `yaml:"min_stacked_levels"`
	ImbalanceRatio   float64 `yaml:"imbalance_ratio"`
	FailureCandles   int     `yaml:"failure_candles"`
	FailureATRMult   float64 `yaml:"failure_atr_mult"`
	Weight           float64 `yaml:"weight"`
}

// DefaultConfig returns a default configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:               true,
		ConfirmationMode:      "boost",
		LookbackCandles:       50, // Total candles to fetch
		MinCombinedScore:      2.0,
		RequireMultipleSignal: false,

		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              true,
			AggressiveEntry:      true,
			LookbackCandles:      12, // 12 candles to see trend develop
			MinDeltaThresholdPct: 60,
			PriceStallATRMult:    0.3,
			BodyRatioMax:         0.4,
			Weight:               1.0,
		},
		Absorption: AbsorptionConfig{
			Enabled:               true,
			AggressiveEntry:       true,
			LookbackCandles:       10, // 10 candles for volume average
			MinVolumeMult:         1.5,
			AbsorptionZoneTicks:   3,
			MinAbsorptionRatio:    0.3,
			OppositeCloseRequired: true,
			Weight:                1.5,
		},
		ImbalanceFlip: ImbalanceFlipConfig{
			Enabled:                true,
			AggressiveEntry:        true,
			LookbackCandles:        12, // 12 candles to see imbalance pattern
			ImbalanceRatio:         3.0,
			MinImbalancesTrend:     3,
			MinFlipImbalances:      2,
			StackedImbalanceLevels: 3,
			Weight:                 1.2,
		},
		VolumeSpikeNoProgress: VolumeSpikeNoProgressConfig{
			Enabled:          true,
			AggressiveEntry:  true,
			LookbackCandles:  20, // 20 candles for reliable volume average
			VolumeSpikeMult:  2.0,
			MaxBodyATRRatio:  0.3,
			MaxRangeATRRatio: 0.5,
			Weight:           1.3,
		},
		StackedImbalanceFailure: StackedImbalanceFailureConfig{
			Enabled:          true,
			AggressiveEntry:  true,
			MinStackedLevels: 3,
			ImbalanceRatio:   3.0,
			FailureCandles:   3, // 3 candles to confirm failure
			FailureATRMult:   0.5,
			Weight:           1.5,
		},
	}
}

// Helper functions

// IsBullish returns true if the candle closed higher than it opened.
func (c *FootprintCandle) IsBullish() bool {
	return c.Close > c.Open
}

// IsBearish returns true if the candle closed lower than it opened.
func (c *FootprintCandle) IsBearish() bool {
	return c.Close < c.Open
}

// Range returns the candle's price range.
func (c *FootprintCandle) Range() float64 {
	return c.High - c.Low
}

// BodySize returns the absolute body size.
func (c *FootprintCandle) BodySize() float64 {
	return math.Abs(c.Close - c.Open)
}

// BodyRatio returns body size / range ratio.
func (c *FootprintCandle) BodyRatio() float64 {
	r := c.Range()
	if r == 0 {
		return 0
	}
	return c.BodySize() / r
}

// TotalVolume returns buy + sell volume.
func (c *FootprintCandle) TotalVolume() float64 {
	return c.BuyVolume + c.SellVolume
}

// DeltaPercent returns delta as percentage of total volume.
func (c *FootprintCandle) DeltaPercent() float64 {
	total := c.TotalVolume()
	if total == 0 {
		return 0
	}
	return (c.Delta / total) * 100
}

// GetLevelAtPrice returns the price level closest to the given price.
func (c *FootprintCandle) GetLevelAtPrice(price float64) *PriceLevel {
	var closest *PriceLevel
	minDiff := math.MaxFloat64
	for i := range c.Levels {
		diff := math.Abs(c.Levels[i].Price - price)
		if diff < minDiff {
			minDiff = diff
			closest = &c.Levels[i]
		}
	}
	return closest
}

// GetLevelsInRange returns all price levels within the given price range.
func (c *FootprintCandle) GetLevelsInRange(low, high float64) []PriceLevel {
	var levels []PriceLevel
	for _, level := range c.Levels {
		if level.Price >= low && level.Price <= high {
			levels = append(levels, level)
		}
	}
	return levels
}

// IsImbalance returns true if the level has a significant imbalance.
func (l *PriceLevel) IsImbalance(ratio float64) (isBuyImbalance, isSellImbalance bool) {
	if l.SellVol > 0 && l.BuyVol/l.SellVol >= ratio {
		return true, false
	}
	if l.BuyVol > 0 && l.SellVol/l.BuyVol >= ratio {
		return false, true
	}
	// Handle zero cases
	if l.SellVol == 0 && l.BuyVol > 0 {
		return true, false
	}
	if l.BuyVol == 0 && l.SellVol > 0 {
		return false, true
	}
	return false, false
}

// TotalVolume returns total volume at this level.
func (l *PriceLevel) TotalVolume() float64 {
	return l.BuyVol + l.SellVol
}
