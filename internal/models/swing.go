package models

// SwingPoint represents a detected swing point with its index and price.
type SwingPoint struct {
	Index int
	Price float64
	Type  string // "high" or "low" - added for Order Block detection
}

// SwingConfig holds configuration for swing point detection.
type SwingConfig struct {
	Lookback                  int
	FilterManipulation        bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
	// ATR-based swing validation: require price movement of ATRSwingMultiplier * ATR
	// from the swing candle to both sides for a valid swing point
	ATRSwingValidation bool
	ATRSwingMultiplier float64 // Default: 2.0 (require 2x ATR movement on each side)
	ATRSwingPeriod     int     // ATR period for swing validation (default: 14)
}

// SwingAnalysisResult holds the result of swing-based market structure analysis.
type SwingAnalysisResult struct {
	Direction              string
	SwingHighs             []SwingPoint
	SwingLows              []SwingPoint
	LISHighsLength         int
	LDSHighsLength         int
	LISLowsLength          int
	LDSLowsLength          int
	LISHighsIndices        []int
	LDSHighsIndices        []int
	LISLowsIndices         []int
	LDSLowsIndices         []int
	HighsThreshold         int
	LowsThreshold          int
	DeltaHighs             float64
	DeltaLows              float64
	UsedTiebreaker         bool
	TiebreakerInconclusive bool
	Reason                 string
}

// SwingAnalysisConfig holds configuration for swing-based market structure analysis.
type SwingAnalysisConfig struct {
	Lookback                    int
	SubsequenceThresholdPct     float64
	MinSwingsRequired           int
	TiebreakerDeltaThresholdPct float64
	FilterManipulation          bool
	ManipulationWickThreshold   float64
	ManipulationATRMultiplier   float64
}
