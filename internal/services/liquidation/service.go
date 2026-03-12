// Package liquidation implements Service B: Liquidation Zone Service.
package liquidation

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// LiquidationConfig holds configuration for liquidation zone analysis.
type LiquidationConfig struct {
	Timeframe                 string
	LiquidationTTL            int
	AnalysisIntervalSeconds   int
	SwingPointLookback        int
	MaxCandles                int
	FVGZonesEnabled           bool
	FVGATRMultiplier          float64
	FVGATRPeriod              int
	RangedMaxResistanceZones  int
	RangedMaxSupportZones     int
	BullishMaxSupportZones    int
	BearishMaxResistanceZones int
	ZoneTolerance             float64
	FibRetracementLow         float64
	FibRetracementHigh        float64
	ManipulationFilterEnabled bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
	MaxWorkers                int

	// Zone Type Toggles
	OTEZonesEnabled        bool // Fib retracement zones (0.618-0.786)
	OrderBlockZonesEnabled bool // HTF Order Block zones
	HTFFVGZonesEnabled     bool // HTF Fair Value Gap zones
	SwingZonesEnabled      bool // Swing-based zones for ranged markets
	EQHLZonesEnabled       bool // Equal Highs/Lows liquidity zones

	// HTF Order Block settings
	OrderBlockMinImpulsive      int     // Minimum impulsive candles in the move
	OrderBlockMaxLookback       int     // Maximum candles to look back for OB
	OrderBlockDisplacementMult  float64 // Displacement multiplier (impulsive move must be >= this * OB body)
	OrderBlockMaxOppositeInMove int     // Max opposite candles allowed within impulsive move
	OrderBlockATRPeriod         int     // ATR period for zone selection (default: 14)
	OrderBlockATRMultiplier     float64 // If candle range > ATR * this, use body (default: 0.5)

	// HTF FVG settings
	HTFFVGMinGapATRPct float64

	// Equal Highs/Lows settings
	EQHLMinCandles     int     // Minimum candles with equal highs/lows
	EQHLTolerance      float64 // Price tolerance for "equal" (e.g., 0.001 = 0.1%)
	EQHLZoneBuffer     float64 // Buffer above/below equal level (e.g., 0.02 = 2%)
	EQHLLookbackWindow int     // How many candles to look back for matching highs/lows
}

// Type aliases for backward compatibility - data structs are now in models package
type InvalidatedZone = models.InvalidatedZone
type LiquidationZone = models.LiquidationZone
type LiquidationResult = models.LiquidationResult
type StructureBreak = models.StructureBreak
type CandleData = models.CandleData
type RawPOIZone = models.RawPOIZone

// ZoneManager tracks zone invalidation and regeneration
type ZoneManager struct {
	mutex            sync.RWMutex
	symbolDirections map[string]string                   // symbol -> last direction
	invalidatedZones map[string][]models.InvalidatedZone // symbol -> invalidated zones
}

// Service is the Liquidation Zone Service (Service B).
type Service struct {
	config        LiquidationConfig
	exchangeName  string // Name of the exchange this service is running for
	symbols       []string
	redis         *repository.RedisRepository
	api           interfaces.MarketDataProvider // Use centralized interface
	logger        *logger.Logger
	zoneManager   *ZoneManager
	zoneGenerator interfaces.CompositeZoneGenerator // Composite zone generator
}

// Compile-time interface verification
var _ interfaces.LiquidationService = (*Service)(nil)

// NewServiceForExchange creates a new Liquidation Service for a specific exchange.
// This is the primary constructor for creating liquidation services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Setup Redis with exchange-specific key prefix
	keyPrefix := cfg.Redis.KeyPrefix
	if exchangeName != "" {
		keyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, strings.ToLower(exchangeName))
	}

	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: keyPrefix,
		TLS:       cfg.Redis.TLS,
	}
	if cfg.Redis.Username != nil {
		redisCfg.Username = *cfg.Redis.Username
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	return NewServiceWithExchange(cfg, api, redis, log, exchangeName, symbols)
}

// NewServiceWithDeps creates a new Liquidation Service with injected dependencies.
// This constructor enables testing and swapping exchange implementations.
func NewServiceWithDeps(cfg *config.Config, api interfaces.MarketDataProvider, redis *repository.RedisRepository, log *logger.Logger) (*Service, error) {
	return NewServiceWithExchange(cfg, api, redis, log, "", cfg.Market.Symbols)
}

// NewServiceWithExchange creates a new Liquidation Service for a specific exchange.
// This is the preferred constructor for multi-exchange setups.
func NewServiceWithExchange(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	redis *repository.RedisRepository,
	log *logger.Logger,
	exchangeName string,
	symbols []string,
) (*Service, error) {
	// Get swing point lookback from config
	swingPointLookback := cfg.Redis.SwingPointLookback
	if swingPointLookback <= 0 {
		return nil, fmt.Errorf("swing_point_lookback must be set in config")
	}

	// Get max candles from config
	maxCandles := cfg.Redis.MaxCandles
	if maxCandles <= 0 {
		return nil, fmt.Errorf("max_candles must be set in config")
	}

	liqCfg := LiquidationConfig{
		Timeframe:                 cfg.Redis.AnalysisTimeframe,
		LiquidationTTL:            cfg.Redis.LiquidationTTL,
		AnalysisIntervalSeconds:   cfg.Redis.AnalysisIntervalSeconds,
		SwingPointLookback:        swingPointLookback,
		MaxCandles:                maxCandles,
		FVGZonesEnabled:           cfg.Strategy.SmartMoneyExecution.FVGZonesEnabled,
		FVGATRMultiplier:          cfg.Strategy.SmartMoneyExecution.FVGATRMultiplier,
		FVGATRPeriod:              cfg.Strategy.SmartMoneyExecution.FVGATRPeriod,
		RangedMaxResistanceZones:  cfg.Redis.RangedMaxResistanceZones,
		RangedMaxSupportZones:     cfg.Redis.RangedMaxSupportZones,
		BullishMaxSupportZones:    cfg.Redis.BullishMaxSupportZones,
		BearishMaxResistanceZones: cfg.Redis.BearishMaxResistanceZones,
		ZoneTolerance:             cfg.Strategy.SmartMoneyLiquidation.ZoneTolerance,
		FibRetracementLow:         cfg.Strategy.SmartMoneyLiquidation.FibRetracementLow,
		FibRetracementHigh:        cfg.Strategy.SmartMoneyLiquidation.FibRetracementHigh,
		ManipulationFilterEnabled: cfg.Redis.ManipulationFilterEnabled,
		ManipulationWickThreshold: cfg.Redis.ManipulationWickThreshold,
		ManipulationATRMultiplier: cfg.Redis.ManipulationATRMultiplier,
		MaxWorkers:                cfg.Strategy.SmartMoneyLiquidation.MaxWorkers,

		// Zone Type Toggles
		OTEZonesEnabled:        cfg.Strategy.SmartMoneyLiquidation.OTEZonesEnabled,
		OrderBlockZonesEnabled: cfg.Strategy.SmartMoneyLiquidation.OrderBlockZonesEnabled,
		HTFFVGZonesEnabled:     cfg.Strategy.SmartMoneyLiquidation.FVGZonesEnabled,
		SwingZonesEnabled:      cfg.Strategy.SmartMoneyLiquidation.SwingZonesEnabled,
		EQHLZonesEnabled:       cfg.Strategy.SmartMoneyLiquidation.EQHLZonesEnabled,

		// HTF Order Block settings
		OrderBlockMinImpulsive:      cfg.Strategy.SmartMoneyLiquidation.OrderBlockMinImpulsive,
		OrderBlockMaxLookback:       cfg.Strategy.SmartMoneyLiquidation.OrderBlockMaxLookback,
		OrderBlockDisplacementMult:  cfg.Strategy.SmartMoneyLiquidation.OrderBlockDisplacementMult,
		OrderBlockMaxOppositeInMove: cfg.Strategy.SmartMoneyLiquidation.OrderBlockMaxOppositeInMove,
		OrderBlockATRPeriod:         cfg.Strategy.SmartMoneyLiquidation.OrderBlockATRPeriod,
		OrderBlockATRMultiplier:     cfg.Strategy.SmartMoneyLiquidation.OrderBlockATRMultiplier,

		// HTF FVG settings
		HTFFVGMinGapATRPct: cfg.Strategy.SmartMoneyLiquidation.FVGMinGapATRPct,

		// Equal Highs/Lows settings
		EQHLMinCandles:     cfg.Strategy.SmartMoneyLiquidation.EQHLMinCandles,
		EQHLTolerance:      cfg.Strategy.SmartMoneyLiquidation.EQHLTolerance,
		EQHLZoneBuffer:     cfg.Strategy.SmartMoneyLiquidation.EQHLZoneBuffer,
		EQHLLookbackWindow: cfg.Strategy.SmartMoneyLiquidation.EQHLLookbackWindow,
	}

	// Sanity: fib levels must be within (0,1) and low < high; otherwise fall back to defaults.
	if liqCfg.FibRetracementLow <= 0 || liqCfg.FibRetracementLow >= 1 ||
		liqCfg.FibRetracementHigh <= 0 || liqCfg.FibRetracementHigh >= 1 ||
		liqCfg.FibRetracementLow >= liqCfg.FibRetracementHigh {
		liqCfg.FibRetracementLow = 0.618
		liqCfg.FibRetracementHigh = 0.786
	}

	// Build zone type status strings
	oteStatus := "❌"
	if liqCfg.OTEZonesEnabled {
		oteStatus = "✅"
	}
	obStatus := "❌"
	if liqCfg.OrderBlockZonesEnabled {
		obStatus = "✅"
	}
	fvgStatus := "❌"
	if liqCfg.HTFFVGZonesEnabled {
		fvgStatus = "✅"
	}

	log.Info().
		Str("exchange", exchangeName).
		Str("timeframe", liqCfg.Timeframe).
		Int("symbols", len(symbols)).
		Int("liquidation_ttl", liqCfg.LiquidationTTL).
		Int("max_candles", liqCfg.MaxCandles).
		Str("ote_zones", oteStatus).
		Str("order_block_zones", obStatus).
		Str("fvg_zones", fvgStatus).
		Msg("🚀 Liquidation Service (Service B) initialized")

	// Initialize composite zone generator with enabled generators
	zoneGen := NewCompositeZoneGenerator(log)

	if liqCfg.OTEZonesEnabled {
		oteGen := NewOTEZoneGenerator(liqCfg.FibRetracementLow, liqCfg.FibRetracementHigh, log)
		zoneGen.AddGenerator("ote", oteGen)
	}

	if liqCfg.OrderBlockZonesEnabled {
		obGen := NewOrderBlockZoneGenerator(
			liqCfg.OrderBlockMinImpulsive,
			liqCfg.OrderBlockMaxLookback,
			liqCfg.OrderBlockDisplacementMult,
			liqCfg.OrderBlockMaxOppositeInMove,
			liqCfg.OrderBlockATRPeriod,
			liqCfg.OrderBlockATRMultiplier,
			log,
		)
		zoneGen.AddGenerator("order_block", obGen)
	}

	if liqCfg.HTFFVGZonesEnabled {
		fvgGen := NewFVGZoneGenerator(liqCfg.HTFFVGMinGapATRPct, log)
		zoneGen.AddGenerator("fvg", fvgGen)
	}

	return &Service{
		config:       liqCfg,
		exchangeName: exchangeName,
		symbols:      symbols,
		redis:        redis,
		api:          api,
		logger:       log,
		zoneManager: &ZoneManager{
			symbolDirections: make(map[string]string),
			invalidatedZones: make(map[string][]InvalidatedZone),
		},
		zoneGenerator: zoneGen,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// getDirectionData gets direction data from Redis (Service A output).
func (s *Service) getDirectionData(ctx context.Context, symbol string) (*models.DirectionCacheData, error) {
	key := s.redis.BuildKey("direction", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.DirectionCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// AnalyzeSymbol analyzes liquidation zones for a single symbol.
// Returns the result with pre-built cache data for bulk publishing.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) LiquidationResult {
	log := s.logger.WithSymbol(symbol)

	// Get direction data from Service A
	directionData, err := s.getDirectionData(ctx, symbol)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to get direction data from Redis")
		return LiquidationResult{Symbol: symbol, Direction: "unknown", Success: false}
	}
	if directionData == nil {
		log.Debug().Msg("No direction data available (Service A may not have processed this symbol yet)")
		return LiquidationResult{Symbol: symbol, Direction: "unknown", Success: false}
	}

	direction := directionData.Direction

	// Fetch candle data
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, s.config.MaxCandles)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch candle data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}
	if len(candles) < 5 {
		log.Warn().Int("candles", len(candles)).Msg("Insufficient candle data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Debug: Log candle count and price range
	if symbol == "COOKIEUSDT" {
		log.Debug().
			Str("symbol", symbol).
			Int("requested_candles", s.config.MaxCandles).
			Int("received_candles", len(candles)).
			Float64("oldest_high", candles[0].High).
			Float64("oldest_low", candles[0].Low).
			Float64("newest_high", candles[len(candles)-1].High).
			Float64("newest_low", candles[len(candles)-1].Low).
			Msg("📊 Candle data fetched")
	}

	// Exclude developing candle
	closedCandles := candles[:len(candles)-1]
	if len(closedCandles) < 5 {
		log.Warn().Int("closed_candles", len(closedCandles)).Msg("Insufficient closed candle data after excluding developing candle")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Find liquidation zones with structure awareness
	zones := s.findLiquidationZones(closedCandles, direction, directionData, symbol)

	// Get current price for context-aware zone selection
	currentPrice := closedCandles[len(closedCandles)-1].Close

	// Generate liquidity targets for the result
	liquidityTargets := s.generateLiquidityTargets(directionData, currentPrice)
	var liquidityTargetsForResult *models.LiquidityTargetsForResult
	if liquidityTargets != nil {
		liquidityTargetsForResult = &models.LiquidityTargetsForResult{}
		if len(liquidityTargets.SellSideLiquidity) > 0 {
			liquidityTargetsForResult.NearestSellSide = &models.LiquidityTargetInfo{
				Price:       liquidityTargets.SellSideLiquidity[0].Price,
				DistancePct: liquidityTargets.SellSideLiquidity[0].DistancePct,
			}
		}
		if len(liquidityTargets.BuySideLiquidity) > 0 {
			liquidityTargetsForResult.NearestBuySide = &models.LiquidityTargetInfo{
				Price:       liquidityTargets.BuySideLiquidity[0].Price,
				DistancePct: liquidityTargets.BuySideLiquidity[0].DistancePct,
			}
		}
	}

	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones found")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false, CurrentPrice: currentPrice, LiquidityTargets: liquidityTargetsForResult}
	}

	// Select the most relevant zone based on price context
	selectedZone := s.selectRelevantZone(zones, direction, currentPrice, symbol)
	if selectedZone == nil {
		log.Debug().Msg("No relevant zone found after price-context filtering")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false, CurrentPrice: currentPrice, LiquidityTargets: liquidityTargetsForResult}
	}

	// Build cache data for bulk publishing (don't publish yet)
	cacheData := s.buildLiquidationCacheData(ctx, symbol, directionData, []LiquidationZone{*selectedZone}, currentPrice, liquidityTargets)

	return LiquidationResult{
		Symbol:           symbol,
		Direction:        direction,
		Zones:            []LiquidationZone{*selectedZone},
		Success:          true,
		CurrentPrice:     currentPrice,
		LiquidityTargets: liquidityTargetsForResult,
		CacheData:        cacheData,
	}
}

// selectRelevantZone selects the most relevant zone based on price context:
// - Bearish market: resistance zone where zone.High >= current price (zone above/at current price)
// - Bullish market: support zone where zone.Low <= current price (zone below/at current price)
// - Ranged market: both resistance (above) and support (below) zones are valid, select closest
// Returns the closest valid zone, or nil if no valid zones exist.
func (s *Service) selectRelevantZone(zones []LiquidationZone, direction string, currentPrice float64, symbol string) *LiquidationZone {
	log := s.logger.WithSymbol(symbol)

	log.Debug().
		Str("direction", direction).
		Float64("current_price", currentPrice).
		Int("total_zones", len(zones)).
		Msg("🎯 Selecting relevant zone based on price context")

	// First, log all zones for debugging
	for i, zone := range zones {
		log.Debug().
			Int("zone_index", i).
			Str("zone_type", zone.ZoneType).
			Float64("zone_low", zone.Low).
			Float64("zone_high", zone.High).
			Float64("size_pct", zone.SizePercent).
			Msg("📊 Available zone")
	}

	var validZones []LiquidationZone

	switch direction {
	case models.DirectionBearish:
		// For bearish markets: select resistance zones where zone.High >= current price
		// This ensures the resistance is above or at current price level
		for _, zone := range zones {
			if zone.ZoneType == models.ZoneTypeResistance && zone.High >= currentPrice {
				validZones = append(validZones, zone)
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Float64("distance", zone.High-currentPrice).
					Msg("✅ Valid resistance zone (above current price)")
			} else {
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Str("zone_type", zone.ZoneType).
					Bool("high_ge_current", zone.High >= currentPrice).
					Msg("❌ Invalid resistance zone (below current price)")
			}
		}
	case models.DirectionBullish:
		// For bullish markets: select support zones where zone.Low <= current price
		// This ensures the support is below or at current price level
		for _, zone := range zones {
			if zone.ZoneType == models.ZoneTypeSupport && zone.Low <= currentPrice {
				validZones = append(validZones, zone)
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Float64("distance", currentPrice-zone.Low).
					Msg("✅ Valid support zone (below current price)")
			} else {
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Str("zone_type", zone.ZoneType).
					Bool("low_le_current", zone.Low <= currentPrice).
					Msg("❌ Invalid support zone (above current price)")
			}
		}
	case models.DirectionRanged:
		// For ranged markets: accept both valid resistance (above) and support (below) zones
		for _, zone := range zones {
			isValid := false
			if zone.ZoneType == models.ZoneTypeResistance && zone.High >= currentPrice {
				isValid = true
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Float64("distance", zone.Low-currentPrice).
					Msg("✅ Valid resistance zone (above current price)")
			} else if zone.ZoneType == models.ZoneTypeSupport && zone.Low <= currentPrice {
				isValid = true
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Float64("distance", currentPrice-zone.High).
					Msg("✅ Valid support zone (below current price)")
			} else {
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Str("zone_type", zone.ZoneType).
					Bool("resistance_valid", zone.ZoneType == models.ZoneTypeResistance && zone.High >= currentPrice).
					Bool("support_valid", zone.ZoneType == models.ZoneTypeSupport && zone.Low <= currentPrice).
					Msg("❌ Invalid zone (wrong position relative to current price)")
			}

			if isValid {
				validZones = append(validZones, zone)
			}
		}
	}

	if len(validZones) == 0 {
		log.Warn().Msg("🚨 No valid zones found after price-context filtering")
		return nil
	}

	// Priority order: OB > FVG > EQH/EQL > OTE > SWING
	priorityOrder := map[string]int{
		"OB":    1, // Highest priority
		"FVG":   2,
		"EQH":   3,
		"EQL":   3, // Same priority as EQH
		"OTE":   4,
		"SWING": 5,
		"":      6, // Unknown/default lowest
	}

	// Select zone by priority first, then by distance if same priority
	var selectedZone *LiquidationZone
	selectedPriority := 999
	minDistance := math.MaxFloat64

	for i, zone := range validZones {
		zonePriority := priorityOrder[zone.Origin]
		if zonePriority == 0 {
			zonePriority = 6 // Default for unknown origins
		}

		var distance float64
		if zone.ZoneType == models.ZoneTypeResistance {
			distance = zone.Low - currentPrice
		} else {
			distance = currentPrice - zone.High
		}

		// Select if higher priority, or same priority but closer
		if zonePriority < selectedPriority || (zonePriority == selectedPriority && distance < minDistance) {
			selectedPriority = zonePriority
			minDistance = distance
			selectedZone = &validZones[i]
		}
	}

	if selectedZone != nil {
		log.Info().
			Str("selected_zone_type", selectedZone.ZoneType).
			Str("selected_zone_origin", selectedZone.Origin).
			Float64("selected_zone_low", selectedZone.Low).
			Float64("selected_zone_high", selectedZone.High).
			Float64("distance_to_zone", minDistance).
			Float64("distance_pct", (minDistance/currentPrice)*100).
			Int("priority", selectedPriority).
			Msg("🎯 Selected zone by priority (OB > FVG > EQH/EQL > OTE > SWING)")
	}

	return selectedZone
}

// findLiquidationZones finds all liquidation zones for a symbol with structure awareness.
// CRITICAL: When CHOCH is detected, ALL zone generation must use only candles from the
// extreme swing point onwards. The extreme point marks where the new trend started,
// so only swings after that point are relevant for the current market structure.
func (s *Service) findLiquidationZones(
	candles models.CandleSlice,
	direction string,
	directionData *models.DirectionCacheData,
	symbol string,
) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 ENTERING findLiquidationZones")

	if len(candles) < 10 {
		return nil
	}

	// Determine which candles to use for zone generation
	// If CHOCH detected, ONLY use candles from extreme point onwards
	candlesToUse := candles
	var extremeIdx int

	if directionData.HTFCHOCHResult != nil && directionData.HTFCHOCHResult.HasCHOCH {
		extremeIdx = directionData.HTFCHOCHResult.ExtremeSwingPoint.Index
		extremePrice := directionData.HTFCHOCHResult.ExtremeSwingPoint.Price

		s.logger.Info().
			Str("symbol", symbol).
			Str("prev_direction", directionData.HTFCHOCHResult.PreviousDirection).
			Str("new_direction", directionData.HTFCHOCHResult.NewDirection).
			Float64("extreme_price", extremePrice).
			Int("extreme_idx", extremeIdx).
			Float64("choch_break_price", directionData.HTFCHOCHResult.LiquidationOrigin).
			Msg("🔄 HTF CHOCH detected - using ONLY candles from extreme point onwards")

		// CRITICAL: Only use candles from extreme point onwards for ALL zone generation
		if extremeIdx >= 0 && extremeIdx < len(candles)-10 {
			candlesToUse = candles[extremeIdx:]
			s.logger.Info().
				Int("original_candles", len(candles)).
				Int("candles_after_extreme", len(candlesToUse)).
				Float64("extreme_price", extremePrice).
				Msg("📊 Filtered candles to post-CHOCH period only")
		} else {
			s.logger.Warn().
				Int("extreme_idx", extremeIdx).
				Int("total_candles", len(candles)).
				Msg("⚠️ Extreme index invalid or not enough candles after extreme point")
		}
	}

	s.logger.Debug().
		Str("symbol", symbol).
		Str("direction", direction).
		Int("candles_count", len(candlesToUse)).
		Msg("🚀 About to generate structure-aware zones")

	// Use structure-aware zone generation with filtered candles
	zones := s.generateStructureAwareLiquidationZones(candlesToUse, direction, symbol)

	if len(zones) == 0 {
		// Fallback to normal zone generation if structure-aware returns nothing
		zones = s.generateNormalLiquidationZonesFromDirectionData(candlesToUse, direction, directionData, symbol)
	}

	return zones
}

// buildFibonacciRetracementPOIZones builds fib retracement POI zones:
// - Bullish: for each swing low, take next swing high => retracement zone [0.618, 0.786] of the move.
// - Bearish: for each swing high, take next swing low => retracement zone [0.618, 0.786] of the move.
//
// Returns ONLY the MOST RECENT valid zone.
//
// Zone boundaries:
// - Bullish (support): [high - range*0.786, high - range*0.618]
// - Bearish (resistance): [low + range*0.618, low + range*0.786]
func buildFibonacciRetracementPOIZones(
	candles models.CandleSlice,
	swingHighs []models.SwingPoint,
	swingLows []models.SwingPoint,
	direction string,
	fibLow float64,
	fibHigh float64,
) []RawPOIZone {
	if direction != models.DirectionBullish && direction != models.DirectionBearish {
		return nil
	}

	// Ensure swings are processed chronologically.
	highs := make([]models.SwingPoint, len(swingHighs))
	copy(highs, swingHighs)
	lows := make([]models.SwingPoint, len(swingLows))
	copy(lows, swingLows)

	sort.Slice(highs, func(i, j int) bool { return highs[i].Index < highs[j].Index })
	sort.Slice(lows, func(i, j int) bool { return lows[i].Index < lows[j].Index })

	var zones []RawPOIZone

	if direction == models.DirectionBullish {
		// Find the MOST RECENT valid swing low -> swing high pair
		// Iterate backwards to find the most recent
		var mostRecentZone *RawPOIZone

		hi := 0
		for _, lo := range lows {
			for hi < len(highs) && highs[hi].Index <= lo.Index {
				hi++
			}
			if hi >= len(highs) {
				break
			}
			h := highs[hi]

			// Range: swing low -> next swing high
			if h.Price <= lo.Price {
				continue
			}
			rng := h.Price - lo.Price
			zoneHigh := h.Price - (rng * fibLow)
			zoneLow := h.Price - (rng * fibHigh)
			if zoneHigh <= zoneLow {
				continue
			}

			var poi *models.Candle
			if h.Index >= 0 && h.Index < len(candles) {
				poi = &candles[h.Index]
			}

			// Keep updating - the last valid one will be the most recent
			mostRecentZone = &RawPOIZone{
				ZoneLow:         zoneLow,
				ZoneHigh:        zoneHigh,
				ZoneType:        models.ZoneTypeSupport,
				POICandle:       poi,
				Origin:          "OTE",
				OriginCandleIdx: h.Index, // Use swing high index for dynamic CHOCH calculation
			}
		}

		if mostRecentZone != nil {
			zones = append(zones, *mostRecentZone)
		}
		return zones
	}

	// Bearish - find the MOST RECENT valid swing high -> swing low pair
	var mostRecentZone *RawPOIZone

	li := 0
	for _, h := range highs {
		for li < len(lows) && lows[li].Index <= h.Index {
			li++
		}
		if li >= len(lows) {
			break
		}
		lo := lows[li]

		// Range: swing high -> next swing low
		if h.Price <= lo.Price {
			continue
		}
		rng := h.Price - lo.Price
		zoneLow := lo.Price + (rng * fibLow)
		zoneHigh := lo.Price + (rng * fibHigh)
		if zoneHigh <= zoneLow {
			continue
		}

		var poi *models.Candle
		if lo.Index >= 0 && lo.Index < len(candles) {
			poi = &candles[lo.Index]
		}

		// Keep updating - the last valid one will be the most recent
		mostRecentZone = &RawPOIZone{
			ZoneLow:         zoneLow,
			ZoneHigh:        zoneHigh,
			ZoneType:        models.ZoneTypeResistance,
			POICandle:       poi,
			Origin:          "OTE",
			OriginCandleIdx: lo.Index, // Use swing low index for dynamic CHOCH calculation
		}
	}

	if mostRecentZone != nil {
		zones = append(zones, *mostRecentZone)
	}

	return zones
}

// buildLiquidationZone builds a LiquidationZone from raw POI zone data.
func (s *Service) buildLiquidationZone(
	raw RawPOIZone,
	direction string,
	candleCount int,
	lastPrice float64,
) *LiquidationZone {
	zoneLow := raw.ZoneLow
	zoneHigh := raw.ZoneHigh
	zoneType := raw.ZoneType

	if zoneType == "" {
		if direction == models.DirectionBullish {
			zoneType = models.ZoneTypeSupport
		} else {
			zoneType = models.ZoneTypeResistance
		}
	}

	// Apply tolerance - but NOT for Order Block zones (OB should be exact candle body)
	tolerance := s.config.ZoneTolerance
	var zoneLowTolerated, zoneHighTolerated float64
	if raw.Origin == "OB" {
		// No tolerance for Order Blocks - use exact candle body
		zoneLowTolerated = zoneLow
		zoneHighTolerated = zoneHigh
	} else {
		zoneLowTolerated = zoneLow * (1 - tolerance)
		zoneHighTolerated = zoneHigh * (1 + tolerance)
	}

	if zoneHighTolerated <= zoneLowTolerated {
		return nil
	}

	// Calculate zone size
	zoneSize := ((zoneHighTolerated - zoneLowTolerated) / ((zoneHighTolerated + zoneLowTolerated) / 2)) * 100
	// Match Python: round(zone_size, 4)
	zoneSize = math.Round(zoneSize*10000) / 10000

	// Build origin candle if available
	var originCandle *models.CandleData
	if raw.POICandle != nil {
		originCandle = &models.CandleData{
			Timestamp: raw.POICandle.Timestamp.Format(time.RFC3339),
			Open:      raw.POICandle.Open,
			High:      raw.POICandle.High,
			Low:       raw.POICandle.Low,
			Close:     raw.POICandle.Close,
			Volume:    raw.POICandle.Volume,
		}
	}

	origin := raw.Origin
	if origin == "" {
		origin = "unknown"
	}

	return &models.LiquidationZone{
		Low:             zoneLowTolerated,
		High:            zoneHighTolerated,
		RawLow:          zoneLow,
		RawHigh:         zoneHigh,
		ZoneType:        zoneType,
		Direction:       direction,
		Confidence:      0.8,
		CandlesAnalyzed: candleCount,
		LastPrice:       lastPrice,
		SizePercent:     zoneSize,
		OriginCandle:    originCandle,
		Origin:          origin,
		OriginCandleIdx: raw.OriginCandleIdx,
	}
}

// buildLiquidationCacheData builds the cache data structure without publishing.
// This is used for bulk publishing at the end of the cycle.
func (s *Service) buildLiquidationCacheData(
	ctx context.Context,
	symbol string,
	directionData *models.DirectionCacheData,
	zones []LiquidationZone,
	currentPrice float64,
	liquidityTargets *models.LiquidityTargetsCacheData,
) *models.LiquidationCacheData {
	// Check if existing data is locked (manual override protection)
	existingData, err := s.getLiquidationFull(ctx, symbol)
	isLocked := false
	var existingManualOverride bool

	if err == nil && existingData != nil {
		isLocked = existingData.Locked
		existingManualOverride = existingData.ManualOverride

		// If locked, preserve existing zone data
		if isLocked {
			s.logger.WithSymbol(symbol).Info().
				Bool("locked", true).
				Msg("🔒 Data is locked: preserving zones, updating price/distance only")

			// Convert existing zones back to our format
			var existingZones []LiquidationZone
			for _, zone := range existingData.LiquidationZones {
				var originCandle *models.CandleData
				if zone.OriginCandle != nil {
					originCandle = &models.CandleData{
						Timestamp: zone.OriginCandle.Timestamp,
						Open:      zone.OriginCandle.Open,
						High:      zone.OriginCandle.High,
						Low:       zone.OriginCandle.Low,
						Close:     zone.OriginCandle.Close,
						Volume:    zone.OriginCandle.Volume,
					}
				}
				existingZones = append(existingZones, models.LiquidationZone{
					Low:             zone.Low,
					High:            zone.High,
					RawLow:          zone.RawLow,
					RawHigh:         zone.RawHigh,
					ZoneType:        zone.Type,
					Direction:       zone.Direction,
					Confidence:      zone.Confidence,
					CandlesAnalyzed: zone.CandlesAnalyzed,
					LastPrice:       zone.LastPrice,
					SizePercent:     zone.SizePercent,
					OriginCandle:    originCandle,
				})
			}
			zones = existingZones
		}
	}

	// Convert zones to format expected by Redis
	zonesData := make([]map[string]interface{}, len(zones))
	for i, z := range zones {
		zoneMap := map[string]interface{}{
			"low":               z.Low,
			"high":              z.High,
			"raw_low":           z.RawLow,
			"raw_high":          z.RawHigh,
			"type":              z.ZoneType,
			"size_percent":      z.SizePercent,
			"direction":         z.Direction,
			"confidence":        z.Confidence,
			"candles_analyzed":  z.CandlesAnalyzed,
			"last_price":        z.LastPrice,
			"origin":            z.Origin,
			"origin_candle_idx": z.OriginCandleIdx,
		}
		if z.OriginCandle != nil {
			zoneMap["origin_candle"] = z.OriginCandle
		}
		zonesData[i] = zoneMap
	}

	// Store the full direction data object
	directionDataMap := map[string]interface{}{
		"symbol":           directionData.Symbol,
		"direction":        directionData.Direction,
		"timestamp":        directionData.Timestamp,
		"timeframe":        directionData.Timeframe,
		"candles_analyzed": directionData.CandlesAnalyzed,
		"filtered_highs":   directionData.FilteredHighs,
		"filtered_lows":    directionData.FilteredLows,
	}
	if directionData.LastCandle != nil {
		directionDataMap["last_candle"] = directionData.LastCandle
	}

	// Convert zones to the format needed for distance calculation
	var liquidationZones []models.LiquidationZoneCacheData
	for _, zone := range zones {
		var originCandle *models.CandleCacheData
		if zone.OriginCandle != nil {
			originCandle = &models.CandleCacheData{
				Timestamp: zone.OriginCandle.Timestamp,
				Open:      zone.OriginCandle.Open,
				High:      zone.OriginCandle.High,
				Low:       zone.OriginCandle.Low,
				Close:     zone.OriginCandle.Close,
				Volume:    zone.OriginCandle.Volume,
			}
		}
		liquidationZones = append(liquidationZones, models.LiquidationZoneCacheData{
			Low:             zone.Low,
			High:            zone.High,
			RawLow:          zone.RawLow,
			RawHigh:         zone.RawHigh,
			Type:            zone.ZoneType,
			SizePercent:     zone.SizePercent,
			Direction:       zone.Direction,
			Confidence:      zone.Confidence,
			CandlesAnalyzed: zone.CandlesAnalyzed,
			LastPrice:       currentPrice,
			OriginCandle:    originCandle,
			Origin:          zone.Origin,
			OriginCandleIdx: zone.OriginCandleIdx,
		})
	}

	// Calculate distances to nearest zones
	nearestSupport, nearestResistance := s.calculateZoneDistances(currentPrice, liquidationZones)

	return &models.LiquidationCacheData{
		Symbol:            symbol,
		Direction:         directionDataMap,
		Timestamp:         time.Now().Format("2006-01-02T15:04:05.999999"),
		Timeframe:         s.config.Timeframe,
		POIZones:          zonesData,
		ServiceVersion:    "B_v1.0",
		CurrentPrice:      currentPrice,
		NearestSupport:    nearestSupport,
		NearestResistance: nearestResistance,
		Locked:            isLocked,
		ManualOverride:    existingManualOverride,
		LiquidityTargets:  liquidityTargets,
	}
}

// RunAnalysisCycle runs one complete analysis cycle for all symbols.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Clear all liquidation data at the start of each cycle to remove stale entries
	pattern := s.redis.BuildKey("liquidation", "*")
	deleted, err := s.redis.DeleteByPattern(ctx, pattern)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to clear old liquidation data")
	} else if deleted > 0 {
		s.logger.Info().Int64("deleted", deleted).Msg("🗑️ Cleared old liquidation data")
	}

	// Start trace span for the liquidation cycle
	tracer := otel.Tracer("liquidation-service")
	ctx, span := tracer.Start(ctx, "liquidation.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.Int("symbols.count", len(s.symbols)),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Msg("🔄 Starting liquidation analysis cycle")

	results := s.analyzeAllSymbols(ctx)
	cycleTime := time.Since(startTime)

	zonesPublished := 0
	for _, r := range results {
		if r.Success {
			zonesPublished++
		}
	}

	span.SetAttributes(
		attribute.Int("zones.published", zonesPublished),
		attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()),
	)

	s.logger.Info().
		Str("duration", cycleTime.String()).
		Int("published", zonesPublished).
		Int("total", len(s.symbols)).
		Msg("✅ Cycle completed")

	// Print liquidation zones summary table
	s.printLiquidationZonesTable(results)

	s.logCycleComplete(cycleID, cycleTime, len(s.symbols))

	return nil
}

// logCycleComplete logs the final cycle completion with total time prominently.
func (s *Service) logCycleComplete(cycleID int64, cycleTime time.Duration, symbolCount int) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols_processed", symbolCount).
		Str("total_time", cycleTime.String()).
		Float64("total_seconds", cycleTime.Seconds()).
		Msg("✅ CYCLE COMPLETE")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().Msg("")
}

// printLiquidationZonesTable prints a summary table of all selected liquidation zones
func (s *Service) printLiquidationZonesTable(results []LiquidationResult) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("📋 LIQUIDATION ZONES TABLE")
	s.logger.Info().Msg("========================================================================================================================================")
	s.logger.Info().Msgf("%-18s | %-8s | %-10s | %-12s | %-12s | %-12s | %-8s | %-8s | %-12s", "SYMBOL", "DIR", "ZONE TYPE", "ZONE LOW", "ZONE HIGH", "CURR PRICE", "DIST %", "SOURCE", "LIQ TARGET")
	s.logger.Info().Msg("----------------------------------------------------------------------------------------------------------------------------------------")

	// Sort results by symbol for consistent output
	sort.Slice(results, func(i, j int) bool {
		return results[i].Symbol < results[j].Symbol
	})

	successCount := 0
	failCount := 0

	for _, result := range results {
		if !result.Success || len(result.Zones) == 0 {
			failCount++
			continue
		}

		successCount++
		zone := result.Zones[0] // We only publish one zone per symbol

		// Direction emoji
		var dirEmoji, dirShort string
		switch result.Direction {
		case models.DirectionBullish:
			dirEmoji = "🟢"
			dirShort = "BULL"
		case models.DirectionBearish:
			dirEmoji = "🔴"
			dirShort = "BEAR"
		default:
			dirEmoji = "🟡"
			dirShort = "RNG"
		}

		// Calculate distance percentage
		var distPct float64
		if result.CurrentPrice > 0 {
			if zone.ZoneType == "resistance" || strings.Contains(zone.ZoneType, "resistance") {
				distPct = ((zone.Low - result.CurrentPrice) / result.CurrentPrice) * 100
			} else {
				distPct = ((result.CurrentPrice - zone.High) / result.CurrentPrice) * 100
			}
		}

		// Zone type short form
		zoneTypeShort := zone.ZoneType
		if len(zoneTypeShort) > 10 {
			if strings.Contains(zoneTypeShort, "resistance") {
				zoneTypeShort = "resistance"
			} else if strings.Contains(zoneTypeShort, "support") {
				zoneTypeShort = "support"
			}
		}

		// Get liquidity target based on direction
		liqTarget := "N/A"
		if result.LiquidityTargets != nil {
			if result.Direction == models.DirectionBullish && result.LiquidityTargets.NearestSellSide != nil {
				// For bullish: TP target is sell-side (swing high above)
				liqTarget = fmt.Sprintf("%.6g", result.LiquidityTargets.NearestSellSide.Price)
			} else if result.Direction == models.DirectionBearish && result.LiquidityTargets.NearestBuySide != nil {
				// For bearish: TP target is buy-side (swing low below)
				liqTarget = fmt.Sprintf("%.6g", result.LiquidityTargets.NearestBuySide.Price)
			} else if result.Direction == models.DirectionRanged {
				// For ranged: show both if available
				if result.LiquidityTargets.NearestSellSide != nil {
					liqTarget = fmt.Sprintf("↑%.6g", result.LiquidityTargets.NearestSellSide.Price)
				}
				if result.LiquidityTargets.NearestBuySide != nil {
					if liqTarget != "N/A" {
						liqTarget += fmt.Sprintf("/↓%.6g", result.LiquidityTargets.NearestBuySide.Price)
					} else {
						liqTarget = fmt.Sprintf("↓%.6g", result.LiquidityTargets.NearestBuySide.Price)
					}
				}
			}
		}

		// Zone source/origin - map to short display names
		zoneSource := zone.Origin
		switch zoneSource {
		case "htf_fvg":
			zoneSource = "FVG"
		case "htf_order_block":
			zoneSource = "OB"
		case "OB":
			zoneSource = "OB"
		case "OTE", "ote_fib":
			zoneSource = "OTE"
		case "SWING":
			zoneSource = "SWING"
		case "EQH":
			zoneSource = "EQH"
		case "EQL":
			zoneSource = "EQL"
		case "":
			zoneSource = "unknown"
		}

		s.logger.Info().Msgf("%-18s | %s %-4s | %-10s | %-12.8g | %-12.8g | %-12.8g | %+6.2f%% | %-8s | %-12s",
			result.Symbol, dirEmoji, dirShort, zoneTypeShort, zone.Low, zone.High, result.CurrentPrice, distPct, zoneSource, liqTarget)
	}

	s.logger.Info().Msg("========================================================================================================================================")
	s.logger.Info().
		Int("zones_published", successCount).
		Int("no_zones", failCount).
		Msg("📊 LIQUIDATION SUMMARY")
	s.logger.Info().Msg("========================================================================================================================================")
}

// generateStructureAwareLiquidationZones generates zones with structure change awareness
func (s *Service) generateStructureAwareLiquidationZones(candles models.CandleSlice, direction string, symbol string) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 Generating structure-aware liquidation zones")
	// Use existing logic with swing validation to ensure real movement
	return s.generateZonesFromExistingLogic(candles, direction, symbol)
}

// generateZonesFromExistingLogic uses the existing zone generation
func (s *Service) generateZonesFromExistingLogic(candles models.CandleSlice, direction, symbol string) []LiquidationZone {
	s.logger.Debug().Str("direction", direction).Str("symbol", symbol).Msg("SWING_VALIDATION: Starting zone generation with swing validation")

	swingCfg := models.SwingConfig{
		Lookback:                  5,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	s.logger.Debug().
		Int("original_swing_highs", len(swingHighs)).
		Int("original_swing_lows", len(swingLows)).
		Str("direction", direction).
		Msg("SWING_VALIDATION: Found swing points before validation")

	// VALIDATE swing points - filter out those that don't lead to real movement
	validSwingHighs := s.validateSwingHighs(swingHighs, swingLows, candles, direction)
	validSwingLows := s.validateSwingLows(swingHighs, swingLows, candles, direction)

	var rawZones []RawPOIZone

	// Generate zones based on enabled zone types
	// Priority order: Order Block → FVG → Equal Highs/Lows → OTE → Swing (ranged only)
	// All algorithms work for all market directions (bullish, bearish, ranged)

	// 1. Order Block zones (highest priority) - only if enabled
	// Also get OB results for FVG filtering
	var obResults []models.OrderBlockResult
	if s.config.OrderBlockZonesEnabled {
		// For ranged markets, detect OBs in both directions
		if direction == models.DirectionRanged {
			// Get bullish OBs (for support zones)
			bullishOBZones, bullishOBs := s.buildOrderBlockLiquidityZones(candles, models.DirectionBullish, symbol)
			rawZones = append(rawZones, bullishOBZones...)
			obResults = append(obResults, bullishOBs...)

			// Get bearish OBs (for resistance zones)
			bearishOBZones, bearishOBs := s.buildOrderBlockLiquidityZones(candles, models.DirectionBearish, symbol)
			rawZones = append(rawZones, bearishOBZones...)
			obResults = append(obResults, bearishOBs...)
		} else {
			orderBlockZones, obs := s.buildOrderBlockLiquidityZones(candles, direction, symbol)
			rawZones = append(rawZones, orderBlockZones...)
			obResults = obs
		}
	}

	// 2. FVG zones - only if enabled
	// Filter out FVGs that fall within OB impulsive move ranges
	if s.config.HTFFVGZonesEnabled {
		if direction == models.DirectionRanged {
			// Get bullish FVGs (for support zones)
			bullishFVGZones := s.buildFVGLiquidityZones(candles, models.DirectionBullish, obResults)
			rawZones = append(rawZones, bullishFVGZones...)

			// Get bearish FVGs (for resistance zones)
			bearishFVGZones := s.buildFVGLiquidityZones(candles, models.DirectionBearish, obResults)
			rawZones = append(rawZones, bearishFVGZones...)
		} else {
			fvgZones := s.buildFVGLiquidityZones(candles, direction, obResults)
			rawZones = append(rawZones, fvgZones...)
		}
	}

	// 3. Equal Highs/Lows zones - only if enabled
	if s.config.EQHLZonesEnabled {
		if direction == models.DirectionRanged {
			// Get both EQH (resistance) and EQL (support) zones
			bullishEQHLZones := s.buildEqualHighsLowsZones(candles, models.DirectionBullish)
			rawZones = append(rawZones, bullishEQHLZones...)

			bearishEQHLZones := s.buildEqualHighsLowsZones(candles, models.DirectionBearish)
			rawZones = append(rawZones, bearishEQHLZones...)
		} else {
			eqhlZones := s.buildEqualHighsLowsZones(candles, direction)
			rawZones = append(rawZones, eqhlZones...)
		}
	}

	// 4. OTE (Fibonacci retracement) zones - only if enabled
	if s.config.OTEZonesEnabled {
		if direction == models.DirectionRanged {
			// Get OTE zones for both directions
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, validSwingHighs, validSwingLows,
				models.DirectionBullish,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, validSwingHighs, validSwingLows,
				models.DirectionBearish,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
		} else {
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, validSwingHighs, validSwingLows,
				direction,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
		}
	}

	// 5. Swing-based zones (lowest priority) - only if enabled
	// Primarily useful for ranged markets as fallback
	if s.config.SwingZonesEnabled {
		poiZones := core.CreatePOIZonesFromSwings(
			candles, validSwingHighs, validSwingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)

		// Find the most recent resistance and support zones by candle index
		var mostRecentResistance *models.POIZone
		var mostRecentSupport *models.POIZone

		for i := range poiZones {
			pz := &poiZones[i]
			switch pz.ZoneType {
			case models.ZoneTypeResistance:
				if mostRecentResistance == nil || pz.SwingIdx > mostRecentResistance.SwingIdx {
					mostRecentResistance = pz
				}
			case models.ZoneTypeSupport:
				if mostRecentSupport == nil || pz.SwingIdx > mostRecentSupport.SwingIdx {
					mostRecentSupport = pz
				}
			}
		}

		// Add only the most recent swing zones
		if mostRecentResistance != nil {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:         mostRecentResistance.ZoneLow,
				ZoneHigh:        mostRecentResistance.ZoneHigh,
				ZoneType:        mostRecentResistance.ZoneType,
				POICandle:       mostRecentResistance.POICandle,
				Origin:          "SWING",
				OriginCandleIdx: mostRecentResistance.SwingIdx,
			})
		}
		if mostRecentSupport != nil {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:         mostRecentSupport.ZoneLow,
				ZoneHigh:        mostRecentSupport.ZoneHigh,
				ZoneType:        mostRecentSupport.ZoneType,
				POICandle:       mostRecentSupport.POICandle,
				Origin:          "SWING",
				OriginCandleIdx: mostRecentSupport.SwingIdx,
			})
		}
	}

	// Apply final zone limits after combining all sources
	rawZones = s.applyZoneLimits(rawZones, direction)

	// Convert raw zones to LiquidationZone format
	zones := make([]LiquidationZone, 0, len(rawZones))

	// Get current price for size percentage calculation
	currentPrice := candles[len(candles)-1].Close

	for _, raw := range rawZones {
		// Calculate zone size as percentage of current price
		zoneSize := raw.ZoneHigh - raw.ZoneLow
		sizePercent := (zoneSize / currentPrice) * 100

		origin := raw.Origin
		if origin == "" {
			origin = "unknown"
		}

		// Build origin candle data if available
		var originCandle *models.CandleData
		if raw.POICandle != nil {
			originCandle = &models.CandleData{
				Timestamp: raw.POICandle.Timestamp.Format(time.RFC3339),
				Open:      raw.POICandle.Open,
				High:      raw.POICandle.High,
				Low:       raw.POICandle.Low,
				Close:     raw.POICandle.Close,
				Volume:    raw.POICandle.Volume,
			}
		}

		// Convert OriginCandleIdx to "candles from end" for dynamic CHOCH calculation
		// If raw.OriginCandleIdx is absolute index (e.g., 299 out of 399), convert to candles from end (e.g., 100)
		candlesFromEnd := len(candles) - 1 - raw.OriginCandleIdx
		if candlesFromEnd < 0 {
			candlesFromEnd = 0
		}

		zones = append(zones, LiquidationZone{
			Low:             raw.ZoneLow,
			High:            raw.ZoneHigh,
			RawLow:          raw.ZoneLow,
			RawHigh:         raw.ZoneHigh,
			ZoneType:        raw.ZoneType,
			Confidence:      0.8,
			SizePercent:     sizePercent,
			CandlesAnalyzed: len(candles),
			LastPrice:       currentPrice,
			OriginCandle:    originCandle,
			Origin:          origin,
			OriginCandleIdx: candlesFromEnd, // Store as "candles from end" not absolute index
			CreatedAt:       time.Now(),
		})
	}

	return zones
}

// applyZoneLimits applies final zone limits respecting priority order: OB > FVG > EQH/EQL > OTE
func (s *Service) applyZoneLimits(rawZones []RawPOIZone, direction string) []RawPOIZone {
	if len(rawZones) == 0 {
		return rawZones
	}

	s.logger.Debug().
		Str("direction", direction).
		Int("input_zones", len(rawZones)).
		Msg("🔢 Applying zone limits with priority")

	// Priority order: OB > FVG > EQH/EQL > OTE
	priorityOrder := map[string]int{
		"OB":    1, // Highest priority
		"FVG":   2,
		"EQH":   3,
		"EQL":   3, // Same priority as EQH
		"OTE":   4,
		"SWING": 5,
		"":      6, // Unknown/default lowest
	}

	// Separate zones by type (support/resistance)
	var supportZones []RawPOIZone
	var resistanceZones []RawPOIZone

	for _, zone := range rawZones {
		switch zone.ZoneType {
		case models.ZoneTypeSupport:
			supportZones = append(supportZones, zone)
		case models.ZoneTypeResistance:
			resistanceZones = append(resistanceZones, zone)
		}
	}

	s.logger.Debug().
		Int("support_zones", len(supportZones)).
		Int("resistance_zones", len(resistanceZones)).
		Msg("🔢 Zone separation")

	// Sort zones by priority (lower number = higher priority)
	sortZonesByPriority := func(zones []RawPOIZone) {
		sort.SliceStable(zones, func(i, j int) bool {
			priI := priorityOrder[zones[i].Origin]
			priJ := priorityOrder[zones[j].Origin]
			if priI == 0 {
				priI = 6 // Unknown origin gets lowest priority
			}
			if priJ == 0 {
				priJ = 6
			}
			return priI < priJ
		})
	}

	sortZonesByPriority(supportZones)
	sortZonesByPriority(resistanceZones)

	// Log the sorted order for debugging
	if len(supportZones) > 0 {
		s.logger.Debug().
			Str("first_support_origin", supportZones[0].Origin).
			Int("total_support", len(supportZones)).
			Msg("🔢 Support zones sorted by priority")
	}
	if len(resistanceZones) > 0 {
		s.logger.Debug().
			Str("first_resistance_origin", resistanceZones[0].Origin).
			Int("total_resistance", len(resistanceZones)).
			Msg("🔢 Resistance zones sorted by priority")
	}

	// Apply limits based on market direction - keep highest priority zones
	var limitedZones []RawPOIZone

	switch direction {
	case models.DirectionBullish:
		// Keep only the highest priority support zones (first N after sorting)
		originalSupportCount := len(supportZones)
		if s.config.BullishMaxSupportZones > 0 && len(supportZones) > s.config.BullishMaxSupportZones {
			supportZones = supportZones[:s.config.BullishMaxSupportZones]
		}
		limitedZones = append(limitedZones, supportZones...)
		// In bullish markets, we typically don't need resistance zones, but keep them if present
		limitedZones = append(limitedZones, resistanceZones...)

		s.logger.Debug().
			Int("original_support_zones", originalSupportCount).
			Int("limited_support_zones", len(supportZones)).
			Int("max_support_limit", s.config.BullishMaxSupportZones).
			Int("final_zones", len(limitedZones)).
			Msg("🔢 Applied bullish zone limits")
	case models.DirectionBearish:
		// Keep only the highest priority resistance zones (first N after sorting)
		originalResistanceCount := len(resistanceZones)
		if s.config.BearishMaxResistanceZones > 0 && len(resistanceZones) > s.config.BearishMaxResistanceZones {
			resistanceZones = resistanceZones[:s.config.BearishMaxResistanceZones]
		}
		limitedZones = append(limitedZones, resistanceZones...)
		// In bearish markets, we typically don't need support zones, but keep them if present
		limitedZones = append(limitedZones, supportZones...)

		s.logger.Debug().
			Int("original_resistance_zones", originalResistanceCount).
			Int("limited_resistance_zones", len(resistanceZones)).
			Int("max_resistance_limit", s.config.BearishMaxResistanceZones).
			Int("final_zones", len(limitedZones)).
			Msg("🔢 Applied bearish zone limits")
	default:
		// For other directions (shouldn't happen here), keep all
		limitedZones = rawZones
	}

	return limitedZones
}

// generateNormalLiquidationZonesFromDirectionData uses existing logic with direction data
func (s *Service) generateNormalLiquidationZonesFromDirectionData(candles models.CandleSlice, direction string, directionData *models.DirectionCacheData, symbol string) []LiquidationZone {
	s.logger.Info().Str("symbol", symbol).Msg("DIRECTIONDATA: generateNormalLiquidationZonesFromDirectionData called")
	// Convert filtered swings from direction data
	swingHighs := make([]models.SwingPoint, len(directionData.FilteredHighs))
	for i, h := range directionData.FilteredHighs {
		swingHighs[i] = models.SwingPoint{Index: h.Index, Price: h.Price}
	}
	swingLows := make([]models.SwingPoint, len(directionData.FilteredLows))
	for i, l := range directionData.FilteredLows {
		swingLows[i] = models.SwingPoint{Index: l.Index, Price: l.Price}
	}

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		return nil
	}

	s.logger.Debug().
		Int("original_swing_highs", len(swingHighs)).
		Int("original_swing_lows", len(swingLows)).
		Str("direction", direction).
		Msg("SWING_VALIDATION: Found swing points from direction data before validation")

	// VALIDATE swing points - filter out those that don't lead to real movement
	validSwingHighs := s.validateSwingHighs(swingHighs, swingLows, candles, direction)
	validSwingLows := s.validateSwingLows(swingHighs, swingLows, candles, direction)

	if len(validSwingHighs) == 0 || len(validSwingLows) == 0 {
		s.logger.Debug().
			Int("valid_highs", len(validSwingHighs)).
			Int("valid_lows", len(validSwingLows)).
			Msg("❌ No valid swing points after validation")
		return nil
	}

	// Use validated swing points for zone generation
	swingHighs = validSwingHighs
	swingLows = validSwingLows

	// Find raw POI zones based on direction
	// Generate zones based on enabled zone types
	// Priority order: Order Block → FVG → Equal Highs/Lows → OTE → Swing
	// All algorithms work for all market directions (bullish, bearish, ranged)
	var rawZones []RawPOIZone

	// 1. Order Block zones (highest priority) - only if enabled
	// Also get OB results for FVG filtering
	var obResults []models.OrderBlockResult
	if s.config.OrderBlockZonesEnabled {
		// For ranged markets, detect OBs in both directions
		if direction == models.DirectionRanged {
			// Get bullish OBs (for support zones)
			bullishOBZones, bullishOBs := s.buildOrderBlockLiquidityZones(candles, models.DirectionBullish, symbol)
			rawZones = append(rawZones, bullishOBZones...)
			obResults = append(obResults, bullishOBs...)

			// Get bearish OBs (for resistance zones)
			bearishOBZones, bearishOBs := s.buildOrderBlockLiquidityZones(candles, models.DirectionBearish, symbol)
			rawZones = append(rawZones, bearishOBZones...)
			obResults = append(obResults, bearishOBs...)
		} else {
			orderBlockZones, obs := s.buildOrderBlockLiquidityZones(candles, direction, symbol)
			rawZones = append(rawZones, orderBlockZones...)
			obResults = obs
		}
	}

	// 2. FVG zones - only if enabled
	// Filter out FVGs that fall within OB impulsive move ranges
	if s.config.HTFFVGZonesEnabled {
		if direction == models.DirectionRanged {
			// Get bullish FVGs (for support zones)
			bullishFVGZones := s.buildFVGLiquidityZones(candles, models.DirectionBullish, obResults)
			rawZones = append(rawZones, bullishFVGZones...)

			// Get bearish FVGs (for resistance zones)
			bearishFVGZones := s.buildFVGLiquidityZones(candles, models.DirectionBearish, obResults)
			rawZones = append(rawZones, bearishFVGZones...)
		} else {
			fvgZones := s.buildFVGLiquidityZones(candles, direction, obResults)
			rawZones = append(rawZones, fvgZones...)
		}
	}

	// 3. Equal Highs/Lows zones - only if enabled
	if s.config.EQHLZonesEnabled {
		if direction == models.DirectionRanged {
			// Get both EQH (resistance) and EQL (support) zones
			bullishEQHLZones := s.buildEqualHighsLowsZones(candles, models.DirectionBullish)
			rawZones = append(rawZones, bullishEQHLZones...)

			bearishEQHLZones := s.buildEqualHighsLowsZones(candles, models.DirectionBearish)
			rawZones = append(rawZones, bearishEQHLZones...)
		} else {
			eqhlZones := s.buildEqualHighsLowsZones(candles, direction)
			rawZones = append(rawZones, eqhlZones...)
		}
	}

	// 4. OTE (Fibonacci retracement) zones - only if enabled
	if s.config.OTEZonesEnabled {
		if direction == models.DirectionRanged {
			// Get OTE zones for both directions
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, swingHighs, swingLows,
				models.DirectionBullish,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, swingHighs, swingLows,
				models.DirectionBearish,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
		} else {
			rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
				candles, swingHighs, swingLows, direction,
				s.config.FibRetracementLow, s.config.FibRetracementHigh,
			)...)
		}
	}

	// 5. Swing-based zones (lowest priority) - only if enabled
	// Primarily useful for ranged markets as fallback
	if s.config.SwingZonesEnabled {
		poiZones := core.CreatePOIZonesFromSwings(
			candles, swingHighs, swingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)

		// Find the most recent resistance and support zones by candle index
		var mostRecentResistance *models.POIZone
		var mostRecentSupport *models.POIZone

		for i := range poiZones {
			pz := &poiZones[i]
			switch pz.ZoneType {
			case models.ZoneTypeResistance:
				if mostRecentResistance == nil || pz.SwingIdx > mostRecentResistance.SwingIdx {
					mostRecentResistance = pz
				}
			case models.ZoneTypeSupport:
				if mostRecentSupport == nil || pz.SwingIdx > mostRecentSupport.SwingIdx {
					mostRecentSupport = pz
				}
			}
		}

		// Add only the most recent swing zones
		if mostRecentResistance != nil {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:         mostRecentResistance.ZoneLow,
				ZoneHigh:        mostRecentResistance.ZoneHigh,
				ZoneType:        mostRecentResistance.ZoneType,
				POICandle:       mostRecentResistance.POICandle,
				Origin:          "SWING",
				OriginCandleIdx: mostRecentResistance.SwingIdx,
			})
		}
		if mostRecentSupport != nil {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:         mostRecentSupport.ZoneLow,
				ZoneHigh:        mostRecentSupport.ZoneHigh,
				ZoneType:        mostRecentSupport.ZoneType,
				POICandle:       mostRecentSupport.POICandle,
				Origin:          "SWING",
				OriginCandleIdx: mostRecentSupport.SwingIdx,
			})
		}
	}

	// Apply final zone limits after combining all sources
	rawZones = s.applyZoneLimits(rawZones, direction)

	if len(rawZones) == 0 {
		return nil
	}

	lastPrice := candles[len(candles)-1].Close
	var zones []LiquidationZone

	for _, rz := range rawZones {
		zone := s.buildLiquidationZone(rz, direction, len(candles), lastPrice)
		if zone != nil {
			zones = append(zones, *zone)
		}
	}

	return zones
}

// analyzeAllSymbols analyzes all symbols concurrently and bulk writes to Redis.
func (s *Service) analyzeAllSymbols(ctx context.Context) []LiquidationResult {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(s.symbols))
	resultsChan := make(chan LiquidationResult, len(s.symbols))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				result := s.AnalyzeSymbol(ctx, symbol)
				resultsChan <- result
			}
		}()
	}

	for _, symbol := range s.symbols {
		jobs <- symbol
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results and prepare bulk write items
	var results []LiquidationResult
	var bulkItems []models.BulkSetItem
	ttl := time.Duration(s.config.LiquidationTTL) * time.Second

	for result := range resultsChan {
		results = append(results, result)

		// Prepare bulk write item if we have cache data
		if result.Success && result.CacheData != nil {
			key := s.redis.BuildKey("liquidation", result.Symbol)
			jsonData, err := json.Marshal(result.CacheData)
			if err != nil {
				s.logger.Error().Err(err).Str("symbol", result.Symbol).Msg("Failed to marshal liquidation data")
				continue
			}
			bulkItems = append(bulkItems, models.BulkSetItem{
				Key:   key,
				Value: string(jsonData),
				TTL:   ttl,
			})
		}
	}

	// Bulk write all results to Redis in a single pipeline
	if len(bulkItems) > 0 {
		s.logger.Info().Int("items", len(bulkItems)).Msg("📤 Bulk publishing liquidation zones to Redis...")
		if err := s.redis.BulkSet(ctx, bulkItems); err != nil {
			s.logger.Error().Err(err).Msg("❌ Failed to bulk publish liquidation zones")
		} else {
			s.logger.Info().Int("items", len(bulkItems)).Msg("✅ Bulk published all liquidation zones to Redis")
		}
	}

	return results
}

// validateSwingHighs filters swing highs that lead to real downward movement (in bearish markets)
// A swing high is valid if subsequent candles break the previous swing low
func (s *Service) validateSwingHighs(swingHighs, swingLows []models.SwingPoint, candles models.CandleSlice, direction string) []models.SwingPoint {
	s.logger.Info().Msg("VALIDATESWING: validateSwingHighs called")
	s.logger.Debug().Int("input_highs", len(swingHighs)).Int("input_lows", len(swingLows)).Str("direction", direction).Msg("SWING_VALIDATION: Starting swing highs validation")

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		s.logger.Debug().Msg("❌ No swing points to validate - returning original highs")
		return swingHighs // No validation possible
	}

	var validHighs []models.SwingPoint

	for _, swingHigh := range swingHighs {
		// Find the previous swing low (before this swing high)
		var prevSwingLow *models.SwingPoint
		for _, swingLow := range swingLows {
			if swingLow.Index < swingHigh.Index {
				if prevSwingLow == nil || swingLow.Index > prevSwingLow.Index {
					prevSwingLow = &swingLow
				}
			}
		}

		if prevSwingLow == nil {
			// No previous swing low to validate against - keep this high
			validHighs = append(validHighs, swingHigh)
			continue
		}

		// Check if subsequent candles (after swing high) BODY takes out the previous swing low
		hasRealMovement := false
		for j := swingHigh.Index + 1; j < len(candles); j++ {
			if candles[j].Close <= prevSwingLow.Price { // BODY closes below previous swing low
				hasRealMovement = true
				break
			}
		}

		if hasRealMovement || direction != models.DirectionBearish {
			// Valid swing high - led to real downward movement OR we're not in bearish market
			validHighs = append(validHighs, swingHigh)

			s.logger.Debug().
				Str("direction", direction).
				Float64("swing_high", swingHigh.Price).
				Float64("prev_swing_low", prevSwingLow.Price).
				Bool("real_movement", hasRealMovement).
				Msg("✅ Valid swing high - BODY closed below previous swing low")
		} else {
			s.logger.Debug().
				Str("direction", direction).
				Float64("swing_high", swingHigh.Price).
				Float64("prev_swing_low", prevSwingLow.Price).
				Bool("real_movement", hasRealMovement).
				Msg("❌ Invalid swing high - no BODY close below previous swing low")
		}
	}

	s.logger.Info().
		Int("original_count", len(swingHighs)).
		Int("valid_count", len(validHighs)).
		Str("direction", direction).
		Msg("Swing high validation completed")

	return validHighs
}

// validateSwingLows filters swing lows that lead to real upward movement (in bullish markets)
// A swing low is valid if subsequent candles break the previous swing high
func (s *Service) validateSwingLows(swingHighs, swingLows []models.SwingPoint, candles models.CandleSlice, direction string) []models.SwingPoint {
	s.logger.Debug().Int("input_highs", len(swingHighs)).Int("input_lows", len(swingLows)).Str("direction", direction).Msg("🔍 Starting swing lows validation")

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		s.logger.Debug().Msg("❌ No swing points to validate - returning original lows")
		return swingLows // No validation possible
	}

	var validLows []models.SwingPoint

	for _, swingLow := range swingLows {
		// Find the previous swing high (before this swing low)
		var prevSwingHigh *models.SwingPoint
		for _, swingHigh := range swingHighs {
			if swingHigh.Index < swingLow.Index {
				if prevSwingHigh == nil || swingHigh.Index > prevSwingHigh.Index {
					prevSwingHigh = &swingHigh
				}
			}
		}

		if prevSwingHigh == nil {
			// No previous swing high to validate against - keep this low
			validLows = append(validLows, swingLow)
			continue
		}

		// Check if subsequent candles (after swing low) BODY takes out the previous swing high
		hasRealMovement := false
		for j := swingLow.Index + 1; j < len(candles); j++ {
			if candles[j].Close >= prevSwingHigh.Price { // BODY closes above previous swing high
				hasRealMovement = true
				break
			}
		}

		if hasRealMovement || direction != models.DirectionBullish {
			// Valid swing low - led to real upward movement OR we're not in bullish market
			validLows = append(validLows, swingLow)

			s.logger.Debug().
				Str("direction", direction).
				Float64("swing_low", swingLow.Price).
				Float64("prev_swing_high", prevSwingHigh.Price).
				Bool("real_movement", hasRealMovement).
				Msg("✅ Valid swing low - BODY closed above previous swing high")
		} else {
			s.logger.Debug().
				Str("direction", direction).
				Float64("swing_low", swingLow.Price).
				Float64("prev_swing_high", prevSwingHigh.Price).
				Bool("real_movement", hasRealMovement).
				Msg("❌ Invalid swing low - no BODY close above previous swing high")
		}
	}

	s.logger.Info().
		Int("original_count", len(swingLows)).
		Int("valid_count", len(validLows)).
		Str("direction", direction).
		Msg("Swing low validation completed")

	return validLows
}

// buildOrderBlockLiquidityZones identifies order block zones using the shared OrderBlockDetector.
// Order Block = the last opposing candle before consecutive impulsive candles
// Returns the zones and the OB results (for FVG filtering).
func (s *Service) buildOrderBlockLiquidityZones(candles models.CandleSlice, direction, symbol string) ([]RawPOIZone, []models.OrderBlockResult) {
	s.logger.Debug().
		Str("direction", direction).
		Str("symbol", symbol).
		Msg("🎯 Building Order Block liquidity zones")

	// Use the shared OrderBlockDetector
	detector := core.NewOrderBlockDetector(models.OrderBlockConfig{
		MinImpulsive:      s.config.OrderBlockMinImpulsive,
		MaxLookback:       s.config.OrderBlockMaxLookback,
		DisplacementMult:  s.config.OrderBlockDisplacementMult,
		MaxOppositeInMove: s.config.OrderBlockMaxOppositeInMove,
		ATRPeriod:         s.config.OrderBlockATRPeriod,
		ATRMultiplier:     s.config.OrderBlockATRMultiplier,
		SwingLookback:     s.config.SwingPointLookback,
	}, s.logger.Logger)

	// Get ALL order blocks for FVG filtering (even if we only use one for the zone)
	allOBs := detector.DetectOrderBlocks(candles, direction)
	if len(allOBs) == 0 {
		s.logger.Debug().
			Str("direction", direction).
			Str("symbol", symbol).
			Msg("❌ No order block found within lookback range")
		return nil, nil
	}

	// Log all found OBs before invalidation check
	s.logger.Debug().
		Str("direction", direction).
		Str("symbol", symbol).
		Int("total_obs_found", len(allOBs)).
		Msg("🔍 Order Blocks found before invalidation check")
	for idx, ob := range allOBs {
		s.logger.Debug().
			Int("ob_num", idx+1).
			Int("ob_candle_idx", ob.CandleIdx).
			Float64("ob_high", ob.High).
			Float64("ob_low", ob.Low).
			Float64("strength", ob.Strength).
			Str("symbol", symbol).
			Msg("   📦 OB candidate")
	}

	// Find the first valid (non-invalidated) OB for the zone
	// Also check price context: for bearish, OB must be above current price; for bullish, below
	lastClosedIdx := len(candles) - 2
	currentPrice := candles[len(candles)-1].Close
	var selectedOB *models.OrderBlockResult

	for i := range allOBs {
		ob := &allOBs[i]
		// Invalidation check using shared function
		invalidationStartIdx := ob.ImpulsiveEndIdx + 1
		if invalidationStartIdx <= ob.CandleIdx {
			invalidationStartIdx = ob.CandleIdx + 1
		}

		if invalidIdx := core.IsZoneInvalidatedByMidpoint(ob.Low, ob.High, direction, candles, invalidationStartIdx, lastClosedIdx); invalidIdx >= 0 {
			s.logger.Debug().
				Str("direction", direction).
				Str("symbol", symbol).
				Float64("ob_high", ob.High).
				Float64("ob_low", ob.Low).
				Int("invalidate_idx", invalidIdx).
				Float64("close_price", candles[invalidIdx].Close).
				Msg("❌ Order Block INVALIDATED: candle closed beyond entire OB zone")
			continue
		}

		// Price context check: OB must be in the right position relative to current price
		if direction == models.DirectionBearish && ob.High < currentPrice {
			s.logger.Debug().
				Str("direction", direction).
				Str("symbol", symbol).
				Float64("ob_high", ob.High).
				Float64("ob_low", ob.Low).
				Float64("current_price", currentPrice).
				Msg("⏭️ Order Block skipped: below current price (bearish needs resistance above)")
			continue
		}
		if direction == models.DirectionBullish && ob.Low > currentPrice {
			s.logger.Debug().
				Str("direction", direction).
				Str("symbol", symbol).
				Float64("ob_high", ob.High).
				Float64("ob_low", ob.Low).
				Float64("current_price", currentPrice).
				Msg("⏭️ Order Block skipped: above current price (bullish needs support below)")
			continue
		}

		selectedOB = ob
		break
	}

	if selectedOB == nil {
		s.logger.Debug().
			Str("direction", direction).
			Str("symbol", symbol).
			Msg("❌ All Order Blocks invalidated")
		return nil, allOBs // Return all OBs for FVG filtering even if none are valid zones
	}

	// Determine zone type based on direction
	zoneType := models.ZoneTypeSupport
	if direction == models.DirectionBearish {
		zoneType = models.ZoneTypeResistance
	}

	s.logger.Debug().
		Int("ob_candle_idx", selectedOB.CandleIdx).
		Float64("ob_high", selectedOB.High).
		Float64("ob_low", selectedOB.Low).
		Float64("displacement_ratio", selectedOB.Strength).
		Int("impulsive_count", selectedOB.ImpulsiveCount).
		Int("opposite_in_move", selectedOB.OppositeCount).
		Str("direction", direction).
		Str("symbol", symbol).
		Msg("✅ Order Block found with valid DISPLACEMENT")

	zone := RawPOIZone{
		ZoneLow:         selectedOB.Low,
		ZoneHigh:        selectedOB.High,
		ZoneType:        zoneType,
		POICandle:       &selectedOB.Candle,
		Origin:          "OB",
		OriginCandleIdx: selectedOB.ImpulsiveStartIdx, // Use impulsive start for dynamic CHOCH calculation
	}

	return []RawPOIZone{zone}, allOBs
}

// buildFVGLiquidityZones identifies Fair Value Gap zones
// Returns only the MOST RECENT valid FVG zone that is NOT within any OB's impulsive move range.
func (s *Service) buildFVGLiquidityZones(candles models.CandleSlice, direction string, obResults []models.OrderBlockResult) []RawPOIZone {
	s.logger.Debug().
		Str("direction", direction).
		Int("ob_count", len(obResults)).
		Msg("🎯 Building FVG liquidity zones")

	var zones []RawPOIZone

	fvgConfig := models.FVGConfig{
		MinGapATRPct:  s.config.HTFFVGMinGapATRPct,
		ATRPeriod:     20,
		SwingLookback: 10,
	}

	fvgZones := core.FindFairValueGaps(candles, direction, fvgConfig)

	// Find the MOST RECENT valid FVG (highest index) that is NOT invalidated
	// and NOT within any OB's impulsive move range
	lastClosedIdx := len(candles) - 2 // Exclude the latest developing candle

	for i := len(fvgZones) - 1; i >= 0; i-- {
		fvg := &fvgZones[i]
		if direction == models.DirectionBullish && fvg.FVGType != models.DirectionBullish {
			continue
		}
		if direction == models.DirectionBearish && fvg.FVGType != models.DirectionBearish {
			continue
		}

		// Check if FVG is within any OB's impulsive move range - if so, skip it
		if core.IsFVGWithinOBImpulsiveMove(fvg.FVGCandleIdx, obResults) {
			s.logger.Debug().
				Int("fvg_candle_idx", fvg.FVGCandleIdx).
				Float64("fvg_high", fvg.GapTop).
				Float64("fvg_low", fvg.GapBottom).
				Msg("❌ FVG discarded: within OB impulsive move range (OB is superior entry)")
			continue
		}

		// Invalidation check using shared function
		invalidationStartIdx := fvg.FVGCandleIdx + 1
		if invalidIdx := core.IsZoneInvalidatedByMidpoint(fvg.GapBottom, fvg.GapTop, direction, candles, invalidationStartIdx, lastClosedIdx); invalidIdx >= 0 {
			s.logger.Debug().
				Float64("fvg_high", fvg.GapTop).
				Float64("fvg_low", fvg.GapBottom).
				Int("invalidate_idx", invalidIdx).
				Float64("close_price", candles[invalidIdx].Close).
				Msg("❌ FVG INVALIDATED: candle closed beyond entire FVG zone")
			continue // Try the next FVG
		}

		// Found a valid, non-invalidated FVG
		zoneType := models.ZoneTypeSupport
		if direction == models.DirectionBearish {
			zoneType = models.ZoneTypeResistance
		}

		// Get the FVG candle (C3) for origin timestamp
		var poiCandle *models.Candle
		if fvg.FVGCandleIdx >= 0 && fvg.FVGCandleIdx < len(candles) {
			poiCandle = &candles[fvg.FVGCandleIdx]
		}

		zone := RawPOIZone{
			ZoneLow:         fvg.GapBottom,
			ZoneHigh:        fvg.GapTop,
			ZoneType:        zoneType,
			POICandle:       poiCandle,
			Origin:          "FVG",
			OriginCandleIdx: fvg.FVGCandleIdx + 1, // Candle after FVG for dynamic CHOCH calculation
		}
		zones = append(zones, zone)

		s.logger.Debug().
			Float64("fvg_low", fvg.GapBottom).
			Float64("fvg_high", fvg.GapTop).
			Float64("gap_size", fvg.GapSize).
			Str("fvg_type", fvg.FVGType).
			Int("fvg_candle_idx", fvg.FVGCandleIdx).
			Msg("✅ MOST RECENT valid FVG zone found")

		return zones // Return the first valid one (most recent)
	}

	s.logger.Debug().Msg("❌ No valid FVG found (all invalidated or within OB impulsive moves)")
	return zones
}

// buildEqualHighsLowsZones finds clusters of equal highs or equal lows (liquidity pools)
// For bearish: find equal highs → zone from high to buffer% above (buy stops)
// For bullish: find equal lows → zone from low to buffer% below (sell stops)
// Includes invalidation logic: if price closes beyond the zone, skip and find next valid one.
func (s *Service) buildEqualHighsLowsZones(candles models.CandleSlice, direction string) []RawPOIZone {
	var zones []RawPOIZone

	// Get config values - NO defaults, must be set in config
	minCandles := s.config.EQHLMinCandles
	tolerance := s.config.EQHLTolerance
	buffer := s.config.EQHLZoneBuffer
	lookbackWindow := s.config.EQHLLookbackWindow

	lastClosedIdx := len(candles) - 2 // Exclude the latest developing candle

	switch direction {
	case models.DirectionBearish:
		// Find equal highs - liquidity above (buy stops)
		// Keep searching until we find a valid (non-invalidated) one
		eqHighResult := s.findEqualHighsWithInvalidation(candles, minCandles, tolerance, lookbackWindow, buffer, lastClosedIdx)
		if eqHighResult != nil {
			zone := &RawPOIZone{
				ZoneLow:         eqHighResult.Price,
				ZoneHigh:        eqHighResult.Price * (1 + buffer),
				ZoneType:        models.ZoneTypeResistance,
				Origin:          "EQH",
				OriginCandleIdx: eqHighResult.CandleIdx,
			}
			zones = append(zones, *zone)
			s.logger.Debug().
				Float64("equal_high", eqHighResult.Price).
				Float64("zone_low", zone.ZoneLow).
				Float64("zone_high", zone.ZoneHigh).
				Int("candle_idx", eqHighResult.CandleIdx).
				Msg("✅ Equal Highs zone found (validated)")
		}

	case models.DirectionBullish:
		// Find equal lows - liquidity below (sell stops)
		// Keep searching until we find a valid (non-invalidated) one
		eqLowResult := s.findEqualLowsWithInvalidation(candles, minCandles, tolerance, lookbackWindow, buffer, lastClosedIdx)
		if eqLowResult != nil {
			zone := &RawPOIZone{
				ZoneLow:         eqLowResult.Price * (1 - buffer),
				ZoneHigh:        eqLowResult.Price,
				ZoneType:        models.ZoneTypeSupport,
				Origin:          "EQL",
				OriginCandleIdx: eqLowResult.CandleIdx,
			}
			zones = append(zones, *zone)
			s.logger.Debug().
				Float64("equal_low", eqLowResult.Price).
				Float64("zone_low", zone.ZoneLow).
				Float64("zone_high", zone.ZoneHigh).
				Int("candle_idx", eqLowResult.CandleIdx).
				Msg("✅ Equal Lows zone found (validated)")
		}
	}

	return zones
}

// eqhlResult holds the result of an equal highs/lows search
type eqhlResult struct {
	Price     float64
	CandleIdx int
}

// findEqualHighsWithInvalidation finds the MOST RECENT valid (non-invalidated) cluster of equal highs
func (s *Service) findEqualHighsWithInvalidation(candles models.CandleSlice, minCandles int, tolerance float64, lookbackWindow int, buffer float64, lastClosedIdx int) *eqhlResult {
	if len(candles) < minCandles {
		return nil
	}

	// Scan from the END (most recent) looking for clusters of equal highs
	for i := len(candles) - 1; i >= minCandles-1; i-- {
		baseHigh := candles[i].High
		matchCount := 1
		sumHighs := baseHigh
		oldestMatchIdx := i

		// Look backwards for matching highs within the configured window
		for j := i - 1; j >= 0 && j >= i-lookbackWindow; j-- {
			priceDiff := math.Abs(candles[j].High-baseHigh) / baseHigh
			if priceDiff <= tolerance {
				matchCount++
				sumHighs += candles[j].High
				oldestMatchIdx = j
			}
		}

		if matchCount >= minCandles {
			avgHigh := sumHighs / float64(matchCount)
			zoneHigh := avgHigh * (1 + buffer)

			// Invalidation check: if any candle AFTER the cluster closed ABOVE the zone, it's invalidated
			invalidationStartIdx := i + 1
			if invalidationStartIdx <= lastClosedIdx {
				invalidated := false
				for k := invalidationStartIdx; k <= lastClosedIdx; k++ {
					if candles[k].Close > zoneHigh {
						s.logger.Debug().
							Float64("equal_high", avgHigh).
							Float64("zone_high", zoneHigh).
							Int("cluster_idx", i).
							Int("invalidate_idx", k).
							Float64("close_price", candles[k].Close).
							Msg("❌ Equal Highs INVALIDATED: candle closed above zone")
						invalidated = true
						break
					}
				}
				if invalidated {
					continue // Try the next cluster
				}
			}

			// Found a valid, non-invalidated equal highs cluster
			s.logger.Debug().
				Float64("equal_high", avgHigh).
				Int("match_count", matchCount).
				Int("candle_idx", i).
				Int("oldest_match_idx", oldestMatchIdx).
				Int("candles_from_end", len(candles)-1-i).
				Msg("🎯 Found VALID equal highs cluster")
			return &eqhlResult{Price: avgHigh, CandleIdx: oldestMatchIdx}
		}
	}

	return nil
}

// findEqualLowsWithInvalidation finds the MOST RECENT valid (non-invalidated) cluster of equal lows
func (s *Service) findEqualLowsWithInvalidation(candles models.CandleSlice, minCandles int, tolerance float64, lookbackWindow int, buffer float64, lastClosedIdx int) *eqhlResult {
	if len(candles) < minCandles {
		return nil
	}

	// Scan from the END (most recent) looking for clusters of equal lows
	for i := len(candles) - 1; i >= minCandles-1; i-- {
		baseLow := candles[i].Low
		matchCount := 1
		sumLows := baseLow
		oldestMatchIdx := i

		// Look backwards for matching lows within the configured window
		for j := i - 1; j >= 0 && j >= i-lookbackWindow; j-- {
			priceDiff := math.Abs(candles[j].Low-baseLow) / baseLow
			if priceDiff <= tolerance {
				matchCount++
				sumLows += candles[j].Low
				oldestMatchIdx = j
			}
		}

		if matchCount >= minCandles {
			avgLow := sumLows / float64(matchCount)
			zoneLow := avgLow * (1 - buffer)

			// Invalidation check: if any candle AFTER the cluster closed BELOW the zone, it's invalidated
			invalidationStartIdx := i + 1
			if invalidationStartIdx <= lastClosedIdx {
				invalidated := false
				for k := invalidationStartIdx; k <= lastClosedIdx; k++ {
					if candles[k].Close < zoneLow {
						s.logger.Debug().
							Float64("equal_low", avgLow).
							Float64("zone_low", zoneLow).
							Int("cluster_idx", i).
							Int("invalidate_idx", k).
							Float64("close_price", candles[k].Close).
							Msg("❌ Equal Lows INVALIDATED: candle closed below zone")
						invalidated = true
						break
					}
				}
				if invalidated {
					continue // Try the next cluster
				}
			}

			// Found a valid, non-invalidated equal lows cluster
			s.logger.Debug().
				Float64("equal_low", avgLow).
				Int("match_count", matchCount).
				Int("candle_idx", i).
				Int("oldest_match_idx", oldestMatchIdx).
				Int("candles_from_end", len(candles)-1-i).
				Msg("🎯 Found VALID equal lows cluster")
			return &eqhlResult{Price: avgLow, CandleIdx: oldestMatchIdx}
		}
	}

	return nil
}

// findEq
// Run runs the liquidation service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Liquidation Service (Service B)")
	s.logger.Info().
		Int("interval_seconds", intervalSeconds).
		Int("interval_minutes", intervalSeconds/60).
		Msg("   Interval")
	s.logger.Info().Msg("================================================================================")

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	// Run first cycle immediately
	if err := s.RunAnalysisCycle(ctx); err != nil {
		s.logger.Error().Err(err).Msg("Analysis cycle failed")
	}

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("🛑 Service stopped")
			return ctx.Err()
		case <-ticker.C:
			if err := s.RunAnalysisCycle(ctx); err != nil {
				s.logger.Error().Err(err).Msg("Analysis cycle failed")
			}
		}
	}
}

// generateLiquidityTargets generates liquidity targets (swing highs/lows) for TP calculation.
// SMC Logic:
// - For bullish trades: target PREVIOUS swing highs above current price (sell-side liquidity)
// - For bearish trades: target PREVIOUS swing lows below current price (buy-side liquidity)
// We prioritize the MOST RECENT previous swing that hasn't been swept yet.
// This balances between:
// - Not too old (unrealistic target)
// - Not too new (might be noise)
// - Actually has liquidity pooled (stop losses accumulated)
func (s *Service) generateLiquidityTargets(directionData *models.DirectionCacheData, currentPrice float64) *models.LiquidityTargetsCacheData {
	if directionData == nil || currentPrice <= 0 {
		return nil
	}

	targets := &models.LiquidityTargetsCacheData{
		SellSideLiquidity: []models.LiquidityTargetData{},
		BuySideLiquidity:  []models.LiquidityTargetData{},
	}

	// Generate sell-side liquidity targets (swing highs above current price)
	// Used as TP for bullish/long trades
	for _, high := range directionData.FilteredHighs {
		if high.Price > currentPrice {
			distance := high.Price - currentPrice
			distancePct := (distance / currentPrice) * 100
			targets.SellSideLiquidity = append(targets.SellSideLiquidity, models.LiquidityTargetData{
				Price:       high.Price,
				Index:       high.Index,
				Type:        "swing_high",
				Distance:    distance,
				DistancePct: distancePct,
			})
		}
	}

	// Generate buy-side liquidity targets (swing lows below current price)
	// Used as TP for bearish/short trades
	for _, low := range directionData.FilteredLows {
		if low.Price < currentPrice {
			distance := currentPrice - low.Price
			distancePct := (distance / currentPrice) * 100
			targets.BuySideLiquidity = append(targets.BuySideLiquidity, models.LiquidityTargetData{
				Price:       low.Price,
				Index:       low.Index,
				Type:        "swing_low",
				Distance:    distance,
				DistancePct: distancePct,
			})
		}
	}

	// Sort by INDEX DESCENDING (most recent swing first)
	// SMC: Target the MOST RECENT previous swing - it's relevant to current price action
	// and not too far away, but still has accumulated liquidity

	// Sell-side: sort by index descending (most recent swing high first)
	for i := 0; i < len(targets.SellSideLiquidity)-1; i++ {
		for j := i + 1; j < len(targets.SellSideLiquidity); j++ {
			if targets.SellSideLiquidity[j].Index > targets.SellSideLiquidity[i].Index {
				targets.SellSideLiquidity[i], targets.SellSideLiquidity[j] = targets.SellSideLiquidity[j], targets.SellSideLiquidity[i]
			}
		}
	}

	// Buy-side: sort by index descending (most recent swing low first)
	for i := 0; i < len(targets.BuySideLiquidity)-1; i++ {
		for j := i + 1; j < len(targets.BuySideLiquidity); j++ {
			if targets.BuySideLiquidity[j].Index > targets.BuySideLiquidity[i].Index {
				targets.BuySideLiquidity[i], targets.BuySideLiquidity[j] = targets.BuySideLiquidity[j], targets.BuySideLiquidity[i]
			}
		}
	}

	s.logger.Debug().
		Int("sell_side_targets", len(targets.SellSideLiquidity)).
		Int("buy_side_targets", len(targets.BuySideLiquidity)).
		Float64("current_price", currentPrice).
		Msg("🎯 Generated liquidity targets (sorted by recency, most recent first)")

	return targets
}

// getLiquidationFull retrieves liquidation data from Redis.
func (s *Service) getLiquidationFull(ctx context.Context, symbol string) (*models.LiquidationCacheDataFull, error) {
	key := s.redis.BuildKey("liquidation", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.LiquidationCacheDataFull
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// calculateZoneDistances calculates distance from current price to nearest support and resistance zones.
func (s *Service) calculateZoneDistances(currentPrice float64, zones []models.LiquidationZoneCacheData) (*models.ZoneDistanceData, *models.ZoneDistanceData) {
	if currentPrice <= 0 || len(zones) == 0 {
		return nil, nil
	}

	var nearestSupport *models.ZoneDistanceData
	var nearestResistance *models.ZoneDistanceData
	var minSupportDistance = math.Inf(1)
	var minResistanceDistance = math.Inf(1)

	for _, zone := range zones {
		var distance float64
		var distancePct float64

		switch zone.Type {
		case models.ZoneTypeSupport:
			if currentPrice >= zone.High {
				distance = currentPrice - zone.High
			} else {
				distance = zone.Low - currentPrice
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minSupportDistance {
				minSupportDistance = distance
				nearestSupport = &models.ZoneDistanceData{
					Type:            models.ZoneTypeSupport,
					Distance:        distance,
					DistancePercent: distancePct,
					ZoneLow:         zone.Low,
					ZoneHigh:        zone.High,
				}
			}
		case models.ZoneTypeResistance:
			if currentPrice <= zone.Low {
				distance = zone.Low - currentPrice
			} else {
				distance = currentPrice - zone.High
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minResistanceDistance {
				minResistanceDistance = distance
				nearestResistance = &models.ZoneDistanceData{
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
