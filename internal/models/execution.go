package models

// SLType represents stop loss calculation type.
type SLType string

const (
	SLTypeBehindCandle  SLType = "behind_candle"
	SLTypeLiquidityZone SLType = "liquidity_zone"
)

// OrderType represents order type.
type OrderType string

const (
	OrderTypeMarket OrderType = "market"
	OrderTypeLimit  OrderType = "limit"
)

// TPBracket represents a TP multiplier bracket.
type TPBracket struct {
	MaxSLDistancePct float64 `json:"max_sl_distance_pct"`
	TPMultiplier     float64 `json:"tp_multiplier"`
}

// PatternTPConfig holds per-pattern TP configuration.
type PatternTPConfig struct {
	Enabled           bool        `json:"enabled"`
	DefaultMultiplier float64     `json:"default_multiplier"`
	Brackets          []TPBracket `json:"brackets"`
}

// TradeResult holds the result of trade execution.
type TradeResult struct {
	Symbol    string
	Success   bool
	Direction string
	Error     error
}

// ZoneGeneratorConfig holds configuration for zone generation.
type ZoneGeneratorConfig struct {
	// OTE (Fib retracement) settings
	FibRetracementLow  float64
	FibRetracementHigh float64

	// Order Block settings
	OrderBlockMinImpulsive     int
	OrderBlockMaxLookback      int
	OrderBlockDisplacementMult float64

	// FVG settings
	FVGMinGapATRPct float64
}
