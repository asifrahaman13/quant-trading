package orderflow

import (
	"github.com/asifr/quant-trading/internal/config"
)

// ConfigFromYAML converts the YAML config to orderflow Config.
func ConfigFromYAML(cfg config.OrderflowConfig) Config {
	return Config{
		Enabled:               cfg.Enabled,
		ConfirmationMode:      cfg.ConfirmationMode,
		LookbackCandles:       cfg.LookbackCandles,
		MinCombinedScore:      cfg.MinCombinedScore,
		RequireMultipleSignal: cfg.RequireMultipleSignals,

		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              cfg.DeltaExhaustion.Enabled,
			AggressiveEntry:      cfg.DeltaExhaustion.AggressiveEntry,
			LookbackCandles:      cfg.DeltaExhaustion.LookbackCandles,
			MinDeltaThresholdPct: cfg.DeltaExhaustion.MinDeltaThresholdPct,
			PriceStallATRMult:    cfg.DeltaExhaustion.PriceStallATRMult,
			BodyRatioMax:         cfg.DeltaExhaustion.BodyRatioMax,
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
			Enabled:          cfg.StackedImbalanceFailure.Enabled,
			AggressiveEntry:  cfg.StackedImbalanceFailure.AggressiveEntry,
			MinStackedLevels: cfg.StackedImbalanceFailure.MinStackedLevels,
			ImbalanceRatio:   cfg.StackedImbalanceFailure.ImbalanceRatio,
			FailureCandles:   cfg.StackedImbalanceFailure.FailureCandles,
			FailureATRMult:   cfg.StackedImbalanceFailure.FailureATRMult,
			Weight:           cfg.StackedImbalanceFailure.Weight,
		},
	}
}

// NewAnalyzerFromConfig creates an analyzer from YAML config.
func NewAnalyzerFromConfig(cfg config.OrderflowConfig) *Analyzer {
	return NewAnalyzer(ConfigFromYAML(cfg))
}
