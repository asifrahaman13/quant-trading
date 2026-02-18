// Package liquidation implements Service B: Liquidation Zone Service.
package liquidation

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/pkg/logger"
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
	ZoneManagement            config.ZoneManagementConfig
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
	config       LiquidationConfig
	exchangeName string // Name of the exchange this service is running for
	symbols      []string
	redis        *repository.RedisRepository
	api          interfaces.MarketDataProvider // Use centralized interface
	logger       *logger.Logger
	zoneManager  *ZoneManager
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
	// Get cascade config for lookback and max candles
	directionCascade := cfg.Redis.DirectionDetectionCascade
	swingPointLookback := 5
	maxCandles := 120
	if len(directionCascade) > 0 && len(directionCascade[0]) > 1 {
		maxCandles = directionCascade[0][0]
		swingPointLookback = directionCascade[0][1]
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
		MaxWorkers:                cfg.Redis.MaxWorkers,
		ZoneManagement:            cfg.Redis.ZoneManagement,
	}

	// Sanity: fib levels must be within (0,1) and low < high; otherwise fall back to defaults.
	if liqCfg.FibRetracementLow <= 0 || liqCfg.FibRetracementLow >= 1 ||
		liqCfg.FibRetracementHigh <= 0 || liqCfg.FibRetracementHigh >= 1 ||
		liqCfg.FibRetracementLow >= liqCfg.FibRetracementHigh {
		liqCfg.FibRetracementLow = 0.618
		liqCfg.FibRetracementHigh = 0.786
	}

	fvgStatus := "❌ disabled"
	if liqCfg.FVGZonesEnabled {
		fvgStatus = "✅ enabled"
	}

	log.Info().
		Str("exchange", exchangeName).
		Str("timeframe", liqCfg.Timeframe).
		Int("symbols", len(symbols)).
		Int("liquidation_ttl", liqCfg.LiquidationTTL).
		Int("max_candles", liqCfg.MaxCandles).
		Str("fvg_zones", fvgStatus).
		Msg("🚀 Liquidation Service (Service B) initialized")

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
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// getDirectionData gets direction data from Redis (Service A output).
func (s *Service) getDirectionData(ctx context.Context, symbol string) (*repository.DirectionData, error) {
	return s.redis.GetDirection(ctx, symbol)
}

// AnalyzeSymbol analyzes liquidation zones for a single symbol.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) LiquidationResult {
	log := s.logger.WithSymbol(symbol)

	// Get direction data from Service A
	directionData, err := s.getDirectionData(ctx, symbol)
	if err != nil || directionData == nil {
		return LiquidationResult{Symbol: symbol, Direction: "unknown", Success: false}
	}

	direction := directionData.Direction

	// Fetch candle data
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, s.config.MaxCandles)
	if err != nil || len(candles) < 5 {
		log.Warn().Msg("Insufficient candle data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Exclude developing candle
	closedCandles := candles[:len(candles)-1]
	if len(closedCandles) < 5 {
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Find liquidation zones with structure awareness
	zones := s.findLiquidationZones(closedCandles, direction, directionData, symbol)

	// Get current price for context-aware zone selection
	currentPrice := closedCandles[len(closedCandles)-1].Close

	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones found")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false, CurrentPrice: currentPrice}
	}

	// Select the most relevant zone based on price context
	selectedZone := s.selectRelevantZone(zones, direction, currentPrice, symbol)
	if selectedZone == nil {
		log.Debug().Msg("No relevant zone found after price-context filtering")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false, CurrentPrice: currentPrice}
	}

	// Publish only the selected relevant zone to Redis
	if err := s.publishLiquidationData(ctx, symbol, directionData, []LiquidationZone{*selectedZone}); err != nil {
		log.Error().Err(err).Msg("Failed to publish liquidation data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Zones: zones, Success: false, CurrentPrice: currentPrice}
	}

	return LiquidationResult{Symbol: symbol, Direction: direction, Zones: []LiquidationZone{*selectedZone}, Success: true, CurrentPrice: currentPrice}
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

	// Select the closest valid zone to current price
	var selectedZone *LiquidationZone
	minDistance := math.MaxFloat64

	for i, zone := range validZones {
		var distance float64
		if zone.ZoneType == models.ZoneTypeResistance {
			// Distance from current price to zone (resistance above)
			distance = zone.Low - currentPrice // Distance to zone entry
		} else { // support
			// Distance from zone to current price (support below)
			distance = currentPrice - zone.High // Distance to zone entry
		}

		if distance < minDistance {
			minDistance = distance
			selectedZone = &validZones[i]
		}
	}

	if selectedZone != nil {
		log.Info().
			Str("selected_zone_type", selectedZone.ZoneType).
			Float64("selected_zone_low", selectedZone.Low).
			Float64("selected_zone_high", selectedZone.High).
			Float64("distance_to_zone", minDistance).
			Float64("distance_pct", (minDistance/currentPrice)*100).
			Msg("🎯 Selected most relevant zone based on price context")
	}

	return selectedZone
}

// findLiquidationZones finds all liquidation zones for a symbol with structure awareness.
func (s *Service) findLiquidationZones(
	candles models.CandleSlice,
	direction string,
	directionData *repository.DirectionData,
	symbol string,
) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 ENTERING findLiquidationZones")

	if len(candles) < 10 {
		return nil
	}

	// Check if HTF CHOCH was detected - if so, use the extreme point for zone marking
	if directionData.HTFCHOCHResult != nil && directionData.HTFCHOCHResult.HasCHOCH {
		s.logger.Info().
			Str("symbol", symbol).
			Str("prev_direction", directionData.HTFCHOCHResult.PreviousDirection).
			Str("new_direction", directionData.HTFCHOCHResult.NewDirection).
			Float64("liquidation_origin", directionData.HTFCHOCHResult.LiquidationOrigin).
			Msg("🔄 HTF CHOCH detected - using extreme point for liquidation zone")

		// Generate zone from the CHOCH extreme point
		zones := s.generateCHOCHBasedLiquidationZones(candles, directionData.HTFCHOCHResult, symbol)
		if len(zones) > 0 {
			return zones
		}
		// Fall through to normal generation if CHOCH-based generation fails
		s.logger.Debug().Str("symbol", symbol).Msg("CHOCH-based zone generation returned no zones, falling back to normal")
	}

	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Int("candles_count", len(candles)).Msg("🚀 About to generate structure-aware zones")

	// Use structure-aware zone generation
	zones := s.generateStructureAwareLiquidationZones(candles, direction, symbol)

	if len(zones) == 0 {
		// Fallback to normal zone generation if structure-aware returns nothing
		zones = s.generateNormalLiquidationZonesFromDirectionData(candles, direction, directionData)
	}

	return zones
}

// generateCHOCHBasedLiquidationZones generates liquidation zones based on HTF CHOCH detection.
// When CHOCH occurs:
// - The extreme swing point marks the START of the new trend
// - We find swing highs/lows that formed AFTER the extreme point
// - We generate Fib retracement zones from these swings, just like normal zone generation
func (s *Service) generateCHOCHBasedLiquidationZones(candles models.CandleSlice, chochResult *repository.HTFCHOCHData, symbol string) []LiquidationZone {
	log := s.logger.WithSymbol(symbol)

	if chochResult == nil || !chochResult.HasCHOCH {
		return nil
	}

	extremeIdx := chochResult.ExtremeSwingPoint.Index
	extremePrice := chochResult.ExtremeSwingPoint.Price
	currentPrice := candles[len(candles)-1].Close

	log.Info().
		Str("prev_direction", chochResult.PreviousDirection).
		Str("new_direction", chochResult.NewDirection).
		Float64("extreme_price", extremePrice).
		Int("extreme_idx", extremeIdx).
		Float64("current_price", currentPrice).
		Msg("🔄 Generating CHOCH-based liquidation zones from extreme point")

	// Get candles AFTER the extreme point (the new trend)
	if extremeIdx >= len(candles)-1 {
		log.Debug().Msg("Not enough candles after extreme point")
		return nil
	}

	// Use candles from extreme point onwards for zone generation
	newTrendCandles := candles[extremeIdx:]
	if len(newTrendCandles) < 10 {
		log.Debug().Int("candles", len(newTrendCandles)).Msg("Not enough candles in new trend for zone generation")
		return nil
	}

	// Find swing points in the new trend (after extreme)
	swingCfg := core.SwingConfig{
		Lookback:                  5,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
	}
	swingHighs, swingLows := core.FindSwingPoints(newTrendCandles, swingCfg)

	log.Info().
		Int("swing_highs", len(swingHighs)).
		Int("swing_lows", len(swingLows)).
		Str("new_direction", chochResult.NewDirection).
		Msg("📊 CHOCH: Found swing points in new trend")

	// Log all swing points for debugging
	for i, sh := range swingHighs {
		log.Debug().
			Int("idx", i).
			Int("candle_idx", sh.Index).
			Float64("price", sh.Price).
			Msg("  📈 Swing High")
	}
	for i, sl := range swingLows {
		log.Debug().
			Int("idx", i).
			Int("candle_idx", sl.Index).
			Float64("price", sl.Price).
			Msg("  📉 Swing Low")
	}

	var zones []LiquidationZone

	switch chochResult.NewDirection {
	case models.DirectionBullish:
		// Bullish trend: Generate SUPPORT zones
		// For each swing low, find the previous swing high and create Fib zone
		// Support zone = Fib retracement from swing HIGH down to swing LOW
		for _, swingLow := range swingLows {
			// Find the swing high BEFORE this swing low (to calculate the range)
			var prevSwingHigh *models.SwingPoint
			for i := len(swingHighs) - 1; i >= 0; i-- {
				if swingHighs[i].Index < swingLow.Index {
					prevSwingHigh = &swingHighs[i]
					break
				}
			}

			if prevSwingHigh == nil {
				// No swing high found before this swing low, skip
				log.Debug().
					Int("swing_low_idx", swingLow.Index).
					Float64("swing_low_price", swingLow.Price).
					Msg("⚠️ No swing high found before swing low, skipping")
				continue
			}

			// Calculate Fib retracement zone
			// For SUPPORT: zone is between swing high and swing low
			// Fib 0.618-0.786 measured from swing HIGH downward
			priceRange := prevSwingHigh.Price - swingLow.Price
			if priceRange <= 0 {
				continue
			}

			// Zone is at Fib levels from the swing HIGH downward
			zoneHigh := prevSwingHigh.Price - (priceRange * s.config.FibRetracementLow) // 0.618 from high
			zoneLow := prevSwingHigh.Price - (priceRange * s.config.FibRetracementHigh) // 0.786 from high

			if zoneLow > zoneHigh {
				zoneLow, zoneHigh = zoneHigh, zoneLow
			}

			zoneSizePercent := ((zoneHigh - zoneLow) / currentPrice) * 100

			log.Info().
				Float64("swing_high", prevSwingHigh.Price).
				Float64("swing_low", swingLow.Price).
				Float64("price_range", priceRange).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Float64("fib_low", s.config.FibRetracementLow).
				Float64("fib_high", s.config.FibRetracementHigh).
				Msg("📍 CHOCH SUPPORT zone: SwingHigh→SwingLow with Fib")

			zones = append(zones, LiquidationZone{
				Low:         zoneLow,
				High:        zoneHigh,
				ZoneType:    models.ZoneTypeSupport,
				Confidence:  0.90,
				SizePercent: zoneSizePercent,
				Origin:      "choch_swing_fib",
				CreatedAt:   time.Now(),
			})
		}

	case models.DirectionBearish:
		// Bearish trend: Generate RESISTANCE zones
		// For each swing high, find the previous swing low and create Fib zone
		// Resistance zone = Fib retracement from swing LOW up to swing HIGH
		for _, swingHigh := range swingHighs {
			// Find the swing low BEFORE this swing high (to calculate the range)
			var prevSwingLow *models.SwingPoint
			for i := len(swingLows) - 1; i >= 0; i-- {
				if swingLows[i].Index < swingHigh.Index {
					prevSwingLow = &swingLows[i]
					break
				}
			}

			if prevSwingLow == nil {
				// No swing low found before this swing high, skip
				log.Debug().
					Int("swing_high_idx", swingHigh.Index).
					Float64("swing_high_price", swingHigh.Price).
					Msg("⚠️ No swing low found before swing high, skipping")
				continue
			}

			// Calculate Fib retracement zone
			// For RESISTANCE: zone is between swing low and swing high
			// Fib 0.618-0.786 measured from swing LOW upward
			priceRange := swingHigh.Price - prevSwingLow.Price
			if priceRange <= 0 {
				continue
			}

			// Zone is at Fib levels from the swing LOW upward
			zoneLow := prevSwingLow.Price + (priceRange * s.config.FibRetracementLow)   // 0.618 from low
			zoneHigh := prevSwingLow.Price + (priceRange * s.config.FibRetracementHigh) // 0.786 from low

			if zoneLow > zoneHigh {
				zoneLow, zoneHigh = zoneHigh, zoneLow
			}

			zoneSizePercent := ((zoneHigh - zoneLow) / currentPrice) * 100

			log.Info().
				Float64("swing_low", prevSwingLow.Price).
				Float64("swing_high", swingHigh.Price).
				Float64("price_range", priceRange).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Float64("fib_low", s.config.FibRetracementLow).
				Float64("fib_high", s.config.FibRetracementHigh).
				Msg("📍 CHOCH RESISTANCE zone: SwingLow→SwingHigh with Fib")

			zones = append(zones, LiquidationZone{
				Low:         zoneLow,
				High:        zoneHigh,
				ZoneType:    models.ZoneTypeResistance,
				Confidence:  0.90,
				SizePercent: zoneSizePercent,
				Origin:      "choch_swing_fib",
				CreatedAt:   time.Now(),
			})
		}
	}

	log.Info().
		Int("zones_generated", len(zones)).
		Str("new_direction", chochResult.NewDirection).
		Msg("✅ Generated CHOCH-based liquidation zones")

	return zones
}

// buildFibonacciRetracementPOIZones builds fib retracement POI zones:
// - Bullish: for each swing low, take next swing high => retracement zone [0.618, 0.786] of the move.
// - Bearish: for each swing high, take next swing low => retracement zone [0.618, 0.786] of the move.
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
	maxSupportZones int,
	maxResistanceZones int,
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

			zones = append(zones, RawPOIZone{
				ZoneLow:   zoneLow,
				ZoneHigh:  zoneHigh,
				ZoneType:  models.ZoneTypeSupport,
				POICandle: poi,
			})
		}

		// Limit to most recent support zones (keep only the last N zones)
		if maxSupportZones > 0 && len(zones) > maxSupportZones {
			zones = zones[len(zones)-maxSupportZones:]
		}

		return zones
	}

	// Bearish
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

		zones = append(zones, RawPOIZone{
			ZoneLow:   zoneLow,
			ZoneHigh:  zoneHigh,
			ZoneType:  models.ZoneTypeResistance,
			POICandle: poi,
		})
	}

	// Limit to most recent resistance zones (keep only the last N zones)
	if maxResistanceZones > 0 && len(zones) > maxResistanceZones {
		zones = zones[len(zones)-maxResistanceZones:]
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

	// Apply tolerance
	tolerance := s.config.ZoneTolerance
	zoneLowTolerated := zoneLow * (1 - tolerance)
	zoneHighTolerated := zoneHigh * (1 + tolerance)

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
	}
}

// publishLiquidationData publishes liquidation zone data to Redis.
func (s *Service) publishLiquidationData(
	ctx context.Context,
	symbol string,
	directionData *repository.DirectionData,
	zones []LiquidationZone,
) error {
	// Check if existing data is locked (manual override protection)
	existingData, err := s.redis.GetLiquidationFull(ctx, symbol)
	isLocked := false
	var existingZones []LiquidationZone
	var existingManualOverride bool

	if err == nil && existingData != nil {
		isLocked = existingData.Locked
		existingManualOverride = existingData.ManualOverride

		// If locked, preserve existing zone data but update price/distance info
		if isLocked {
			s.logger.WithSymbol(symbol).Info().
				Bool("locked", true).
				Msg("🔒 Data is locked: preserving zones, updating price/distance only")

			// Convert existing zones back to our format for distance calculation
			for _, zone := range existingData.LiquidationZones {
				// Convert repository.CandleData to models.CandleData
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
			// Use existing zones instead of new ones
			zones = existingZones
		}
	}

	// Convert zones to format expected by Redis
	zonesData := make([]map[string]interface{}, len(zones))
	for i, z := range zones {
		zoneMap := map[string]interface{}{
			"low":              z.Low,
			"high":             z.High,
			"raw_low":          z.RawLow,
			"raw_high":         z.RawHigh,
			"type":             z.ZoneType,
			"size_percent":     z.SizePercent,
			"direction":        z.Direction,
			"confidence":       z.Confidence,
			"candles_analyzed": z.CandlesAnalyzed,
			"last_price":       z.LastPrice,
		}
		if z.OriginCandle != nil {
			zoneMap["origin_candle"] = z.OriginCandle
		}
		zonesData[i] = zoneMap
	}

	// Store the full direction data object like Python does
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

	// Get current price from the last candle
	currentPrice := 0.0
	if directionData.LastCandle != nil {
		currentPrice = directionData.LastCandle.Close
	}

	// Convert zones to the format needed for distance calculation
	var liquidationZones []repository.LiquidationZoneData
	for _, zone := range zones {
		// Convert models.CandleData to repository.CandleData
		var originCandle *repository.CandleData
		if zone.OriginCandle != nil {
			originCandle = &repository.CandleData{
				Timestamp: zone.OriginCandle.Timestamp,
				Open:      zone.OriginCandle.Open,
				High:      zone.OriginCandle.High,
				Low:       zone.OriginCandle.Low,
				Close:     zone.OriginCandle.Close,
				Volume:    zone.OriginCandle.Volume,
			}
		}
		liquidationZones = append(liquidationZones, repository.LiquidationZoneData{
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
		})
	}

	// Calculate distances to nearest zones
	nearestSupport, nearestResistance := repository.CalculateZoneDistances(currentPrice, liquidationZones)

	// Log distance information
	if currentPrice > 0 {
		s.logger.WithSymbol(symbol).Info().
			Float64("current_price", currentPrice).
			Msg("📍 Current price recorded")

		if nearestSupport != nil {
			s.logger.WithSymbol(symbol).Info().
				Float64("support_distance", nearestSupport.Distance).
				Float64("support_distance_pct", nearestSupport.DistancePercent).
				Float64("support_zone_low", nearestSupport.ZoneLow).
				Float64("support_zone_high", nearestSupport.ZoneHigh).
				Msg("🟢 Nearest support zone identified")
		}

		if nearestResistance != nil {
			s.logger.WithSymbol(symbol).Info().
				Float64("resistance_distance", nearestResistance.Distance).
				Float64("resistance_distance_pct", nearestResistance.DistancePercent).
				Float64("resistance_zone_low", nearestResistance.ZoneLow).
				Float64("resistance_zone_high", nearestResistance.ZoneHigh).
				Msg("🔴 Nearest resistance zone identified")
		}
	}

	// Preserve locked status from existing data (if any)
	locked := isLocked
	manualOverride := existingManualOverride

	liquidationData := &repository.LiquidationData{
		Symbol:    symbol,
		Direction: directionDataMap,
		// Match Python's datetime.now().isoformat() (no timezone, microsecond-ish)
		Timestamp:         time.Now().Format("2006-01-02T15:04:05.999999"),
		Timeframe:         s.config.Timeframe,
		POIZones:          zonesData,
		ServiceVersion:    "B_v1.0",
		CurrentPrice:      currentPrice,
		NearestSupport:    nearestSupport,
		NearestResistance: nearestResistance,
		Locked:            locked,
		ManualOverride:    manualOverride,
	}

	if err := s.redis.SetLiquidation(ctx, symbol, liquidationData, s.config.LiquidationTTL); err != nil {
		return err
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("direction", directionData.Direction).
		Int("zones", len(zones)).
		Msg("📤 Published liquidation zones")
	s.logger.WithSymbol(symbol).Info().Msgf("📤 [%s] %s zones: %d (direction=%s, TTL: %ds, price: %.8f, locked: %v)",
		symbol,
		func() string {
			if locked {
				return "Updated locked"
			} else {
				return "Published"
			}
		}(),
		len(zones),
		strings.ToUpper(directionData.Direction),
		s.config.LiquidationTTL,
		currentPrice,
		locked,
	)
	for i, z := range zones {
		// This is intentionally human-readable (Python-like) for quick inspection.
		originTS := ""
		if z.OriginCandle != nil {
			originTS = z.OriginCandle.Timestamp
		}
		s.logger.WithSymbol(symbol).Info().Msgf(
			"   └─ ZONE #%d type=%s low=%.8f high=%.8f raw_low=%.8f raw_high=%.8f size_pct=%.4f origin_ts=%s",
			i+1,
			z.ZoneType,
			z.Low,
			z.High,
			z.RawLow,
			z.RawHigh,
			z.SizePercent,
			originTS,
		)
	}

	return nil
}

// RunAnalysisCycle runs one complete analysis cycle for all symbols.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Msg("🔄 Starting liquidation analysis cycle")

	startTime := time.Now()
	results := s.analyzeAllSymbols(ctx)
	cycleTime := time.Since(startTime)

	zonesPublished := 0
	for _, r := range results {
		if r.Success {
			zonesPublished++
		}
	}

	s.logger.Info().
		Str("duration", cycleTime.String()).
		Int("published", zonesPublished).
		Int("total", len(s.symbols)).
		Msg("✅ Cycle completed")

	// Print liquidation zones summary table
	s.printLiquidationZonesTable(results)

	return nil
}

// printLiquidationZonesTable prints a summary table of all selected liquidation zones
func (s *Service) printLiquidationZonesTable(results []LiquidationResult) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("📋 LIQUIDATION ZONES TABLE")
	s.logger.Info().Msg("============================================================================================================")
	s.logger.Info().Msgf("%-18s | %-8s | %-10s | %-12s | %-12s | %-12s | %-10s", "SYMBOL", "DIR", "ZONE TYPE", "ZONE LOW", "ZONE HIGH", "CURR PRICE", "DIST %")
	s.logger.Info().Msg("------------------------------------------------------------------------------------------------------------")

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

		s.logger.Info().Msgf("%-18s | %s %-4s | %-10s | %-12.8g | %-12.8g | %-12.8g | %+.2f%%",
			result.Symbol, dirEmoji, dirShort, zoneTypeShort, zone.Low, zone.High, result.CurrentPrice, distPct)
	}

	s.logger.Info().Msg("============================================================================================================")
	s.logger.Info().
		Int("zones_published", successCount).
		Int("no_zones", failCount).
		Msg("📊 LIQUIDATION SUMMARY")
	s.logger.Info().Msg("============================================================================================================")
}

// generateStructureAwareLiquidationZones generates zones with structure change awareness
func (s *Service) generateStructureAwareLiquidationZones(candles models.CandleSlice, direction string, symbol string) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 Generating structure-aware liquidation zones")
	// Use existing logic with swing validation to ensure real movement
	return s.generateZonesFromExistingLogic(candles, direction)
}

// generateZonesFromExistingLogic uses the existing zone generation
func (s *Service) generateZonesFromExistingLogic(candles models.CandleSlice, direction string) []LiquidationZone {
	s.logger.Debug().Str("direction", direction).Msg("SWING_VALIDATION: Starting zone generation with swing validation")

	swingCfg := core.SwingConfig{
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

	if direction == models.DirectionRanged {
		// For ranged markets, use validated swing-based POI zones
		poiZones := core.CreatePOIZonesFromSwings(
			candles, validSwingHighs, validSwingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)
		for _, pz := range poiZones {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:   pz.ZoneLow,
				ZoneHigh:  pz.ZoneHigh,
				ZoneType:  pz.ZoneType,
				POICandle: pz.POICandle,
			})
		}
	} else {
		// For trending markets, use validated swings for Fibonacci retracement zones
		rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
			candles,
			validSwingHighs,
			validSwingLows,
			direction,
			s.config.FibRetracementLow,
			s.config.FibRetracementHigh,
			s.config.BullishMaxSupportZones,
			s.config.BearishMaxResistanceZones,
		)...)

		// Add Order Block / Breaker Block liquidity zones
		orderBlockZones := s.buildOrderBlockLiquidityZones(candles, validSwingHighs, validSwingLows, direction)
		rawZones = append(rawZones, orderBlockZones...)

		// Apply final zone limits after combining all sources (Fibonacci + Order Block)
		rawZones = s.applyZoneLimits(rawZones, direction)
	}

	// Convert raw zones to LiquidationZone format
	zones := make([]LiquidationZone, 0, len(rawZones))

	// Get current price for size percentage calculation
	currentPrice := candles[len(candles)-1].Close

	for _, raw := range rawZones {
		// Calculate zone size as percentage of current price
		zoneSize := raw.ZoneHigh - raw.ZoneLow
		sizePercent := (zoneSize / currentPrice) * 100

		zones = append(zones, LiquidationZone{
			Low:         raw.ZoneLow,
			High:        raw.ZoneHigh,
			ZoneType:    raw.ZoneType, // Just "support" or "resistance"
			Confidence:  0.8,
			SizePercent: sizePercent,
			Origin:      "normal_generation",
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// applyZoneLimits applies final zone limits to ensure only the most recent zones are kept
func (s *Service) applyZoneLimits(rawZones []RawPOIZone, direction string) []RawPOIZone {
	if len(rawZones) == 0 {
		return rawZones
	}

	s.logger.Debug().
		Str("direction", direction).
		Int("input_zones", len(rawZones)).
		Msg("🔢 Applying zone limits")

	// Separate zones by type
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

	// Sort zones by POI candle index to keep the most recent ones
	// (zones with higher indices are more recent)
	sortZonesByRecency := func(zones []RawPOIZone) {
		sort.Slice(zones, func(i, j int) bool {
			// Handle nil poiCandle cases
			if zones[i].POICandle == nil && zones[j].POICandle == nil {
				return false
			}
			if zones[i].POICandle == nil {
				return false // nil comes first (older)
			}
			if zones[j].POICandle == nil {
				return true // non-nil comes later (newer)
			}
			// Sort by timestamp - newer timestamps come later
			return zones[i].POICandle.Timestamp.Before(zones[j].POICandle.Timestamp)
		})
	}

	sortZonesByRecency(supportZones)
	sortZonesByRecency(resistanceZones)

	// Apply limits based on market direction
	var limitedZones []RawPOIZone

	switch direction {
	case models.DirectionBullish:
		// Keep only the most recent support zones
		originalSupportCount := len(supportZones)
		if s.config.BullishMaxSupportZones > 0 && len(supportZones) > s.config.BullishMaxSupportZones {
			supportZones = supportZones[len(supportZones)-s.config.BullishMaxSupportZones:]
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
		// Keep only the most recent resistance zones
		originalResistanceCount := len(resistanceZones)
		if s.config.BearishMaxResistanceZones > 0 && len(resistanceZones) > s.config.BearishMaxResistanceZones {
			resistanceZones = resistanceZones[len(resistanceZones)-s.config.BearishMaxResistanceZones:]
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
func (s *Service) generateNormalLiquidationZonesFromDirectionData(candles models.CandleSlice, direction string, directionData *repository.DirectionData) []LiquidationZone {
	s.logger.Info().Msg("DIRECTIONDATA: generateNormalLiquidationZonesFromDirectionData called")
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
	var rawZones []RawPOIZone

	if direction == models.DirectionRanged {
		poiZones := core.CreatePOIZonesFromSwings(
			candles, swingHighs, swingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)
		for _, pz := range poiZones {
			rawZones = append(rawZones, RawPOIZone{
				ZoneLow:   pz.ZoneLow,
				ZoneHigh:  pz.ZoneHigh,
				ZoneType:  pz.ZoneType,
				POICandle: pz.POICandle,
			})
		}
	} else {
		rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
			candles, swingHighs, swingLows, direction,
			s.config.FibRetracementLow, s.config.FibRetracementHigh,
			s.config.BullishMaxSupportZones, s.config.BearishMaxResistanceZones,
		)...)

		// Apply final zone limits after combining all sources
		rawZones = s.applyZoneLimits(rawZones, direction)
	}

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

// analyzeAllSymbols analyzes all symbols concurrently.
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

	var results []LiquidationResult
	for result := range resultsChan {
		results = append(results, result)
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

// buildOrderBlockLiquidityZones identifies order block/breaker block zones
// These are the candles where aggressive moves started that led to structure breaks
func (s *Service) buildOrderBlockLiquidityZones(candles models.CandleSlice, validSwingHighs, validSwingLows []models.SwingPoint, direction string) []RawPOIZone {
	s.logger.Debug().
		Str("direction", direction).
		Int("swing_highs", len(validSwingHighs)).
		Int("swing_lows", len(validSwingLows)).
		Msg("🎯 Building Order Block liquidity zones")

	var zones []RawPOIZone

	switch direction {
	case models.DirectionBearish:
		// For bearish market: find aggressive moves that broke structure by taking out lows
		zones = append(zones, s.findBearishOrderBlocks(candles, validSwingLows)...)
	case models.DirectionBullish:
		// For bullish market: find aggressive moves that broke structure by taking out highs
		zones = append(zones, s.findBullishOrderBlocks(candles, validSwingHighs)...)
	}

	s.logger.Debug().
		Int("order_block_zones", len(zones)).
		Str("direction", direction).
		Msg("🎯 Order Block zones generated")

	return zones
}

// findBearishOrderBlocks finds THE main order block for bearish markets
// Looks for THE most significant structure break and traces back to THE order block that caused it
func (s *Service) findBearishOrderBlocks(candles models.CandleSlice, validSwingLows []models.SwingPoint) []RawPOIZone {
	var zones []RawPOIZone

	// Find THE most significant structure break (lowest point reached)
	significantBreak := s.findMostSignificantBreak(candles, validSwingLows, models.DirectionBearish)
	if significantBreak == nil {
		s.logger.Debug().Msg("❌ No significant bearish structure break found")
		return zones
	}

	s.logger.Debug().
		Float64("break_level", significantBreak.SwingPrice).
		Int("break_index", significantBreak.BreakIndex).
		Float64("extreme_point", significantBreak.ExtremePoint).
		Msg("🎯 Found significant bearish structure break")

	// Trace back to find THE order block that initiated this major move
	orderBlockCandle := s.findMainOrderBlock(candles, significantBreak, models.DirectionBearish)
	if orderBlockCandle == -1 {
		s.logger.Debug().Msg("❌ No order block candle found for significant break")
		return zones
	}

	// Create THE order block zone
	zone := s.createOrderBlockZone(candles, orderBlockCandle, significantBreak.ExtremePoint, models.ZoneTypeResistance)
	if zone != nil {
		zones = append(zones, *zone)
		s.logger.Debug().
			Int("order_block_index", orderBlockCandle).
			Float64("order_block_price", candles[orderBlockCandle].Close).
			Float64("extreme_point", significantBreak.ExtremePoint).
			Float64("zone_low", zone.ZoneLow).
			Float64("zone_high", zone.ZoneHigh).
			Msg("✅ THE Bearish Order Block zone created")
	}

	return zones
}

// findBullishOrderBlocks finds THE main order block for bullish markets
// Looks for THE most significant structure break and traces back to THE order block that caused it
func (s *Service) findBullishOrderBlocks(candles models.CandleSlice, validSwingHighs []models.SwingPoint) []RawPOIZone {
	var zones []RawPOIZone

	// Find THE most significant structure break (highest point reached)
	significantBreak := s.findMostSignificantBreak(candles, validSwingHighs, models.DirectionBullish)
	if significantBreak == nil {
		s.logger.Debug().Msg("❌ No significant bullish structure break found")
		return zones
	}

	s.logger.Debug().
		Float64("break_level", significantBreak.SwingPrice).
		Int("break_index", significantBreak.BreakIndex).
		Float64("extreme_point", significantBreak.ExtremePoint).
		Msg("🎯 Found significant bullish structure break")

	// Trace back to find THE order block that initiated this major move
	orderBlockCandle := s.findMainOrderBlock(candles, significantBreak, models.DirectionBullish)
	if orderBlockCandle == -1 {
		s.logger.Debug().Msg("❌ No order block candle found for significant break")
		return zones
	}

	// Create THE order block zone
	zone := s.createOrderBlockZone(candles, orderBlockCandle, significantBreak.ExtremePoint, models.ZoneTypeSupport)
	if zone != nil {
		zones = append(zones, *zone)
		s.logger.Debug().
			Int("order_block_index", orderBlockCandle).
			Float64("order_block_price", candles[orderBlockCandle].Close).
			Float64("extreme_point", significantBreak.ExtremePoint).
			Float64("zone_low", zone.ZoneLow).
			Float64("zone_high", zone.ZoneHigh).
			Msg("✅ THE Bullish Order Block zone created")
	}

	return zones
}

// findMostSignificantBreak finds THE most significant structure break in the given swings
func (s *Service) findMostSignificantBreak(candles models.CandleSlice, swingPoints []models.SwingPoint, direction string) *StructureBreak {
	var mostSignificant *StructureBreak
	var maxMoveSize float64

	for _, swing := range swingPoints {
		// Find if this swing was broken
		breakIndex, extremePoint := s.findStructureBreakDetails(candles, swing.Index, swing.Price, direction)
		if breakIndex == -1 {
			continue // No break found
		}

		// Calculate the size of the move after the break
		moveSize := math.Abs(extremePoint - swing.Price)

		// Keep track of the most significant break (largest move)
		if moveSize > maxMoveSize {
			maxMoveSize = moveSize
			mostSignificant = &StructureBreak{
				SwingPrice:   swing.Price,
				SwingIndex:   swing.Index,
				BreakIndex:   breakIndex,
				ExtremePoint: extremePoint,
			}
		}
	}

	return mostSignificant
}

// findMainOrderBlock traces back from the structure break to find THE order block that initiated the move
func (s *Service) findMainOrderBlock(candles models.CandleSlice, structureBreak *StructureBreak, direction string) int {
	// Start from the break point and work backwards to find the consolidation area
	// Look for the range where price consolidated before the aggressive move

	consolidationStart := s.findConsolidationStart(candles, structureBreak, direction)
	if consolidationStart == -1 {
		return -1
	}

	// Within the consolidation area, find THE order block candle
	if direction == models.DirectionBearish {
		// Find the last significant green candle in consolidation (where buying orders were placed)
		return s.findLastSignificantOpposingCandle(candles, consolidationStart, structureBreak.BreakIndex, "green")
	} else {
		// Find the last significant red candle in consolidation (where selling orders were placed)
		return s.findLastSignificantOpposingCandle(candles, consolidationStart, structureBreak.BreakIndex, "red")
	}
}

// findConsolidationStart finds where the consolidation/accumulation phase started before the breakout
func (s *Service) findConsolidationStart(candles models.CandleSlice, structureBreak *StructureBreak, direction string) int {
	// Look backwards from break to find where price started consolidating
	consolidationRange := (structureBreak.SwingPrice * 0.02) // 2% range for consolidation detection

	for i := structureBreak.BreakIndex - 1; i > structureBreak.SwingIndex; i-- {
		if direction == models.DirectionBearish {
			// Look for where price moved significantly above the swing low (start of consolidation)
			if candles[i].High > (structureBreak.SwingPrice + consolidationRange) {
				return i
			}
		} else {
			// Look for where price moved significantly below the swing high (start of consolidation)
			if candles[i].Low < (structureBreak.SwingPrice - consolidationRange) {
				return i
			}
		}
	}

	return structureBreak.SwingIndex + 1 // Default to right after swing
}

// findLastSignificantOpposingCandle finds the last significant opposing candle in the consolidation range
func (s *Service) findLastSignificantOpposingCandle(candles models.CandleSlice, startIndex, endIndex int, candleColor string) int {
	var bestCandle int = -1
	var bestSignificance float64 = 0

	// Look for the most significant opposing candle in the range
	for i := endIndex - 1; i >= startIndex; i-- {
		candle := candles[i]
		bodySize := math.Abs(candle.Close - candle.Open)

		isTargetColor := false
		if candleColor == "green" && candle.Close > candle.Open {
			isTargetColor = true
		} else if candleColor == "red" && candle.Close < candle.Open {
			isTargetColor = true
		}

		if isTargetColor && bodySize > bestSignificance {
			bestSignificance = bodySize
			bestCandle = i
		}
	}

	return bestCandle
}

// findStructureBreakDetails finds where and how much a structure level was broken
func (s *Service) findStructureBreakDetails(candles models.CandleSlice, swingIndex int, swingPrice float64, direction string) (breakIndex int, extremePoint float64) {
	// Look for breaks after the swing point
	for i := swingIndex + 1; i < len(candles); i++ {
		switch direction {
		case models.DirectionBearish:
			// Look for body close below swing low
			if candles[i].Close < swingPrice {
				// Found the break, now find the lowest point reached
				lowestPoint := swingPrice
				for j := swingIndex; j < len(candles); j++ {
					if candles[j].Low < lowestPoint {
						lowestPoint = candles[j].Low
					}
				}
				return i, lowestPoint
			}
		case models.DirectionBullish:
			// Look for body close above swing high
			if candles[i].Close > swingPrice {
				// Found the break, now find the highest point reached
				highestPoint := swingPrice
				for j := swingIndex; j < len(candles); j++ {
					if candles[j].High > highestPoint {
						highestPoint = candles[j].High
					}
				}
				return i, highestPoint
			}
		}
	}
	return -1, 0 // No break found
}

// createOrderBlockZone creates fibonacci retracement zone from order block candle to extreme point
func (s *Service) createOrderBlockZone(candles models.CandleSlice, candleIndex int, extremePoint float64, zoneType string) *RawPOIZone {
	if candleIndex < 0 || candleIndex >= len(candles) {
		return nil
	}

	candle := candles[candleIndex]
	candlePrice := candle.Close

	// Calculate range from candle to extreme point
	priceRange := math.Abs(extremePoint - candlePrice)
	if priceRange == 0 {
		return nil
	}

	var zoneLow, zoneHigh float64

	if zoneType == models.ZoneTypeResistance {
		// For resistance zones (bearish market order blocks)
		// Create zone in the upper portion of the range (where price might retrace to)
		high := math.Max(candlePrice, extremePoint)
		zoneLow = high - (priceRange * 0.236)  // 23.6% retracement
		zoneHigh = high - (priceRange * 0.382) // 38.2% retracement
		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}
	} else {
		// For support zones (bullish market order blocks)
		// Create zone in the lower portion of the range (where price might retrace to)
		low := math.Min(candlePrice, extremePoint)
		zoneLow = low + (priceRange * 0.236)  // 23.6% retracement
		zoneHigh = low + (priceRange * 0.382) // 38.2% retracement
		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}
	}

	return &RawPOIZone{
		ZoneLow:   zoneLow,
		ZoneHigh:  zoneHigh,
		ZoneType:  zoneType,
		POICandle: &candle,
	}
}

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
