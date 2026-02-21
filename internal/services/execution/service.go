// Package execution implements Service C: Execution Service.
package execution

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/pkg/logger"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

// Type aliases for backward compatibility - data structs are now in models package
type SLType = models.SLType
type OrderType = models.OrderType
type TPBracket = models.TPBracket
type PatternTPConfig = models.PatternTPConfig
type TradeResult = models.TradeResult

// Re-export constants for backward compatibility
const (
	SLTypeBehindCandle  = models.SLTypeBehindCandle
	SLTypeLiquidityZone = models.SLTypeLiquidityZone
	OrderTypeMarket     = models.OrderTypeMarket
	OrderTypeLimit      = models.OrderTypeLimit
)

// ExecutionConfig holds configuration for execution service.
type ExecutionConfig struct {
	Timeframe               string
	ExecutionTTL            int
	AnalysisIntervalSeconds int
	Leverage                int

	// Pattern detection
	PatternConfig core.PatternConfig

	// SL/TP settings
	SLType                    models.SLType
	SLBufferPercent           float64
	ConfirmationMarginPercent float64
	TradeAmountUSDT           float64

	// Adaptive TP
	AdaptiveTPEnabled         bool
	AdaptiveTPATRPeriod       int
	AdaptiveTPMaxSLDistPctCap float64
	AdaptiveTPMinSLDistPct    float64
	SkipIfSLExceedsCap        bool
	AdaptiveTPDefault         float64
	AdaptiveTPBrackets        []models.TPBracket
	TPMultiplierByPattern     map[string]models.PatternTPConfig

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

	// Parse pattern config - Pure SMC only
	patternCfg := core.DefaultPatternConfig()

	// Debug log function for pattern detection
	debugLogFunc := func(msg string, fields map[string]any) {
		ev := log.Debug().Str("component", "pattern")
		for k, v := range fields {
			ev = ev.Interface(k, v)
		}
		ev.Msg(msg)
	}

	// Override with config values where available
	patternCfg.CHOCHEnabled = smc.CHOCHEnabled
	patternCfg.CHOCHTimeframe = smc.CHOCHTimeframe
	patternCfg.CHOCHCandles = smc.CHOCHCandles
	patternCfg.CHOCHAnalysisCandles = smc.CHOCHAnalysisCandles
	patternCfg.CHOCHSwingLookback = smc.CHOCHSwingLookback
	patternCfg.CHOCHRequireLiquidationZoneTouch = smc.CHOCHRequireLiquidationZoneTouch
	patternCfg.CHOCHAsDirectEntry = smc.CHOCHAsDirectEntry
	patternCfg.CHOCHEntryLevelPct = smc.CHOCHEntryLevelPct
	patternCfg.CHOCHMaxAgeCandles = smc.CHOCHMaxAgeCandles
	patternCfg.CHOCHConfirmationEnabled = smc.CHOCHConfirmationEnabled
	patternCfg.CHOCHConfirmationLookback = smc.CHOCHConfirmationLookback
	patternCfg.CHOCHConfirmationRequiredCount = smc.CHOCHConfirmationRequiredCount
	patternCfg.OrderBlockEnabled = smc.OrderBlockEnabled
	patternCfg.OrderBlockRequireLiquidationZoneTouch = smc.OrderBlockRequireLiquidationZoneTouch
	patternCfg.OrderBlockMinCandles = smc.OrderBlockMinCandles
	patternCfg.OrderBlockMaxAgeCandles = smc.OrderBlockMaxAgeCandles
	patternCfg.OrderBlockValidation = smc.OrderBlockValidationRequired
	patternCfg.OrderBlockMinStrength = smc.OrderBlockMinStrength
	patternCfg.OrderBlockEntryLevelPct = smc.OrderBlockEntryLevelPct
	patternCfg.FVGEnabled = smc.FVGEnabled
	patternCfg.FVGRequireLiquidationZoneTouch = smc.FVGRequireLiquidationZoneTouch
	patternCfg.FVGEntryLevelPct = smc.FVGEntryLevelPct
	patternCfg.FVGSelectionStrategy = smc.FVGSelectionStrategy
	patternCfg.FVGMinGapATRPct = smc.FVGMinGapATRPct
	patternCfg.TouchAndGoEnabled = smc.TouchAndGoEnabled
	patternCfg.TouchAndGoLookback = smc.TouchAndGoLookback
	patternCfg.TouchAndGoMinWickPct = smc.TouchAndGoMinWickPct
	patternCfg.TouchAndGoRespectLookback = smc.TouchAndGoRespectLookback
	patternCfg.SLBufferPercent = smc.SLBufferPercent
	patternCfg.LiquidityInvalidation = core.LiquidityInvalidationConfig{
		Enabled:                 smc.LiquidityInvalidationEnabled,
		CloseBeyondEnabled:      smc.LiquidityCloseBeyondEnabled,
		SwingRetracementEnabled: smc.LiquiditySwingRetracementEnabled,
		SwingRetracementPct:     smc.LiquiditySwingRetracementPct,
	}
	patternCfg.DebugLog = debugLogFunc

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

	// Parse adaptive TP brackets
	var brackets []TPBracket
	if risk.AdaptiveTPMultiplier.Brackets != nil {
		for _, b := range risk.AdaptiveTPMultiplier.Brackets {
			brackets = append(brackets, TPBracket{
				MaxSLDistancePct: b.MaxSLDistancePct,
				TPMultiplier:     b.TPMultiplier,
			})
		}
	}

	// Parse per-pattern TP config
	patternTP := make(map[string]PatternTPConfig)
	for k, v := range risk.TPMultiplierByPattern {
		brs := make([]TPBracket, 0, len(v.Brackets))
		for _, b := range v.Brackets {
			brs = append(brs, TPBracket{
				MaxSLDistancePct: b.MaxSLDistancePct,
				TPMultiplier:     b.TPMultiplier,
			})
		}
		patternTP[k] = PatternTPConfig{
			Enabled:           v.Enabled,
			DefaultMultiplier: v.DefaultMultiplier,
			Brackets:          brs,
		}
	}

	execCfg := ExecutionConfig{
		Timeframe:                 smc.ExecutionTimeframe,
		ExecutionTTL:              3600,
		AnalysisIntervalSeconds:   cfg.Redis.ExecutionIntervalSeconds,
		Leverage:                  cfg.Market.Leverage,
		PatternConfig:             patternCfg,
		SLType:                    slType,
		SLBufferPercent:           smc.SLBufferPercent,
		ConfirmationMarginPercent: smc.ConfirmationMarginPercent,
		TradeAmountUSDT:           smc.TradeAmountUSDT,
		AdaptiveTPEnabled:         risk.AdaptiveTPMultiplier.Enabled,
		AdaptiveTPATRPeriod:       risk.AdaptiveTPMultiplier.ATRPeriod,
		AdaptiveTPMaxSLDistPctCap: risk.AdaptiveTPMultiplier.MaxSLDistancePctCap,
		AdaptiveTPMinSLDistPct:    risk.AdaptiveTPMultiplier.MinSLDistancePct,
		SkipIfSLExceedsCap:        risk.AdaptiveTPMultiplier.SkipIfSLExceedsCap,
		AdaptiveTPDefault:         risk.AdaptiveTPMultiplier.DefaultMultiplier,
		AdaptiveTPBrackets:        brackets,
		TPMultiplierByPattern:     patternTP,
		TradeBullishMarkets:       smc.TradeBullishMarkets,
		TradeBearishMarkets:       smc.TradeBearishMarkets,
		TradeRangedMarkets:        smc.TradeRangedMarkets,
		RequireVerifiedZones:      smc.RequireVerifiedZones,
		OrderType:                 orderType,
		TradeCooldownEnabled:      smc.TradeCooldownEnabled,
		TradeCooldownMinutes:      smc.TradeCooldownMinutes,
		APIRateLimiting:           smc.APIRateLimiting,
		MaxWorkers:                cfg.Redis.MaxWorkers,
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

// getPatternTPMultiplier gets TP multiplier based on pattern type and SL distance.
func (s *Service) getPatternTPMultiplier(patternType core.PatternType, slDistance, entryPrice float64) (float64, float64, string) {
	// Add debug logging to see what's happening
	s.logger.Debug().
		Str("pattern_type", string(patternType)).
		Float64("sl_distance", slDistance).
		Float64("entry_price", entryPrice).
		Msg("🔍 Looking up TP multiplier for pattern")

	// Mirrors Python _get_pattern_tp_multiplier:
	// - if tp_multiplier_by_pattern[patternType] enabled: use its brackets/default
	// - else if adaptive_tp_enabled: use global adaptive brackets
	// - else fixed
	if entryPrice <= 0 {
		s.logger.Warn().Msg("❌ Entry price <= 0, returning default")
		return s.config.AdaptiveTPDefault, 0.0, "fixed"
	}

	distancePct := (slDistance / entryPrice) * 100
	cap := s.config.AdaptiveTPMaxSLDistPctCap
	distancePctUsed := distancePct
	if cap > 0 && distancePct > cap {
		distancePctUsed = cap
	}

	s.logger.Debug().
		Float64("distance_pct", distancePct).
		Float64("distance_pct_used", distancePctUsed).
		Msg("🔍 Calculated SL distance percentage")

	if cfg, ok := s.config.TPMultiplierByPattern[string(patternType)]; ok && cfg.Enabled {
		s.logger.Debug().
			Str("pattern_type", string(patternType)).
			Bool("enabled", cfg.Enabled).
			Float64("default_multiplier", cfg.DefaultMultiplier).
			Int("brackets_count", len(cfg.Brackets)).
			Msg("✅ Found pattern config in TPMultiplierByPattern")
		brackets := make([]TPBracket, 0, len(cfg.Brackets))
		brackets = append(brackets, cfg.Brackets...)
		// sort by MaxSLDistancePct ascending (small slice; insertion sort is fine)
		for i := 1; i < len(brackets); i++ {
			for j := i; j > 0 && brackets[j-1].MaxSLDistancePct > brackets[j].MaxSLDistancePct; j-- {
				brackets[j-1], brackets[j] = brackets[j], brackets[j-1]
			}
		}
		for _, b := range brackets {
			if distancePctUsed < b.MaxSLDistancePct {
				return b.TPMultiplier, distancePctUsed, fmt.Sprintf("adaptive:%s", patternType)
			}
		}
		// If no bracket matched, use default
		defaultMult := cfg.DefaultMultiplier
		if defaultMult <= 0 {
			defaultMult = s.config.AdaptiveTPDefault
		}
		return defaultMult, distancePctUsed, fmt.Sprintf("adaptive:%s", patternType)
	}

	// Pattern not found in config - this is the issue!
	s.logger.Warn().
		Str("pattern_type", string(patternType)).
		Interface("available_patterns", func() []string {
			var patterns []string
			for k := range s.config.TPMultiplierByPattern {
				patterns = append(patterns, k)
			}
			return patterns
		}()).
		Msg("❌ Pattern NOT found in TPMultiplierByPattern config")

	if s.config.AdaptiveTPEnabled {
		s.logger.Debug().Msg("🔄 Falling back to global adaptive TP")
		// Use adaptive brackets if pattern-specific config not found
		if len(s.config.AdaptiveTPBrackets) > 0 {
			for _, b := range s.config.AdaptiveTPBrackets {
				if distancePctUsed < b.MaxSLDistancePct {
					return b.TPMultiplier, distancePctUsed, "adaptive"
				}
			}
		}
		return s.config.AdaptiveTPDefault, distancePctUsed, "adaptive"
	}

	s.logger.Warn().Msg("❌ No TP multiplier found - returning 0")
	return 0.0, distancePctUsed, "fixed"
}

// calculateSLTP calculates SL and TP prices.
func (s *Service) calculateSLTP(
	direction string,
	entryPrice float64,
	zoneLow, zoneHigh float64,
	patternType core.PatternType,
	patternSLPrice float64,
) (slPrice, tpPrice, slDistance, tpMultiplier float64, tpSource string, skip bool) {
	buffer := s.config.SLBufferPercent

	// Calculate SL
	if s.config.SLType == SLTypeBehindCandle && patternSLPrice > 0 {
		if direction == models.TradeSideLong {
			slPrice = patternSLPrice * (1 - buffer)
		} else {
			slPrice = patternSLPrice * (1 + buffer)
		}
		slDistance = math.Abs(entryPrice - slPrice)
	} else {
		// Zone-based SL
		if direction == models.TradeSideLong {
			slPrice = zoneLow * (1 - buffer)
		} else {
			slPrice = zoneHigh * (1 + buffer)
		}
		slDistance = math.Abs(entryPrice - slPrice) // Fix: use actual distance from entry to SL
	}

	// Apply SL cap
	cap := s.config.AdaptiveTPMaxSLDistPctCap
	if cap > 0 {
		rawDistPct := (slDistance / entryPrice) * 100
		if rawDistPct > cap {
			if s.config.SkipIfSLExceedsCap {
				return 0, 0, 0, 0, "skipped", true
			}
			// Clamp SL to cap
			slDistance = entryPrice * (cap / 100.0)
			if direction == models.TradeSideLong {
				slPrice = entryPrice - slDistance
			} else {
				slPrice = entryPrice + slDistance
			}
		}
	}

	// Get TP multiplier
	m, _, src := s.getPatternTPMultiplier(patternType, slDistance, entryPrice)
	if m > 0 {
		tpMultiplier = m
		tpSource = src
	} else {
		// No fallback - if pattern multiplier fails, we have a problem
		return 0, 0, 0, 0, "error:no_multiplier", true
	}

	// Calculate TP
	if direction == models.TradeSideLong {
		tpPrice = entryPrice + (slDistance * tpMultiplier)
	} else {
		tpPrice = entryPrice - (slDistance * tpMultiplier)
	}

	return slPrice, tpPrice, slDistance, tpMultiplier, tpSource, false
}

func getPatternTimestamp(pattern *models.PatternResult) time.Time {
	if pattern.PatternCandle != nil {
		return pattern.PatternCandle.Timestamp
	}
	// Fallback to current time for patterns without specific candles (like FVG without CHOCH)
	return time.Now()
}

func candleToCandleData(c *models.Candle) *repository.CandleData {
	if c == nil {
		return nil
	}
	return &repository.CandleData{
		Timestamp: c.Timestamp.Format(time.RFC3339),
		Open:      c.Open,
		High:      c.High,
		Low:       c.Low,
		Close:     c.Close,
		Volume:    c.Volume,
	}
}

func (s *Service) calculateLimitEntryPrice(direction string, pattern *models.PatternResult, zoneLow, zoneHigh float64) (float64, bool) {
	// Pure SMC: Use the entry price calculated by pattern detection
	// This ensures we use the actual structure range (Order Block or FVG) not the entire zone
	if pattern.EntryPrice > 0 {
		return pattern.EntryPrice, true
	}

	// Fallback for legacy patterns (should not be used in pure SMC)
	switch pattern.PatternType {
	case core.PatternCHOCH:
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
	case core.PatternOrderBlock:
		// Legacy fallback: Entry at configured mitigation level (should not reach here)
		if zoneLow >= zoneHigh {
			return 0, false
		}
		zoneRange := zoneHigh - zoneLow
		entryPct := 0.5 // 50% mitigation level (SMC standard)
		return zoneLow + (zoneRange * entryPct), true
	case core.PatternFVG:
		// FVG: Use 50% of FVG range (should use pattern.EntryPrice instead)
		if pattern.StructureLow >= pattern.StructureHigh {
			return 0, false
		}
		fvgRange := pattern.StructureHigh - pattern.StructureLow
		return pattern.StructureLow + (fvgRange * 0.5), true
	case core.PatternTouchAndGo:
		// Touch and Go: Use the entry price from pattern (tap candle close)
		if pattern.EntryPrice > 0 {
			return pattern.EntryPrice, true
		}
		// Fallback to pattern candle close
		if pattern.PatternCandle != nil {
			return pattern.PatternCandle.Close, true
		}
		return 0, false
	default:
		return 0, false
	}
}

func (s *Service) determineEntryPrice(symbol string, direction string, pattern *models.PatternResult, marketPrice float64, zoneLow, zoneHigh float64) (float64, OrderType) {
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

// convertPatternBiasToCoreTradeDirection converts pattern bias to core.TradeDirection
func convertPatternBiasToCoreTradeDirection(patternBias string) core.TradeDirection {
	switch patternBias {
	case models.DirectionBullish:
		return core.DirectionLong
	case models.DirectionBearish:
		return core.DirectionShort
	default:
		return core.DirectionLong // Default fallback
	}
}

func validateSLTPVsEntry(direction string, entryPrice, slPrice, tpPrice float64) error {
	if entryPrice <= 0 {
		return fmt.Errorf("invalid entry price %f", entryPrice)
	}
	if slPrice <= 0 {
		return fmt.Errorf("invalid SL price %f", slPrice)
	}
	if tpPrice <= 0 {
		return fmt.Errorf("invalid TP price %f", tpPrice)
	}
	switch direction {
	case models.TradeSideLong:
		// Exchange requires SL below entry for buy orders.
		if slPrice >= entryPrice {
			return fmt.Errorf("invalid long SL: sl=%f must be < entry=%f", slPrice, entryPrice)
		}
		if tpPrice <= entryPrice {
			return fmt.Errorf("invalid long TP: tp=%f must be > entry=%f", tpPrice, entryPrice)
		}
	case models.TradeSideShort:
		// Exchange requires SL above entry for sell orders.
		if slPrice <= entryPrice {
			return fmt.Errorf("invalid short SL: sl=%f must be > entry=%f", slPrice, entryPrice)
		}
		if tpPrice >= entryPrice {
			return fmt.Errorf("invalid short TP: tp=%f must be < entry=%f", tpPrice, entryPrice)
		}
	default:
		return fmt.Errorf("unknown direction %q", direction)
	}
	return nil
}

// AnalyzeSymbol analyzes and potentially executes trades for a symbol.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) *TradeResult {
	log := s.logger.WithSymbol(symbol)

	// Get zone data
	zoneData, err := s.redis.GetLiquidationFull(ctx, symbol)
	if err != nil || zoneData == nil {
		log.Debug().Msg("No liquidation data in Redis (skipping)")
		return nil
	}

	// Extract direction
	marketStructure := zoneData.GetDirection()

	// Check market direction filter
	skipMarket := (marketStructure == models.DirectionBullish && !s.config.TradeBullishMarkets) ||
		(marketStructure == models.DirectionBearish && !s.config.TradeBearishMarkets) ||
		(marketStructure == models.DirectionRanged && !s.config.TradeRangedMarkets)
	if skipMarket {
		log.Debug().Str("direction", marketStructure).Msg("Skipping market (disabled in config)")
		return nil
	}

	// Check verification requirement
	if s.config.RequireVerifiedZones {
		if !zoneData.Locked {
			log.Debug().
				Bool("locked", zoneData.Locked).
				Msg("Skipping symbol: zones not verified (require_verified_zones=true)")
			return nil
		}
		log.Debug().Msg("✅ Symbol verified (locked=true)")
	}

	zones := zoneData.LiquidationZones
	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones (skipping)")
		return nil
	}

	// Per-symbol cooldown: if we recently placed an order for this symbol, skip it.
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		active, err := s.redis.IsTradeCooldownActive(ctx, symbol)
		if err != nil {
			log.Warn().Err(err).Msg("Failed to check trade cooldown (continuing)")
		} else if active {
			log.Info().
				Int("cooldown_minutes", s.config.TradeCooldownMinutes).
				Msg("⏭️ Skipping symbol: trade cooldown active")
			return nil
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
			return nil
		}
	}

	// Ensure we have sufficient candles
	if len(candles) < 10 { // Very minimal requirement - just need some basic data
		log.Debug().
			Int("available", len(candles)).
			Msg("Insufficient candles")
		return nil
	}

	// Get current market price for distance validation
	marketPrice, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get market price")
		return nil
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

		// Only proceed to entry patterns if CHOCH is confirmed (or disabled) AND no direct CHOCH entry
		if !chochConfirmed || (pcfg.CHOCHAsDirectEntry && pattern != nil) {
			if !chochConfirmed {
				continue // Skip this zone, no CHOCH confirmation
			}
			// If using CHOCH as direct entry and we have one, skip other patterns
			if pcfg.CHOCHAsDirectEntry && pattern != nil {
				// Process the CHOCH trade
				success := s.executeTrade(ctx, symbol, pattern, zone, zoneIdx+1, marketStructure, marketPrice)
				if success {
					return &TradeResult{
						Symbol:    symbol,
						Success:   true,
						Direction: string(pattern.Direction),
					}
				}
			}
		}

		// FVG Entry - PRIMARY entry tool (configurable % mitigation of gap)
		if pcfg.FVGEnabled && pattern == nil {
			pattern = core.DetectFVGPattern(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult, symbol)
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
					Msg("🔥 FAIR VALUE GAP detected")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No FVG pattern")
			}
		}

		// Order Block Entry - SECONDARY entry tool (50% mitigation)
		if pcfg.OrderBlockEnabled && pattern == nil {
			pattern = core.DetectOrderBlockPattern(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult)
			if pattern != nil {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Str("direction", string(pattern.Direction)).
					Str("pattern", string(pattern.PatternType)).
					Float64("entry_price", pattern.EntryPrice).
					Float64("structure_high", pattern.StructureHigh).
					Float64("structure_low", pattern.StructureLow).
					Msg("📦 ORDER BLOCK detected")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No order block pattern")
			}
		}

		// Touch and Go Entry - Fallback entry tool (tap pattern)
		if pcfg.TouchAndGoEnabled && pattern == nil {
			pattern = core.DetectTouchAndGoPattern(candles, convertPatternBiasToCoreTradeDirection(patternBias), poiLow, poiHigh, pcfg)
			if pattern != nil {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Str("direction", string(pattern.Direction)).
					Str("pattern", string(pattern.PatternType)).
					Float64("entry_price", pattern.EntryPrice).
					Time("pattern_candle_time", pattern.PatternCandle.Timestamp).
					Msg("👆 TOUCH AND GO detected")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No Touch and Go pattern")
			}
		}

		if pattern != nil {
			success := s.executeTrade(ctx, symbol, pattern, zone, zoneIdx+1, marketStructure, marketPrice)
			if success {
				return &TradeResult{
					Symbol:    symbol,
					Success:   true,
					Direction: string(pattern.Direction),
				}
			}
		}
	}

	log.Debug().
		Str("market_structure", marketStructure).
		Int("zones", len(zones)).
		Msg("No patterns found in any zone")
	return nil
}

// executeTrade executes a trade with SL and TP.
func (s *Service) executeTrade(
	ctx context.Context,
	symbol string,
	pattern *models.PatternResult,
	zone repository.LiquidationZoneData,
	zoneIdx int,
	marketStructure string,
	marketPrice interfaces.TickerResult,
) bool {
	log := s.logger.WithSymbol(symbol)

	direction := string(pattern.Direction)

	entryPrice, orderType := s.determineEntryPrice(symbol, direction, pattern, marketPrice.GetLastPrice(), zone.Low, zone.High)
	if !validateEntryVsZone(direction, entryPrice, zone.Low, zone.High) {
		log.Info().
			Int("zone", zoneIdx).
			Str("zone_type", zone.Type).
			Float64("zone_low", zone.Low).
			Float64("zone_high", zone.High).
			Str("direction", direction).
			Float64("entry", entryPrice).
			Msg("⏭️ SKIPPING: Entry price invalid vs zone")
		return false
	}

	// Calculate SL/TP
	slPrice, tpPrice, slDistance, tpMultiplier, tpSource, skip := s.calculateSLTP(
		direction,
		entryPrice,
		zone.Low,
		zone.High,
		pattern.PatternType,
		pattern.PatternSLPrice,
	)

	if skip {
		log.Info().Msg("⏭️ SKIPPING: SL distance exceeds cap")
		return false
	}

	// Validate SL distance
	finalDistPct := (slDistance / entryPrice) * 100
	if s.config.AdaptiveTPMinSLDistPct > 0 && finalDistPct < s.config.AdaptiveTPMinSLDistPct {
		log.Info().Msg("⏭️ SKIPPING: SL distance too small")
		return false
	}

	// Calculate quantity
	quantity := s.config.TradeAmountUSDT / entryPrice
	if quantity < 0.001 {
		quantity = 0.001
	}

	// Guardrail: if LIMIT order would be rejected by CoinDCX (SL/TP relative to entry or qty cap),
	// fallback to MARKET with a fresh entry & recalculated SL/TP/qty (closer to how Python "falls back").
	if orderType == OrderTypeLimit {
		if err := validateSLTPVsEntry(direction, entryPrice, slPrice, tpPrice); err != nil {
			log.Warn().
				Int("zone", zoneIdx).
				Str("zone_type", zone.Type).
				Float64("zone_low", zone.Low).
				Float64("zone_high", zone.High).
				Str("pattern", string(pattern.PatternType)).
				Str("direction", direction).
				Float64("limit_entry", entryPrice).
				Float64("market_entry", marketPrice.GetLastPrice()).
				Float64("sl", slPrice).
				Float64("tp", tpPrice).
				Float64("qty", quantity).
				Err(err).
				Msg("LIMIT order params invalid; falling back to MARKET")

			entryPrice = marketPrice.GetLastPrice()
			orderType = OrderTypeMarket

			// Re-check entry vs zone for the new (market) entry
			if !validateEntryVsZone(direction, entryPrice, zone.Low, zone.High) {
				log.Info().
					Int("zone", zoneIdx).
					Str("zone_type", zone.Type).
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Str("direction", direction).
					Float64("entry", entryPrice).
					Msg("⏭️ SKIPPING: MARKET entry price invalid vs zone after fallback")
				return false
			}

			// Recalculate SL/TP and quantity using market entry.
			slPrice, tpPrice, slDistance, tpMultiplier, tpSource, skip = s.calculateSLTP(
				direction,
				entryPrice,
				zone.Low,
				zone.High,
				pattern.PatternType,
				pattern.PatternSLPrice,
			)
			if skip {
				log.Info().Msg("⏭️ SKIPPING: SL distance exceeds cap (after market fallback)")
				return false
			}
			finalDistPct = (slDistance / entryPrice) * 100
			if s.config.AdaptiveTPMinSLDistPct > 0 && finalDistPct < s.config.AdaptiveTPMinSLDistPct {
				log.Info().Msg("⏭️ SKIPPING: SL distance too small (after market fallback)")
				return false
			}
			quantity = s.config.TradeAmountUSDT / entryPrice
			if quantity < 0.001 {
				quantity = 0.001
			}

			if err := validateSLTPVsEntry(direction, entryPrice, slPrice, tpPrice); err != nil {
				log.Info().
					Int("zone", zoneIdx).
					Str("zone_type", zone.Type).
					Str("pattern", string(pattern.PatternType)).
					Str("direction", direction).
					Float64("entry", entryPrice).
					Float64("sl", slPrice).
					Float64("tp", tpPrice).
					Err(err).
					Msg("⏭️ SKIPPING: invalid SL/TP relative to entry (even after market fallback)")
				return false
			}
		}

		// CoinDCX limit-order qty cap parity with Python client (9500).
		// If the position sizing requires more than the exchange allows for LIMIT, fallback to MARKET.
		if quantity >= 9500.0 {
			log.Warn().
				Int("zone", zoneIdx).
				Str("zone_type", zone.Type).
				Str("pattern", string(pattern.PatternType)).
				Str("direction", direction).
				Float64("limit_entry", entryPrice).
				Float64("market_entry", marketPrice.GetLastPrice()).
				Float64("qty", quantity).
				Msg("LIMIT qty exceeds CoinDCX cap (9500); falling back to MARKET")

			entryPrice = marketPrice.GetLastPrice()
			orderType = OrderTypeMarket

			if !validateEntryVsZone(direction, entryPrice, zone.Low, zone.High) {
				log.Info().
					Int("zone", zoneIdx).
					Str("zone_type", zone.Type).
					Float64("zone_low", zone.Low).
					Float64("zone_high", zone.High).
					Str("direction", direction).
					Float64("entry", entryPrice).
					Msg("⏭️ SKIPPING: MARKET entry price invalid vs zone after qty fallback")
				return false
			}

			// Recalculate SL/TP and quantity using market entry.
			slPrice, tpPrice, slDistance, tpMultiplier, tpSource, skip = s.calculateSLTP(
				direction,
				entryPrice,
				zone.Low,
				zone.High,
				pattern.PatternType,
				pattern.PatternSLPrice,
			)
			if skip {
				log.Info().Msg("⏭️ SKIPPING: SL distance exceeds cap (after qty fallback)")
				return false
			}
			finalDistPct = (slDistance / entryPrice) * 100
			if s.config.AdaptiveTPMinSLDistPct > 0 && finalDistPct < s.config.AdaptiveTPMinSLDistPct {
				log.Info().Msg("⏭️ SKIPPING: SL distance too small (after qty fallback)")
				return false
			}
			quantity = s.config.TradeAmountUSDT / entryPrice
			if quantity < 0.001 {
				quantity = 0.001
			}
			// Now orderType is market, so qty cap no longer applies, but SL/TP must still be valid.
			if err := validateSLTPVsEntry(direction, entryPrice, slPrice, tpPrice); err != nil {
				log.Info().
					Int("zone", zoneIdx).
					Str("zone_type", zone.Type).
					Str("pattern", string(pattern.PatternType)).
					Str("direction", direction).
					Float64("entry", entryPrice).
					Float64("sl", slPrice).
					Float64("tp", tpPrice).
					Err(err).
					Msg("⏭️ SKIPPING: invalid SL/TP relative to entry (after qty fallback)")
				return false
			}
		}
	}

	// Final guardrail (applies to both MARKET and LIMIT after any fallback):
	// never send SL/TP that violates CoinDCX rules for the side.
	if err := validateSLTPVsEntry(direction, entryPrice, slPrice, tpPrice); err != nil {
		log.Info().
			Int("zone", zoneIdx).
			Str("zone_type", zone.Type).
			Str("pattern", string(pattern.PatternType)).
			Str("direction", direction).
			Float64("entry", entryPrice).
			Float64("sl", slPrice).
			Float64("tp", tpPrice).
			Str("order_type", string(orderType)).
			Err(err).
			Msg("⏭️ SKIPPING: invalid SL/TP relative to entry (guardrail)")
		return false
	}

	// Check for existing position (Python: skip if already active)
	openPositions, err := s.api.GetOpenPositions(ctx)
	if err == nil && len(openPositions) > 0 {
		active := make(map[string]bool, len(openPositions))
		for _, item := range openPositions {
			pairVal, _ := item["pair"].(string)
			activePos := 0.0
			switch v := item["active_pos"].(type) {
			case float64:
				activePos = v
			case int:
				activePos = float64(v)
			case string:
				if f, e := strconv.ParseFloat(v, 64); e == nil {
					activePos = f
				}
			}

			if activePos != 0.0 && pairVal != "" {
				normalized := strings.ReplaceAll(strings.ReplaceAll(pairVal, "B-", ""), "_", "")
				active[normalized] = true
			}
		}
		if active[symbol] {
			log.Info().Msg("⏭️ Skipping trade: existing open position")
			return false
		}
	}

	// Check for existing pending limit orders for this symbol
	log.Debug().Str("symbol", symbol).Str("direction", direction).Msg("🔍 DEBUG: About to check for existing pending limit orders")
	hasPendingOrder, pendingOrderErr := s.hasPendingLimitOrder(ctx, symbol, direction)
	if pendingOrderErr != nil {
		log.Error().Err(pendingOrderErr).Msg("🔍 DEBUG: Failed to check pending orders (continuing anyway)")
	} else if hasPendingOrder {
		log.Info().
			Str("symbol", symbol).
			Str("direction", direction).
			Msg("⏭️ Skipping trade: existing pending limit order")
		return false
	} else {
		log.Debug().Str("symbol", symbol).Str("direction", direction).Msg("✅ No existing pending limit orders found")
	}

	// Log trade details
	log.Info().
		Int("zone", zoneIdx).
		Str("zone_type", zone.Type).
		Float64("zone_low", zone.Low).
		Float64("zone_high", zone.High).
		Str("pattern", string(pattern.PatternType)).
		Str("direction", direction).
		Float64("entry", entryPrice).
		Float64("sl", slPrice).
		Float64("tp", tpPrice).
		Float64("tp_mult", tpMultiplier).
		Str("tp_mult_src", tpSource).
		Float64("quantity", quantity).
		Float64("sl_distance", slDistance).
		Float64("sl_distance_pct", finalDistPct).
		Str("order_type", string(orderType)).
		Int("leverage", s.config.Leverage).
		Msg("📈 Executing trade")

	// Place order
	side := models.OrderSideBuy
	if direction == models.TradeSideShort {
		side = models.OrderSideSell
	}

	// All SMC patterns are important - log order placement
	log.Info().
		Int("zone", zoneIdx).
		Str("zone_type", zone.Type).
		Str("pattern", string(pattern.PatternType)).
		Str("direction", direction).
		Str("side", side).
		Str("order_type", string(orderType)).
		Float64("entry", entryPrice).
		Float64("sl", slPrice).
		Float64("tp", tpPrice).
		Msg("📈 SMC pattern conditions satisfied - placing order")

	orderResult, err := s.api.PlaceOrder(
		ctx,
		symbol,
		entryPrice,
		side,
		string(orderType),
		quantity,
		slPrice,
		tpPrice,
		s.config.Leverage,
	)

	// Create signal record regardless of order success/failure
	signal := repository.Signal{
		Symbol:     symbol,
		Direction:  direction,
		Pattern:    string(pattern.PatternType),
		EntryPrice: entryPrice,
		StopLoss:   slPrice,
		TakeProfit: tpPrice,
		ZoneType:   zone.Type,
		ZoneLow:    zone.Low,
		ZoneHigh:   zone.High,
		// SMC Structure Details (Order Block/FVG range used for entry)
		StructureHigh:   pattern.StructureHigh,
		StructureLow:    pattern.StructureLow,
		StructureRange:  pattern.StructureHigh - pattern.StructureLow,
		MarketStructure: marketStructure,
		Timestamp:       getPatternTimestamp(pattern),
	}

	if err != nil {
		// Signal generated but order failed
		signal.OrderStatus = "failed"
		signal.OrderError = err.Error()

		// Save the failed signal
		if signalErr := s.mongo.SaveSignal(ctx, signal); signalErr != nil {
			log.Error().Err(signalErr).Msg("Failed to save signal (order failed)")
		}

		log.Error().
			Err(err).
			Int("zone", zoneIdx).
			Str("zone_type", zone.Type).
			Float64("zone_low", zone.Low).
			Float64("zone_high", zone.High).
			Str("pattern", string(pattern.PatternType)).
			Str("side", side).
			Float64("entry", entryPrice).
			Float64("sl", slPrice).
			Float64("tp", tpPrice).
			Float64("quantity", quantity).
			Str("order_type", string(orderType)).
			Int("leverage", s.config.Leverage).
			Msg("❌ Order placement failed")
		return false
	}

	// Signal generated and order placed successfully
	signal.OrderStatus = "placed"
	signal.OrderID = orderResult.GetOrderID()

	// Save the successful signal
	if signalErr := s.mongo.SaveSignal(ctx, signal); signalErr != nil {
		log.Error().Err(signalErr).Msg("Failed to save signal (order placed)")
	}

	log.Info().
		Int("zone", zoneIdx).
		Str("zone_type", zone.Type).
		Str("pattern", string(pattern.PatternType)).
		Str("order_id", orderResult.GetOrderID()).
		Str("status", orderResult.GetStatus()).
		Msg("✅ Order placed")

	// Save execution data
	execData := &repository.ExecutionData{
		Symbol:           symbol,
		Direction:        direction,
		OrderID:          orderResult.GetOrderID(),
		OrderType:        string(orderType),
		EntryPrice:       entryPrice,
		SLPrice:          slPrice,
		TPPrice:          tpPrice,
		Quantity:         quantity,
		Timestamp:        time.Now().UTC().Format(time.RFC3339),
		PatternCandle:    candleToCandleData(pattern.PatternCandle),
		SLDistance:       slDistance,
		SLDistancePct:    finalDistPct,
		TPMultiplierUsed: tpMultiplier,
		TPMultiplierSrc:  tpSource,
		OrderResult:      orderResult.GetRaw(),
	}

	if err := s.redis.SetExecution(ctx, symbol, execData, s.config.ExecutionTTL); err != nil {
		log.Error().Err(err).Msg("Failed to save execution data")
	}

	// Save to MongoDB (matches Python behavior when mongodb.enabled=true)
	if s.mongo != nil {
		orderID := uuid.NewString()
		tradeRecord := map[string]interface{}{
			"order_id":             orderID,
			"symbol":               symbol,
			"direction":            direction,
			"order_type":           string(orderType),
			"market_structure":     marketStructure,
			"trend_direction":      marketStructure,
			"timestamp":            execData.Timestamp,
			"entry_price":          execData.EntryPrice,
			"sl_price":             execData.SLPrice,
			"tp_price":             execData.TPPrice,
			"quantity":             execData.Quantity,
			"sl_distance":          execData.SLDistance,
			"tp_multiplier_used":   execData.TPMultiplierUsed,
			"tp_multiplier_source": execData.TPMultiplierSrc,
			"poi_zone": map[string]interface{}{
				"low":  zone.Low,
				"high": zone.High,
				"type": zone.Type,
			},
			"pattern_type": string(pattern.PatternType),
			"status":       "open",
			// CHOCH swing point information for analytics
			"choch_swing_point": getSwingPointInfo(pattern),
			// keep full exchange response for debugging / parity
			"order_result": execData.OrderResult,
		}
		if err := s.mongo.SaveOrderExecution(ctx, tradeRecord); err != nil {
			log.Error().Err(err).Msg("Failed to save trade to MongoDB")
		} else {
			log.Info().Str("order_id", orderID).Msg("✅ Trade saved to MongoDB")
		}
	}

	// Set per-symbol cooldown after a successful order placement.
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		if err := s.redis.SetTradeCooldown(ctx, symbol, ttl); err != nil {
			log.Warn().Err(err).Int("cooldown_minutes", s.config.TradeCooldownMinutes).Msg("Failed to set trade cooldown")
		} else {
			log.Info().Int("cooldown_minutes", s.config.TradeCooldownMinutes).Msg("🧊 Trade cooldown set")
		}
	}

	log.Info().Msg("✅ Trade executed successfully")
	return true
}

// getSwingPointInfo extracts swing point information from pattern for database storage
func getSwingPointInfo(pattern *models.PatternResult) map[string]interface{} {
	if pattern.CHOCHSwingPoint == nil {
		return nil // No swing point info for non-CHOCH patterns
	}

	return map[string]interface{}{
		"swing_price":     pattern.CHOCHSwingPoint.SwingPrice,
		"swing_index":     pattern.CHOCHSwingPoint.SwingIndex,
		"swing_type":      pattern.CHOCHSwingPoint.SwingType,
		"swing_timestamp": pattern.CHOCHSwingPoint.SwingTimestamp,
		"break_index":     pattern.CHOCHSwingPoint.BreakIndex,
		"break_price":     pattern.CHOCHSwingPoint.BreakPrice,
		"break_timestamp": pattern.CHOCHSwingPoint.BreakTimestamp,
	}
}

// getActiveSymbols gets symbols that have POI zones from Service B.
func (s *Service) getActiveSymbols(ctx context.Context) []string {
	symbols, err := s.redis.GetActiveLiquidationSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get active symbols")
		return nil
	}

	var activeSymbols []string
	for _, symbol := range symbols {
		zoneData, err := s.redis.GetLiquidationFull(ctx, symbol)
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
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	s.logger.Info().Msg("🔄 Starting execution analysis cycle")

	startTime := time.Now()

	activeSymbols := s.getActiveSymbols(ctx)
	s.logger.Info().Int("symbols_with_zones", len(activeSymbols)).Msg("🎯 Active symbols")

	if len(activeSymbols) == 0 {
		s.logger.Info().Str("duration", time.Since(startTime).String()).Msg("✅ Cycle completed")
		return nil
	}

	results := s.analyzeAllSymbols(ctx, activeSymbols)

	tradesExecuted := 0
	patternsFound := 0
	for _, r := range results {
		if r != nil {
			patternsFound++
			if r.Success {
				tradesExecuted++
			}
		}
	}

	if patternsFound > 0 {
		s.logger.Info().
			Int("patterns_found", patternsFound).
			Int("trades_executed", tradesExecuted).
			Msg("📊 Pattern summary")
	}

	s.logger.Info().Str("duration", time.Since(startTime).String()).Msg("✅ Cycle completed")
	return nil
}

// analyzeAllSymbols analyzes all symbols concurrently.
func (s *Service) analyzeAllSymbols(ctx context.Context, symbols []string) []*TradeResult {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(symbols))
	resultsChan := make(chan *TradeResult, len(symbols))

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

	for _, symbol := range symbols {
		jobs <- symbol
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var results []*TradeResult
	for result := range resultsChan {
		results = append(results, result)
	}

	return results
}

// Run runs the execution service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Execution Service (Service C)")
	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("   Interval")
	s.logger.Info().Msg("================================================================================")

	// Debug: List all current open orders at startup
	s.debugListAllOpenOrders(ctx)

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

// hasPendingLimitOrder checks if there are any existing pending limit orders for the symbol
func (s *Service) hasPendingLimitOrder(ctx context.Context, symbol, direction string) (bool, error) {
	// Convert direction to side for API call
	var sides []string
	switch direction {
	case models.TradeSideLong:
		sides = []string{models.OrderSideBuy}
	case models.TradeSideShort:
		sides = []string{models.OrderSideSell}
	default:
		sides = []string{models.OrderSideBuy, models.OrderSideSell}
	}

	// Convert symbol to CoinDCX pair format for comparison
	targetPair := s.api.ConvertSymbolToPair(symbol)

	s.logger.Debug().
		Str("symbol", symbol).
		Str("direction", direction).
		Str("target_pair", targetPair).
		Interface("sides_to_check", sides).
		Msg("🔍 DEBUG: Starting pending order check")

	// Check for open orders on relevant sides
	for _, side := range sides {
		s.logger.Debug().
			Str("side", side).
			Msg("🔍 DEBUG: Checking orders for side")

		// Check first page only (most recent orders)
		orders, err := s.api.GetFuturesOrders(ctx, "open", side, 1, 50)
		if err != nil {
			s.logger.Error().
				Str("side", side).
				Err(err).
				Msg("🔍 DEBUG: Failed to fetch open orders")
			return false, fmt.Errorf("failed to fetch open orders for side %s: %w", side, err)
		}

		s.logger.Debug().
			Str("side", side).
			Int("orders_count", len(orders)).
			Msg("🔍 DEBUG: Retrieved orders from API")

		for i, order := range orders {
			s.logger.Debug().
				Int("order_index", i).
				Str("order_id", order.GetID()).
				Str("order_pair", order.GetPair()).
				Str("order_side", order.GetSide()).
				Str("order_type", order.GetOrderType()).
				Str("order_status", order.GetStatus()).
				Str("target_pair", targetPair).
				Bool("pair_matches", order.GetPair() == targetPair).
				Bool("is_limit", strings.Contains(strings.ToLower(order.GetOrderType()), "limit")).
				Msg("🔍 DEBUG: Examining order")

			// Check if it's the same symbol and it's a limit order
			// API returns "limit_order" so we use Contains instead of exact match
			if order.GetPair() == targetPair && strings.Contains(strings.ToLower(order.GetOrderType()), "limit") {
				s.logger.Info().
					Str("existing_order_id", order.GetID()).
					Str("existing_pair", order.GetPair()).
					Str("existing_side", order.GetSide()).
					Str("existing_type", order.GetOrderType()).
					Str("existing_status", order.GetStatus()).
					Str("symbol", symbol).
					Str("direction", direction).
					Msg("🚨 Found existing pending limit order - DUPLICATE PREVENTION TRIGGERED")
				return true, nil
			}
		}
	}

	s.logger.Debug().
		Str("symbol", symbol).
		Str("direction", direction).
		Str("target_pair", targetPair).
		Msg("🔍 DEBUG: No existing pending limit orders found")

	return false, nil
}

// debugListAllOpenOrders is a helper function to list all open orders for debugging
func (s *Service) debugListAllOpenOrders(ctx context.Context) {
	sides := []string{models.OrderSideBuy, models.OrderSideSell}

	s.logger.Info().Msg("🔍 DEBUG: Listing ALL open orders for debugging...")

	for _, side := range sides {
		orders, err := s.api.GetFuturesOrders(ctx, "open", side, 1, 100) // Get more orders
		if err != nil {
			s.logger.Error().
				Str("side", side).
				Err(err).
				Msg("🔍 DEBUG: Failed to fetch open orders")
			continue
		}

		s.logger.Info().
			Str("side", side).
			Int("total_orders", len(orders)).
			Msg("🔍 DEBUG: Open orders count")

		for i, order := range orders {
			s.logger.Info().
				Int("index", i).
				Str("id", order.GetID()).
				Str("pair", order.GetPair()).
				Str("side", order.GetSide()).
				Str("type", order.GetOrderType()).
				Str("status", order.GetStatus()).
				Msg("🔍 DEBUG: Open order details")
		}
	}
}
