package models

// LiquidityInvalidationConfig holds invalidation settings for liquidity zones.
type LiquidityInvalidationConfig struct {
	// Enable liquidity zone invalidation logic
	Enabled bool

	// Rule 1: Close beyond zone threshold
	CloseBeyondEnabled bool

	// Rule 2: Swing retracement invalidation
	SwingRetracementEnabled bool
	SwingRetracementPct     float64 // Default: 0.60 (60%)
}

// LiquidityInvalidationResult represents the result of invalidation check.
type LiquidityInvalidationResult struct {
	IsInvalidated bool
	Reason        string
	InvalidatedBy string // candle timestamp
	Details       map[string]interface{}
}
