package models

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Response models for API endpoints
type TradeStats struct {
	TotalTrades   int     `json:"total_trades"`
	WinningTrades int     `json:"winning_trades"`
	LosingTrades  int     `json:"losing_trades"`
	Wins          int     `json:"wins"`   // Alias for winning_trades
	Losses        int     `json:"losses"` // Alias for losing_trades
	OpenTrades    int     `json:"open_trades"`
	WinRate       float64 `json:"win_rate"`
	TotalPnL      float64 `json:"total_pnl"`
	AvgWin        float64 `json:"avg_win"`
	AvgLoss       float64 `json:"avg_loss"`
}

type EntryTypeStats struct {
	PatternType   string  `json:"pattern_type"`
	TotalTrades   int     `json:"total_trades"`
	ClosedTrades  int     `json:"closed_trades"`
	WinningTrades int     `json:"winning_trades"`
	LosingTrades  int     `json:"losing_trades"`
	OpenTrades    int     `json:"open_trades"`
	WinRate       float64 `json:"win_rate"`
	AverageRR     float64 `json:"average_rr"`
	TotalPnL      float64 `json:"total_pnl"`
}

type TradeSequenceData struct {
	Trades []TradeSequenceItem `json:"trades"`
}

type TradeSequenceItem struct {
	ID             string  `bson:"_id" json:"_id"`
	Symbol         string  `bson:"symbol" json:"symbol"`
	Direction      string  `bson:"direction" json:"direction"`
	PatternType    string  `bson:"pattern_type" json:"pattern_type"`
	EntryPrice     float64 `bson:"entry_price" json:"entry_price"`
	PnL            int     `bson:"pnl" json:"pnl"`
	PnLUSD         float64 `bson:"pnl_usd" json:"pnl_usd"`
	PositionStatus string  `bson:"position_status" json:"position_status"`
	Timestamp      string  `bson:"timestamp" json:"timestamp"`
}

type DailyPerformanceData struct {
	Date      string  `json:"date"`
	Wins      int     `json:"wins"`
	Losses    int     `json:"losses"`
	Total     int     `json:"total"`
	WinRate   float64 `json:"win_rate"`
	NetResult float64 `json:"net_result"`
}

type SessionPerformanceData struct {
	Hour    int     `json:"hour"`
	Wins    int     `json:"wins"`
	Losses  int     `json:"losses"`
	Trades  int     `json:"trades"`
	WinRate float64 `json:"win_rate"`
}

type DirectionData struct {
	Symbol           string    `json:"symbol"`
	Direction        *string   `json:"direction"`
	Confidence       float64   `json:"confidence"`
	LastSwingHigh    float64   `json:"last_swing_high"`
	LastSwingLow     float64   `json:"last_swing_low"`
	LastUpdated      time.Time `json:"last_updated"`
	ValidationLevel  string    `json:"validation_level"`
	CascadeWindow    int       `json:"cascade_window"`
	SwingLookback    int       `json:"swing_lookback"`
	LastPrice        float64   `json:"last_price"`
	PriceChange24h   float64   `json:"price_change_24h"`
	Volume24h        float64   `json:"volume_24h"`
	MarketCap        *float64  `json:"market_cap"`
	StructureContext *string   `json:"structure_context"`
}

type LiquidationData struct {
	Symbol      string      `json:"symbol"`
	Direction   interface{} `json:"direction"` // Can be string or DirectionInfo
	Zones       []Zone      `json:"zones"`
	LastUpdated time.Time   `json:"last_updated"`
}

type DirectionInfo struct {
	Direction  string  `json:"direction"`
	Confidence float64 `json:"confidence"`
}

type Zone struct {
	Type         string   `json:"type"`
	High         float64  `json:"high"`
	Low          float64  `json:"low"`
	Strength     float64  `json:"strength"`
	TouchCount   int      `json:"touch_count"`
	LastTouch    string   `json:"last_touch"`
	IsBroken     bool     `json:"is_broken"`
	Verified     bool     `json:"verified"`
	CreatedFrom  string   `json:"created_from"`
	SwingType    string   `json:"swing_type"`
	PatternTypes []string `json:"pattern_types"`
}

type TradeRecord struct {
	ID             primitive.ObjectID `bson:"_id" json:"id"`
	Symbol         string             `bson:"symbol" json:"symbol"`
	Direction      string             `bson:"direction" json:"direction"`
	EntryPrice     float64            `bson:"entry_price" json:"entry_price"`
	SLPrice        float64            `bson:"sl_price" json:"sl_price"`
	TPPrice        float64            `bson:"tp_price" json:"tp_price"`
	Quantity       float64            `bson:"quantity" json:"quantity"`
	PatternType    string             `bson:"pattern_type" json:"pattern_type"`
	PositionStatus *string            `bson:"position_status" json:"position_status"`
	Timestamp      time.Time          `bson:"timestamp" json:"timestamp"`
	EntryType      string             `bson:"entry_type" json:"entry_type"`
	OrderType      string             `json:"order_type"`
	RiskReward     float64            `json:"risk_reward_ratio"`
	PnLUSD         *float64           `json:"pnl_usd"`
	Notes          string             `bson:"notes" json:"notes"`
	Comment        string             `bson:"comment" json:"comment"`
	IdealRR        *float64           `bson:"ideal_rr" json:"ideal_rr"`
}

type TradesResponse struct {
	Trades     []TradeRecord `json:"trades"`
	TotalCount int           `json:"total_count"`
	Page       int           `json:"page"`
	Limit      int           `json:"limit"`
	HasMore    bool          `json:"has_more"`
}

type SessionHourData struct {
	ID struct {
		Hour int `bson:"hour" json:"hour"`
	} `bson:"_id" json:"_id"`
	Wins    int     `bson:"wins" json:"wins"`
	Losses  int     `bson:"losses" json:"losses"`
	Trades  int     `bson:"trades" json:"trades"`
	WinRate float64 `bson:"win_rate" json:"win_rate"`
}

type DayData struct {
	ID struct {
		Day   int `bson:"day" json:"day"`
		Month int `bson:"month" json:"month"`
		Year  int `bson:"year" json:"year"`
	} `bson:"_id" json:"_id"`
	Wins      int     `bson:"wins" json:"wins"`
	Losses    int     `bson:"losses" json:"losses"`
	Total     int     `bson:"total_trades" json:"total"`
	WinRate   float64 `bson:"win_rate" json:"win_rate"`
	NetResult float64 `bson:"net_result" json:"net_result"`
}

type SignalRecord struct {
	ID              primitive.ObjectID `bson:"_id" json:"id"`
	Symbol          string             `bson:"symbol" json:"symbol"`
	Direction       string             `bson:"direction" json:"direction"`
	Pattern         string             `bson:"pattern" json:"pattern"`
	EntryPrice      float64            `bson:"entry_price" json:"entry_price"`
	StopLoss        float64            `bson:"stop_loss" json:"stop_loss"`
	TakeProfit      float64            `bson:"take_profit" json:"take_profit"`
	ZoneType        string             `bson:"zone_type" json:"zone_type"`
	ZoneLow         float64            `bson:"zone_low" json:"zone_low"`
	ZoneHigh        float64            `bson:"zone_high" json:"zone_high"`
	StructureHigh   *float64           `bson:"structure_high,omitempty" json:"structure_high,omitempty"`
	StructureLow    *float64           `bson:"structure_low,omitempty" json:"structure_low,omitempty"`
	StructureRange  *float64           `bson:"structure_range,omitempty" json:"structure_range,omitempty"`
	MarketStructure string             `bson:"market_structure" json:"market_structure"`
	OrderStatus     string             `bson:"order_status" json:"order_status"`
	OrderError      *string            `bson:"order_error,omitempty" json:"order_error,omitempty"`
	OrderID         *string            `bson:"order_id,omitempty" json:"order_id,omitempty"`
	Timestamp       time.Time          `bson:"timestamp" json:"timestamp"`
	CreatedAt       time.Time          `bson:"created_at" json:"created_at"`
}

type ServiceStatus struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	LastUpdated string `json:"last_updated"`
}

type ExecutionControlRequest struct {
	Action string `json:"action"` // "start" or "stop"
}

type ExecutionControlResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

// MongoDB aggregation result types
type BackendEntryTypeStats struct {
	ID           string  `bson:"_id" json:"_id"`
	TotalTrades  int     `bson:"total_trades" json:"total_trades"`
	ClosedTrades int     `bson:"closed_trades" json:"closed_trades"`
	Wins         int     `bson:"wins" json:"wins"`
	Losses       int     `bson:"losses" json:"losses"`
	OpenTrades   int     `bson:"open_trades" json:"open_trades"`
	WinRate      float64 `bson:"win_rate" json:"win_rate"`
	TotalPnL     float64 `bson:"total_pnl" json:"total_pnl"`
}
