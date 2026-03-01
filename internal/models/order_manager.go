package models

import "time"

// TrailingSLUpdate represents a trailing stop loss update result.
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

// PositionJob represents a position to be processed for trailing SL.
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
