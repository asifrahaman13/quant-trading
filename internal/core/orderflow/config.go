// Package orderflow provides algorithms for analyzing orderflow data from Binance aggTrades.
// These algorithms detect reversal patterns based on buy/sell volume at each price level.
package orderflow

import (
	"github.com/asifr/quant-trading/internal/config"
)

// Config holds configuration for all orderflow algorithms.
type Config struct {
	Enabled               bool    `yaml:"enabled"`
	ConfirmationMode      string  `yaml:"confirmation_mode"` // required, boost, filter, independent
	LookbackCandles       int     `yaml:"lookback_candles"`
	MinCombinedScore      float64 `yaml:"min_combined_score"`
	RequireMultipleSignal bool    `yaml:"require_multiple_signals"`

	// Global intensity filter - applies to all algorithms
	MinDeltaIntensityPct float64 `yaml:"min_delta_intensity_pct"` // Min delta as % of volume (e.g., 50 = 50%)

	DeltaDivergence         DeltaDivergenceConfig         `yaml:"delta_divergence"`
	DeltaExhaustion         DeltaExhaustionConfig         `yaml:"delta_exhaustion"`
	Absorption              AbsorptionConfig              `yaml:"absorption"`
	ImbalanceFlip           ImbalanceFlipConfig           `yaml:"imbalance_flip"`
	VolumeSpikeNoProgress   VolumeSpikeNoProgressConfig   `yaml:"volume_spike_no_progress"`
	StackedImbalanceFailure StackedImbalanceFailureConfig `yaml:"stacked_imbalance_failure"`
}

// DeltaDivergenceConfig holds config for delta divergence algorithm.
// Delta divergence is the #1 professional signal - when price and delta disagree, delta wins.
type DeltaDivergenceConfig struct {
	Enabled         bool    `yaml:"enabled"`
	AggressiveEntry bool    `yaml:"aggressive_entry"`
	LookbackCandles int     `yaml:"lookback_candles"` // Candles to find swing highs/lows
	MinSwingSize    float64 `yaml:"min_swing_size"`   // Min swing size as ATR multiplier
	DivergencePct   float64 `yaml:"divergence_pct"`   // Min divergence % (e.g., 20 = 20% divergence)
}

// DeltaExhaustionConfig holds config for delta exhaustion algorithm.
type DeltaExhaustionConfig struct {
	Enabled              bool    `yaml:"enabled"`
	AggressiveEntry      bool    `yaml:"aggressive_entry"`
	LookbackCandles      int     `yaml:"lookback_candles"`
	MinDeltaThresholdPct float64 `yaml:"min_delta_threshold_pct"`
	PriceStallATRMult    float64 `yaml:"price_stall_atr_mult"`
	BodyRatioMax         float64 `yaml:"body_ratio_max"`
	MinWickRatio         float64 `yaml:"min_wick_ratio"` // Min rejection wick as % of range (e.g., 0.5 = 50%)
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
	MinAbsorptionCandles  int     `yaml:"min_absorption_candles"` // Min consecutive candles showing absorption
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
	MinImbalanceVolumeMult float64 `yaml:"min_imbalance_volume_mult"` // Imbalance volume must be >= X * avg level volume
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
	Enabled                bool    `yaml:"enabled"`
	AggressiveEntry        bool    `yaml:"aggressive_entry"`
	MinStackedLevels       int     `yaml:"min_stacked_levels"`
	ImbalanceRatio         float64 `yaml:"imbalance_ratio"`
	FailureCandles         int     `yaml:"failure_candles"`
	FailureATRMult         float64 `yaml:"failure_atr_mult"`
	MinImbalanceVolumeMult float64 `yaml:"min_imbalance_volume_mult"` // Imbalance volume must be >= X * avg level volume
	Weight                 float64 `yaml:"weight"`
}

// DefaultConfig returns a default configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:               true,
		ConfirmationMode:      "boost",
		LookbackCandles:       50, // Total candles to fetch
		MinCombinedScore:      2.0,
		RequireMultipleSignal: false,
		MinDeltaIntensityPct:  40, // Delta must be at least 40% of volume

		DeltaDivergence: DeltaDivergenceConfig{
			Enabled:         true,
			AggressiveEntry: true,
			LookbackCandles: 10, // 10 candles to find swing points
			MinSwingSize:    0.5,
			DivergencePct:   20, // 20% divergence required
		},
		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              true,
			AggressiveEntry:      true,
			LookbackCandles:      12, // 12 candles to see trend develop
			MinDeltaThresholdPct: 60,
			PriceStallATRMult:    0.3,
			BodyRatioMax:         0.4,
			MinWickRatio:         0.4, // 40% wick required for rejection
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
			MinAbsorptionCandles:  2, // At least 2 candles showing absorption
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
			MinImbalanceVolumeMult: 1.5, // Imbalance volume must be 1.5x avg level volume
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
			Enabled:                true,
			AggressiveEntry:        true,
			MinStackedLevels:       3,
			ImbalanceRatio:         3.0,
			FailureCandles:         3, // 3 candles to confirm failure
			FailureATRMult:         0.5,
			MinImbalanceVolumeMult: 1.5, // Imbalance volume must be 1.5x avg level volume
			Weight:                 1.5,
		},
	}
}

// ConfigFromYAML converts config.OrderflowConfig to orderflow.Config.
func ConfigFromYAML(cfg config.OrderflowConfig) Config {
	return Config{
		Enabled:               cfg.Enabled,
		ConfirmationMode:      cfg.ConfirmationMode,
		LookbackCandles:       cfg.LookbackCandles,
		MinCombinedScore:      cfg.MinCombinedScore,
		RequireMultipleSignal: cfg.RequireMultipleSignals,
		MinDeltaIntensityPct:  cfg.MinDeltaIntensityPct,

		DeltaDivergence: DeltaDivergenceConfig{
			Enabled:         cfg.DeltaDivergence.Enabled,
			AggressiveEntry: cfg.DeltaDivergence.AggressiveEntry,
			LookbackCandles: cfg.DeltaDivergence.LookbackCandles,
			MinSwingSize:    cfg.DeltaDivergence.MinSwingSize,
			DivergencePct:   cfg.DeltaDivergence.DivergencePct,
		},
		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              cfg.DeltaExhaustion.Enabled,
			AggressiveEntry:      cfg.DeltaExhaustion.AggressiveEntry,
			LookbackCandles:      cfg.DeltaExhaustion.LookbackCandles,
			MinDeltaThresholdPct: cfg.DeltaExhaustion.MinDeltaThresholdPct,
			PriceStallATRMult:    cfg.DeltaExhaustion.PriceStallATRMult,
			BodyRatioMax:         cfg.DeltaExhaustion.BodyRatioMax,
			MinWickRatio:         cfg.DeltaExhaustion.MinWickRatio,
			Weight:               cfg.DeltaExhaustion.Weight,
		},
		Absorption: AbsorptionConfig{
			Enabled:               cfg.Absorption.Enabled,
			AggressiveEntry:       cfg.Absorption.AggressiveEntry,
			LookbackCandles:       cfg.Absorption.LookbackCandles,
			MinVolumeMult:         cfg.Absorption.MinVolumeMult,
			AbsorptionZoneTicks:   cfg.Absorption.AbsorptionZoneTicks,
			MinAbsorptionRatio:    cfg.Absorption.MinAbsorptionRatio,
			OppositeCloseRequired: cfg.Absorption.OppositeCloseRequired,
			MinAbsorptionCandles:  cfg.Absorption.MinAbsorptionCandles,
			Weight:                cfg.Absorption.Weight,
		},
		ImbalanceFlip: ImbalanceFlipConfig{
			Enabled:                cfg.ImbalanceFlip.Enabled,
			AggressiveEntry:        cfg.ImbalanceFlip.AggressiveEntry,
			LookbackCandles:        cfg.ImbalanceFlip.LookbackCandles,
			ImbalanceRatio:         cfg.ImbalanceFlip.ImbalanceRatio,
			MinImbalancesTrend:     cfg.ImbalanceFlip.MinImbalancesTrend,
			MinFlipImbalances:      cfg.ImbalanceFlip.MinFlipImbalances,
			StackedImbalanceLevels: cfg.ImbalanceFlip.StackedImbalanceLevels,
			MinImbalanceVolumeMult: cfg.ImbalanceFlip.MinImbalanceVolumeMult,
			Weight:                 cfg.ImbalanceFlip.Weight,
		},
		VolumeSpikeNoProgress: VolumeSpikeNoProgressConfig{
			Enabled:          cfg.VolumeSpikeNoProgress.Enabled,
			AggressiveEntry:  cfg.VolumeSpikeNoProgress.AggressiveEntry,
			LookbackCandles:  cfg.VolumeSpikeNoProgress.LookbackCandles,
			VolumeSpikeMult:  cfg.VolumeSpikeNoProgress.VolumeSpikeMult,
			MaxBodyATRRatio:  cfg.VolumeSpikeNoProgress.MaxBodyATRRatio,
			MaxRangeATRRatio: cfg.VolumeSpikeNoProgress.MaxRangeATRRatio,
			Weight:           cfg.VolumeSpikeNoProgress.Weight,
		},
		StackedImbalanceFailure: StackedImbalanceFailureConfig{
			Enabled:                cfg.StackedImbalanceFailure.Enabled,
			AggressiveEntry:        cfg.StackedImbalanceFailure.AggressiveEntry,
			MinStackedLevels:       cfg.StackedImbalanceFailure.MinStackedLevels,
			ImbalanceRatio:         cfg.StackedImbalanceFailure.ImbalanceRatio,
			FailureCandles:         cfg.StackedImbalanceFailure.FailureCandles,
			FailureATRMult:         cfg.StackedImbalanceFailure.FailureATRMult,
			MinImbalanceVolumeMult: cfg.StackedImbalanceFailure.MinImbalanceVolumeMult,
			Weight:                 cfg.StackedImbalanceFailure.Weight,
		},
	}
}
