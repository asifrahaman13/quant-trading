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

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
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

// StructureChangeContext holds information about structure changes
type StructureChangeContext struct {
	PreviousDirection   string    `json:"previous_direction"`
	ChangeDetectedAt    time.Time `json:"change_detected_at"`
	BreakoutPrice       float64   `json:"breakout_price"`
	ConfirmationCandles int       `json:"confirmation_candles"`
}

// InvalidatedZone represents a zone that was invalidated due to structure change
type InvalidatedZone struct {
	Price         float64   `json:"price"`
	Type          string    `json:"type"`   // "resistance", "support"
	Reason        string    `json:"reason"` // "structure_change", "breakout"
	InvalidatedAt time.Time `json:"invalidated_at"`
}

// ZoneManager tracks zone invalidation and regeneration
type ZoneManager struct {
	mutex            sync.RWMutex
	symbolDirections map[string]string            // symbol -> last direction
	invalidatedZones map[string][]InvalidatedZone // symbol -> invalidated zones
}

// LiquidationZone represents a POI zone with full metadata.
type LiquidationZone struct {
	Low             float64
	High            float64
	RawLow          float64
	RawHigh         float64
	Type            string // "support", "resistance"
	ZoneType        string // "normal_support", "breakout_support", etc.
	Direction       string
	Confidence      float64
	CandlesAnalyzed int
	LastPrice       float64
	SizePercent     float64
	OriginCandle    *repository.CandleData
	// New fields for structure change context
	Origin    string    `json:"origin"` // "normal_generation", "structure_change_breakout", etc.
	CreatedAt time.Time `json:"created_at"`
}

// LiquidationResult holds the result of liquidation zone analysis.
type LiquidationResult struct {
	Symbol    string
	Direction string
	Zones     []LiquidationZone
	Success   bool
}

// Service is the Liquidation Zone Service (Service B).
type Service struct {
	config      LiquidationConfig
	symbols     []string
	redis       *repository.RedisRepository
	api         *exchange.CoinDCXAPI
	logger      *logger.Logger
	zoneManager *ZoneManager
}

// NewService creates a new Liquidation Service.
func NewService(cfg *config.Config, creds *config.APICredentials, log *logger.Logger) (*Service, error) {
	// Setup Redis
	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: cfg.Redis.KeyPrefix,
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	// Setup API
	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true,
	)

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
		Str("timeframe", liqCfg.Timeframe).
		Int("symbols", len(cfg.Market.Symbols)).
		Int("liquidation_ttl", liqCfg.LiquidationTTL).
		Int("max_candles", liqCfg.MaxCandles).
		Str("fvg_zones", fvgStatus).
		Msg("🚀 Liquidation Service (Service B) initialized")

	return &Service{
		config:  liqCfg,
		symbols: cfg.Market.Symbols,
		redis:   redis,
		api:     api,
		logger:  log,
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

	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones found")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Get current price for context-aware zone selection
	currentPrice := closedCandles[len(closedCandles)-1].Close

	// Select the most relevant zone based on price context
	selectedZone := s.selectRelevantZone(zones, direction, currentPrice, symbol)
	if selectedZone == nil {
		log.Debug().Msg("No relevant zone found after price-context filtering")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Publish only the selected relevant zone to Redis
	if err := s.publishLiquidationData(ctx, symbol, directionData, []LiquidationZone{*selectedZone}); err != nil {
		log.Error().Err(err).Msg("Failed to publish liquidation data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Zones: zones, Success: false}
	}

	return LiquidationResult{Symbol: symbol, Direction: direction, Zones: []LiquidationZone{*selectedZone}, Success: true}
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

	if direction == "bearish" {
		// For bearish markets: select resistance zones where zone.High >= current price
		// This ensures the resistance is above or at current price level
		for _, zone := range zones {
			if zone.ZoneType == "resistance" && zone.High >= currentPrice {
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
	} else if direction == "bullish" {
		// For bullish markets: select support zones where zone.Low <= current price
		// This ensures the support is below or at current price level
		for _, zone := range zones {
			if zone.ZoneType == "support" && zone.Low <= currentPrice {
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
	} else if direction == "ranged" {
		// For ranged markets: accept both valid resistance (above) and support (below) zones
		for _, zone := range zones {
			isValid := false
			if zone.ZoneType == "resistance" && zone.High >= currentPrice {
				isValid = true
				log.Debug().
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Float64("distance", zone.Low-currentPrice).
					Msg("✅ Valid resistance zone (above current price)")
			} else if zone.ZoneType == "support" && zone.Low <= currentPrice {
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
					Bool("resistance_valid", zone.ZoneType == "resistance" && zone.High >= currentPrice).
					Bool("support_valid", zone.ZoneType == "support" && zone.Low <= currentPrice).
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
		if zone.ZoneType == "resistance" {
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
	candles core.CandleSlice,
	direction string,
	directionData *repository.DirectionData,
	symbol string,
) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 ENTERING findLiquidationZones")

	if len(candles) < 10 {
		return nil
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

type rawPOIZone struct {
	zoneLow   float64
	zoneHigh  float64
	zoneType  string
	poiCandle *core.Candle
}

// buildFibonacciRetracementPOIZones builds fib retracement POI zones:
// - Bullish: for each swing low, take next swing high => retracement zone [0.618, 0.786] of the move.
// - Bearish: for each swing high, take next swing low => retracement zone [0.618, 0.786] of the move.
//
// Zone boundaries:
// - Bullish (support): [high - range*0.786, high - range*0.618]
// - Bearish (resistance): [low + range*0.618, low + range*0.786]
func buildFibonacciRetracementPOIZones(
	candles core.CandleSlice,
	swingHighs []core.SwingPoint,
	swingLows []core.SwingPoint,
	direction string,
	fibLow float64,
	fibHigh float64,
	maxSupportZones int,
	maxResistanceZones int,
) []rawPOIZone {
	if direction != "bullish" && direction != "bearish" {
		return nil
	}

	// Ensure swings are processed chronologically.
	highs := make([]core.SwingPoint, len(swingHighs))
	copy(highs, swingHighs)
	lows := make([]core.SwingPoint, len(swingLows))
	copy(lows, swingLows)

	sort.Slice(highs, func(i, j int) bool { return highs[i].Index < highs[j].Index })
	sort.Slice(lows, func(i, j int) bool { return lows[i].Index < lows[j].Index })

	var zones []rawPOIZone

	if direction == "bullish" {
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

			var poi *core.Candle
			if h.Index >= 0 && h.Index < len(candles) {
				poi = &candles[h.Index]
			}

			zones = append(zones, rawPOIZone{
				zoneLow:   zoneLow,
				zoneHigh:  zoneHigh,
				zoneType:  "support",
				poiCandle: poi,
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

		var poi *core.Candle
		if lo.Index >= 0 && lo.Index < len(candles) {
			poi = &candles[lo.Index]
		}

		zones = append(zones, rawPOIZone{
			zoneLow:   zoneLow,
			zoneHigh:  zoneHigh,
			zoneType:  "resistance",
			poiCandle: poi,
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
	raw rawPOIZone,
	direction string,
	candleCount int,
	lastPrice float64,
) *LiquidationZone {
	zoneLow := raw.zoneLow
	zoneHigh := raw.zoneHigh
	zoneType := raw.zoneType

	if zoneType == "" {
		if direction == "bullish" {
			zoneType = "support"
		} else {
			zoneType = "resistance"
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
	var originCandle *repository.CandleData
	if raw.poiCandle != nil {
		originCandle = &repository.CandleData{
			Timestamp: raw.poiCandle.Timestamp.Format(time.RFC3339),
			Open:      raw.poiCandle.Open,
			High:      raw.poiCandle.High,
			Low:       raw.poiCandle.Low,
			Close:     raw.poiCandle.Close,
			Volume:    raw.poiCandle.Volume,
		}
	}

	return &LiquidationZone{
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
				existingZones = append(existingZones, LiquidationZone{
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
					OriginCandle:    zone.OriginCandle,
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
			OriginCandle:    zone.OriginCandle,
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

	return nil
}

// generateStructureAwareLiquidationZones generates zones with structure change awareness
func (s *Service) generateStructureAwareLiquidationZones(candles core.CandleSlice, direction string, symbol string) []LiquidationZone {
	s.logger.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🎯 Generating structure-aware liquidation zones")
	// Use existing logic with swing validation to ensure real movement
	return s.generateZonesFromExistingLogic(candles, direction)
}

// invalidatePreviousZones marks previous zones as invalid
func (s *Service) invalidatePreviousZones(symbol, previousDirection string) {
	if !s.config.ZoneManagement.StructureChangeHandling.InvalidatePreviousZones {
		return
	}

	s.zoneManager.mutex.Lock()
	defer s.zoneManager.mutex.Unlock()

	invalidationReason := fmt.Sprintf("structure_change_%s_to_new", previousDirection)

	// Create invalidation records (for tracking purposes)
	if s.zoneManager.invalidatedZones[symbol] == nil {
		s.zoneManager.invalidatedZones[symbol] = make([]InvalidatedZone, 0)
	}

	invalidation := InvalidatedZone{
		Reason:        invalidationReason,
		InvalidatedAt: time.Now(),
	}

	s.zoneManager.invalidatedZones[symbol] = append(s.zoneManager.invalidatedZones[symbol], invalidation)

	s.logger.Info().
		Str("symbol", symbol).
		Str("previous_direction", previousDirection).
		Str("reason", invalidationReason).
		Msg("🚫 Previous zones invalidated")
}

// generatePostStructureChangeZones creates zones after structure change
func (s *Service) generatePostStructureChangeZones(candles core.CandleSlice, newDirection, oldDirection string, symbol string) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Focus on recent price action for new structure
	lookback := s.config.ZoneManagement.StructureChangeHandling.PostChangeLookback
	if lookback > len(candles) {
		lookback = len(candles)
	}
	recentCandles := candles.Tail(lookback)

	switch newDirection {
	case "bullish":
		zones = append(zones, s.generateBullishSupportZones(recentCandles, oldDirection, symbol)...)
	case "bearish":
		zones = append(zones, s.generateBearishResistanceZones(recentCandles, oldDirection, symbol)...)
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("new_direction", newDirection).
		Int("new_zones_count", len(zones)).
		Msg("Generated post-structure-change zones")

	return zones
}

// generateBullishSupportZones creates support zones for new bullish structure
func (s *Service) generateBullishSupportZones(candles core.CandleSlice, previousDirection string, symbol string) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Find swing points in recent price action
	swingCfg := core.SwingConfig{Lookback: 5}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	// 1. BREAKOUT ZONE: The area where structure broke (becomes support)
	if s.config.ZoneManagement.StructureChangeHandling.IncludeBreakoutZone {
		breakoutZone := s.identifyBreakoutZone(candles, swingHighs, symbol)
		if breakoutZone != nil {
			zones = append(zones, *breakoutZone)
		}
	}

	// 2. RECENT SWING LOWS: Lows that were respected during the breakout move
	recentLowZones := s.createSupportFromRecentLows(swingLows, candles)
	zones = append(zones, recentLowZones...)

	// 3. FIBONACCI RETRACEMENTS: From the bullish moves that created the structure change
	fibZones := s.createFibRetracementZones(candles, swingHighs, swingLows, "bullish")
	zones = append(zones, fibZones...)

	return zones
}

// generateBearishResistanceZones creates resistance zones for new bearish structure
func (s *Service) generateBearishResistanceZones(candles core.CandleSlice, previousDirection string, symbol string) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Find swing points in recent price action
	swingCfg := core.SwingConfig{Lookback: 5}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	// 1. BREAKOUT ZONE: The area where structure broke (becomes resistance)
	if s.config.ZoneManagement.StructureChangeHandling.IncludeBreakoutZone {
		breakoutZone := s.identifyBreakoutZoneBearish(candles, swingLows, symbol)
		if breakoutZone != nil {
			zones = append(zones, *breakoutZone)
		}
	}

	// 2. RECENT SWING HIGHS: Highs that were respected during the breakout move
	recentHighZones := s.createResistanceFromRecentHighs(swingHighs, candles)
	zones = append(zones, recentHighZones...)

	// 3. FIBONACCI RETRACEMENTS: From the bearish moves that created the structure change
	fibZones := s.createFibRetracementZones(candles, swingHighs, swingLows, "bearish")
	zones = append(zones, fibZones...)

	return zones
}

// identifyBreakoutZone identifies breakout area that becomes new support
func (s *Service) identifyBreakoutZone(candles core.CandleSlice, swingHighs []core.SwingPoint, symbol string) *LiquidationZone {
	if len(swingHighs) < 2 {
		return nil
	}

	// Find the high that was likely broken for structure change
	var breakoutHigh *core.SwingPoint
	currentPrice := candles[len(candles)-1].Close

	for i := len(swingHighs) - 1; i >= 0; i-- {
		if swingHighs[i].Price < currentPrice {
			breakoutHigh = &swingHighs[i]
			break
		}
	}

	if breakoutHigh == nil {
		return nil
	}

	// Create support zone around the breakout area
	breakoutCandle := candles[breakoutHigh.Index]
	zoneLow := math.Min(breakoutCandle.Open, breakoutCandle.Close)
	zoneHigh := breakoutCandle.High

	s.logger.Debug().
		Str("symbol", symbol).
		Float64("zone_low", zoneLow).
		Float64("zone_high", zoneHigh).
		Msg("Created breakout support zone")

	return &LiquidationZone{
		Low:         zoneLow,
		High:        zoneHigh,
		Type:        "support",
		ZoneType:    "support", // Keep simple for Service C compatibility
		Confidence:  s.config.ZoneManagement.StructureChangeHandling.BreakoutZoneConfidence,
		SizePercent: ((zoneHigh - zoneLow) / candles[len(candles)-1].Close) * 100,
		Origin:      "structure_change_breakout",
		CreatedAt:   time.Now(),
	}
}

// identifyBreakoutZoneBearish identifies breakout area that becomes new resistance
func (s *Service) identifyBreakoutZoneBearish(candles core.CandleSlice, swingLows []core.SwingPoint, symbol string) *LiquidationZone {
	if len(swingLows) < 2 {
		return nil
	}

	// Find the low that was likely broken for structure change
	var breakoutLow *core.SwingPoint
	currentPrice := candles[len(candles)-1].Close

	for i := len(swingLows) - 1; i >= 0; i-- {
		if swingLows[i].Price > currentPrice {
			breakoutLow = &swingLows[i]
			break
		}
	}

	if breakoutLow == nil {
		return nil
	}

	// Create resistance zone around the breakout area
	breakoutCandle := candles[breakoutLow.Index]
	zoneHigh := math.Max(breakoutCandle.Open, breakoutCandle.Close)
	zoneLow := breakoutCandle.Low

	s.logger.Debug().
		Str("symbol", symbol).
		Float64("zone_low", zoneLow).
		Float64("zone_high", zoneHigh).
		Msg("Created breakout resistance zone")

	return &LiquidationZone{
		Low:         zoneLow,
		High:        zoneHigh,
		Type:        "resistance",
		ZoneType:    "resistance", // Keep simple for Service C compatibility
		Confidence:  s.config.ZoneManagement.StructureChangeHandling.BreakoutZoneConfidence,
		SizePercent: ((zoneHigh - zoneLow) / candles[len(candles)-1].Close) * 100,
		Origin:      "structure_change_breakout",
		CreatedAt:   time.Now(),
	}
}

// createSupportFromRecentLows creates support zones from recent swing lows
func (s *Service) createSupportFromRecentLows(swingLows []core.SwingPoint, candles core.CandleSlice) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Only use the most recent 2-3 swing lows
	recentLows := swingLows
	if len(swingLows) > 3 {
		recentLows = swingLows[len(swingLows)-3:]
	}

	for _, low := range recentLows {
		lowCandle := candles[low.Index]

		// Calculate zone size as percentage of current price
		currentPrice := candles[len(candles)-1].Close
		zoneSize := math.Max(lowCandle.Open, lowCandle.Close) - lowCandle.Low
		sizePercent := (zoneSize / currentPrice) * 100

		zones = append(zones, LiquidationZone{
			Low:         lowCandle.Low,
			High:        math.Max(lowCandle.Open, lowCandle.Close),
			Type:        "support",
			ZoneType:    "support", // Keep simple for Service C compatibility
			Confidence:  0.7,
			SizePercent: sizePercent,
			Origin:      "recent_swing_low",
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// createResistanceFromRecentHighs creates resistance zones from recent swing highs
func (s *Service) createResistanceFromRecentHighs(swingHighs []core.SwingPoint, candles core.CandleSlice) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Only use the most recent 2-3 swing highs
	recentHighs := swingHighs
	if len(swingHighs) > 3 {
		recentHighs = swingHighs[len(swingHighs)-3:]
	}

	for _, high := range recentHighs {
		highCandle := candles[high.Index]

		// Calculate zone size as percentage of current price
		currentPrice := candles[len(candles)-1].Close
		zoneSize := highCandle.High - math.Min(highCandle.Open, highCandle.Close)
		sizePercent := (zoneSize / currentPrice) * 100

		zones = append(zones, LiquidationZone{
			Low:         math.Min(highCandle.Open, highCandle.Close),
			High:        highCandle.High,
			Type:        "resistance",
			ZoneType:    "resistance", // Keep simple for Service C compatibility
			Confidence:  0.7,
			SizePercent: sizePercent,
			Origin:      "recent_swing_high",
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// createFibRetracementZones creates Fibonacci retracement zones for new structure
func (s *Service) createFibRetracementZones(candles core.CandleSlice, swingHighs, swingLows []core.SwingPoint, direction string) []LiquidationZone {
	// Get raw zones from existing fibonacci retracement logic
	rawZones := buildFibonacciRetracementPOIZones(
		candles,
		swingHighs,
		swingLows,
		direction,
		s.config.FibRetracementLow,
		s.config.FibRetracementHigh,
		s.config.BullishMaxSupportZones,
		s.config.BearishMaxResistanceZones,
	)

	// Convert raw zones to LiquidationZone format
	zones := make([]LiquidationZone, 0, len(rawZones))
	lastPrice := candles[len(candles)-1].Close

	for _, raw := range rawZones {
		// Calculate zone size as percentage of current price
		zoneSize := raw.zoneHigh - raw.zoneLow
		sizePercent := (zoneSize / lastPrice) * 100

		zones = append(zones, LiquidationZone{
			Low:         raw.zoneLow,
			High:        raw.zoneHigh,
			Type:        raw.zoneType,
			ZoneType:    raw.zoneType, // Keep simple "support" or "resistance" for Service C compatibility
			Confidence:  0.7,
			SizePercent: sizePercent,
			Origin:      "fibonacci_retracement",
			CreatedAt:   time.Now(),
			LastPrice:   lastPrice,
		})
	}

	return zones
}

// generateNormalLiquidationZones generates zones using existing logic
func (s *Service) generateNormalLiquidationZones(candles core.CandleSlice, direction string) []LiquidationZone {
	// This is the existing zone generation logic
	// We'll call the existing analyzeSymbol logic here
	return s.generateZonesFromExistingLogic(candles, direction)
}

// generateZonesFromExistingLogic uses the existing zone generation
func (s *Service) generateZonesFromExistingLogic(candles core.CandleSlice, direction string) []LiquidationZone {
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

	var rawZones []rawPOIZone

	if direction == "ranged" {
		// For ranged markets, use validated swing-based POI zones
		poiZones := core.CreatePOIZonesFromSwings(
			candles, validSwingHighs, validSwingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)
		for _, pz := range poiZones {
			rawZones = append(rawZones, rawPOIZone{
				zoneLow:   pz.ZoneLow,
				zoneHigh:  pz.ZoneHigh,
				zoneType:  pz.ZoneType,
				poiCandle: pz.POICandle,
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
		zoneSize := raw.zoneHigh - raw.zoneLow
		sizePercent := (zoneSize / currentPrice) * 100

		zones = append(zones, LiquidationZone{
			Low:         raw.zoneLow,
			High:        raw.zoneHigh,
			Type:        raw.zoneType,
			ZoneType:    raw.zoneType, // Just "support" or "resistance"
			Confidence:  0.8,
			SizePercent: sizePercent,
			Origin:      "normal_generation",
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// applyZoneLimits applies final zone limits to ensure only the most recent zones are kept
func (s *Service) applyZoneLimits(rawZones []rawPOIZone, direction string) []rawPOIZone {
	if len(rawZones) == 0 {
		return rawZones
	}

	s.logger.Debug().
		Str("direction", direction).
		Int("input_zones", len(rawZones)).
		Msg("🔢 Applying zone limits")

	// Separate zones by type
	var supportZones []rawPOIZone
	var resistanceZones []rawPOIZone

	for _, zone := range rawZones {
		if zone.zoneType == "support" {
			supportZones = append(supportZones, zone)
		} else if zone.zoneType == "resistance" {
			resistanceZones = append(resistanceZones, zone)
		}
	}

	s.logger.Debug().
		Int("support_zones", len(supportZones)).
		Int("resistance_zones", len(resistanceZones)).
		Msg("🔢 Zone separation")

	// Sort zones by POI candle index to keep the most recent ones
	// (zones with higher indices are more recent)
	sortZonesByRecency := func(zones []rawPOIZone) {
		sort.Slice(zones, func(i, j int) bool {
			// Handle nil poiCandle cases
			if zones[i].poiCandle == nil && zones[j].poiCandle == nil {
				return false
			}
			if zones[i].poiCandle == nil {
				return false // nil comes first (older)
			}
			if zones[j].poiCandle == nil {
				return true // non-nil comes later (newer)
			}
			// Sort by timestamp - newer timestamps come later
			return zones[i].poiCandle.Timestamp.Before(zones[j].poiCandle.Timestamp)
		})
	}

	sortZonesByRecency(supportZones)
	sortZonesByRecency(resistanceZones)

	// Apply limits based on market direction
	var limitedZones []rawPOIZone

	switch direction {
	case "bullish":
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
	case "bearish":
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
func (s *Service) generateNormalLiquidationZonesFromDirectionData(candles core.CandleSlice, direction string, directionData *repository.DirectionData) []LiquidationZone {
	s.logger.Info().Msg("DIRECTIONDATA: generateNormalLiquidationZonesFromDirectionData called")
	// Convert filtered swings from direction data
	swingHighs := make([]core.SwingPoint, len(directionData.FilteredHighs))
	for i, h := range directionData.FilteredHighs {
		swingHighs[i] = core.SwingPoint{Index: h.Index, Price: h.Price}
	}
	swingLows := make([]core.SwingPoint, len(directionData.FilteredLows))
	for i, l := range directionData.FilteredLows {
		swingLows[i] = core.SwingPoint{Index: l.Index, Price: l.Price}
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
	var rawZones []rawPOIZone

	if direction == "ranged" {
		poiZones := core.CreatePOIZonesFromSwings(
			candles, swingHighs, swingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)
		for _, pz := range poiZones {
			rawZones = append(rawZones, rawPOIZone{
				zoneLow:   pz.ZoneLow,
				zoneHigh:  pz.ZoneHigh,
				zoneType:  pz.ZoneType,
				poiCandle: pz.POICandle,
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
func (s *Service) validateSwingHighs(swingHighs, swingLows []core.SwingPoint, candles core.CandleSlice, direction string) []core.SwingPoint {
	s.logger.Info().Msg("VALIDATESWING: validateSwingHighs called")
	s.logger.Debug().Int("input_highs", len(swingHighs)).Int("input_lows", len(swingLows)).Str("direction", direction).Msg("SWING_VALIDATION: Starting swing highs validation")

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		s.logger.Debug().Msg("❌ No swing points to validate - returning original highs")
		return swingHighs // No validation possible
	}

	var validHighs []core.SwingPoint

	for _, swingHigh := range swingHighs {
		// Find the previous swing low (before this swing high)
		var prevSwingLow *core.SwingPoint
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

		if hasRealMovement || direction != "bearish" {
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
func (s *Service) validateSwingLows(swingHighs, swingLows []core.SwingPoint, candles core.CandleSlice, direction string) []core.SwingPoint {
	s.logger.Debug().Int("input_highs", len(swingHighs)).Int("input_lows", len(swingLows)).Str("direction", direction).Msg("🔍 Starting swing lows validation")

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		s.logger.Debug().Msg("❌ No swing points to validate - returning original lows")
		return swingLows // No validation possible
	}

	var validLows []core.SwingPoint

	for _, swingLow := range swingLows {
		// Find the previous swing high (before this swing low)
		var prevSwingHigh *core.SwingPoint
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

		if hasRealMovement || direction != "bullish" {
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
func (s *Service) buildOrderBlockLiquidityZones(candles core.CandleSlice, validSwingHighs, validSwingLows []core.SwingPoint, direction string) []rawPOIZone {
	s.logger.Debug().
		Str("direction", direction).
		Int("swing_highs", len(validSwingHighs)).
		Int("swing_lows", len(validSwingLows)).
		Msg("🎯 Building Order Block liquidity zones")

	var zones []rawPOIZone

	if direction == "bearish" {
		// For bearish market: find aggressive moves that broke structure by taking out lows
		zones = append(zones, s.findBearishOrderBlocks(candles, validSwingHighs, validSwingLows)...)
	} else if direction == "bullish" {
		// For bullish market: find aggressive moves that broke structure by taking out highs
		zones = append(zones, s.findBullishOrderBlocks(candles, validSwingHighs, validSwingLows)...)
	}

	s.logger.Debug().
		Int("order_block_zones", len(zones)).
		Str("direction", direction).
		Msg("🎯 Order Block zones generated")

	return zones
}

// findBearishOrderBlocks finds THE main order block for bearish markets
// Looks for THE most significant structure break and traces back to THE order block that caused it
func (s *Service) findBearishOrderBlocks(candles core.CandleSlice, validSwingHighs, validSwingLows []core.SwingPoint) []rawPOIZone {
	var zones []rawPOIZone

	// Find THE most significant structure break (lowest point reached)
	significantBreak := s.findMostSignificantBreak(candles, validSwingLows, "bearish")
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
	orderBlockCandle := s.findMainOrderBlock(candles, significantBreak, "bearish")
	if orderBlockCandle == -1 {
		s.logger.Debug().Msg("❌ No order block candle found for significant break")
		return zones
	}

	// Create THE order block zone
	zone := s.createOrderBlockZone(candles, orderBlockCandle, significantBreak.ExtremePoint, "resistance")
	if zone != nil {
		zones = append(zones, *zone)
		s.logger.Debug().
			Int("order_block_index", orderBlockCandle).
			Float64("order_block_price", candles[orderBlockCandle].Close).
			Float64("extreme_point", significantBreak.ExtremePoint).
			Float64("zone_low", zone.zoneLow).
			Float64("zone_high", zone.zoneHigh).
			Msg("✅ THE Bearish Order Block zone created")
	}

	return zones
}

// findBullishOrderBlocks finds THE main order block for bullish markets
// Looks for THE most significant structure break and traces back to THE order block that caused it
func (s *Service) findBullishOrderBlocks(candles core.CandleSlice, validSwingHighs, validSwingLows []core.SwingPoint) []rawPOIZone {
	var zones []rawPOIZone

	// Find THE most significant structure break (highest point reached)
	significantBreak := s.findMostSignificantBreak(candles, validSwingHighs, "bullish")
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
	orderBlockCandle := s.findMainOrderBlock(candles, significantBreak, "bullish")
	if orderBlockCandle == -1 {
		s.logger.Debug().Msg("❌ No order block candle found for significant break")
		return zones
	}

	// Create THE order block zone
	zone := s.createOrderBlockZone(candles, orderBlockCandle, significantBreak.ExtremePoint, "support")
	if zone != nil {
		zones = append(zones, *zone)
		s.logger.Debug().
			Int("order_block_index", orderBlockCandle).
			Float64("order_block_price", candles[orderBlockCandle].Close).
			Float64("extreme_point", significantBreak.ExtremePoint).
			Float64("zone_low", zone.zoneLow).
			Float64("zone_high", zone.zoneHigh).
			Msg("✅ THE Bullish Order Block zone created")
	}

	return zones
}

// StructureBreak represents a significant market structure break
type StructureBreak struct {
	SwingPrice   float64 // The structure level that was broken
	SwingIndex   int     // Index of the swing point
	BreakIndex   int     // Index where the break occurred
	ExtremePoint float64 // The most extreme point reached after the break
}

// findMostSignificantBreak finds THE most significant structure break in the given swings
func (s *Service) findMostSignificantBreak(candles core.CandleSlice, swingPoints []core.SwingPoint, direction string) *StructureBreak {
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
func (s *Service) findMainOrderBlock(candles core.CandleSlice, structureBreak *StructureBreak, direction string) int {
	// Start from the break point and work backwards to find the consolidation area
	// Look for the range where price consolidated before the aggressive move

	consolidationStart := s.findConsolidationStart(candles, structureBreak, direction)
	if consolidationStart == -1 {
		return -1
	}

	// Within the consolidation area, find THE order block candle
	if direction == "bearish" {
		// Find the last significant green candle in consolidation (where buying orders were placed)
		return s.findLastSignificantOpposingCandle(candles, consolidationStart, structureBreak.BreakIndex, "green")
	} else {
		// Find the last significant red candle in consolidation (where selling orders were placed)
		return s.findLastSignificantOpposingCandle(candles, consolidationStart, structureBreak.BreakIndex, "red")
	}
}

// findConsolidationStart finds where the consolidation/accumulation phase started before the breakout
func (s *Service) findConsolidationStart(candles core.CandleSlice, structureBreak *StructureBreak, direction string) int {
	// Look backwards from break to find where price started consolidating
	consolidationRange := (structureBreak.SwingPrice * 0.02) // 2% range for consolidation detection

	for i := structureBreak.BreakIndex - 1; i > structureBreak.SwingIndex; i-- {
		if direction == "bearish" {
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
func (s *Service) findLastSignificantOpposingCandle(candles core.CandleSlice, startIndex, endIndex int, candleColor string) int {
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
func (s *Service) findStructureBreakDetails(candles core.CandleSlice, swingIndex int, swingPrice float64, direction string) (breakIndex int, extremePoint float64) {
	// Look for breaks after the swing point
	for i := swingIndex + 1; i < len(candles); i++ {
		if direction == "bearish" {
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
		} else if direction == "bullish" {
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

// findAggressiveMoveStart traces back to find where the aggressive move leading to structure break started
func (s *Service) findAggressiveMoveStart(candles core.CandleSlice, swingIndex, breakIndex int, direction string) int {
	// Start from break index and work backwards to find consolidation/opposing movement
	for i := breakIndex - 1; i > swingIndex; i-- {
		if direction == "bearish" {
			// Look for the last candle that was not part of aggressive downward move
			// (e.g., green candle or significant consolidation)
			if candles[i].Close > candles[i].Open { // Green candle
				return i + 1 // Aggressive move started after this green candle
			}
		} else if direction == "bullish" {
			// Look for the last candle that was not part of aggressive upward move
			// (e.g., red candle or significant consolidation)
			if candles[i].Close < candles[i].Open { // Red candle
				return i + 1 // Aggressive move started after this red candle
			}
		}
	}
	return swingIndex + 1 // Default to right after swing point
}

// findLastOpposingCandle finds the last candle of opposite color before/at the given index
func (s *Service) findLastOpposingCandle(candles core.CandleSlice, startIndex int, candleColor string) int {
	// Look backwards from startIndex to find the last opposing candle
	for i := startIndex; i >= 0; i-- {
		if candleColor == "green" && candles[i].Close > candles[i].Open {
			return i // Found green candle
		}
		if candleColor == "red" && candles[i].Close < candles[i].Open {
			return i // Found red candle
		}
	}
	return -1 // Not found
}

// createOrderBlockZone creates fibonacci retracement zone from order block candle to extreme point
func (s *Service) createOrderBlockZone(candles core.CandleSlice, candleIndex int, extremePoint float64, zoneType string) *rawPOIZone {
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

	if zoneType == "resistance" {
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

	return &rawPOIZone{
		zoneLow:   zoneLow,
		zoneHigh:  zoneHigh,
		zoneType:  zoneType,
		poiCandle: &candle,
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
