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

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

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

// Re-export constants for backward compatibility
const (
	SLTypeBehindCandle  = models.SLTypeBehindCandle
	SLTypeLiquidityZone = models.SLTypeLiquidityZone
	OrderTypeMarket     = models.OrderTypeMarket
	OrderTypeLimit      = models.OrderTypeLimit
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
	AnalysisIntervalSeconds int

	// Pattern detection
	PatternConfig models.PatternConfig

	// SL/TP settings
	SLType          models.SLType
	SLBufferPercent float64

	// SMC-based Risk Management (TP from liquidity targets)
	MinRiskRewardRatio          float64 // Minimum R:R to take trade
	MaxSLDistancePct            float64 // Max SL distance (skip if exceeded)
	MinSLDistancePct            float64 // Min SL distance (skip if too tight)
	MaxTPDistancePct            float64 // Max TP distance (0 = no limit)
	AllowNoLiquidityTarget      bool    // Allow trades when no liquidity target found
	DefaultTPRiskRewardMultiple float64 // Default R:R multiplier when no liquidity target

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// Order type
	OrderType models.OrderType

	// Per-symbol cooldown after publishing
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

// simpleTickerResult wraps a price value to implement interfaces.TickerResult.
type simpleTickerResult struct {
	price float64
}

func (s *simpleTickerResult) GetLastPrice() float64 {
	return s.price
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
		CHOCHMaxAgeCandles:                    smc.CHOCHMaxAgeCandles,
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
		FVGMitigationPct:                      smc.FVGMitigationPct,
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

	execCfg := ExecutionConfig{
		Timeframe:                   smc.ExecutionTimeframe,
		AnalysisIntervalSeconds:     cfg.Redis.ExecutionIntervalSeconds,
		PatternConfig:               patternCfg,
		SLType:                      slType,
		SLBufferPercent:             smc.SLBufferPercent,
		MinRiskRewardRatio:          risk.MinRiskRewardRatio,
		MaxSLDistancePct:            risk.MaxSLDistancePct,
		MinSLDistancePct:            risk.MinSLDistancePct,
		MaxTPDistancePct:            risk.MaxTPDistancePct,
		AllowNoLiquidityTarget:      risk.AllowNoLiquidityTarget,
		DefaultTPRiskRewardMultiple: risk.DefaultTPRiskRewardMultiple,
		TradeBullishMarkets:         smc.TradeBullishMarkets,
		TradeBearishMarkets:         smc.TradeBearishMarkets,
		TradeRangedMarkets:          smc.TradeRangedMarkets,
		RequireVerifiedZones:        smc.RequireVerifiedZones,
		OrderType:                   orderType,
		TradeCooldownEnabled:        smc.TradeCooldownEnabled,
		TradeCooldownMinutes:        smc.TradeCooldownMinutes,
		APIRateLimiting:             smc.APIRateLimiting,
		MaxWorkers:                  smc.MaxWorkers,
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
		URI:      cfg.MongoDB.URI,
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

func (s *Service) calculateLimitEntryPrice(pattern *models.PatternResult, zoneLow, zoneHigh float64) (float64, bool) {
	// Pure SMC: Use the entry price calculated by pattern detection
	// This ensures we use the actual structure range (Order Block or FVG) not the entire zone
	if pattern.EntryPrice > 0 {
		return pattern.EntryPrice, true
	}

	// Fallback for legacy patterns (should not be used in pure SMC)
	switch pattern.PatternType {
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

func (s *Service) determineEntryPrice(symbol string, pattern *models.PatternResult, marketPrice float64, zoneLow, zoneHigh float64) (float64, OrderType) {
	if s.config.OrderType != OrderTypeLimit {
		return marketPrice, OrderTypeMarket
	}

	limitPrice, ok := s.calculateLimitEntryPrice(pattern, zoneLow, zoneHigh)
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
) (*PotentialTrade, string) {
	log := s.logger.WithSymbol(symbol)
	direction := string(pattern.Direction)

	entryPrice, orderType := s.determineEntryPrice(symbol, pattern, marketPrice.GetLastPrice(), zone.Low, zone.High)

	if !validateEntryVsZone(direction, entryPrice, zone.Low, zone.High) {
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

// AnalyzeSymbol analyzes a symbol and returns potential trades.
// Does NOT execute trades - just collects valid candidates for prioritization.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) []*PotentialTrade {
	// Fetch zone data from Redis
	zoneData, err := s.getLiquidationFull(ctx, symbol)
	if err != nil || zoneData == nil {
		s.logger.WithSymbol(symbol).Debug().Msg("No liquidation data in Redis (skipping)")
		return nil
	}
	// Fetch ticker price (fallback for non-batch usage)
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil || ticker == nil {
		s.logger.WithSymbol(symbol).Error().Err(err).Msg("Failed to get market price")
		return nil
	}
	return s.AnalyzeSymbolWithData(ctx, symbol, zoneData, ticker.GetLastPrice())
}

// AnalyzeSymbolWithData analyzes a symbol with pre-fetched zone data and market price.
// This is the optimized version that avoids redundant Redis reads and API calls.
func (s *Service) AnalyzeSymbolWithData(ctx context.Context, symbol string, zoneData *models.LiquidationCacheDataFull, marketPriceValue float64) []*PotentialTrade {
	log := s.logger.WithSymbol(symbol)

	// Collect limit order trade candidates (FVG/OB)
	var limitOrderTrades []*PotentialTrade

	if zoneData == nil {
		log.Debug().Msg("No liquidation data (skipping)")
		return nil
	}

	if marketPriceValue <= 0 {
		log.Debug().Msg("Invalid market price (skipping)")
		return nil
	}

	// Wrap the price in a simple struct that implements TickerResult
	marketPrice := &simpleTickerResult{price: marketPriceValue}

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
		active, err := s.isTradeCooldownActive(ctx, symbol)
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

		var err error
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

		var err error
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
			// First, get the raw CHOCH result to find the extreme swing point for FVG/OB timing
			closedCandles := chochCandles[:len(chochCandles)-1]
			rawChochResult := core.DetectCHOCHRaw(closedCandles, marketStructure, pcfg, symbol)

			if rawChochResult.HasCHOCH {
				// We have a valid CHOCH structure (extreme swing + break)
				// This gives us the timing window for FVG/OB detection
				chochResult = &rawChochResult

				// Now check if we also have full CHOCH confirmation (LH/HL pattern)
				chochPattern = core.DetectCHOCHPattern(candles, patternBias, poiLow, poiHigh, marketStructure, chochCandles, pcfg)
				if chochPattern != nil {
					chochConfirmed = true
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("zone_low", poiLow).
						Float64("zone_high", poiHigh).
						Str("direction", string(chochPattern.Direction)).
						Str("pattern", string(chochPattern.PatternType)).
						Str("signal_ts", chochPattern.PatternCandle.Timestamp.Format(time.RFC3339)).
						Msg("🚀 CHOCH CONFIRMATION detected")
				} else {
					log.Debug().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Int("extreme_swing_idx", rawChochResult.SwingIndex).
						Msg("CHOCH structure found (no LH/HL confirmation yet) - FVG/OB detection enabled from extreme swing")
				}
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No CHOCH structure found")
			}
		} else if !pcfg.CHOCHEnabled {
			// If CHOCH disabled, FVG/OB detection proceeds without timing constraint
			chochResult = nil
		}

		// Collect ALL patterns (FVGs and Order Blocks) for this zone
		var fvgPatterns []*models.PatternResult
		var obPatterns []*models.PatternResult

		// Detect ALL FVGs
		// If CHOCH is enabled, we need a valid CHOCH structure (extreme swing) for timing window
		// If CHOCH is disabled, FVG detection proceeds without timing constraint
		if pcfg.FVGEnabled && (!pcfg.CHOCHEnabled || chochResult != nil) {
			// Use chochCandles (5m) for swing/SL detection, candles (15m) for FVG detection
			fvgPatterns = core.DetectAllFVGPatterns(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult, symbol, chochCandles)
			if len(fvgPatterns) > 0 {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("fvg_count", len(fvgPatterns)).
					Bool("choch_confirmed", chochConfirmed).
					Msg("🔥 FAIR VALUE GAPS detected")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No FVG patterns")
			}
		}

		// Detect ALL Order Blocks
		// If CHOCH is enabled, we need a valid CHOCH structure (extreme swing) for timing window
		// If CHOCH is disabled, OB detection proceeds without timing constraint
		if pcfg.OrderBlockEnabled && (!pcfg.CHOCHEnabled || chochResult != nil) {
			// Use chochCandles (5m) for swing/SL detection, candles (15m) for OB detection
			obPatterns = core.DetectAllOrderBlockPatterns(candles, convertPatternBiasToTradeDirection(patternBias), poiLow, poiHigh, pcfg, chochResult, chochCandles)
			if len(obPatterns) > 0 {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("ob_count", len(obPatterns)).
					Bool("choch_confirmed", chochConfirmed).
					Msg("📦 ORDER BLOCKS detected")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Msg("No order block patterns")
			}
		}

		// Filter FVGs that fall within Order Block impulsive move ranges
		// If an FVG is part of an OB's impulsive move, discard it (OB is better entry)
		filteredFVGs := filterFVGsOutsideOBImpulsiveMoves(fvgPatterns, obPatterns, log)
		if len(fvgPatterns) > 0 && len(filteredFVGs) < len(fvgPatterns) {
			log.Info().
				Int("zone", zoneIdx+1).
				Int("original_fvgs", len(fvgPatterns)).
				Int("filtered_fvgs", len(filteredFVGs)).
				Int("removed", len(fvgPatterns)-len(filteredFVGs)).
				Msg("🔄 FVGs filtered (within OB impulsive moves)")
		}

		// Combine filtered FVGs and Order Blocks
		var allPatterns []*models.PatternResult
		allPatterns = append(allPatterns, filteredFVGs...)
		allPatterns = append(allPatterns, obPatterns...)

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
		Msg("Symbol analysis complete")
	return limitOrderTrades
}

// getActiveSymbols gets symbols that have POI zones from Service B.
// Returns symbols along with their pre-fetched zone data to avoid double Redis reads.
func (s *Service) getActiveSymbolsWithData(ctx context.Context) map[string]*models.LiquidationCacheDataFull {
	symbols, err := s.getActiveLiquidationSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get active symbols")
		return nil
	}

	if len(symbols) == 0 {
		return nil
	}

	// Fetch liquidation data in parallel
	type result struct {
		symbol   string
		zoneData *models.LiquidationCacheDataFull
	}

	resultsChan := make(chan result, len(symbols))
	maxWorkers := s.config.MaxWorkers
	if maxWorkers > len(symbols) {
		maxWorkers = len(symbols)
	}

	jobs := make(chan string, len(symbols))
	var wg sync.WaitGroup

	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				zoneData, err := s.getLiquidationFull(ctx, symbol)
				if err == nil && zoneData != nil && len(zoneData.LiquidationZones) > 0 {
					resultsChan <- result{symbol: symbol, zoneData: zoneData}
				} else {
					resultsChan <- result{symbol: symbol, zoneData: nil}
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

	activeSymbols := make(map[string]*models.LiquidationCacheDataFull)
	for r := range resultsChan {
		if r.zoneData != nil {
			activeSymbols[r.symbol] = r.zoneData
		}
	}

	return activeSymbols
}

// RunAnalysisCycle runs one complete analysis cycle.
// Priority: Limit orders (FVG/OB) sorted by TP distance %, then CHOCH fallback sorted by TP distance %.
// Executes ALL valid trades in priority order.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the watchlist cycle
	tracer := otel.Tracer("watchlist-service")
	ctx, span := tracer.Start(ctx, "watchlist.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	// Clean up stale watchlist data before starting new cycle
	pattern := s.redis.BuildKey("watchlist", "*")
	deleted, err := s.redis.DeleteByPattern(ctx, pattern)
	if err != nil {
		s.logger.Warn().Err(err).Msg("⚠️ Failed to clean up stale watchlist data")
	} else if deleted > 0 {
		s.logger.Info().Int64("deleted_keys", deleted).Msg("🧹 Cleaned up stale watchlist data")
	}

	s.logger.Info().Msg("🔄 Starting watchlist analysis cycle")

	// Fetch ALL ticker prices in a single API call (major optimization)
	allPrices, err := s.api.GetAllTickers(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to fetch batch ticker prices")
		return fmt.Errorf("failed to fetch batch ticker prices: %w", err)
	}
	s.logger.Info().Int("tickers_fetched", len(allPrices)).Msg("📊 Batch ticker prices fetched")

	// Get active symbols WITH their zone data (avoids double Redis reads)
	activeSymbolsData := s.getActiveSymbolsWithData(ctx)
	s.logger.Info().Int("symbols_with_zones", len(activeSymbolsData)).Msg("🎯 Active symbols")
	span.SetAttributes(attribute.Int("symbols.active", len(activeSymbolsData)))

	if len(activeSymbolsData) == 0 {
		cycleTime := time.Since(startTime)
		span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))
		s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
		s.logCycleComplete(cycleID, cycleTime, 0)
		return nil
	}

	// Analyze all symbols - collect limit order candidates (pass pre-fetched zone data AND prices)
	limitOrders := s.analyzeAllSymbolsWithData(ctx, activeSymbolsData, allPrices)

	s.logger.Info().
		Int("limit_order_candidates", len(limitOrders)).
		Msg("📋 Trade candidates collected")

	// Group trades by symbol for publishing to Redis
	symbolTrades := make(map[string][]*PotentialTrade)
	for _, trade := range limitOrders {
		symbolTrades[trade.Symbol] = append(symbolTrades[trade.Symbol], trade)
	}

	// Collect published symbols data for tabular summary
	type publishedSymbolInfo struct {
		Symbol        string
		OrderType     string // long or short
		ZoneLow       float64
		ZoneHigh      float64
		ZoneType      string // FVG, OB, or CHOCH
		SLPrice       float64
		TPPrice       float64
		SLDistPct     float64
		TPDistPct     float64
		RefinedLow    float64 // Refined zone low (for FVG)
		RefinedHigh   float64 // Refined zone high (for FVG)
		HasRefinement bool    // Whether this zone has refinement
	}
	var publishedSymbols []publishedSymbolInfo

	// Build watchlist data for each symbol (collect for bulk write)
	var bulkItems []models.BulkSetItem
	ttl := 4 * time.Hour // Watchlist TTL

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
			case models.PatternFVG:
				// Calculate refined zone based on mitigation percentage
				mitigationPct := s.config.PatternConfig.FVGMitigationPct
				if mitigationPct <= 0 {
					mitigationPct = 1.0 // Default to full zone if not configured
				}
				refinedTop, refinedBottom := calculateRefinedFVGZone(
					pattern.StructureHigh,
					pattern.StructureLow,
					string(pattern.Direction),
					mitigationPct,
				)

				fvgData := models.WatchlistFVGData{
					GapTop:        pattern.StructureHigh,
					GapBottom:     pattern.StructureLow,
					FVGCandleIdx:  0, // Not tracked in PatternResult
					FVGType:       string(pattern.Direction),
					EntryPrice:    trade.EntryPrice,
					StopLoss:      trade.SLPrice,
					GapSize:       pattern.StructureHigh - pattern.StructureLow,
					RefinedTop:    refinedTop,
					RefinedBottom: refinedBottom,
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

		// Prepare bulk write item
		key := s.redis.BuildKey("watchlist", symbol)
		jsonData, err := json.Marshal(watchlistData)
		if err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal watchlist data")
			continue
		}
		bulkItems = append(bulkItems, models.BulkSetItem{
			Key:   key,
			Value: string(jsonData),
			TTL:   ttl,
		})

		publishedCount++

		// Add ALL FVGs to the summary (one row per FVG)
		// Find matching trade for SL/TP info
		for _, fvg := range watchlistData.FVGs {
			// Find the trade that matches this FVG
			var slPrice, tpPrice, slDistPct, tpDistPct float64
			for _, trade := range trades {
				if trade.Pattern != nil &&
					trade.Pattern.PatternType == models.PatternFVG &&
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
				Symbol:        symbol,
				OrderType:     watchlistData.Direction,
				ZoneLow:       fvg.GapBottom,
				ZoneHigh:      fvg.GapTop,
				ZoneType:      "FVG",
				SLPrice:       slPrice,
				TPPrice:       tpPrice,
				SLDistPct:     slDistPct,
				TPDistPct:     tpDistPct,
				RefinedLow:    fvg.RefinedBottom,
				RefinedHigh:   fvg.RefinedTop,
				HasRefinement: true,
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

	// Bulk write all watchlist data to Redis in a single pipeline
	if len(bulkItems) > 0 {
		s.logger.Info().Int("items", len(bulkItems)).Msg("📤 Bulk publishing watchlist to Redis...")
		if err := s.redis.BulkSet(ctx, bulkItems); err != nil {
			s.logger.Error().Err(err).Msg("❌ Failed to bulk publish watchlist")
		} else {
			s.logger.Info().Int("items", len(bulkItems)).Msg("✅ Bulk published all watchlist data to Redis")
		}
	}

	// Print tabular summary
	if len(publishedSymbols) > 0 {
		s.logger.Info().Msg("")
		s.logger.Info().Msg("┌───────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐")
		s.logger.Info().Msg("│                                           📋 WATCHLIST PUBLISHED TO REDIS                                                                        │")
		s.logger.Info().Msg("├──────────────┬────────────┬──────────────────────────┬──────────────────────────┬───────────┬────────────┬────────────┬─────────┬─────────────┤")
		s.logger.Info().Msg("│ Symbol       │ Order Type │ Original Zone            │ Refined Zone             │ Zone Type │ SL Price   │ TP Price   │ SL %    │ TP %        │")
		s.logger.Info().Msg("├──────────────┼────────────┼──────────────────────────┼──────────────────────────┼───────────┼────────────┼────────────┼─────────┼─────────────┤")
		for _, info := range publishedSymbols {
			refinedZone := "        -             "
			if info.HasRefinement {
				refinedZone = fmt.Sprintf("%10.6f - %-10.6f", info.RefinedLow, info.RefinedHigh)
			}
			s.logger.Info().Msgf("│ %-12s │ %-10s │ %10.6f - %-10.6f │ %s │ %-9s │ %10.6f │ %10.6f │ %6.2f%% │ %10.2f%% │",
				info.Symbol, info.OrderType, info.ZoneLow, info.ZoneHigh, refinedZone, info.ZoneType, info.SLPrice, info.TPPrice, info.SLDistPct, info.TPDistPct)
		}
		s.logger.Info().Msg("└──────────────┴────────────┴──────────────────────────┴──────────────────────────┴───────────┴────────────┴────────────┴─────────┴─────────────┘")
		s.logger.Info().Msg("")
	}

	s.logger.Info().
		Int("symbols_analyzed", len(activeSymbolsData)).
		Int("symbols_with_patterns", len(symbolTrades)).
		Int("symbols_published", publishedCount).
		Int("total_entry_zones", len(publishedSymbols)).
		Int("total_patterns", len(limitOrders)).
		Str("duration", time.Since(startTime).String()).
		Msg("📊 Watchlist cycle summary")

	cycleTime := time.Since(startTime)
	span.SetAttributes(
		attribute.Int("symbols.analyzed", len(activeSymbolsData)),
		attribute.Int("symbols.with_patterns", len(symbolTrades)),
		attribute.Int("symbols.published", publishedCount),
		attribute.Int("patterns.total", len(limitOrders)),
		attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()),
	)

	s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
	s.logCycleComplete(cycleID, cycleTime, len(activeSymbolsData))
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

// AnalysisResult holds results from analyzing a single symbol
type AnalysisResult struct {
	LimitOrders []*PotentialTrade
}

// AnalysisJob represents a job for the worker pool with pre-fetched data.
type AnalysisJob struct {
	Symbol      string
	ZoneData    *models.LiquidationCacheDataFull
	MarketPrice float64
}

// analyzeAllSymbolsWithData analyzes all symbols concurrently with pre-fetched zone data and prices.
// This avoids double Redis reads and per-symbol ticker API calls.
func (s *Service) analyzeAllSymbolsWithData(ctx context.Context, symbolsData map[string]*models.LiquidationCacheDataFull, allPrices map[string]float64) []*PotentialTrade {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan AnalysisJob, len(symbolsData))
	resultsChan := make(chan AnalysisResult, len(symbolsData))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				limitOrders := s.AnalyzeSymbolWithData(ctx, job.Symbol, job.ZoneData, job.MarketPrice)
				resultsChan <- AnalysisResult{
					LimitOrders: limitOrders,
				}
			}
		}()
	}

	for symbol, zoneData := range symbolsData {
		price := allPrices[symbol]
		if price <= 0 {
			s.logger.Debug().Str("symbol", symbol).Msg("No price in batch ticker, skipping")
			continue
		}
		jobs <- AnalysisJob{Symbol: symbol, ZoneData: zoneData, MarketPrice: price}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var allLimitOrders []*PotentialTrade
	for ar := range resultsChan {
		allLimitOrders = append(allLimitOrders, ar.LimitOrders...)
	}

	return allLimitOrders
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

// filterFVGsOutsideOBImpulsiveMoves filters out FVGs that fall within any Order Block's impulsive move range.
// If an FVG's candle index falls between an OB's ImpulsiveStartIdx and ImpulsiveEndIdx, it's discarded.
// This is because trading from the OB origin is more profitable than trading from an FVG within the move.
func filterFVGsOutsideOBImpulsiveMoves(fvgPatterns, obPatterns []*models.PatternResult, log *logger.Logger) []*models.PatternResult {
	if len(fvgPatterns) == 0 || len(obPatterns) == 0 {
		return fvgPatterns
	}

	var filtered []*models.PatternResult
	for _, fvg := range fvgPatterns {
		isWithinOBMove := false
		for _, ob := range obPatterns {
			// Check if FVG candle index falls within OB impulsive move range
			if fvg.PatternCandleIdx >= ob.ImpulsiveStartIdx && fvg.PatternCandleIdx <= ob.ImpulsiveEndIdx {
				log.Debug().
					Int("fvg_idx", fvg.PatternCandleIdx).
					Int("ob_start", ob.ImpulsiveStartIdx).
					Int("ob_end", ob.ImpulsiveEndIdx).
					Float64("fvg_high", fvg.StructureHigh).
					Float64("fvg_low", fvg.StructureLow).
					Float64("ob_high", ob.StructureHigh).
					Float64("ob_low", ob.StructureLow).
					Msg("FVG discarded: within OB impulsive move range")
				isWithinOBMove = true
				break
			}
		}
		if !isWithinOBMove {
			filtered = append(filtered, fvg)
		}
	}
	return filtered
}

// calculateRefinedFVGZone calculates the refined FVG zone after applying mitigation percentage.
// For bullish FVG: We want price to retrace DOWN into the gap, so refined zone is the lower portion.
// For bearish FVG: We want price to retrace UP into the gap, so refined zone is the upper portion.
// mitigationPct of 0.618 means we want 61.8% retracement into the FVG.
func calculateRefinedFVGZone(gapTop, gapBottom float64, direction string, mitigationPct float64) (refinedTop, refinedBottom float64) {
	gapSize := gapTop - gapBottom
	mitigationSize := gapSize * mitigationPct

	if direction == models.DirectionBullish || direction == models.TradeSideLong {
		// Bullish FVG: Price retraces DOWN into gap
		// Refined zone is the lower portion (deeper retracement = better entry)
		refinedTop = gapBottom + mitigationSize
		refinedBottom = gapBottom
	} else {
		// Bearish FVG: Price retraces UP into gap
		// Refined zone is the upper portion (deeper retracement = better entry)
		refinedTop = gapTop
		refinedBottom = gapTop - mitigationSize
	}
	return refinedTop, refinedBottom
}
