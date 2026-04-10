package models

import "time"

// TrailingSLUpdateType constants for trade management update types.
const (
	TSLUpdateTypeClosePosition = "close_position"
	TSLUpdateTypePartialProfit = "partial_profit"
	TSLUpdateTypeCHOCHExit     = "choch_exit"
)

// TrailingSLUpdate represents a trade management update result.
type TrailingSLUpdate struct {
	Symbol         string
	Side           string
	AvgPrice       float64
	CurrentPrice   float64
	ProfitMultiple float64
	OldSL          float64
	NewSL          float64
	UpdateType     string
}

// PositionJob represents a position to be processed for trade management.
type PositionJob struct {
	PositionID string
	Pair       string
	Side       string
	Quantity   float64
	AvgPrice   float64
	CurrentTP  float64
	CurrentSL  float64
}

// PositionResult represents the result of processing a position.
type PositionResult struct {
	Update  *TrailingSLUpdate
	Success bool
}

// StaleOrder represents an order that may need to be cancelled.
type StaleOrder struct {
	OrderID   string
	Pair      string
	Side      string
	OrderType string
	Age       time.Duration
}

// TrailingSLTier defines trade management behavior for a specific SL distance range.
// Tiers are evaluated in order - first matching tier (sl_distance_pct <= MaxSLDistancePct) is used.
type TrailingSLTier struct {
	// Maximum SL distance percentage for this tier (e.g., 0.5 means SL <= 0.5%)
	// Use a large value (e.g., 100) for the "catch-all" tier
	MaxSLDistancePct float64 `yaml:"max_sl_distance_pct"`

	// Activation: CHOCH exit only activates after profit reaches this multiple of SL distance
	// Set to 0 to always allow CHOCH exit (no minimum profit required)
	ActivationSLMultiple float64 `yaml:"activation_sl_multiple"`

	// Minimum profit percentage required before CHOCH exit activates (raw % move from entry)
	// This is an additional check on top of ActivationSLMultiple
	// Both conditions must be met: profit >= ActivationSLMultiple AND profit_pct >= MinProfitPct
	// Set to 0 to disable this check
	MinProfitPct float64 `yaml:"min_profit_pct"`

	// Max TP payout: close position to book profit when profit reaches this multiple of SL distance
	// Set to 0 to disable (use existing TP from order)
	MaxTPPayout float64 `yaml:"max_tp_payout"`
}

// PartialProfitState tracks which partial profit tiers have been executed for a position.
type PartialProfitState struct {
	PositionID     string    `json:"position_id"`
	Symbol         string    `json:"symbol"`
	TiersExecuted  []int     `json:"tiers_executed"` // Indices of executed tiers
	TotalClosed    float64   `json:"total_closed"`   // Total quantity closed via partial profits
	OriginalQty    float64   `json:"original_qty"`   // Original position quantity
	LastUpdateTime time.Time `json:"last_update_time"`
}

// MaxTPResult contains the result of max TP payout check.
type MaxTPResult struct {
	UpdateType string
}

// BOSPoint represents a Break of Structure point in the BOS chain
type BOSPoint struct {
	Index     int       // Candle index
	Price     float64   // BOS price (the extreme that was broken)
	BreakHigh float64   // High of the BOS candle
	BreakLow  float64   // Low of the BOS candle
	Timestamp time.Time // Timestamp of the BOS candle
}

// CHOCHExitResult contains the result of CHOCH exit check
type CHOCHExitResult struct {
	ShouldExit     bool    // Whether to exit the trade
	Reason         string  // Reason for exit
	InternalLevel  float64 // The internal level that was broken
	BreakPrice     float64 // Price at which CHOCH occurred
	BreakCandleIdx int     // Index of the candle that broke the internal level
	BOSCount       int     // Number of BOS found
	LastBOSIdx     int     // Index of the last BOS candle
	LastBOSPrice   float64 // Price of the last BOS
}
