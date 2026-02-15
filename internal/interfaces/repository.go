// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"
	"time"
)

// Repository defines the contract for data storage operations.
// This enables swapping between Redis, in-memory, or other storage backends.
type Repository interface {
	DirectionRepository
	LiquidationRepository
	ExecutionRepository
	TradeCooldownRepository
	Close() error
	Ping(ctx context.Context) error
}

// DirectionRepository defines methods for direction data storage.
type DirectionRepository interface {
	// GetDirection retrieves direction data for a symbol.
	GetDirection(ctx context.Context, symbol string) (*DirectionData, error)

	// SetDirection stores direction data for a symbol with TTL.
	SetDirection(ctx context.Context, symbol string, data *DirectionData, ttlSeconds int) error

	// GetAllDirections retrieves all direction data.
	GetAllDirections(ctx context.Context) ([]DirectionData, error)

	// GetActiveDirectionSymbols returns all symbols with active direction data.
	GetActiveDirectionSymbols(ctx context.Context) ([]string, error)
}

// LiquidationRepository defines methods for liquidation zone data storage.
type LiquidationRepository interface {
	// GetLiquidation retrieves liquidation data for a symbol.
	GetLiquidation(ctx context.Context, symbol string) (*LiquidationData, error)

	// SetLiquidation stores liquidation data for a symbol with TTL.
	SetLiquidation(ctx context.Context, symbol string, data *LiquidationData, ttlSeconds int) error

	// GetLiquidationFull retrieves liquidation data with zones fully parsed.
	GetLiquidationFull(ctx context.Context, symbol string) (*LiquidationDataFull, error)

	// GetActiveLiquidationSymbols returns all symbols with active liquidation zones.
	GetActiveLiquidationSymbols(ctx context.Context) ([]string, error)
}

// ExecutionRepository defines methods for execution data storage.
type ExecutionRepository interface {
	// GetExecution retrieves execution data for a symbol.
	GetExecution(ctx context.Context, symbol string) (*ExecutionData, error)

	// SetExecution stores execution data for a symbol with TTL.
	SetExecution(ctx context.Context, symbol string, data *ExecutionData, ttlSeconds int) error

	// GetActiveExecutionSymbols returns all symbols with active execution data.
	GetActiveExecutionSymbols(ctx context.Context) ([]string, error)
}

// TradeCooldownRepository defines methods for trade cooldown management.
type TradeCooldownRepository interface {
	// IsTradeCooldownActive returns true if a cooldown is active for the symbol.
	IsTradeCooldownActive(ctx context.Context, symbol string) (bool, error)

	// SetTradeCooldown sets a cooldown with a TTL for the symbol.
	SetTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error
}

// DirectionData represents the direction analysis result.
type DirectionData struct {
	Symbol          string       `json:"symbol"`
	Direction       string       `json:"direction"`
	Timestamp       string       `json:"timestamp"`
	Timeframe       string       `json:"timeframe"`
	CandlesAnalyzed int          `json:"candles_analyzed"`
	FilteredHighs   []SwingPoint `json:"filtered_highs"`
	FilteredLows    []SwingPoint `json:"filtered_lows"`
	LastCandle      *CandleData  `json:"last_candle,omitempty"`
}

// SwingPoint represents a swing point with index and price.
type SwingPoint struct {
	Index int     `json:"index"`
	Price float64 `json:"price"`
}

// CandleData represents OHLCV candle data.
type CandleData struct {
	Timestamp string  `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

// LiquidationData represents liquidation zone data.
type LiquidationData struct {
	Symbol            string        `json:"symbol"`
	Direction         interface{}   `json:"direction"`
	Timestamp         string        `json:"timestamp"`
	Timeframe         string        `json:"timeframe"`
	POIZones          interface{}   `json:"liquidation_zones"`
	ServiceVersion    string        `json:"service_version,omitempty"`
	FVGZones          interface{}   `json:"fvg_zones,omitempty"`
	CurrentPrice      float64       `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistance `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistance `json:"nearest_resistance,omitempty"`
	Locked            bool          `json:"locked,omitempty"`
	ManualOverride    bool          `json:"manual_override,omitempty"`
}

// LiquidationDataFull represents full liquidation data with zones parsed.
type LiquidationDataFull struct {
	Symbol            string                `json:"symbol"`
	Direction         interface{}           `json:"direction"`
	LiquidationZones  []LiquidationZoneData `json:"liquidation_zones"`
	Timestamp         string                `json:"timestamp"`
	Timeframe         string                `json:"timeframe"`
	ServiceVersion    string                `json:"service_version,omitempty"`
	Locked            bool                  `json:"locked,omitempty"`
	ManualOverride    bool                  `json:"manual_override,omitempty"`
	CurrentPrice      float64               `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistance         `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistance         `json:"nearest_resistance,omitempty"`
}

// LiquidationZoneData represents a single liquidation zone.
type LiquidationZoneData struct {
	Low             float64     `json:"low"`
	High            float64     `json:"high"`
	RawLow          float64     `json:"raw_low"`
	RawHigh         float64     `json:"raw_high"`
	Type            string      `json:"type"`
	SizePercent     float64     `json:"size_percent"`
	Direction       string      `json:"direction"`
	Confidence      float64     `json:"confidence"`
	CandlesAnalyzed int         `json:"candles_analyzed"`
	LastPrice       float64     `json:"last_price"`
	OriginCandle    *CandleData `json:"origin_candle,omitempty"`
}

// ZoneDistance represents distance calculation from current price to a zone.
type ZoneDistance struct {
	Type            string  `json:"type"`
	Distance        float64 `json:"distance"`
	DistancePercent float64 `json:"distance_pct"`
	ZoneLow         float64 `json:"zone_low"`
	ZoneHigh        float64 `json:"zone_high"`
}

// ExecutionData represents trade execution data.
type ExecutionData struct {
	Symbol           string      `json:"symbol"`
	Direction        string      `json:"direction"`
	OrderID          string      `json:"order_id,omitempty"`
	OrderType        string      `json:"order_type,omitempty"`
	EntryPrice       float64     `json:"entry_price"`
	SLPrice          float64     `json:"sl_price"`
	TPPrice          float64     `json:"tp_price"`
	Quantity         float64     `json:"quantity"`
	Timestamp        string      `json:"timestamp"`
	PatternCandle    *CandleData `json:"pattern_candle,omitempty"`
	SLDistance       float64     `json:"sl_distance"`
	SLDistancePct    float64     `json:"sl_distance_pct"`
	TPMultiplierUsed float64     `json:"tp_multiplier_used"`
	TPMultiplierSrc  string      `json:"tp_multiplier_source"`
	OrderResult      interface{} `json:"order_result,omitempty"`
}
