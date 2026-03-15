package dto

// TradeHistoryResponse contains both individual trades and aggregated positions.
type TradeHistoryResponse struct {
	Trades    []TradeHistory    `json:"trades"`
	Positions []PositionSummary `json:"positions"`
	Stats     TradeStats        `json:"stats"`
}

// TradeHistory represents a completed trade with PnL.
type TradeHistory struct {
	Pair       string  `json:"pair"`
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`
	EntryPrice float64 `json:"entry_price"`
	ExitPrice  float64 `json:"exit_price"`
	Quantity   float64 `json:"quantity"`
	EntryValue float64 `json:"entry_value"`
	ExitValue  float64 `json:"exit_value"`
	PnL        float64 `json:"pnl"`
	PnLPercent float64 `json:"pnl_percent"`
	Fees       float64 `json:"fees"`
	NetPnL     float64 `json:"net_pnl"`
	Result     string  `json:"result"`
	ExitReason string  `json:"exit_reason"`
	EntryTime  int64   `json:"entry_time"`
	ExitTime   int64   `json:"exit_time"`
	Duration   string  `json:"duration"`
	IsPartial  bool    `json:"is_partial,omitempty"`
}

// PositionSummary represents an aggregated position (combining partials with final close).
type PositionSummary struct {
	Pair       string  `json:"pair"`
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`
	EntryPrice float64 `json:"entry_price"`
	EntryTime  int64   `json:"entry_time"`
	ExitTime   int64   `json:"exit_time"`
	TotalPnL   float64 `json:"total_pnl"`
	TotalFees  float64 `json:"total_fees"`
	NetPnL     float64 `json:"net_pnl"`
	Result     string  `json:"result"`
	TradeCount int     `json:"trade_count"`
	Duration   string  `json:"duration"`
	ExitReason string  `json:"exit_reason"`
}

// TradeStats contains pre-calculated statistics for the trades.
type TradeStats struct {
	TotalTrades    int     `json:"total_trades"`
	TotalPositions int     `json:"total_positions"`
	PartialCount   int     `json:"partial_count"`
	Wins           int     `json:"wins"`
	Losses         int     `json:"losses"`
	WinRate        float64 `json:"win_rate"`
	TotalPnL       float64 `json:"total_pnl"`
	TotalFees      float64 `json:"total_fees"`
	NetPnL         float64 `json:"net_pnl"`
}
