// Package repository provides data storage abstractions.
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/pkg/logger"
)

// RedisRepository provides Redis operations for Smart Money Concept data.
type RedisRepository struct {
	client    *redis.Client
	keyPrefix string
	logger    *logger.Logger
}

// RedisConfig holds Redis connection configuration.
type RedisConfig struct {
	Host      string
	Port      int
	DB        int
	Password  string
	KeyPrefix string
}

// NewRedisRepository creates a new Redis repository.
func NewRedisRepository(cfg RedisConfig, log *logger.Logger) (*RedisRepository, error) {
	password := cfg.Password

	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Password: password,
		DB:       cfg.DB,
	})

	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	log.Info().
		Str("host", cfg.Host).
		Int("port", cfg.Port).
		Int("db", cfg.DB).
		Msg("✅ Redis connected")

	return &RedisRepository{
		client:    client,
		keyPrefix: cfg.KeyPrefix,
		logger:    log,
	}, nil
}

// Close closes the Redis connection.
func (r *RedisRepository) Close() error {
	r.logger.Info().Msg("🔌 Redis connection closed")
	return r.client.Close()
}

// Ping tests the Redis connection.
func (r *RedisRepository) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// GetRedisClient returns the underlying Redis client for direct operations.
func (r *RedisRepository) GetRedisClient() *redis.Client {
	return r.client
}

// Key generation helpers

func (r *RedisRepository) directionKey(symbol string) string {
	return fmt.Sprintf("%s:direction:%s", r.keyPrefix, symbol)
}

func (r *RedisRepository) liquidationKey(symbol string) string {
	return fmt.Sprintf("%s:liquidation:%s", r.keyPrefix, symbol)
}

func (r *RedisRepository) executionKey(symbol string) string {
	return fmt.Sprintf("%s:execution:%s", r.keyPrefix, symbol)
}

func (r *RedisRepository) tradeCooldownKey(symbol string) string {
	return fmt.Sprintf("%s:trade_cooldown:%s", r.keyPrefix, symbol)
}

// IsTradeCooldownActive returns true if a cooldown key exists for the symbol.
func (r *RedisRepository) IsTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	key := r.tradeCooldownKey(symbol)
	n, err := r.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// SetTradeCooldown sets a cooldown key with a TTL for the symbol.
func (r *RedisRepository) SetTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	key := r.tradeCooldownKey(symbol)
	// Value is informational; TTL controls behavior.
	return r.client.Set(ctx, key, time.Now().UTC().Format(time.RFC3339), ttl).Err()
}

// DirectionData represents the direction analysis result stored in Redis.
type DirectionData struct {
	Symbol          string       `json:"symbol"`
	Direction       string       `json:"direction"`
	Timestamp       string       `json:"timestamp"`
	Timeframe       string       `json:"timeframe"`
	CandlesAnalyzed int          `json:"candles_analyzed"`
	FilteredHighs   []SwingPoint `json:"filtered_highs"`
	FilteredLows    []SwingPoint `json:"filtered_lows"`
	LastCandle      *CandleData  `json:"last_candle,omitempty"`
	// HTF CHOCH detection result
	HTFCHOCHResult *HTFCHOCHData `json:"htf_choch_result,omitempty"`
}

// HTFCHOCHData represents HTF CHOCH detection result stored in Redis.
type HTFCHOCHData struct {
	HasCHOCH          bool       `json:"has_choch"`
	PreviousDirection string     `json:"previous_direction"`
	NewDirection      string     `json:"new_direction"`
	ExtremeSwingPoint SwingPoint `json:"extreme_swing_point"`
	BrokenSwingPoint  SwingPoint `json:"broken_swing_point"`
	BreakCandleIdx    int        `json:"break_candle_idx"`
	BreakPrice        float64    `json:"break_price"`
	LiquidationOrigin float64    `json:"liquidation_origin"`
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

// GetDirection retrieves direction data for a symbol.
func (r *RedisRepository) GetDirection(ctx context.Context, symbol string) (*DirectionData, error) {
	key := r.directionKey(symbol)
	data, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to get direction")
		return nil, err
	}

	var result DirectionData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse direction data")
		return nil, err
	}

	return &result, nil
}

// SetDirection stores direction data for a symbol with TTL.
func (r *RedisRepository) SetDirection(ctx context.Context, symbol string, data *DirectionData, ttlSeconds int) error {
	key := r.directionKey(symbol)

	jsonData, err := json.Marshal(data)
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal direction data")
		return err
	}

	ttl := time.Duration(ttlSeconds) * time.Second
	if err := r.client.SetEx(ctx, key, jsonData, ttl).Err(); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to set direction")
		return err
	}

	return nil
}

// GetAllDirections retrieves all direction data.
func (r *RedisRepository) GetAllDirections(ctx context.Context) ([]DirectionData, error) {
	pattern := fmt.Sprintf("%s:direction:*", r.keyPrefix)
	keys, err := r.client.Keys(ctx, pattern).Result()
	if err != nil {
		r.logger.Error().Err(err).Msg("Failed to get direction keys")
		return nil, err
	}

	var results []DirectionData
	for _, key := range keys {
		data, err := r.client.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var dir DirectionData
		if err := json.Unmarshal([]byte(data), &dir); err != nil {
			continue
		}
		results = append(results, dir)
	}

	return results, nil
}

// LiquidationData represents liquidation zone data stored in Redis.
type LiquidationData struct {
	Symbol            string        `json:"symbol"`
	Direction         interface{}   `json:"direction"` // Full direction data object or string
	Timestamp         string        `json:"timestamp"`
	Timeframe         string        `json:"timeframe"`
	POIZones          interface{}   `json:"liquidation_zones"` // Match Python field name
	ServiceVersion    string        `json:"service_version,omitempty"`
	FVGZones          interface{}   `json:"fvg_zones,omitempty"`
	CurrentPrice      float64       `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistance `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistance `json:"nearest_resistance,omitempty"`
	Locked            bool          `json:"locked,omitempty"`
	ManualOverride    bool          `json:"manual_override,omitempty"`
	// Liquidity targets for TP calculation (SMC-based)
	LiquidityTargets *LiquidityTargets `json:"liquidity_targets,omitempty"`
}

// LiquidityTargets represents HTF swing points as TP targets.
// For bearish: target previous swing lows (buy-side liquidity)
// For bullish: target previous swing highs (sell-side liquidity)
type LiquidityTargets struct {
	// For bullish trades: swing highs above current price (sell-side liquidity)
	SellSideLiquidity []LiquidityTarget `json:"sell_side_liquidity,omitempty"`
	// For bearish trades: swing lows below current price (buy-side liquidity)
	BuySideLiquidity []LiquidityTarget `json:"buy_side_liquidity,omitempty"`
}

// LiquidityTarget represents a single liquidity target (swing high/low).
type LiquidityTarget struct {
	Price       float64 `json:"price"`
	Index       int     `json:"index"`
	Type        string  `json:"type"`         // "swing_high" or "swing_low"
	Distance    float64 `json:"distance"`     // Distance from current price
	DistancePct float64 `json:"distance_pct"` // Distance as percentage
}

// GetLiquidation retrieves liquidation data for a symbol.
func (r *RedisRepository) GetLiquidation(ctx context.Context, symbol string) (*LiquidationData, error) {
	key := r.liquidationKey(symbol)
	data, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to get liquidation")
		return nil, err
	}

	var result LiquidationData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse liquidation data")
		return nil, err
	}

	return &result, nil
}

// SetLiquidation stores liquidation data for a symbol with TTL.
func (r *RedisRepository) SetLiquidation(ctx context.Context, symbol string, data *LiquidationData, ttlSeconds int) error {
	key := r.liquidationKey(symbol)

	jsonData, err := json.Marshal(data)
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal liquidation data")
		return err
	}

	ttl := time.Duration(ttlSeconds) * time.Second
	if err := r.client.SetEx(ctx, key, jsonData, ttl).Err(); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to set liquidation")
		return err
	}

	return nil
}

// GetActiveLiquidationSymbols returns all symbols with active liquidation zones.
func (r *RedisRepository) GetActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	pattern := fmt.Sprintf("%s:liquidation:*", r.keyPrefix)
	keys, err := r.client.Keys(ctx, pattern).Result()
	if err != nil {
		r.logger.Error().Err(err).Msg("Failed to get liquidation keys")
		return nil, err
	}

	prefixLen := len(fmt.Sprintf("%s:liquidation:", r.keyPrefix))
	var symbols []string
	for _, key := range keys {
		if len(key) > prefixLen {
			symbols = append(symbols, key[prefixLen:])
		}
	}

	return symbols, nil
}

// GetActiveDirectionSymbols returns all symbols with active direction data.
func (r *RedisRepository) GetActiveDirectionSymbols(ctx context.Context) ([]string, error) {
	pattern := fmt.Sprintf("%s:direction:*", r.keyPrefix)
	keys, err := r.client.Keys(ctx, pattern).Result()
	if err != nil {
		r.logger.Error().Err(err).Msg("Failed to get direction keys")
		return nil, err
	}

	prefixLen := len(fmt.Sprintf("%s:direction:", r.keyPrefix))
	var symbols []string
	for _, key := range keys {
		if len(key) > prefixLen {
			symbols = append(symbols, key[prefixLen:])
		}
	}

	return symbols, nil
}

// GetActiveExecutionSymbols returns all symbols with active execution data.
func (r *RedisRepository) GetActiveExecutionSymbols(ctx context.Context) ([]string, error) {
	pattern := fmt.Sprintf("%s:execution:*", r.keyPrefix)
	keys, err := r.client.Keys(ctx, pattern).Result()
	if err != nil {
		r.logger.Error().Err(err).Msg("Failed to get execution keys")
		return nil, err
	}

	prefixLen := len(fmt.Sprintf("%s:execution:", r.keyPrefix))
	var symbols []string
	for _, key := range keys {
		if len(key) > prefixLen {
			symbols = append(symbols, key[prefixLen:])
		}
	}

	return symbols, nil
}

// LiquidationZoneData represents a single liquidation zone from Redis.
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

// ZoneDistance represents distance calculation from current price to a zone
type ZoneDistance struct {
	Type            string  `json:"type"`         // support | resistance
	Distance        float64 `json:"distance"`     // absolute price distance
	DistancePercent float64 `json:"distance_pct"` // percentage distance
	ZoneLow         float64 `json:"zone_low"`
	ZoneHigh        float64 `json:"zone_high"`
}

// LiquidationDataFull represents full liquidation data with zones parsed.
type LiquidationDataFull struct {
	Symbol            string                `json:"symbol"`
	Direction         interface{}           `json:"direction"` // Can be string or map
	LiquidationZones  []LiquidationZoneData `json:"liquidation_zones"`
	Timestamp         string                `json:"timestamp"`
	Timeframe         string                `json:"timeframe"`
	ServiceVersion    string                `json:"service_version,omitempty"`
	Locked            bool                  `json:"locked,omitempty"`
	ManualOverride    bool                  `json:"manual_override,omitempty"`
	CurrentPrice      float64               `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistance         `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistance         `json:"nearest_resistance,omitempty"`
	// Liquidity targets for TP calculation (SMC-based)
	LiquidityTargets *LiquidityTargets `json:"liquidity_targets,omitempty"`
}

// GetDirection returns the direction as a string.
func (l *LiquidationDataFull) GetDirection() string {
	if l.Direction == nil {
		return models.DirectionRanged
	}

	// If it's a string, return it directly
	if dirStr, ok := l.Direction.(string); ok {
		return dirStr
	}

	// If it's a map, extract the "direction" field
	if dirMap, ok := l.Direction.(map[string]interface{}); ok {
		if dir, exists := dirMap["direction"]; exists {
			if dirStr, ok := dir.(string); ok {
				return dirStr
			}
		}
	}

	return models.DirectionRanged
}

// GetLiquidationFull retrieves liquidation data with zones fully parsed.
func (r *RedisRepository) GetLiquidationFull(ctx context.Context, symbol string) (*LiquidationDataFull, error) {
	key := r.liquidationKey(symbol)
	data, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to get liquidation")
		return nil, err
	}

	var result LiquidationDataFull
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse liquidation data")
		return nil, err
	}

	return &result, nil
}

// ExecutionData represents trade execution data stored in Redis.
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

// GetExecution retrieves execution data for a symbol.
func (r *RedisRepository) GetExecution(ctx context.Context, symbol string) (*ExecutionData, error) {
	key := r.executionKey(symbol)
	data, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to get execution")
		return nil, err
	}

	var result ExecutionData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse execution data")
		return nil, err
	}

	return &result, nil
}

// SetExecution stores execution data for a symbol with TTL.
func (r *RedisRepository) SetExecution(ctx context.Context, symbol string, data *ExecutionData, ttlSeconds int) error {
	key := r.executionKey(symbol)

	jsonData, err := json.Marshal(data)
	if err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal execution data")
		return err
	}

	ttl := time.Duration(ttlSeconds) * time.Second
	if err := r.client.SetEx(ctx, key, jsonData, ttl).Err(); err != nil {
		r.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to set execution")
		return err
	}

	return nil
}

// CalculateZoneDistances calculates distance from current price to nearest support and resistance zones
func CalculateZoneDistances(currentPrice float64, zones []LiquidationZoneData) (*ZoneDistance, *ZoneDistance) {
	if currentPrice <= 0 || len(zones) == 0 {
		return nil, nil
	}

	var nearestSupport *ZoneDistance
	var nearestResistance *ZoneDistance
	var minSupportDistance = math.Inf(1)
	var minResistanceDistance = math.Inf(1)

	for _, zone := range zones {
		var distance float64
		var distancePct float64

		switch zone.Type {
		case models.ZoneTypeSupport:
			// For support zones, calculate distance to the high of the zone (closest boundary to price)
			if currentPrice >= zone.High {
				// Price is above support zone
				distance = currentPrice - zone.High
			} else {
				// Price is below support zone (unusual but possible)
				distance = zone.Low - currentPrice
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minSupportDistance {
				minSupportDistance = distance
				nearestSupport = &ZoneDistance{
					Type:            models.ZoneTypeSupport,
					Distance:        distance,
					DistancePercent: distancePct,
					ZoneLow:         zone.Low,
					ZoneHigh:        zone.High,
				}
			}
		case models.ZoneTypeResistance:
			// For resistance zones, calculate distance to the low of the zone (closest boundary to price)
			if currentPrice <= zone.Low {
				// Price is below resistance zone
				distance = zone.Low - currentPrice
			} else {
				// Price is above resistance zone (price broke through)
				distance = currentPrice - zone.High
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minResistanceDistance {
				minResistanceDistance = distance
				nearestResistance = &ZoneDistance{
					Type:            models.ZoneTypeResistance,
					Distance:        distance,
					DistancePercent: distancePct,
					ZoneLow:         zone.Low,
					ZoneHigh:        zone.High,
				}
			}
		}
	}

	return nearestSupport, nearestResistance
}
