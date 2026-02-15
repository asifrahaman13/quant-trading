package models

// SwingPoint represents a detected swing point with its index and price.
type SwingPoint struct {
	Index int
	Price float64
	Type  string // "high" or "low" - added for SMC Order Block detection
}

// SwingConfig holds configuration for swing point detection.
type SwingConfig struct {
	Lookback                  int
	FilterManipulation        bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
}

// MarketStructureResult holds the result of market structure analysis.
type MarketStructureResult struct {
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

// MarketStructureConfig holds configuration for market structure analysis.
type MarketStructureConfig struct {
	Lookback                    int
	SubsequenceThresholdPct     float64
	MinSwingsRequired           int
	TiebreakerDeltaThresholdPct float64
	FilterManipulation          bool
	ManipulationWickThreshold   float64
	ManipulationATRMultiplier   float64
}
