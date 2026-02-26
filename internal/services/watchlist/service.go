// Package watchlist implements the Watchlist Service.
// It detects CHOCH, FVG, and Order Block patterns and publishes them to Redis for the Watcher service.
package watchlist

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"golang.org/x/time/rate"
)

// Type aliases for backward compatibility - data structs are now in models package
type SLType = models.SLType
type OrderType = models.OrderType
type TPBracket = models.TPBracket
type PatternTPConfig = models.PatternTPConfig
type TradeResult = models.TradeResult
type PriorityType = models.PriorityType

// Re-export constants for backward compatibility
const (
	SLTypeBehindCandle  = models.SLTypeBehindCandle
	SLTypeLiquidityZone = models.SLTypeLiquidityZone
	OrderTypeMarket     = models.OrderTypeMarket
	OrderTypeLimit      = models.OrderTypeLimit
	PriorityExpectancy  = models.PriorityExpectancy
	PriorityFillRate    = models.PriorityFillRate
)

// PotentialTrade represents a trade candidate found during analysis.
// Used to collect and prioritize trades before execution.
type PotentialTrade struct {
	Symbol           string
	Pattern          *models.PatternResult
	Zone             models.LiquidationZoneCacheData
	ZoneIdx          int
	MarketStructure  string
	MarketPrice      interfaces.TickerResult
	LiquidityTargets *models.LiquidityTargetsCacheData
	OrderType        OrderType // Limit or Market
	IsCHOCHFallback  bool      // True if this is a CHOCH direct entry fallback

	// Pre-calculated trade parameters for prioritization
	EntryPrice       float64
	SLPrice          float64
	TPPrice          float64
	SLDistancePct    float64
	TPDistancePct    float64 // Used for expectancy prioritization (higher = better potential)
	EntryDistancePct float64 // Distance from current price to entry (for fill rate prioritization)
	RiskReward       float64
	TPSource         string
}

// ExecutionConfig holds configuration for execution service.
type ExecutionConfig struct {
	Timeframe               string
	ExecutionTTL            int
	AnalysisIntervalSeconds int
	Leverage                int

	// Execution toggle - if false, skip order placement (dry run mode)
	ExecutionEnabled bool

	// Pattern detection
	PatternConfig models.PatternConfig

	// SL/TP settings
	SLType                    models.SLType
	SLBufferPercent           float64
	ConfirmationMarginPercent float64
	TradeAmountUSDT           float64

	// SMC-based Risk Management (TP from liquidity targets)
	MinRiskRewardRatio          float64 // Minimum R:R to take trade
	MaxSLDistancePct            float64 // Max SL distance (skip if exceeded)
	MinSLDistancePct            float64 // Min SL distance (skip if too tight)
	MaxTPDistancePct            float64 // Max TP distance (0 = no limit)
	AllowNoLiquidityTarget      bool    // Allow trades when no liquidity target found
	DefaultTPRiskRewardMultiple float64 // Default R:R multiplier when no liquidity target

	// Trade prioritization
	PriorityType PriorityType // "expectancy" or "fill_rate"

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// Order type
	OrderType models.OrderType

	// Per-symbol cooldown after placing an order
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

	// API Rate Limiting
	APIRateLimiting config.APIRateLimitingConfig

	// Worker pool configuration
	MaxWorkers int
}

// Service is the Execution Service (Service C).
type Service struct {
	config       ExecutionConfig
	exchangeName string // Name of the exchange this service is running for
	symbols      []string
	redis        *repository.RedisRepository
	api          interfaces.ExchangeAPI // Use centralized interface
	logger       *logger.Logger
	mongo        *repository.MongoDBStorage
	rateLimiter  *rate.Limiter // API rate limiter shared across all goroutines
}

// Compile-time interface verification
var _ interfaces.ExecutionService = (*Service)(nil)

// NewServiceForExchange creates a new Execution Service for a specific exchange.
// This is the primary constructor for creating execution services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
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

	smc := cfg.Strategy.SmartMoneyExecution
	risk := cfg.RiskManagement

	// Debug log function for pattern detection
	debugLogFunc := func(msg string, fields map[string]any) {
		ev := log.Debug().Str("component", "pattern")
		for k, v := range fields {
			ev = ev.Interface(k, v)
		}
		ev.Msg(msg)
	}

	// Build pattern config directly from config values - NO defaults
	patternCfg := models.PatternConfig{
		CHOCHEnabled:                          smc.CHOCHEnabled,
		CHOCHTimeframe:                        smc.CHOCHTimeframe,
		CHOCHCandles:                          smc.CHOCHCandles,
		CHOCHAnalysisCandles:                  smc.CHOCHAnalysisCandles,
		CHOCHSwingLookback:                    smc.CHOCHSwingLookback,
		CHOCHRequireLiquidationZoneTouch:      smc.CHOCHRequireLiquidationZoneTouch,
		CHOCHAsDirectEntry:                    smc.CHOCHAsDirectEntry,
		CHOCHOnlyDirectEntry:                  smc.CHOCHOnlyDirectEntry,
		CHOCHEntryLevelPct:                    smc.CHOCHEntryLevelPct,
		CHOCHMaxAgeCandles:                    smc.CHOCHMaxAgeCandles,
		CHOCHConfirmationEnabled:              smc.CHOCHConfirmationEnabled,
		CHOCHConfirmationLookback:             smc.CHOCHConfirmationLookback,
		CHOCHConfirmationRequiredCount:        smc.CHOCHConfirmationRequiredCount,
		OrderBlockEnabled:                     smc.OrderBlockEnabled,
		OrderBlockRequireLiquidationZoneTouch: smc.OrderBlockRequireLiquidationZoneTouch,
		OrderBlockEntryLevelPct:               smc.OrderBlockEntryLevelPct,
		OrderBlockMinImpulsive:                smc.OrderBlockMinImpulsive,
		OrderBlockMaxLookback:                 smc.OrderBlockMaxLookback,
		OrderBlockDisplacementMult:            smc.OrderBlockDisplacementMult,
		OrderBlockMaxOppositeInMove:           smc.OrderBlockMaxOppositeInMove,
		FVGEnabled:                            smc.FVGEnabled,
		FVGRequireLiquidationZoneTouch:        smc.FVGRequireLiquidationZoneTouch,
		FVGEntryLevelPct:                      smc.FVGEntryLevelPct,
		FVGMinGapATRPct:                       smc.FVGMinGapATRPct,
		AggressiveEntryEnabled:                smc.AggressiveEntryEnabled,
		AggressiveEntryLevelPct:               smc.AggressiveEntryLevelPct,
		AggressiveMinGapATRPct:                smc.AggressiveMinGapATRPct,
		AggressiveMaxLookback:                 smc.AggressiveMaxLookback,
		SLBufferPercent:                       smc.SLBufferPercent,
		LiquidityInvalidation: models.LiquidityInvalidationConfig{
			Enabled:                 smc.LiquidityInvalidationEnabled,
			CloseBeyondEnabled:      smc.LiquidityCloseBeyondEnabled,
			SwingRetracementEnabled: smc.LiquiditySwingRetracementEnabled,
			SwingRetracementPct:     smc.LiquiditySwingRetracementPct,
		},
		DebugLog: debugLogFunc,
	}

	// Parse SL type
	slType := SLTypeBehindCandle
	if smc.SLType == "liquidity_zone" {
		slType = SLTypeLiquidityZone
	}

	// Parse order type
	orderType := OrderTypeMarket
	if smc.OrderType == "limit" {
		orderType = OrderTypeLimit
	}

	// Parse priority type
	priorityType := PriorityExpectancy
	if smc.PriorityType == "fill_rate" {
		priorityType = PriorityFillRate
	}

	execCfg := ExecutionConfig{
		Timeframe:                   smc.ExecutionTimeframe,
		ExecutionTTL:                3600,
		AnalysisIntervalSeconds:     cfg.Redis.ExecutionIntervalSeconds,
		Leverage:                    cfg.RiskManagement.Leverage,
		ExecutionEnabled:            smc.ExecutionEnabled,
		PatternConfig:               patternCfg,
		SLType:                      slType,
		SLBufferPercent:             smc.SLBufferPercent,
		ConfirmationMarginPercent:   smc.ConfirmationMarginPercent,
		TradeAmountUSDT:             smc.TradeAmountUSDT,
		MinRiskRewardRatio:          risk.MinRiskRewardRatio,
		MaxSLDistancePct:            risk.MaxSLDistancePct,
		MinSLDistancePct:            risk.MinSLDistancePct,
		MaxTPDistancePct:            risk.MaxTPDistancePct,
		AllowNoLiquidityTarget:      risk.AllowNoLiquidityTarget,
		DefaultTPRiskRewardMultiple: risk.DefaultTPRiskRewardMultiple,
		PriorityType:                priorityType,
		TradeBullishMarkets:         smc.TradeBullishMarkets,
		TradeBearishMarkets:         smc.TradeBearishMarkets,
		TradeRangedMarkets:          smc.TradeRangedMarkets,
		RequireVerifiedZones:        smc.RequireVerifiedZones,
		OrderType:                   orderType,
		TradeCooldownEnabled:        smc.TradeCooldownEnabled,
		TradeCooldownMinutes:        smc.TradeCooldownMinutes,
		APIRateLimiting:             smc.APIRateLimiting,
		MaxWorkers:                  cfg.Redis.MaxWorkers,
	}

	bullish := "✅"
	bearish := "✅"
	ranged := "✅"
	if !execCfg.TradeBullishMarkets {
		bullish = "❌"
	}
	if !execCfg.TradeBearishMarkets {
		bearish = "❌"
	}
	if !execCfg.TradeRangedMarkets {
		ranged = "❌"
	}

	chochStatus := "disabled"
	if patternCfg.CHOCHEnabled {
		chochStatus = "enabled"
	}
	orderBlockStatus := "disabled"
	if patternCfg.OrderBlockEnabled {
		orderBlockStatus = "enabled"
	}

	fvgStatus := "disabled"
	if patternCfg.FVGEnabled {
		fvgStatus = "enabled"
	}

	verificationStatus := "🔓 optional"
	if execCfg.RequireVerifiedZones {
		verificationStatus = "🔒 required"
	}

	log.Info().
		Str("timeframe", execCfg.Timeframe).
		Int("symbols", len(cfg.Market.Symbols)).
		Int("interval", execCfg.AnalysisIntervalSeconds).
		Str("choch", chochStatus).
		Str("order_block", orderBlockStatus).
		Str("fvg", fvgStatus).
		Str("order_type", string(execCfg.OrderType)).
		Str("verification", verificationStatus).
		Str("markets", fmt.Sprintf("Bullish=%s Bearish=%s Ranged=%s", bullish, bearish, ranged)).
		Msg("🚀 Execution Service (Service C) initialized - Pure SMC")

	mongoCfg := repository.MongoDBConfig{
		Enabled:  cfg.MongoDB.Enabled,
		Host:     cfg.MongoDB.Host,
		Port:     cfg.MongoDB.Port,
		Database: cfg.MongoDB.Database,
		Username: cfg.MongoDB.Username,
		Password: cfg.MongoDB.Password,
	}
	mongo := repository.NewMongoDBStorage(mongoCfg, log)
	// Connect only when enabled; log failures (don’t silently ignore).
	if cfg.MongoDB.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := mongo.Connect(ctx); err != nil {
			log.Error().Err(err).Msg("MongoDB connect failed (Mongo persistence disabled for this run)")
		}
	}

	// Initialize API rate limiter if enabled
	var rateLimiter *rate.Limiter
	if execCfg.APIRateLimiting.Enabled {
		rps := float64(execCfg.APIRateLimiting.RequestsPerSecond)
		burst := execCfg.APIRateLimiting.BurstCapacity
		rateLimiter = rate.NewLimiter(rate.Limit(rps), burst)
		log.Info().
			Float64("requests_per_second", rps).
			Int("burst_capacity", burst).
			Msg("API rate limiter enabled")
	} else {
		log.Info().Msg("API rate limiter disabled")
	}

	return &Service{
		config:      execCfg,
		symbols:     cfg.Market.Symbols,
		redis:       redis,
		api:         api,
		logger:      log,
		mongo:       mongo,
		rateLimiter: rateLimiter,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	_ = s.mongo.Close(context.Background())
	return s.redis.Close()
}

// calculateSLTP calculates SL and TP prices using SMC liquidity targets.
// TP is set to the nearest HTF swing point (liquidity target) that meets minimum R:R.
func (s *Service) calculateSLTP(
	direction string,
	entryPrice float64,
	zoneLow, zoneHigh float64,
	patternSLPrice float64,
	liquidityTargets *models.LiquidityTargetsCacheData,
) (slPrice, tpPrice, slDistance, riskReward float64, tpSource string, skip bool) {
	buffer := s.config.SLBufferPercent

	// Calculate SL
	if s.config.SLType == SLTypeBehindCandle && patternSLPrice > 0 {
		// Pattern SL already has buffer applied in pattern detection
		// Use it directly without applying buffer again
		slPrice = patternSLPrice
		slDistance = math.Abs(entryPrice - slPrice)
	} else {
		// Zone-based SL - apply buffer here
		if direction == models.TradeSideLong {
			slPrice = zoneLow * (1 - buffer)
		} else {
			slPrice = zoneHigh * (1 + buffer)
		}
		slDistance = math.Abs(entryPrice - slPrice)
	}

	// Validate SL distance
	slDistancePct := (slDistance / entryPrice) * 100

	// Check minimum SL distance
	if s.config.MinSLDistancePct > 0 && slDistancePct < s.config.MinSLDistancePct {
		return 0, 0, 0, 0, fmt.Sprintf("sl_too_tight:%.2f%%<%.2f%%", slDistancePct, s.config.MinSLDistancePct), true
	}

	// Check maximum SL distance
	if s.config.MaxSLDistancePct > 0 && slDistancePct > s.config.MaxSLDistancePct {
		return 0, 0, 0, 0, fmt.Sprintf("sl_too_wide:%.2f%%>%.2f%%", slDistancePct, s.config.MaxSLDistancePct), true
	}

	// Find TP from liquidity targets - NO defaults, must be set in config
	var tpTarget *models.LiquidityTargetData
	minRR := s.config.MinRiskRewardRatio

	if liquidityTargets != nil {
		if direction == models.TradeSideLong {
			// For long: target sell-side liquidity (swing highs above entry)
			for i := range liquidityTargets.SellSideLiquidity {
				target := &liquidityTargets.SellSideLiquidity[i]
				if target.Price <= entryPrice {
					continue // Must be above entry for long TP
				}
				tpDistance := target.Price - entryPrice
				rr := tpDistance / slDistance
				if rr >= minRR {
					// Check max TP distance
					tpDistPct := (tpDistance / entryPrice) * 100
					if s.config.MaxTPDistancePct > 0 && tpDistPct > s.config.MaxTPDistancePct {
						continue // Too far
					}
					tpTarget = target
					break // Take nearest valid target
				}
			}
		} else {
			// For short: target buy-side liquidity (swing lows below entry)
			for i := range liquidityTargets.BuySideLiquidity {
				target := &liquidityTargets.BuySideLiquidity[i]
				if target.Price >= entryPrice {
					continue // Must be below entry for short TP
				}
				tpDistance := entryPrice - target.Price
				rr := tpDistance / slDistance
				if rr >= minRR {
					// Check max TP distance
					tpDistPct := (tpDistance / entryPrice) * 100
					if s.config.MaxTPDistancePct > 0 && tpDistPct > s.config.MaxTPDistancePct {
						continue // Too far
					}
					tpTarget = target
					break // Take nearest valid target
				}
			}
		}
	}

	// If no valid liquidity target found, check if we allow default R:R based TP
	if tpTarget == nil {
		// Log why no target was found for debugging
		var sellCount, buyCount int
		var nearestSellDist, nearestBuyDist float64 = -1, -1
		if liquidityTargets != nil {
			sellCount = len(liquidityTargets.SellSideLiquidity)
			buyCount = len(liquidityTargets.BuySideLiquidity)
			if sellCount > 0 {
				nearestSellDist = liquidityTargets.SellSideLiquidity[0].DistancePct
			}
			if buyCount > 0 {
				nearestBuyDist = liquidityTargets.BuySideLiquidity[0].DistancePct
			}
		}

		// Check if we allow trades without liquidity targets
		if !s.config.AllowNoLiquidityTarget {
			return 0, 0, 0, 0, fmt.Sprintf("no_liquidity_target:min_rr=%.1f:sl_dist=%.2f%%:sell_targets=%d:buy_targets=%d:nearest_sell=%.2f%%:nearest_buy=%.2f%%",
				minRR, (slDistance/entryPrice)*100, sellCount, buyCount, nearestSellDist, nearestBuyDist), true
		}

		// Use default R:R multiplier to calculate TP - NO defaults, must be set in config
		defaultRR := s.config.DefaultTPRiskRewardMultiple

		tpDistance := slDistance * defaultRR
		if direction == models.TradeSideLong {
			tpPrice = entryPrice + tpDistance
		} else {
			tpPrice = entryPrice - tpDistance
		}

		// Check max TP distance
		tpDistPct := (tpDistance / entryPrice) * 100
		if s.config.MaxTPDistancePct > 0 && tpDistPct > s.config.MaxTPDistancePct {
			return 0, 0, 0, 0, fmt.Sprintf("default_tp_too_far:%.2f%%>%.2f%%", tpDistPct, s.config.MaxTPDistancePct), true
		}

		riskReward = defaultRR
		tpSource = fmt.Sprintf("default_rr:%.1f:tp=%.4f", defaultRR, tpPrice)

		return slPrice, tpPrice, slDistance, riskReward, tpSource, false
	}

	// Set TP to liquidity target
	tpPrice = tpTarget.Price
	tpDistance := math.Abs(tpPrice - entryPrice)
	riskReward = tpDistance / slDistance
	tpSource = fmt.Sprintf("liquidity_%s:%.4f:rr=%.1f", tpTarget.Type, tpTarget.Price, riskReward)

	return slPrice, tpPrice, slDistance, riskReward, tpSource, false
}

func (s *Service) calculateLimitEntryPrice(direction string, pattern *models.PatternResult, zoneLow, zoneHigh float64) (float64, bool) {
	// Pure SMC: Use the entry price calculated by pattern detection
	// This ensures we use the actual structure range (Order Block or FVG) not the entire zone
	if pattern.EntryPrice > 0 {
		return pattern.EntryPrice, true
	}

	// Fallback for legacy patterns (should not be used in pure SMC)
	switch pattern.PatternType {
	case models.PatternCHOCH:
		// CHOCH: Entry between latest swing point and break candle extreme
		if pattern.PatternCandle == nil {
			return 0, false
		}

		// Get latest swing point (for tighter entry/SL)
		latestSwingPrice := pattern.PatternSLPrice // This now contains the LATEST swing point
		breakCandle := pattern.PatternCandle       // The candle that broke the previous swing

		// Get entry level from config (default 0.5 = 50%)
		entryLevelPct := s.config.PatternConfig.CHOCHEntryLevelPct
		if entryLevelPct <= 0 || entryLevelPct > 1 {
			entryLevelPct = 0.5
		}

		var entryPrice float64

		if direction == models.TradeSideLong {
			// Bullish CHOCH: Entry between latest swing LOW and break candle HIGH
			swingLow := latestSwingPrice
			breakCandleHigh := breakCandle.High
			// Entry at configured percentage between the two points
			entryPrice = swingLow + (breakCandleHigh-swingLow)*entryLevelPct

			s.logger.Debug().
				Str("direction", direction).
				Float64("latest_swing_low", swingLow).
				Float64("break_candle_high", breakCandleHigh).
				Float64("entry_level_pct", entryLevelPct).
				Float64("entry_price", entryPrice).
				Msg("🎯 BULLISH CHOCH: Entry at configured level between LATEST swing LOW and break candle HIGH")
		} else {
			// Bearish CHOCH: Entry between latest swing HIGH and break candle LOW
			swingHigh := latestSwingPrice
			breakCandleLow := breakCandle.Low
			// Entry at configured percentage between the two points (from high going down)
			entryPrice = swingHigh - (swingHigh-breakCandleLow)*entryLevelPct

			s.logger.Debug().
				Str("direction", direction).
				Float64("latest_swing_high", swingHigh).
				Float64("break_candle_low", breakCandleLow).
				Float64("entry_level_pct", entryLevelPct).
				Float64("entry_price", entryPrice).
				Msg("🎯 BEARISH CHOCH: Entry at configured level between LATEST swing HIGH and break candle LOW")
		}

		return entryPrice, true
	case models.PatternOrderBlock:
		// Legacy fallback: Entry at configured mitigation level (should not reach here)
		if zoneLow >= zoneHigh {
			return 0, false
		}
		zoneRange := zoneHigh - zoneLow
		entryPct := 0.5 // 50% mitigation level (SMC standard)
		return zoneLow + (zoneRange * entryPct), true
	case models.PatternFVG:
		// FVG: Use 50% of FVG range (should use pattern.EntryPrice instead)
		if pattern.StructureLow >= pattern.StructureHigh {
			return 0, false
		}
		fvgRange := pattern.StructureHigh - pattern.StructureLow
		return pattern.StructureLow + (fvgRange * 0.5), true
	default:
		return 0, false
	}
}

func (s *Service) determineEntryPrice(symbol string, direction string, pattern *models.PatternResult, marketPrice float64, zoneLow, zoneHigh float64) (float64, OrderType) {
	// If pattern.EntryPrice is 0, it means market entry is forced (e.g., CHOCH direct entry)
	if pattern.EntryPrice == 0 && pattern.PatternType == models.PatternCHOCH {
		s.logger.WithSymbol(symbol).Info().
			Float64("market", marketPrice).
			Msg("Using MARKET order entry (CHOCH direct entry)")
		return marketPrice, OrderTypeMarket
	}

	if s.config.OrderType != OrderTypeLimit {
		return marketPrice, OrderTypeMarket
	}

	limitPrice, ok := s.calculateLimitEntryPrice(direction, pattern, zoneLow, zoneHigh)
	if ok && limitPrice > 0 {
		s.logger.WithSymbol(symbol).Info().
			Float64("limit", limitPrice).
			Float64("market", marketPrice).
			Msg("Using LIMIT order entry")
		return limitPrice, OrderTypeLimit
	}

	s.logger.WithSymbol(symbol).Warn().Msg("Limit price calc failed; falling back to MARKET")
	return marketPrice, OrderTypeMarket
}

func validateEntryVsZone(direction string, entryPrice float64, zoneLow float64, zoneHigh float64) bool {
	// Validate entry is within the premium zone (discount for longs, premium for shorts)
	// Long (Bullish): Entry must be <= zoneHigh (within or penetrated into zone - buying at discount)
	// Short (Bearish): Entry must be >= zoneLow (within or penetrated into zone - selling at premium)
	if direction == models.TradeSideLong && entryPrice > zoneHigh {
		return false // Entry is above zone - not in discount area
	}
	if direction == models.TradeSideShort && entryPrice < zoneLow {
		return false // Entry is below zone - not in premium area
	}
	return true
}

// convertPatternBiasToTradeDirection converts pattern bias to trade direction
func convertPatternBiasToTradeDirection(patternBias string) string {
	switch patternBias {
	case models.DirectionBullish:
		return models.TradeSideLong
	case models.DirectionBearish:
		return models.TradeSideShort
	default:
		return patternBias // Return as-is for invalid values (will be caught later)
	}
}

// validateAndCalculateTrade validates a potential trade and calculates SL/TP parameters.
// Returns a fully populated PotentialTrade if valid, or nil with a skip reason if invalid.
func (s *Service) validateAndCalculateTrade(
	symbol string,
	pattern *models.PatternResult,
	zone models.LiquidationZoneCacheData,
	zoneIdx int,
	marketStructure string,
	marketPrice interfaces.TickerResult,
	liquidityTargets *models.LiquidityTargetsCacheData,
	isCHOCHFallback bool,
) (*PotentialTrade, string) {
	log := s.logger.WithSymbol(symbol)
	direction := string(pattern.Direction)

	entryPrice, orderType := s.determineEntryPrice(symbol, direction, pattern, marketPrice.GetLastPrice(), zone.Low, zone.High)

	// For CHOCH direct entry (market orders), skip zone validation
	isCHOCHDirectEntry := pattern.PatternType == models.PatternCHOCH && orderType == OrderTypeMarket

	if !isCHOCHDirectEntry && !validateEntryVsZone(direction, entryPrice, zone.Low, zone.High) {
		return nil, fmt.Sprintf("entry price %.8g invalid vs zone [%.8g-%.8g]", entryPrice, zone.Low, zone.High)
	}

	// Calculate SL/TP
	slPrice, tpPrice, slDistance, riskReward, tpSource, skip := s.calculateSLTP(
		direction,
		entryPrice,
		zone.Low,
		zone.High,
		pattern.PatternSLPrice,
		liquidityTargets,
	)

	if skip {
		return nil, tpSource // tpSource contains the skip reason
	}

	// Calculate distance percentages
	slDistancePct := (slDistance / entryPrice) * 100
	var tpDistancePct float64
	if direction == models.TradeSideLong {
		tpDistancePct = ((tpPrice - entryPrice) / entryPrice) * 100
	} else {
		tpDistancePct = ((entryPrice - tpPrice) / entryPrice) * 100
	}

	// Calculate entry distance from current price (for fill rate prioritization)
	currentPrice := marketPrice.GetLastPrice()
	entryDistancePct := math.Abs((entryPrice-currentPrice)/currentPrice) * 100

	log.Debug().
		Str("pattern", string(pattern.PatternType)).
		Float64("entry", entryPrice).
		Float64("current_price", currentPrice).
		Float64("sl", slPrice).
		Float64("tp", tpPrice).
		Float64("sl_dist_pct", slDistancePct).
		Float64("tp_dist_pct", tpDistancePct).
		Float64("entry_dist_pct", entryDistancePct).
		Float64("rr", riskReward).
		Bool("is_choch_fallback", isCHOCHFallback).
		Msg("Trade candidate validated")

	return &PotentialTrade{
		Symbol:           symbol,
		Pattern:          pattern,
		Zone:             zone,
		ZoneIdx:          zoneIdx,
		MarketStructure:  marketStructure,
		MarketPrice:      marketPrice,
		LiquidityTargets: liquidityTargets,
		OrderType:        orderType,
		IsCHOCHFallback:  isCHOCHFallback,
		EntryPrice:       entryPrice,
		SLPrice:          slPrice,
		TPPrice:          tpPrice,
		SLDistancePct:    slDistancePct,
		TPDistancePct:    tpDistancePct,
		EntryDistancePct: entryDistancePct,
		RiskReward:       riskReward,
		TPSource:         tpSource,
	}, ""
}

// AnalyzeSymbol analyzes a symbol and returns potential trades (both limit and CHOCH fallback).
// Does NOT execute trades - just collects valid candidates for prioritization.
// Returns: (limitOrderTrades, chochFallbackTrade)
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) ([]*PotentialTrade, *PotentialTrade) {
	log := s.logger.WithSymbol(symbol)

	// Collect limit order trade candidates (FVG/OB)
	var limitOrderTrades []*PotentialTrade
	// Track CHOCH fallback trade candidate (only one per symbol)
	var chochFallbackTrade *PotentialTrade

	// Get zone data
	zoneData, err := s.getLiquidationFull(ctx, symbol)
	if err != nil || zoneData == nil {
		log.Debug().Msg("No liquidation data in Redis (skipping)")
		return nil, nil
	}

	// Extract direction
	marketStructure := zoneData.GetDirection()

	// Check market direction filter
	skipMarket := (marketStructure == models.DirectionBullish && !s.config.TradeBullishMarkets) ||
		(marketStructure == models.DirectionBearish && !s.config.TradeBearishMarkets) ||
		(marketStructure == models.DirectionRanged && !s.config.TradeRangedMarkets)
	if skipMarket {
		log.Debug().Str("direction", marketStructure).Msg("Skipping market (disabled in config)")
		return nil, nil
	}

	// Check verification requirement
	if s.config.RequireVerifiedZones {
		if !zoneData.Locked {
			log.Debug().
				Bool("locked", zoneData.Locked).
				Msg("Skipping symbol: zones not verified (require_verified_zones=true)")
			return nil, nil
		}
		log.Debug().Msg("✅ Symbol verified (locked=true)")
	}

	zones := zoneData.LiquidationZones
	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones (skipping)")
		return nil, nil
	}

	// Per-symbol cooldown: if we recently placed an order for this symbol, skip it.
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		active, err := s.isTradeCooldownActive(ctx, symbol)
		if err != nil {
			log.Warn().Err(err).Msg("Failed to check trade cooldown (continuing)")
		} else if active {
			log.Info().
				Int("cooldown_minutes", s.config.TradeCooldownMinutes).
				Msg("⏭️ Skipping symbol: trade cooldown active")
			return nil, nil
		}
	}

	log.Info().Str("direction", marketStructure).Int("zones", len(zones)).Msg("Analyzing")

	// Pre-fetch CHOCH candles once per symbol (if CHOCH is enabled)
	// This prevents duplicate API calls for each zone of the same symbol
	var chochCandles models.CandleSlice
	var candles models.CandleSlice
	pcfg := s.config.PatternConfig
	if pcfg.CHOCHEnabled {
		// Apply rate limiting before API call
		if s.rateLimiter != nil {
			if err := s.rateLimiter.Wait(ctx); err != nil {
				log.Debug().Err(err).Msg("Rate limiter wait failed")
			}
		}

		chochCandles, err = s.api.GetKlines(ctx, symbol, pcfg.CHOCHTimeframe, pcfg.CHOCHCandles)
		if err != nil {
			log.Debug().
				Err(err).
				Str("choch_timeframe", pcfg.CHOCHTimeframe).
				Int("choch_candles", pcfg.CHOCHCandles).
				Msg("CHOCH API call failed for symbol (CHOCH disabled for this symbol)")
			// Set chochCandles to nil to disable CHOCH for this symbol
			chochCandles = nil
		}

		// Use CHOCH candles for all pattern detection to avoid duplicate API calls
		candles = chochCandles
	} else {
		// If CHOCH is disabled, fetch minimal candles for other patterns
		// Apply rate limiting before API call
		if s.rateLimiter != nil {
			if err := s.rateLimiter.Wait(ctx); err != nil {
				log.Debug().Err(err).Msg("Rate limiter wait failed")
			}
		}

		candles, err = s.api.GetKlines(ctx, symbol, s.config.Timeframe, 100)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to fetch candles")
			return nil, nil
		}
	}

	// Ensure we have sufficient candles
	if len(candles) < 10 { // Very minimal requirement - just need some basic data
		log.Debug().
			Int("available", len(candles)).
			Msg("Insufficient candles")
		return nil, nil
	}

	// Get current market price for distance validation
	marketPrice, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get market price")
		return nil, nil
	}

	// Check each zone for patterns
	for zoneIdx, zone := range zones {
		poiLow := zone.Low
		poiHigh := zone.High
		zoneType := zone.Type

		if poiLow <= 0 || poiHigh <= 0 || poiHigh <= poiLow {
			log.Debug().
				Int("zone", zoneIdx+1).
				Str("type", zoneType).
				Float64("low", poiLow).
				Float64("high", poiHigh).
				Msg("Skipping invalid zone bounds")
			continue
		}

		// Check if zone should be invalidated based on subsequent price action
		// Only perform invalidation checks if enabled in config
		if pcfg.LiquidityInvalidation.Enabled && len(candles) >= 20 {
			// We need to estimate when this zone was created - use a reasonable lookback
			zoneCreatedTime := candles[len(candles)-20].Timestamp // Assume zone was created ~20 candles ago
			invalidationResult := core.CheckLiquidityZoneInvalidation(
				poiLow, poiHigh, zoneType, zoneCreatedTime, candles, pcfg.LiquidityInvalidation,
			)

			if invalidationResult.IsInvalidated {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("type", zoneType).
					Float64("low", poiLow).
					Float64("high", poiHigh).
					Str("invalidation_reason", invalidationResult.Reason).
					Str("invalidated_by", invalidationResult.InvalidatedBy).
					Interface("details", invalidationResult.Details).
					Msg("🚫 ZONE INVALIDATED - Skipping")
				continue
			}
		}

		log.Debug().
			Int("zone", zoneIdx+1).
			Str("type", zoneType).
			Float64("low", poiLow).
			Float64("high", poiHigh).
			Str("market_structure", marketStructure).
			Msg("Checking zone")

		// Determine pattern bias
		patternBias := marketStructure
		if marketStructure == models.DirectionRanged {
			switch zoneType {
			case models.ZoneTypeSupport, models.ZoneTypeDemand:
				patternBias = models.DirectionBullish
			case models.ZoneTypeResistance, models.ZoneTypeSupply:
				patternBias = models.DirectionBearish
			default:
				continue
			}
		}

		// Try patterns
		var pattern *models.PatternResult

		// Zone-scoped debug hook so invalidation logs include zone details.
		pcfg.DebugLog = func(msg string, fields map[string]any) {
			// Use symbol from fields if available, otherwise use closure symbol
			symbolToUse := symbol
			if fieldSymbol, ok := fields["symbol"]; ok && fieldSymbol != nil {
				if symbolStr, isString := fieldSymbol.(string); isString && symbolStr != "" {
					symbolToUse = symbolStr
				}
			}

			ev := log.Debug().
				Str("symbol", symbolToUse). // Add symbol to all pattern detection logs
				Int("zone", zoneIdx+1).
				Str("zone_type", zoneType).
				Float64("zone_low", poiLow).
				Float64("zone_high", poiHigh).
				Str("pattern_bias", patternBias).
				Str("market_structure", marketStructure)
			for k, v := range fields {
				// Skip the symbol field since we're already adding it above
				if k != "symbol" {
					ev = ev.Interface(k, v)
				}
			}
			ev.Msg(msg)
		}

		// Pure SMC Pattern Detection: Only CHOCH (mandatory) and Order Block (entry tool)

		// CHOCH (Change of Character) - CONFIRMATION CHECK ONLY
		var chochConfirmed bool
		var chochPattern *models.PatternResult
		var chochResult *models.CHOCHResult // Store raw CHOCH result for timing validation
		if pcfg.CHOCHEnabled && chochCandles != nil {
			// Use pre-fetched CHOCH candles (fetched once per symbol outside zone loop)
			chochPattern = core.DetectCHOCHPattern(candles, patternBias, poiLow, poiHigh, marketStructure, chochCandles, pcfg)
			if chochPattern != nil {
				chochConfirmed = true

				// Extract raw CHOCH result for timing validation
				closedCandles := chochCandles[:len(chochCandles)-1]
				chochResult = &models.CHOCHResult{}
				*chochResult = core.DetectCHOCHRaw(closedCandles, marketStructure, pcfg, symbol)

				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Str("direction", string(chochPattern.Direction)).
					Str("pattern", string(chochPattern.PatternType)).
					Str("signal_ts", chochPattern.PatternCandle.Timestamp.Format(time.RFC3339)).
					Msg("🚀 CHOCH CONFIRMATION detected")

				// If CHOCH as direct entry is enabled, use it as the pattern
				if pcfg.CHOCHAsDirectEntry {
					pattern = chochPattern
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Msg("Using CHOCH as direct entry signal")
				}
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No CHOCH confirmation")
			}
		} else {
			// If CHOCH disabled, consider it always confirmed
			chochConfirmed = true
			chochResult = nil // No CHOCH result available
		}

		// Priority 1: Aggressive FVG Entry - does NOT require CHOCH confirmation
		// Check this BEFORE the CHOCH skip so it runs for all zones
		if !pcfg.CHOCHOnlyDirectEntry && pcfg.AggressiveEntryEnabled && pattern == nil {
			pattern = core.DetectAggressiveFVGPattern(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, symbol)
			if pattern != nil {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Str("direction", string(pattern.Direction)).
					Str("pattern", string(pattern.PatternType)).
					Float64("entry_price", pattern.EntryPrice).
					Float64("gap_top", pattern.StructureHigh).
					Float64("gap_bottom", pattern.StructureLow).
					Msg("⚡ AGGRESSIVE FVG detected (no CHOCH required)")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No aggressive FVG pattern")
			}
		}

		// Skip zone if CHOCH is required but not confirmed AND no aggressive pattern found
		if !chochConfirmed && pattern == nil {
			continue
		}

		// Collect ALL patterns (FVGs and Order Blocks) for this zone
		var allPatterns []*models.PatternResult

		// Add aggressive FVG if found
		if pattern != nil {
			allPatterns = append(allPatterns, pattern)
		}

		// If CHOCHOnlyDirectEntry is enabled, skip all other pattern detection
		// and go straight to CHOCH direct entry
		if !pcfg.CHOCHOnlyDirectEntry {
			// Detect ALL FVGs (requires CHOCH confirmation)
			if pcfg.FVGEnabled && chochConfirmed {
				fvgPatterns := core.DetectAllFVGPatterns(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult, symbol)
				if len(fvgPatterns) > 0 {
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Int("fvg_count", len(fvgPatterns)).
						Msg("🔥 FAIR VALUE GAPS detected")
					allPatterns = append(allPatterns, fvgPatterns...)
				} else {
					log.Debug().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Msg("No FVG patterns")
				}
			}

			// Detect ALL Order Blocks (requires CHOCH confirmation)
			if pcfg.OrderBlockEnabled && chochConfirmed {
				obPatterns := core.DetectAllOrderBlockPatterns(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult)
				if len(obPatterns) > 0 {
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Int("ob_count", len(obPatterns)).
						Msg("📦 ORDER BLOCKS detected")
					allPatterns = append(allPatterns, obPatterns...)
				} else {
					log.Debug().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Msg("No order block patterns")
				}
			}
		}

		// CHOCH Direct Entry - when CHOCHOnlyDirectEntry is true, this is the ONLY entry method
		// Otherwise, it's a FALLBACK when no FVG/OrderBlock found
		// This uses MARKET entry at current price with SL at latest swing
		if (pcfg.CHOCHOnlyDirectEntry || pcfg.CHOCHAsDirectEntry) && pattern == nil && chochConfirmed && chochPattern != nil {
			currentPrice := marketPrice.GetLastPrice()

			// For CHOCHOnlyDirectEntry: Validate favorable entry price
			// We want to enter at a price in our favor, not chase the move
			// - Bearish: current price should be ABOVE the CHOCH break price (selling at premium)
			// - Bullish: current price should be BELOW the CHOCH break price (buying at discount)
			if pcfg.CHOCHOnlyDirectEntry && chochPattern.CHOCHSwingPoint != nil {
				breakPrice := chochPattern.CHOCHSwingPoint.BreakPrice
				direction := chochPattern.Direction

				if direction == models.DirectionShort && currentPrice < breakPrice {
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("current_price", currentPrice).
						Float64("break_price", breakPrice).
						Str("direction", string(direction)).
						Msg("⏭️ SKIPPING CHOCH: Price below break level (not favorable for short)")
					continue
				}

				if direction == models.DirectionLong && currentPrice > breakPrice {
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("current_price", currentPrice).
						Float64("break_price", breakPrice).
						Str("direction", string(direction)).
						Msg("⏭️ SKIPPING CHOCH: Price above break level (not favorable for long)")
					continue
				}

				log.Debug().
					Int("zone", zoneIdx+1).
					Float64("current_price", currentPrice).
					Float64("break_price", breakPrice).
					Str("direction", string(direction)).
					Msg("✅ CHOCH favorable entry: price is in our favor")
			}

			// Store as CHOCH direct entry candidate - validate and calculate trade params
			chochDirectPattern := *chochPattern // Copy to avoid modifying original
			chochDirectPattern.EntryPrice = 0   // Force market entry

			// When CHOCHOnlyDirectEntry is true, this is NOT a fallback - it's the primary entry
			isFallback := !pcfg.CHOCHOnlyDirectEntry

			potentialTrade, skipReason := s.validateAndCalculateTrade(
				symbol,
				&chochDirectPattern,
				zone,
				zoneIdx+1,
				marketStructure,
				marketPrice,
				zoneData.LiquidityTargets,
				isFallback,
			)

			if potentialTrade != nil {
				if pcfg.CHOCHOnlyDirectEntry {
					// When only_direct_entry is true, treat as limit order (primary entry)
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("zone_low", poiLow).
						Float64("zone_high", poiHigh).
						Str("direction", string(chochPattern.Direction)).
						Float64("sl_price", chochPattern.PatternSLPrice).
						Float64("tp_dist_pct", potentialTrade.TPDistancePct).
						Msg("🚀 CHOCH DIRECT ENTRY (only_direct_entry mode)")
					limitOrderTrades = append(limitOrderTrades, potentialTrade)
				} else {
					// Fallback mode - store for later if no limit orders
					log.Debug().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("zone_low", poiLow).
						Float64("zone_high", poiHigh).
						Str("direction", string(chochPattern.Direction)).
						Float64("sl_price", chochPattern.PatternSLPrice).
						Float64("tp_dist_pct", potentialTrade.TPDistancePct).
						Msg("🚀 CHOCH DIRECT ENTRY candidate validated (fallback)")
					chochFallbackTrade = potentialTrade
				}
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Str("skip_reason", skipReason).
					Msg("CHOCH direct entry candidate skipped")
			}
		}

		// Validate and collect ALL patterns (FVGs and Order Blocks)
		for _, p := range allPatterns {
			potentialTrade, skipReason := s.validateAndCalculateTrade(
				symbol,
				p,
				zone,
				zoneIdx+1,
				marketStructure,
				marketPrice,
				zoneData.LiquidityTargets,
				false, // not CHOCH fallback
			)

			if potentialTrade != nil {
				log.Info().
					Str("pattern", string(p.PatternType)).
					Float64("entry", potentialTrade.EntryPrice).
					Float64("tp_dist_pct", potentialTrade.TPDistancePct).
					Float64("rr", potentialTrade.RiskReward).
					Msg("📋 Entry zone collected")
				limitOrderTrades = append(limitOrderTrades, potentialTrade)
			} else {
				log.Debug().
					Str("pattern", string(p.PatternType)).
					Str("skip_reason", skipReason).
					Msg("Entry zone skipped")
			}
		}
	}

	// Return collected trades
	log.Debug().
		Str("market_structure", marketStructure).
		Int("zones", len(zones)).
		Int("limit_order_candidates", len(limitOrderTrades)).
		Bool("has_choch_fallback", chochFallbackTrade != nil).
		Msg("Symbol analysis complete")
	return limitOrderTrades, chochFallbackTrade
}

// getActiveSymbols gets symbols that have POI zones from Service B.
func (s *Service) getActiveSymbols(ctx context.Context) []string {
	symbols, err := s.getActiveLiquidationSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get active symbols")
		return nil
	}

	var activeSymbols []string
	for _, symbol := range symbols {
		zoneData, err := s.getLiquidationFull(ctx, symbol)
		if err != nil || zoneData == nil {
			continue
		}
		if len(zoneData.LiquidationZones) > 0 {
			activeSymbols = append(activeSymbols, symbol)
		}
	}

	return activeSymbols
}

// RunAnalysisCycle runs one complete analysis cycle.
// Priority: Limit orders (FVG/OB) sorted by TP distance %, then CHOCH fallback sorted by TP distance %.
// Executes ALL valid trades in priority order.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	s.logger.Info().Msg("🔄 Starting watchlist analysis cycle")

	startTime := time.Now()

	activeSymbols := s.getActiveSymbols(ctx)
	s.logger.Info().Int("symbols_with_zones", len(activeSymbols)).Msg("🎯 Active symbols")

	if len(activeSymbols) == 0 {
		s.logger.Info().Str("duration", time.Since(startTime).String()).Msg("✅ Cycle completed")
		return nil
	}

	// Analyze all symbols - collect limit order candidates and CHOCH fallback candidates
	limitOrders, chochFallbacks := s.analyzeAllSymbols(ctx, activeSymbols)

	s.logger.Info().
		Int("limit_order_candidates", len(limitOrders)).
		Int("choch_fallback_candidates", len(chochFallbacks)).
		Msg("📋 Trade candidates collected")

	// Group trades by symbol for publishing to Redis
	symbolTrades := make(map[string][]*PotentialTrade)
	for _, trade := range limitOrders {
		symbolTrades[trade.Symbol] = append(symbolTrades[trade.Symbol], trade)
	}
	for _, trade := range chochFallbacks {
		symbolTrades[trade.Symbol] = append(symbolTrades[trade.Symbol], trade)
	}

	// Collect published symbols data for tabular summary
	type publishedSymbolInfo struct {
		Symbol    string
		OrderType string // long or short
		ZoneLow   float64
		ZoneHigh  float64
		ZoneType  string // FVG, OB, or CHOCH
		SLPrice   float64
		TPPrice   float64
		SLDistPct float64
		TPDistPct float64
	}
	var publishedSymbols []publishedSymbolInfo

	// Publish each symbol's patterns to Redis watchlist
	publishedCount := 0
	for symbol, trades := range symbolTrades {
		if len(trades) == 0 {
			continue
		}

		// Use first trade for common data (all trades for same symbol share zone/direction)
		firstTrade := trades[0]

		// Build watchlist data with ALL patterns
		watchlistData := &models.WatchlistCacheData{
			Symbol:          symbol,
			Direction:       string(firstTrade.Pattern.Direction),
			MarketStructure: firstTrade.MarketStructure,
			Zone: models.WatchlistZoneData{
				Low:     firstTrade.Zone.Low,
				High:    firstTrade.Zone.High,
				Type:    firstTrade.Zone.Type,
				ZoneIdx: firstTrade.ZoneIdx,
			},
			LiquidityTargets: firstTrade.LiquidityTargets,
			Timestamp:        time.Now().Format(time.RFC3339),
			ExpiresAt:        time.Now().Add(4 * time.Hour).Format(time.RFC3339),
			Timeframe:        s.config.Timeframe,
			FVGs:             []models.WatchlistFVGData{},
			OrderBlocks:      []models.WatchlistOrderBlockData{},
		}

		// Collect all FVGs and Order Blocks from trades
		for _, trade := range trades {
			pattern := trade.Pattern
			if pattern == nil {
				continue
			}

			switch pattern.PatternType {
			case models.PatternFVG, models.PatternAggressiveFVG:
				fvgData := models.WatchlistFVGData{
					GapTop:       pattern.StructureHigh,
					GapBottom:    pattern.StructureLow,
					FVGCandleIdx: 0, // Not tracked in PatternResult
					FVGType:      string(pattern.Direction),
					EntryPrice:   trade.EntryPrice,
					StopLoss:     trade.SLPrice,
					GapSize:      pattern.StructureHigh - pattern.StructureLow,
				}
				watchlistData.FVGs = append(watchlistData.FVGs, fvgData)

			case models.PatternOrderBlock:
				obData := models.WatchlistOrderBlockData{
					High:       pattern.StructureHigh,
					Low:        pattern.StructureLow,
					CandleIdx:  0, // Not tracked in PatternResult
					OBType:     string(pattern.Direction),
					EntryPrice: trade.EntryPrice,
					StopLoss:   trade.SLPrice,
				}
				if pattern.PatternCandle != nil {
					obData.Open = pattern.PatternCandle.Open
					obData.Close = pattern.PatternCandle.Close
				}
				watchlistData.OrderBlocks = append(watchlistData.OrderBlocks, obData)

			case models.PatternCHOCH:
				// Add CHOCH data
				if pattern.CHOCHSwingPoint != nil {
					watchlistData.CHOCH = &models.WatchlistCHOCHData{
						HasCHOCH:       true,
						BreakPrice:     pattern.CHOCHSwingPoint.BreakPrice,
						SwingPrice:     pattern.CHOCHSwingPoint.SwingPrice,
						SwingIndex:     pattern.CHOCHSwingPoint.SwingIndex,
						BreakCandleIdx: pattern.CHOCHSwingPoint.BreakIndex,
						Timeframe:      s.config.PatternConfig.CHOCHTimeframe,
					}
				}
			}
		}

		// Publish to Redis
		if err := s.setWatchlist(ctx, symbol, watchlistData); err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to publish watchlist")
			continue
		}

		publishedCount++

		// Add ALL FVGs to the summary (one row per FVG)
		// Find matching trade for SL/TP info
		for _, fvg := range watchlistData.FVGs {
			// Find the trade that matches this FVG
			var slPrice, tpPrice, slDistPct, tpDistPct float64
			for _, trade := range trades {
				if trade.Pattern != nil &&
					(trade.Pattern.PatternType == models.PatternFVG || trade.Pattern.PatternType == models.PatternAggressiveFVG) &&
					trade.Pattern.StructureHigh == fvg.GapTop &&
					trade.Pattern.StructureLow == fvg.GapBottom {
					slPrice = trade.SLPrice
					tpPrice = trade.TPPrice
					slDistPct = trade.SLDistancePct
					tpDistPct = trade.TPDistancePct
					break
				}
			}
			publishedSymbols = append(publishedSymbols, publishedSymbolInfo{
				Symbol:    symbol,
				OrderType: watchlistData.Direction,
				ZoneLow:   fvg.GapBottom,
				ZoneHigh:  fvg.GapTop,
				ZoneType:  "FVG",
				SLPrice:   slPrice,
				TPPrice:   tpPrice,
				SLDistPct: slDistPct,
				TPDistPct: tpDistPct,
			})
		}

		// Add ALL Order Blocks to the summary (one row per OB)
		for _, ob := range watchlistData.OrderBlocks {
			// Find the trade that matches this OB
			var slPrice, tpPrice, slDistPct, tpDistPct float64
			for _, trade := range trades {
				if trade.Pattern != nil &&
					trade.Pattern.PatternType == models.PatternOrderBlock &&
					trade.Pattern.StructureHigh == ob.High &&
					trade.Pattern.StructureLow == ob.Low {
					slPrice = trade.SLPrice
					tpPrice = trade.TPPrice
					slDistPct = trade.SLDistancePct
					tpDistPct = trade.TPDistancePct
					break
				}
			}
			publishedSymbols = append(publishedSymbols, publishedSymbolInfo{
				Symbol:    symbol,
				OrderType: watchlistData.Direction,
				ZoneLow:   ob.Low,
				ZoneHigh:  ob.High,
				ZoneType:  "OB",
				SLPrice:   slPrice,
				TPPrice:   tpPrice,
				SLDistPct: slDistPct,
				TPDistPct: tpDistPct,
			})
		}

		// Add CHOCH if present and no FVG/OB
		if len(watchlistData.FVGs) == 0 && len(watchlistData.OrderBlocks) == 0 && watchlistData.CHOCH != nil {
			// Find the CHOCH trade for SL/TP info
			var slPrice, tpPrice, slDistPct, tpDistPct float64
			for _, trade := range trades {
				if trade.Pattern != nil && trade.Pattern.PatternType == models.PatternCHOCH {
					slPrice = trade.SLPrice
					tpPrice = trade.TPPrice
					slDistPct = trade.SLDistancePct
					tpDistPct = trade.TPDistancePct
					break
				}
			}
			publishedSymbols = append(publishedSymbols, publishedSymbolInfo{
				Symbol:    symbol,
				OrderType: watchlistData.Direction,
				ZoneLow:   watchlistData.Zone.Low,
				ZoneHigh:  watchlistData.Zone.High,
				ZoneType:  "CHOCH",
				SLPrice:   slPrice,
				TPPrice:   tpPrice,
				SLDistPct: slDistPct,
				TPDistPct: tpDistPct,
			})
		}
	}

	// Print tabular summary
	if len(publishedSymbols) > 0 {
		s.logger.Info().Msg("")
		s.logger.Info().Msg("┌─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐")
		s.logger.Info().Msg("│                                    📋 WATCHLIST PUBLISHED TO REDIS                                                 │")
		s.logger.Info().Msg("├──────────────┬────────────┬──────────────────────────┬───────────┬────────────┬────────────┬─────────┬─────────────┤")
		s.logger.Info().Msg("│ Symbol       │ Order Type │ Zone Range               │ Zone Type │ SL Price   │ TP Price   │ SL %    │ TP %        │")
		s.logger.Info().Msg("├──────────────┼────────────┼──────────────────────────┼───────────┼────────────┼────────────┼─────────┼─────────────┤")
		for _, info := range publishedSymbols {
			s.logger.Info().Msgf("│ %-12s │ %-10s │ %10.6f - %-10.6f │ %-9s │ %10.6f │ %10.6f │ %6.2f%% │ %10.2f%% │",
				info.Symbol, info.OrderType, info.ZoneLow, info.ZoneHigh, info.ZoneType, info.SLPrice, info.TPPrice, info.SLDistPct, info.TPDistPct)
		}
		s.logger.Info().Msg("└──────────────┴────────────┴──────────────────────────┴───────────┴────────────┴────────────┴─────────┴─────────────┘")
		s.logger.Info().Msg("")
	}

	s.logger.Info().
		Int("symbols_analyzed", len(activeSymbols)).
		Int("symbols_with_patterns", len(symbolTrades)).
		Int("symbols_published", publishedCount).
		Int("total_entry_zones", len(publishedSymbols)).
		Int("total_fvg_patterns", len(limitOrders)).
		Int("total_choch_patterns", len(chochFallbacks)).
		Str("duration", time.Since(startTime).String()).
		Msg("📊 Watchlist cycle summary")

	s.logger.Info().Str("duration", time.Since(startTime).String()).Msg("✅ Cycle completed")
	return nil
}

// AnalysisResult holds results from analyzing a single symbol
type AnalysisResult struct {
	LimitOrders   []*PotentialTrade
	CHOCHFallback *PotentialTrade
}

// analyzeAllSymbols analyzes all symbols concurrently.
// Returns all limit order candidates and CHOCH fallback candidates.
func (s *Service) analyzeAllSymbols(ctx context.Context, symbols []string) ([]*PotentialTrade, []*PotentialTrade) {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(symbols))
	resultsChan := make(chan AnalysisResult, len(symbols))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				limitOrders, chochFallback := s.AnalyzeSymbol(ctx, symbol)
				resultsChan <- AnalysisResult{
					LimitOrders:   limitOrders,
					CHOCHFallback: chochFallback,
				}
			}
		}()
	}

	for _, symbol := range symbols {
		jobs <- symbol
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var allLimitOrders []*PotentialTrade
	var allCHOCHFallbacks []*PotentialTrade
	for ar := range resultsChan {
		allLimitOrders = append(allLimitOrders, ar.LimitOrders...)
		if ar.CHOCHFallback != nil {
			allCHOCHFallbacks = append(allCHOCHFallbacks, ar.CHOCHFallback)
		}
	}

	return allLimitOrders, allCHOCHFallbacks
}

// Run runs the watchlist service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Watchlist Service (Pattern Detection)")
	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("   Interval")
	s.logger.Info().Msg("   Publishes CHOCH/FVG/OB patterns to Redis for execution service")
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

// setWatchlist stores watchlist data in Redis for the watcher service.
func (s *Service) setWatchlist(ctx context.Context, symbol string, data *models.WatchlistCacheData) error {
	key := s.redis.BuildKey("watchlist", symbol)
	jsonData, err := json.Marshal(data)
	if err != nil {
		s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal watchlist data")
		return err
	}
	// Use 4 hour TTL for watchlist entries (configurable via WatchlistTTLSeconds)
	ttl := 4 * time.Hour
	return s.redis.Set(ctx, key, string(jsonData), ttl)
}

// isTradeCooldownActive checks if a trade cooldown is active for a symbol.
func (s *Service) isTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	key := s.redis.BuildKey("trade_cooldown", symbol)
	return s.redis.Exists(ctx, key)
}

// getActiveLiquidationSymbols returns all symbols with active liquidation zones.
func (s *Service) getActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("liquidation", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("liquidation") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}
