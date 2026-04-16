// Package watchlist implements the Watchlist Service.
// It detects CHOCH, FVG, and Order Block patterns and publishes them to Redis for the Watcher service.
package watchlist

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/asifr/quant-trading/internal/services/common"
	"golang.org/x/time/rate"
)

// ExecutionConfig holds configuration for watchlist service.
type ExecutionConfig struct {
	Timeframe               string
	AnalysisIntervalSeconds int
	WatchlistTTLSeconds     int // Watchlist entry expiry

	// Pattern detection
	PatternConfig models.PatternConfig

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// API Rate Limiting
	APIRateLimiting config.APIRateLimitingConfig

	// Worker pool configuration
	MaxWorkers int
}

// Service is the Execution Service (Service C).
type Service struct {
	config               ExecutionConfig
	exchangeName         string // Name of the exchange this service is running for
	symbols              []string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI // Use centralized interface
	logger               *logger.Logger
	rateLimiter          *rate.Limiter // API rate limiter shared across all goroutines
	positionLimitChecker *common.PositionLimitChecker
	analysisCycleLock    *common.AnalysisCycleLock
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
	if len(symbols) == 0 {
		return nil, fmt.Errorf("watchlist: empty symbols for exchange %s; set exchanges.*.symbols in config", exchangeName)
	}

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

	strategyCfg := cfg.Strategy.StrategyExecution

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
		CHOCHTimeframe:                        strategyCfg.CHOCHTimeframe,
		CHOCHAnalysisCandles:                  strategyCfg.CHOCHAnalysisCandles,
		CHOCHSwingLookback:                    strategyCfg.CHOCHSwingLookback,
		CHOCHInternalRetracementPct:           strategyCfg.CHOCHInternalRetracementPct,
		CHOCHRequireLiquidationZoneTouch:      strategyCfg.CHOCHRequireLiquidationZoneTouch,
		FVGRequireLiquidationZoneTouch:        strategyCfg.FVGRequireLiquidationZoneTouch,
		OrderBlockRequireLiquidationZoneTouch: strategyCfg.OrderBlockRequireLiquidationZoneTouch,
		CHOCHPOIZoneFibLevel:                  strategyCfg.CHOCHPOIZoneFibLevel,
		CHOCHMaxAgeCandles:                    strategyCfg.CHOCHMaxAgeCandles,
		FVGMaxAgeAfterCHOCHCandles:            strategyCfg.FVGMaxAgeAfterCHOCHCandles,
		// Prefer per-pattern max_age_candles for BOS-based FVG detection.
		// Fallback to legacy strategy.execution.fvg_max_age_candles if not set.
		FVGMaxAgeCandles: func() int {
			if strategyCfg.Patterns.FVG.MaxAgeCandles > 0 {
				return strategyCfg.Patterns.FVG.MaxAgeCandles
			}
			return strategyCfg.FVGMaxAgeCandles
		}(),
		OrderBlockMaxAgeAfterCHOCHCandles: strategyCfg.OrderBlockMaxAgeAfterCHOCHCandles,
		// Prefer per-pattern max_age_candles for BOS-based OB detection.
		// Fallback to legacy strategy.execution.order_block_max_age_candles if not set.
		OrderBlockMaxAgeCandles: func() int {
			if strategyCfg.Patterns.OrderBlock.MaxAgeCandles > 0 {
				return strategyCfg.Patterns.OrderBlock.MaxAgeCandles
			}
			return strategyCfg.OrderBlockMaxAgeCandles
		}(),
		FVGMaxAgeAfterLastBOSCandles:        strategyCfg.Patterns.FVG.MaxAgeAfterLastBOSCandles,
		OrderBlockMaxAgeAfterLastBOSCandles: strategyCfg.Patterns.OrderBlock.MaxAgeAfterLastBOSCandles,
		CHOCHExhaustionEnabled:              strategyCfg.CHOCHExhaustionEnabled,
		CHOCHLiquiditySweepMinWickPct:       strategyCfg.CHOCHLiquiditySweepMinWickPct,
		OrderBlockEnabled:                   strategyCfg.Patterns.OrderBlock.Enabled,
		OrderBlockEntryLevelPct:             strategyCfg.Patterns.OrderBlock.EntryLevelPct,
		OrderBlockMinImpulsive:              strategyCfg.Patterns.OrderBlock.MinImpulsive,
		OrderBlockMaxLookback:               strategyCfg.Patterns.OrderBlock.MaxLookback,
		OrderBlockDisplacementMult:          strategyCfg.Patterns.OrderBlock.DisplacementMult,
		OrderBlockMaxOppositeInMove:         strategyCfg.Patterns.OrderBlock.MaxOppositeInMove,
		OrderBlockATRPeriod:                 strategyCfg.Patterns.OrderBlock.ATRPeriod,
		OrderBlockATRMultiplier:             strategyCfg.Patterns.OrderBlock.ATRMultiplier,
		OrderBlockSwingLookback:             strategyCfg.Patterns.FVG.SwingLookback, // Reuse FVG swing lookback for BOS validation
		FVGEnabled:                          strategyCfg.Patterns.FVG.Enabled,
		FVGEntryLevelPct:                    strategyCfg.Patterns.FVG.EntryLevelPct,
		FVGMinGapATRPct:                     strategyCfg.Patterns.FVG.MinGapATRPct,
		FVGSwingLookback:                    strategyCfg.Patterns.FVG.SwingLookback,
		FVGImpulseVolumeMult:                strategyCfg.Patterns.FVG.ImpulseVolumeMult,
		FVGVolumeAvgPeriod:                  strategyCfg.Patterns.FVG.VolumeAvgPeriod,
		FVGMaxWickPct:                       strategyCfg.Patterns.FVG.MaxWickPct,
		MaxPriceMovementPct:                 strategyCfg.MaxPriceMovementPct,
		LiquidityInvalidation: models.LiquidityInvalidationConfig{
			Enabled:                 strategyCfg.LiquidityInvalidationEnabled,
			CloseBeyondEnabled:      strategyCfg.LiquidityCloseBeyondEnabled,
			SwingRetracementEnabled: strategyCfg.LiquiditySwingRetracementEnabled,
			SwingRetracementPct:     strategyCfg.LiquiditySwingRetracementPct,
		},
		Patterns: models.PatternConfigs{
			StructureBreak: models.PatternConfigEntry{
				Name:           strategyCfg.Patterns.StructureBreak.Name,
				Priority:       strategyCfg.Patterns.StructureBreak.Priority,
				EntryType:      strategyCfg.Patterns.StructureBreak.EntryType,
				MaxAgeCandles:  strategyCfg.Patterns.StructureBreak.MaxAgeCandles,
				MaxAgeAfterBOS: strategyCfg.Patterns.StructureBreak.MaxAgeAfterBOS,
			},
			LiquiditySweep: models.PatternConfigEntry{
				Name:           strategyCfg.Patterns.LiquiditySweep.Name,
				Priority:       strategyCfg.Patterns.LiquiditySweep.Priority,
				EntryType:      strategyCfg.Patterns.LiquiditySweep.EntryType,
				MaxAgeCandles:  strategyCfg.Patterns.LiquiditySweep.MaxAgeCandles,
				MaxAgeAfterBOS: strategyCfg.Patterns.LiquiditySweep.MaxAgeAfterBOS,
			},
			BOSChainAligned: models.PatternConfigEntry{
				Name:                      strategyCfg.Patterns.BOSChainAligned.Name,
				Priority:                  strategyCfg.Patterns.BOSChainAligned.Priority,
				EntryType:                 strategyCfg.Patterns.BOSChainAligned.EntryType,
				MaxAgeCandles:             strategyCfg.Patterns.BOSChainAligned.MaxAgeCandles,
				MaxAgeAfterBOS:            strategyCfg.Patterns.BOSChainAligned.MaxAgeAfterBOS,
				MaxAgeAfterLastBOSCandles: strategyCfg.Patterns.BOSChainAligned.MaxAgeAfterLastBOSCandles,
				FibLevel:                  strategyCfg.Patterns.BOSChainAligned.FibLevel,
			},
			FVG: models.PatternConfigEntry{
				Name:           strategyCfg.Patterns.FVG.Name,
				Priority:       strategyCfg.Patterns.FVG.Priority,
				EntryType:      strategyCfg.Patterns.FVG.EntryType,
				MaxAgeCandles:  strategyCfg.Patterns.FVG.MaxAgeCandles,
				MaxAgeAfterBOS: strategyCfg.Patterns.FVG.MaxAgeAfterBOS,
			},
			OrderBlock: models.PatternConfigEntry{
				Name:           strategyCfg.Patterns.OrderBlock.Name,
				Priority:       strategyCfg.Patterns.OrderBlock.Priority,
				EntryType:      strategyCfg.Patterns.OrderBlock.EntryType,
				MaxAgeCandles:  strategyCfg.Patterns.OrderBlock.MaxAgeCandles,
				MaxAgeAfterBOS: strategyCfg.Patterns.OrderBlock.MaxAgeAfterBOS,
			},
			VolumeRejection: models.VolumeRejectionPatternEntry{
				Name:                   strategyCfg.Patterns.VolumeRejection.Name,
				Priority:               strategyCfg.Patterns.VolumeRejection.Priority,
				EntryType:              strategyCfg.Patterns.VolumeRejection.EntryType,
				MaxAgeCandles:          strategyCfg.Patterns.VolumeRejection.MaxAgeCandles,
				MaxAgeAfterBOS:         strategyCfg.Patterns.VolumeRejection.MaxAgeAfterBOS,
				RejectionVolumeMult:    strategyCfg.Patterns.VolumeRejection.RejectionVolumeMult,
				RejectionMinWickPct:    strategyCfg.Patterns.VolumeRejection.RejectionMinWickPct,
				ConfirmationVolumeMult: strategyCfg.Patterns.VolumeRejection.ConfirmationVolumeMult,
				ConfirmationMinBodyPct: strategyCfg.Patterns.VolumeRejection.ConfirmationMinBodyPct,
				ConfirmationLookback:   strategyCfg.Patterns.VolumeRejection.ConfirmationLookback,
				VolumeAvgPeriod:        strategyCfg.Patterns.VolumeRejection.VolumeAvgPeriod,
			},
			VolumeProfile: models.VolumeProfilePatternEntry{
				Name:               strategyCfg.Patterns.VolumeProfile.Name,
				Priority:           strategyCfg.Patterns.VolumeProfile.Priority,
				EntryType:          strategyCfg.Patterns.VolumeProfile.EntryType,
				MaxAgeCandles:      strategyCfg.Patterns.VolumeProfile.MaxAgeCandles,
				MaxAgeAfterBOS:     strategyCfg.Patterns.VolumeProfile.MaxAgeAfterBOS,
				Enabled:            strategyCfg.Patterns.VolumeProfile.Enabled,
				NumLevels:          strategyCfg.Patterns.VolumeProfile.NumLevels,
				MinHVNs:            strategyCfg.Patterns.VolumeProfile.MinHVNs,
				HVNBreakoutPct:     strategyCfg.Patterns.VolumeProfile.HVNBreakoutPct,
				BandwidthFactor:    strategyCfg.Patterns.VolumeProfile.BandwidthFactor,
				MinProminenceRatio: strategyCfg.Patterns.VolumeProfile.MinProminenceRatio,
				HVNBoundaryRatio:   strategyCfg.Patterns.VolumeProfile.HVNBoundaryRatio,
			},
		},
		DebugLog: debugLogFunc,
	}

	execCfg := ExecutionConfig{
		Timeframe:               strategyCfg.ExecutionTimeframe,
		AnalysisIntervalSeconds: cfg.Redis.ExecutionIntervalSeconds,
		WatchlistTTLSeconds:     strategyCfg.WatchlistTTLSeconds,
		PatternConfig:           patternCfg,
		TradeBullishMarkets:     strategyCfg.TradeBullishMarkets,
		TradeBearishMarkets:     strategyCfg.TradeBearishMarkets,
		TradeRangedMarkets:      strategyCfg.TradeRangedMarkets,
		RequireVerifiedZones:    strategyCfg.RequireVerifiedZones,
		APIRateLimiting:         strategyCfg.APIRateLimiting,
		MaxWorkers:              strategyCfg.MaxWorkers,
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
		Int("symbols", len(symbols)).
		Int("interval", execCfg.AnalysisIntervalSeconds).
		Str("order_block", orderBlockStatus).
		Str("fvg", fvgStatus).
		Str("verification", verificationStatus).
		Str("markets", fmt.Sprintf("Bullish=%s Bearish=%s Ranged=%s", bullish, bearish, ranged)).
		Msg("🚀 Watchlist Service initialized")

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

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	// Create distributed lock for analysis cycle coordination
	// Lock TTL should be short to allow quick recovery if service crashes
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "watchlist", 15*time.Second, log)

	return &Service{
		config:               execCfg,
		symbols:              symbols,
		redis:                redis,
		api:                  api,
		logger:               log,
		rateLimiter:          rateLimiter,
		positionLimitChecker: positionLimitChecker,
		analysisCycleLock:    analysisCycleLock,
	}, nil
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

// createPotentialTrade creates a potential trade from a detected pattern.
// No SL/TP calculation - execution service handles risk management.
func (s *Service) createPotentialTrade(
	symbol string,
	pattern *models.PatternResult,
	zone models.LiquidationZoneCacheData,
	zoneIdx int,
	marketStructure string,
	marketPrice float64,
	liquidityTargets *models.LiquidityTargetsCacheData,
) *models.WatchlistPotentialTrade {
	s.logger.WithSymbol(symbol).Debug().
		Str("pattern", string(pattern.PatternType)).
		Str("direction", string(pattern.Direction)).
		Float64("entry", pattern.EntryPrice).
		Msg("Trade candidate created")

	return &models.WatchlistPotentialTrade{
		Symbol:           symbol,
		Pattern:          pattern,
		Zone:             zone,
		ZoneIdx:          zoneIdx,
		MarketStructure:  marketStructure,
		MarketPrice:      marketPrice,
		LiquidityTargets: liquidityTargets,
	}
}

// AnalyzeSymbol analyzes a symbol and returns potential trades.
// Does NOT execute trades - just collects valid candidates for prioritization.
// calculateCHOCHCandles calculates CHOCH candles based on zone origin.
// If OB formed N HTF candles ago, we need N × HTF_hours × 60 / CHOCH_minutes candles.
// Example: OB 10 HTF candles ago (4h) for 5m CHOCH = 10 × 4 × 60 / 5 = 480 candles
func (s *Service) calculateCHOCHCandles(zones []models.LiquidationZoneCacheData, htfTimeframe string, chochTimeframe string, log *logger.Logger) int {
	// Find the largest OriginCandleIdx (oldest zone - most candles from end)
	htfCandlesAgo := 0
	var zoneOrigin string

	for _, zone := range zones {
		if zone.Origin != "" && zone.Origin != models.ZoneOriginUnknown {
			if zone.OriginCandleIdx > htfCandlesAgo {
				htfCandlesAgo = zone.OriginCandleIdx
				zoneOrigin = zone.Origin
			}
		}
	}

	// If no valid origin found, use default
	if htfCandlesAgo == 0 {
		log.Debug().Msg("No zone origin found, using default 100 candles")
		return 100
	}

	// Get HTF timeframe in hours
	htfHours := timeframeToHours(htfTimeframe)
	// Get CHOCH timeframe in minutes
	chochMinutes := timeframeToMinutes(chochTimeframe)

	if htfHours == 0 || chochMinutes == 0 {
		log.Debug().
			Str("htf_timeframe", htfTimeframe).
			Str("choch_timeframe", chochTimeframe).
			Msg("Invalid timeframe, using default 100 candles")
		return 100
	}

	// Formula: htf_candles_ago × htf_hours × 60 / choch_minutes
	// Example: 10 HTF candles ago (4h) for 5m = 10 × 4 × 60 / 5 = 480 candles
	requiredCandles := htfCandlesAgo * htfHours * 60 / chochMinutes

	// Add small buffer
	requiredCandles += 10

	// Apply min/max limits
	minCandles := 50
	maxCandles := 2000

	if requiredCandles < minCandles {
		requiredCandles = minCandles
	}
	if requiredCandles > maxCandles {
		requiredCandles = maxCandles
	}

	log.Info().
		Int("htf_candles_ago", htfCandlesAgo).
		Str("zone_origin", zoneOrigin).
		Int("htf_hours", htfHours).
		Int("choch_minutes", chochMinutes).
		Int("required_candles", requiredCandles).
		Msg("📊 Dynamic CHOCH candles calculated")

	return requiredCandles
}

// timeframeToHours converts a timeframe string to hours
func timeframeToHours(tf string) int {
	switch tf {
	case "1m":
		return 0 // Less than 1 hour
	case "5m":
		return 0
	case "15m":
		return 0
	case "30m":
		return 0
	case "1h":
		return 1
	case "4h":
		return 4
	case "1d":
		return 24
	default:
		return 0
	}
}

// getDirectionData gets direction data from Redis (from Direction Service).
func (s *Service) getDirectionData(ctx context.Context, symbol string) (*models.DirectionCacheData, error) {
	key := s.redis.BuildKey(models.RedisNSDirection, symbol)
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

// timeframeToMinutes converts a timeframe string to minutes
func timeframeToMinutes(tf string) int {
	switch tf {
	case "1m":
		return 1
	case "3m":
		return 3
	case "5m":
		return 5
	case "15m":
		return 15
	case "30m":
		return 30
	case "1h":
		return 60
	case "4h":
		return 240
	case "1d":
		return 1440
	default:
		return 0
	}
}

func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) []*models.WatchlistPotentialTrade {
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
	trades, _, _, _, _ := s.AnalyzeSymbolWithData(ctx, symbol, zoneData, ticker.GetLastPrice())
	return trades
}

// AnalyzeSymbolWithData analyzes a symbol with pre-fetched zone data and market price.
// This is the optimized version that avoids redundant Redis reads and API calls.
// Returns both trade candidates AND raw BOS result (for publishing even without trades).
func (s *Service) AnalyzeSymbolWithData(ctx context.Context, symbol string, zoneData *models.LiquidationCacheDataFull, marketPriceValue float64) ([]*models.WatchlistPotentialTrade, *models.CHOCHResult, *models.VolumeRejectionResult, *models.WatchlistVolumeProfileData, *models.WatchlistBOSChainAligned) {
	log := s.logger.WithSymbol(symbol)
	pcfg := s.config.PatternConfig

	// Collect limit order trade candidates (FVG/OB)
	var limitOrderTrades []*models.WatchlistPotentialTrade

	if zoneData == nil {
		log.Debug().Msg("No liquidation data (skipping)")
		return nil, nil, nil, nil, nil
	}

	if marketPriceValue <= 0 {
		log.Debug().Msg("Invalid market price (skipping)")
		return nil, nil, nil, nil, nil
	}

	// Extract direction
	marketStructure := zoneData.GetDirection()

	zones := zoneData.LiquidationZones
	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones (skipping)")
		return nil, nil, nil, nil, nil
	}

	chochCandles, candles, closedCandlesForBOS, ok := s.fetchCHOCHCandles(ctx, symbol, zones, zoneData.Timeframe, log)
	if !ok {
		return nil, nil, nil, nil, nil
	}

	_, bosDirection := deriveBOSBias(marketStructure, zones)

	// Calculate raw BOS result using HTF swing points as starting point
	rawBOSResult := s.calculateRawBOSResult(ctx, symbol, closedCandlesForBOS, bosDirection, log)

	// New watchlist pattern: BOS-chain continuation aligned with HTF direction.
	// Non-negotiable: B1 (latest BOS candle) must penetrate an HTF liquidation zone.
	bosChainAligned := s.detectBOSChainAlignedPattern(closedCandlesForBOS, marketStructure, &rawBOSResult, zones)

	// Apply market direction filter for POI pattern detection
	if s.shouldSkipMarket(marketStructure) {
		log.Debug().Str("direction", marketStructure).Msg("Skipping market (disabled in config)")
		return nil, &rawBOSResult, nil, nil, bosChainAligned
	}

	// Check verification requirement
	if s.config.RequireVerifiedZones {
		if !zoneData.Locked {
			log.Debug().
				Bool("locked", zoneData.Locked).
				Msg("Skipping symbol: zones not verified (require_verified_zones=true)")
			// Still return the raw BOS result for publishing
			return nil, &rawBOSResult, nil, nil, bosChainAligned
		}
		log.Debug().Msg("✅ Symbol verified (locked=true)")
	}

	log.Info().Str("direction", marketStructure).Int("zones", len(zones)).Msg("Analyzing")

	// Track volume rejection across zones (only keep first valid one)
	var volumeRejectionResult *models.VolumeRejectionResult
	vrCfg := pcfg.Patterns.VolumeRejection

	// Check each zone for patterns
	for zoneIdx, zone := range zones {
		poiLow := zone.Low
		poiHigh := zone.High
		zoneType := zone.Type

		if !validateZoneBounds(poiLow, poiHigh) {
			log.Debug().
				Int("zone", zoneIdx+1).
				Str("type", zoneType).
				Float64("low", poiLow).
				Float64("high", poiHigh).
				Msg("Skipping invalid zone bounds")
			continue
		}

		// Check if zone should be invalidated based on subsequent price action
		if checkZoneInvalidation(poiLow, poiHigh, zoneType, candles, pcfg, log, zoneIdx) {
			continue
		}

		// Volume rejection detection (only keep first valid one)
		if volumeRejectionResult == nil {
			volumeRejectionResult = detectVolumeRejectionInZone(candles, marketStructure, vrCfg, poiLow, poiHigh, log, zoneIdx, zoneType)
		}

		log.Debug().
			Int("zone", zoneIdx+1).
			Str("type", zoneType).
			Float64("low", poiLow).
			Float64("high", poiHigh).
			Str("market_structure", marketStructure).
			Msg("Checking zone")

		// Determine pattern bias
		patternBias, validBias := determinePatternBias(marketStructure, zoneType)
		if !validBias {
			continue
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

		// Pattern Detection: CHOCH (mandatory) and Order Block/FVG (entry tools)

		// CHOCH (Change of Character) - MANDATORY CONFIRMATION CHECK
		var chochConfirmed bool
		var chochPattern *models.PatternResult

		closedCandles := chochCandles[:len(chochCandles)-1]
		chochDirection := marketStructure
		if marketStructure == models.DirectionRanged {
			chochDirection = patternBias
		}

		// Use the pre-calculated rawBOSResult for BOS-based OB/FVG detection
		zoneRawChochResult := rawBOSResult

		// Try to get CHOCH pattern
		chochPattern = core.DetectCHOCHPattern(candles, patternBias, poiLow, poiHigh, chochDirection, chochCandles, pcfg)

		if chochPattern != nil && chochPattern.CHOCHSwingPoint != nil {
			// Zone Respect Validation
			if pcfg.CHOCHRequireLiquidationZoneTouch {
				if !validateCHOCHZoneTouch(chochPattern, poiLow, poiHigh, patternBias, closedCandles, log, zoneIdx, zoneType) {
					continue
				}
			}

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

			// Price Movement Validation
			if !validatePriceMovement(chochPattern, closedCandles, marketPriceValue, pcfg.MaxPriceMovementPct, log) {
				chochConfirmed = false
				chochPattern = nil
			}
		}

		// Collect ALL patterns for this zone
		var fvgPatterns []*models.PatternResult
		var obPatterns []*models.PatternResult

		// BOS-based zone touch validation
		requireZoneTouchForOB := pcfg.OrderBlockRequireLiquidationZoneTouch
		requireZoneTouchForFVG := pcfg.FVGRequireLiquidationZoneTouch
		requireZoneTouchForOBFVG := requireZoneTouchForOB || requireZoneTouchForFVG

		bosZoneTouchValid := false
		if len(zoneRawChochResult.BOSLevels) >= 2 {
			if requireZoneTouchForOBFVG {
				bosZoneTouchValid = validateBOSZoneTouch(zoneRawChochResult.BOSLevels, poiLow, poiHigh, patternBias, closedCandles, log, zoneIdx, zoneType)
			} else {
				bosZoneTouchValid = true
			}
		}

		// Order Blocks: Detect using BOS-based validation
		if pcfg.OrderBlockEnabled && len(zoneRawChochResult.BOSLevels) >= 2 && bosZoneTouchValid {
			// Use the new BOS-based Order Block detection
			obPatterns = core.DetectAllOrderBlockPatternsWithBOS(
				candles,
				convertPatternBiasToTradeDirection(patternBias),
				poiLow, poiHigh,
				pcfg,
				chochCandles,
				zoneRawChochResult.BOSLevels,
				zoneRawChochResult.InternalLevels,
			)
			if len(obPatterns) > 0 {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("ob_count", len(obPatterns)).
					Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
					Msg("📦 ORDER BLOCKS detected (BOS-based validation)")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
					Msg("No order block patterns (BOS-based)")
			}
		} else if pcfg.OrderBlockEnabled && len(zoneRawChochResult.BOSLevels) < 2 {
			log.Debug().
				Int("zone", zoneIdx+1).
				Str("zone_type", zoneType).
				Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
				Msg("Order Block skipped: need at least 2 BOS levels")
		}

		// FVGs: Detect using BOS-based validation (NO CHOCH required)
		// FVGs are valid if they fall within the price range between internal level and latest BOS
		if pcfg.FVGEnabled && len(zoneRawChochResult.BOSLevels) >= 2 && bosZoneTouchValid {
			// Use the new BOS-based FVG detection
			fvgPatterns = core.DetectAllFVGPatternsWithBOS(
				candles,
				convertPatternBiasToTradeDirection(patternBias),
				poiLow, poiHigh,
				pcfg,
				symbol,
				chochCandles,
				zoneRawChochResult.BOSLevels,
				zoneRawChochResult.InternalLevels,
			)
			if len(fvgPatterns) > 0 {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("fvg_count", len(fvgPatterns)).
					Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
					Msg("🔥 FAIR VALUE GAPS detected (BOS-based validation)")
			} else {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
					Msg("No FVG patterns (BOS-based)")
			}
		} else if pcfg.FVGEnabled && len(zoneRawChochResult.BOSLevels) < 2 {
			log.Debug().
				Int("zone", zoneIdx+1).
				Str("zone_type", zoneType).
				Int("bos_levels", len(zoneRawChochResult.BOSLevels)).
				Msg("FVG skipped: need at least 2 BOS levels")
		}

		// CHOCH entries: Still require CHOCH confirmation (optional entry type)
		if chochConfirmed {
			// Add the CHOCH pattern itself (with POI zone)
			potentialTrade := s.createPotentialTrade(
				symbol,
				chochPattern,
				zone,
				zoneIdx+1,
				marketStructure,
				marketPriceValue,
				zoneData.LiquidityTargets,
			)
			log.Info().
				Str("pattern", string(chochPattern.PatternType)).
				Msg("📋 CHOCH POI zone collected")
			limitOrderTrades = append(limitOrderTrades, potentialTrade)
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

		// Skip zone if no patterns found at all
		if len(allPatterns) == 0 && !chochConfirmed {
			log.Debug().
				Int("zone", zoneIdx+1).
				Str("zone_type", zoneType).
				Msg("No patterns found for zone - skipping")
			continue
		}

		// Collect ALL patterns (FVGs and Order Blocks) - no filtering, execution handles risk management
		for _, p := range allPatterns {
			potentialTrade := s.createPotentialTrade(
				symbol,
				p,
				zone,
				zoneIdx+1,
				marketStructure,
				marketPriceValue,
				zoneData.LiquidityTargets,
			)

			log.Info().
				Str("pattern", string(p.PatternType)).
				Float64("entry", p.EntryPrice).
				Msg("📋 Entry zone collected")
			limitOrderTrades = append(limitOrderTrades, potentialTrade)
		}
	}

	// Volume Profile CHOCH detection
	// NOTE: rawBOSResult uses closedCandlesForBOS (chochCandles[:len-1]), so indices are relative to that
	// We pass closedCandlesForBOS to keep indices aligned
	var volumeProfileResult *models.WatchlistVolumeProfileData
	vpCfg := pcfg.Patterns.VolumeProfile
	if vpCfg.Enabled && len(rawBOSResult.BOSLevels) >= 2 && len(zones) > 0 {
		// Validate: last BOS candle must penetrate into ANY of the HTF liquidity zones
		// For bearish: check if the HIGH of the BOS candle penetrates the zone
		// For bullish: check if the LOW of the BOS candle penetrates the zone
		lastBOS := rawBOSResult.BOSLevels[len(rawBOSResult.BOSLevels)-1]
		lastBOSPenetrates := false
		var penetratedZone models.LiquidationZoneCacheData

		// Get the actual BOS candle to check high/low
		var bosCandleHigh, bosCandleLow float64
		if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandlesForBOS) {
			bosCandle := closedCandlesForBOS[lastBOS.Index]
			bosCandleHigh = bosCandle.High
			bosCandleLow = bosCandle.Low
		} else {
			// Fallback to BOSPrice if index is out of range
			bosCandleHigh = lastBOS.BOSPrice
			bosCandleLow = lastBOS.BOSPrice
		}

		for _, zone := range zones {
			// For bearish (resistance zones): check if candle HIGH penetrates the zone
			// For bullish (support zones): check if candle LOW penetrates the zone
			if zone.Type == models.ZoneTypeResistance {
				// Bearish setup: HIGH must be in zone
				if bosCandleHigh >= zone.Low && bosCandleHigh <= zone.High {
					lastBOSPenetrates = true
					penetratedZone = zone
					break
				}
			} else {
				// Bullish setup: LOW must be in zone
				if bosCandleLow >= zone.Low && bosCandleLow <= zone.High {
					lastBOSPenetrates = true
					penetratedZone = zone
					break
				}
			}
		}

		if !lastBOSPenetrates {
			log.Debug().
				Float64("last_bos_close", lastBOS.BOSPrice).
				Float64("last_bos_high", bosCandleHigh).
				Float64("last_bos_low", bosCandleLow).
				Int("zones_checked", len(zones)).
				Msg("Volume Profile: last BOS candle does not penetrate any HTF zone, skipping")
		} else {
			log.Debug().
				Float64("last_bos_close", lastBOS.BOSPrice).
				Float64("last_bos_high", bosCandleHigh).
				Float64("last_bos_low", bosCandleLow).
				Float64("zone_low", penetratedZone.Low).
				Float64("zone_high", penetratedZone.High).
				Str("zone_type", penetratedZone.Type).
				Msg("Volume Profile: last BOS candle penetrates HTF zone")
			// Determine VP direction based on market structure
			vpDirection := models.DirectionBullish
			if marketStructure == models.DirectionBearish {
				vpDirection = models.DirectionBearish
			}
			// Use closedCandlesForBOS to match the indices from rawBOSResult
			volumeProfileResult = detectVolumeProfileCHOCH(
				closedCandlesForBOS,
				rawBOSResult.BOSLevels,
				vpDirection,
				vpCfg,
				s.config.PatternConfig.CHOCHPOIZoneFibLevel,
				log,
			)
			if volumeProfileResult != nil {
				volumeProfileResult.Timeframe = s.config.PatternConfig.CHOCHTimeframe
				log.Info().
					Bool("has_choch", volumeProfileResult.HasCHOCH).
					Float64("poc", volumeProfileResult.POC).
					Int("hvns", len(volumeProfileResult.HVNs)).
					Msg("📊 Volume Profile analysis complete")

				// If VP CHOCH detected, add as tradeable pattern
				if volumeProfileResult.HasCHOCH && volumeProfileResult.BrokenHVN != nil {
					// Use the first zone for the trade entry (VP CHOCH is symbol-level, not zone-specific)
					if len(zones) > 0 {
						zone := zones[0]
						zoneType := zone.Type
						if zoneType == "" {
							if marketStructure == models.DirectionBearish {
								zoneType = models.ZoneTypeResistance
							} else {
								zoneType = models.ZoneTypeSupport
							}
						}

						// Determine trade direction from VP direction
						var tradeDirection models.TradeDirection
						if volumeProfileResult.Direction == models.DirectionBullish {
							tradeDirection = models.DirectionLong
						} else {
							tradeDirection = models.DirectionShort
						}

						// Calculate entry and SL from broken HVN
						brokenHVN := volumeProfileResult.BrokenHVN
						var entryPrice, slPrice float64
						if tradeDirection == models.DirectionLong {
							// Bullish: entry at HVN high, SL below HVN low
							entryPrice = brokenHVN.High
							slPrice = brokenHVN.Low
						} else {
							// Bearish: entry at HVN low, SL above HVN high
							entryPrice = brokenHVN.Low
							slPrice = brokenHVN.High
						}

						vpPattern := &models.PatternResult{
							Direction:      tradeDirection,
							PatternType:    models.PatternVolumeProfile,
							PatternSLPrice: slPrice,
							EntryPrice:     entryPrice,
							StructureHigh:  brokenHVN.High,
							StructureLow:   brokenHVN.Low,
						}

						potentialTrade := s.createPotentialTrade(
							symbol,
							vpPattern,
							zone,
							1,
							marketStructure,
							marketPriceValue,
							zoneData.LiquidityTargets,
						)

						log.Info().
							Str("pattern", string(vpPattern.PatternType)).
							Float64("entry", vpPattern.EntryPrice).
							Float64("sl", vpPattern.PatternSLPrice).
							Float64("poc", volumeProfileResult.POC).
							Msg("📊 Volume Profile CHOCH entry collected")
						limitOrderTrades = append(limitOrderTrades, potentialTrade)
					}
				}
			}
		}
	}

	if volumeRejectionResult != nil {
		attachVolumeRejectionFibPOIZone(
			volumeRejectionResult,
			closedCandlesForBOS,
			rawBOSResult.BOSLevels,
			pcfg.CHOCHPOIZoneFibLevel,
			log,
		)
	}

	// Return collected trades, raw BOS result, volume rejection, and volume profile
	log.Debug().
		Str("market_structure", marketStructure).
		Int("zones", len(zones)).
		Int("limit_order_candidates", len(limitOrderTrades)).
		Bool("volume_rejection", volumeRejectionResult != nil).
		Bool("volume_profile", volumeProfileResult != nil).
		Msg("Symbol analysis complete")
	return limitOrderTrades, &rawBOSResult, volumeRejectionResult, volumeProfileResult, bosChainAligned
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

	// Try to acquire distributed lock - only one of direction/liquidation/watchlist can run
	acquired, err := s.analysisCycleLock.TryAcquire(ctx)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to check analysis cycle lock")
		// Continue on error to avoid blocking all services
	} else if !acquired {
		span.SetAttributes(attribute.Bool("skipped.lock_held", true))
		return nil
	}
	defer func() {
		if acquired {
			_ = s.analysisCycleLock.Release(ctx)
		}
	}()

	s.logger.Info().Msg("🔄 Starting watchlist analysis cycle")

	// Check max open positions limit early to avoid unnecessary processing
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return nil
	}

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

	// If batch ticker returned empty (exchange doesn't support it), fetch individual tickers
	if len(allPrices) == 0 && len(activeSymbolsData) > 0 {
		s.logger.Info().Int("symbols", len(activeSymbolsData)).Msg("📊 Batch ticker empty, fetching individual tickers...")
		allPrices = make(map[string]float64)
		fetched := 0
		for symbol := range activeSymbolsData {
			ticker, err := s.api.GetTicker(ctx, symbol)
			if err != nil {
				s.logger.Debug().Err(err).Str("symbol", symbol).Msg("Failed to get individual ticker")
				continue
			}
			allPrices[symbol] = ticker.GetLastPrice()
			fetched++
			if fetched%10 == 0 {
				s.logger.Info().Int("fetched", fetched).Int("total", len(activeSymbolsData)).Msg("📊 Fetching tickers...")
			}
		}
		s.logger.Info().Int("tickers_fetched", len(allPrices)).Msg("📊 Individual ticker prices fetched")
	}

	if len(activeSymbolsData) == 0 {
		cycleTime := time.Since(startTime)
		span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))
		s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
		s.logCycleComplete(cycleID, cycleTime, 0)
		return nil
	}

	// Analyze all symbols - collect limit order candidates AND raw BOS results (pass pre-fetched zone data AND prices)
	limitOrders, symbolBOSResults, symbolVolumeRejections, symbolVolumeProfiles, symbolBOSChainAligned := s.analyzeAllSymbolsWithData(ctx, activeSymbolsData, allPrices)

	s.logger.Info().
		Int("limit_order_candidates", len(limitOrders)).
		Int("symbols_with_bos_data", len(symbolBOSResults)).
		Int("symbols_with_volume_rejection", len(symbolVolumeRejections)).
		Int("symbols_with_volume_profile", len(symbolVolumeProfiles)).
		Int("symbols_with_bos_chain_aligned", len(symbolBOSChainAligned)).
		Msg("📋 Trade candidates collected")

	// Group trades by symbol for publishing to Redis
	symbolTrades := make(map[string][]*models.WatchlistPotentialTrade)
	for _, trade := range limitOrders {
		symbolTrades[trade.Symbol] = append(symbolTrades[trade.Symbol], trade)
	}

	// Collect published symbols data for tabular summary
	var publishedSymbols []models.PublishedSymbolInfo

	// Build watchlist data for each symbol (collect for bulk write)
	var bulkItems []models.BulkSetItem
	ttl := time.Duration(s.config.WatchlistTTLSeconds) * time.Second
	if ttl == 0 {
		ttl = 1 * time.Hour // Default fallback
	}

	publishedCount := 0

	// Only symbols with at least one table-row signal are written to Redis (same as the log table).
	for symbol, rawBOS := range symbolBOSResults {
		trades := symbolTrades[symbol]
		zoneData := activeSymbolsData[symbol]

		var watchlistData *models.WatchlistCacheData

		if len(trades) > 0 {
			// Use first trade for common data (all trades for same symbol share zone/direction)
			firstTrade := trades[0]

			// Build watchlist data with ALL patterns
			watchlistData = &models.WatchlistCacheData{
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
				ExpiresAt:        time.Now().Add(ttl).Format(time.RFC3339),
				Timeframe:        s.config.Timeframe,
				FVGs:             []models.WatchlistFVGData{},
				OrderBlocks:      []models.WatchlistOrderBlockData{},
			}
		} else {
			// No trades, but we still have BOS data to publish
			// Create minimal watchlist entry with zone data from activeSymbolsData
			watchlistData = &models.WatchlistCacheData{
				Symbol:          symbol,
				Direction:       "",
				MarketStructure: "",
				Timestamp:       time.Now().Format(time.RFC3339),
				ExpiresAt:       time.Now().Add(ttl).Format(time.RFC3339),
				Timeframe:       s.config.Timeframe,
				FVGs:            []models.WatchlistFVGData{},
				OrderBlocks:     []models.WatchlistOrderBlockData{},
			}
			if zoneData != nil {
				marketDir := zoneData.GetDirection()
				watchlistData.MarketStructure = marketDir
				// Set trade direction based on market structure
				switch marketDir {
				case models.DirectionBearish:
					watchlistData.Direction = string(models.DirectionShort)
				case models.DirectionBullish:
					watchlistData.Direction = string(models.DirectionLong)
				}
				watchlistData.LiquidityTargets = zoneData.LiquidityTargets
				if len(zoneData.LiquidationZones) > 0 {
					zone := zoneData.LiquidationZones[0]
					watchlistData.Zone = models.WatchlistZoneData{
						Low:     zone.Low,
						High:    zone.High,
						Type:    zone.Type,
						ZoneIdx: 1,
					}
				}
			} else if rawBOS != nil {
				// No zone data but we have BOS result - derive direction from BOS structure
				// PrevStructure tells us what the retracement was doing:
				// - Bearish retracement (lower lows) → bullish CHOCH → market is bullish → long
				// - Bullish retracement (higher highs) → bearish CHOCH → market is bearish → short
				switch rawBOS.PrevStructure {
				case models.DirectionBearish:
					// Bearish retracement → bullish CHOCH → market is bullish
					watchlistData.MarketStructure = models.DirectionBullish
					watchlistData.Direction = string(models.DirectionLong)
				case models.DirectionBullish:
					// Bullish retracement → bearish CHOCH → market is bearish
					watchlistData.MarketStructure = models.DirectionBearish
					watchlistData.Direction = string(models.DirectionShort)
				}
			}
		}

		// Get total candle count from rawBOS if available
		totalCandles := 0
		if rawBOS != nil {
			totalCandles = rawBOS.CandleCount
		}

		// Collect all FVGs and Order Blocks from trades
		for _, trade := range trades {
			pattern := trade.Pattern
			if pattern == nil {
				continue
			}

			switch pattern.PatternType {
			case models.PatternFVG:
				fvgCfg := s.config.PatternConfig.Patterns.FVG
				fvgData := models.WatchlistFVGData{
					GapTop:          pattern.StructureHigh,
					GapBottom:       pattern.StructureLow,
					FVGCandleIdx:    pattern.PatternCandleIdx,
					FVGType:         string(pattern.Direction),
					EntryPrice:      pattern.EntryPrice,
					StopLoss:        pattern.PatternSLPrice,
					GapSize:         pattern.StructureHigh - pattern.StructureLow,
					PatternName:     fvgCfg.Name,
					PatternPriority: fvgCfg.Priority,
					EntryType:       fvgCfg.EntryType,
					MaxAgeCandles:   fvgCfg.MaxAgeCandles,
					TotalCandles:    totalCandles,
				}
				// Add timestamp from pattern candle for dynamic LTF candle calculation
				if pattern.PatternCandle != nil {
					fvgData.Timestamp = pattern.PatternCandle.Timestamp.Format(time.RFC3339)
				}
				watchlistData.FVGs = append(watchlistData.FVGs, fvgData)

			case models.PatternOrderBlock:
				obCfg := s.config.PatternConfig.Patterns.OrderBlock
				obData := models.WatchlistOrderBlockData{
					High:            pattern.StructureHigh,
					Low:             pattern.StructureLow,
					CandleIdx:       pattern.PatternCandleIdx,
					OBType:          string(pattern.Direction),
					EntryPrice:      pattern.EntryPrice,
					StopLoss:        pattern.PatternSLPrice,
					PatternName:     obCfg.Name,
					PatternPriority: obCfg.Priority,
					EntryType:       obCfg.EntryType,
					MaxAgeCandles:   obCfg.MaxAgeCandles,
					TotalCandles:    totalCandles,
				}
				if pattern.PatternCandle != nil {
					obData.Open = pattern.PatternCandle.Open
					obData.Close = pattern.PatternCandle.Close
					obData.Timestamp = pattern.PatternCandle.Timestamp.Format(time.RFC3339)
				}
				watchlistData.OrderBlocks = append(watchlistData.OrderBlocks, obData)

			case models.PatternCHOCH:
				// Add CHOCH data
				if pattern.CHOCHSwingPoint != nil {
					watchlistData.CHOCH = &models.WatchlistCHOCHData{
						HasCHOCH:         true,
						BreakPrice:       pattern.CHOCHSwingPoint.BreakPrice,
						SwingPrice:       pattern.CHOCHSwingPoint.SwingPrice,
						SwingIndex:       pattern.CHOCHSwingPoint.SwingIndex,
						BreakCandleIdx:   pattern.CHOCHSwingPoint.BreakIndex,
						Timeframe:        s.config.PatternConfig.CHOCHTimeframe,
						CandleCount:      pattern.CHOCHSwingPoint.CandleCount,
						InternalLevel:    pattern.CHOCHSwingPoint.InternalLevel,
						InternalLevelIdx: pattern.CHOCHSwingPoint.InternalLevelIdx,
						BOSLevels:        pattern.CHOCHSwingPoint.BOSLevels,
						InternalLevels:   pattern.CHOCHSwingPoint.InternalLevels,
						// Liquidity Sweep specific fields
						SweepCandleIdx:  pattern.CHOCHSwingPoint.SweepCandleIdx,
						SweepCandleTime: pattern.CHOCHSwingPoint.SweepCandleTime,
						SweepHigh:       pattern.CHOCHSwingPoint.SweepHigh,
						SweepLow:        pattern.CHOCHSwingPoint.SweepLow,
					}
					// Add POI zone if available
					if pattern.CHOCHPOIZone != nil {
						watchlistData.CHOCH.POIZone = &models.WatchlistPOIZoneData{
							High:           pattern.CHOCHPOIZone.High,
							Low:            pattern.CHOCHPOIZone.Low,
							StartIdx:       pattern.CHOCHPOIZone.StartIdx,
							EndIdx:         pattern.CHOCHPOIZone.EndIdx,
							StartTimestamp: pattern.CHOCHPOIZone.StartTimestamp,
							EndTimestamp:   pattern.CHOCHPOIZone.EndTimestamp,
							Algorithm:      pattern.CHOCHPOIZone.Algorithm,
						}
						// Add pattern metadata based on algorithm
						algorithm := pattern.CHOCHPOIZone.Algorithm
						if algorithm == "liquidity_sweep" {
							patternCfg := s.config.PatternConfig.Patterns.LiquiditySweep
							watchlistData.CHOCH.PatternName = patternCfg.Name
							watchlistData.CHOCH.PatternPriority = patternCfg.Priority
							watchlistData.CHOCH.EntryType = patternCfg.EntryType
							watchlistData.CHOCH.MaxAgeCandles = patternCfg.MaxAgeCandles
						} else {
							// Default to structure_break
							patternCfg := s.config.PatternConfig.Patterns.StructureBreak
							watchlistData.CHOCH.PatternName = patternCfg.Name
							watchlistData.CHOCH.PatternPriority = patternCfg.Priority
							watchlistData.CHOCH.EntryType = patternCfg.EntryType
							watchlistData.CHOCH.MaxAgeCandles = patternCfg.MaxAgeCandles
						}
					}
				}

			case models.PatternVolumeProfile:
				// Volume Profile pattern is handled separately via symbolVolumeProfiles
				// The VP data is already added to watchlistData.VolumeProfile
				// Just log that we have a VP trade entry
				vpCfg := s.config.PatternConfig.Patterns.VolumeProfile
				if watchlistData.VolumeProfile != nil {
					watchlistData.VolumeProfile.PatternName = vpCfg.Name
					watchlistData.VolumeProfile.PatternPriority = vpCfg.Priority
					watchlistData.VolumeProfile.EntryType = vpCfg.EntryType
					watchlistData.VolumeProfile.MaxAgeCandles = vpCfg.MaxAgeCandles
				}
			}
		}

		// If no CHOCH from trades but we have raw BOS data, add it for visualization
		// NOTE: We set HasCHOCH = false here because the raw BOS result hasn't been validated
		// against the liquidation zone touch requirement. Only validated CHOCH patterns from
		// trades should have HasCHOCH = true.
		if watchlistData.CHOCH == nil && rawBOS != nil && len(rawBOS.BOSLevels) > 0 {
			watchlistData.CHOCH = &models.WatchlistCHOCHData{
				HasCHOCH:       false, // Raw BOS data only - not validated against zone touch
				BOSLevels:      rawBOS.BOSLevels,
				InternalLevels: rawBOS.InternalLevels,
				Timeframe:      s.config.PatternConfig.CHOCHTimeframe,
			}
			// Still populate the break info for visualization, but HasCHOCH remains false
			if rawBOS.HasCHOCH {
				watchlistData.CHOCH.BreakPrice = rawBOS.BreakPrice
				watchlistData.CHOCH.SwingPrice = rawBOS.ProtectedSwing
				watchlistData.CHOCH.SwingIndex = rawBOS.SwingIndex
				watchlistData.CHOCH.BreakCandleIdx = rawBOS.BreakCandleIdx
				watchlistData.CHOCH.InternalLevel = rawBOS.InternalLevel
				watchlistData.CHOCH.InternalLevelIdx = rawBOS.InternalLevelIdx
			}
		}

		// Add Volume Rejection data if detected
		if vrResult, ok := symbolVolumeRejections[symbol]; ok && vrResult != nil {
			vrCfg := s.config.PatternConfig.Patterns.VolumeRejection
			watchlistData.VolumeRejection = &models.WatchlistVolumeRejection{
				Direction:              vrResult.Direction,
				RejectionCandleIdx:     vrResult.RejectionCandleIdx,
				RejectionCandleTime:    vrResult.RejectionCandleTime,
				RejectionHigh:          vrResult.RejectionHigh,
				RejectionLow:           vrResult.RejectionLow,
				RejectionVolume:        vrResult.RejectionVolume,
				RejectionWickPct:       vrResult.RejectionWickPct,
				ConfirmationCandleIdx:  vrResult.ConfirmationCandleIdx,
				ConfirmationCandleTime: vrResult.ConfirmationCandleTime,
				ConfirmationHigh:       vrResult.ConfirmationHigh,
				ConfirmationLow:        vrResult.ConfirmationLow,
				ConfirmationVolume:     vrResult.ConfirmationVolume,
				ConfirmationBodyPct:    vrResult.ConfirmationBodyPct,
				AverageVolume:          vrResult.AverageVolume,
				EntryPrice:             vrResult.EntryPrice,
				StopLoss:               vrResult.StopLoss,
				PatternName:            vrCfg.Name,
				PatternPriority:        vrCfg.Priority,
				EntryType:              vrCfg.EntryType,
				MaxAgeCandles:          vrCfg.MaxAgeCandles,
				TotalCandles:           vrResult.TotalCandles,
				Timeframe:              s.config.PatternConfig.CHOCHTimeframe,
				POIZone:                vrResult.POIZone,
			}
		}

		// Add Volume Profile data if detected
		if vpResult, ok := symbolVolumeProfiles[symbol]; ok && vpResult != nil {
			watchlistData.VolumeProfile = vpResult
		}

		// Add BOS-chain-aligned pattern if detected
		if aligned, ok := symbolBOSChainAligned[symbol]; ok && aligned != nil && aligned.HasPattern {
			watchlistData.BOSChainAligned = aligned
		}

		if !watchlistData.HasWatchlistTableSignal() {
			continue
		}

		// Prepare bulk write item
		key := s.redis.BuildKey(models.RedisNSWatchlist, symbol)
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

		// Helper to calculate candle age (candles from end) from CHOCH data
		calcCHOCHAge := func(choch *models.WatchlistCHOCHData) int {
			if choch == nil || choch.CandleCount <= 0 || choch.BreakCandleIdx <= 0 {
				return 0
			}
			return choch.CandleCount - 1 - choch.BreakCandleIdx
		}

		// Add ALL FVGs to the summary (one row per FVG)
		for _, fvg := range watchlistData.FVGs {
			brokenLevel := 0.0
			candleAge := 0
			// Calculate FVG age from its own candle index
			if fvg.TotalCandles > 0 && fvg.FVGCandleIdx > 0 {
				candleAge = fvg.TotalCandles - 1 - fvg.FVGCandleIdx
			} else if watchlistData.CHOCH != nil {
				// Fallback to CHOCH age if FVG doesn't have its own
				candleAge = calcCHOCHAge(watchlistData.CHOCH)
			}
			if watchlistData.CHOCH != nil {
				brokenLevel = watchlistData.CHOCH.SwingPrice
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     fvg.GapBottom,
				ZoneHigh:    fvg.GapTop,
				ZoneType:    models.EntryZoneTypeFVG,
				BrokenLevel: brokenLevel,
				CandleCount: candleAge,
			})
		}

		// Add ALL Order Blocks to the summary (one row per OB)
		for _, ob := range watchlistData.OrderBlocks {
			brokenLevel := 0.0
			candleAge := 0
			// Calculate OB age from its own candle index
			if ob.TotalCandles > 0 && ob.CandleIdx > 0 {
				candleAge = ob.TotalCandles - 1 - ob.CandleIdx
			} else if watchlistData.CHOCH != nil {
				// Fallback to CHOCH age if OB doesn't have its own
				candleAge = calcCHOCHAge(watchlistData.CHOCH)
			}
			if watchlistData.CHOCH != nil {
				brokenLevel = watchlistData.CHOCH.SwingPrice
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     ob.Low,
				ZoneHigh:    ob.High,
				ZoneType:    models.EntryZoneTypeOB,
				BrokenLevel: brokenLevel,
				CandleCount: candleAge,
			})
		}

		// Only add CHOCH if it's a validated CHOCH pattern (not just raw BOS data)
		if watchlistData.CHOCH != nil && watchlistData.CHOCH.HasCHOCH {
			// Use POI zone if available, otherwise fall back to HTF zone
			zoneLow := watchlistData.Zone.Low
			zoneHigh := watchlistData.Zone.High
			zoneType := models.EntryZoneTypeChangeOfChar // Default
			if watchlistData.CHOCH.POIZone != nil {
				zoneLow = watchlistData.CHOCH.POIZone.Low
				zoneHigh = watchlistData.CHOCH.POIZone.High
				zoneType = models.CHOCHAlgorithm(watchlistData.CHOCH.POIZone.Algorithm).DisplayName()
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     zoneLow,
				ZoneHigh:    zoneHigh,
				ZoneType:    zoneType,
				BrokenLevel: watchlistData.CHOCH.SwingPrice,
				CandleCount: calcCHOCHAge(watchlistData.CHOCH),
			})
		}

		// Add BOS-chain-aligned continuation pattern to the summary if detected
		if watchlistData.BOSChainAligned != nil && watchlistData.BOSChainAligned.HasPattern && watchlistData.BOSChainAligned.POIZone != nil {
			age := 0
			if watchlistData.BOSChainAligned.TotalCandles > 0 && watchlistData.BOSChainAligned.BOS3Idx > 0 {
				age = watchlistData.BOSChainAligned.TotalCandles - 1 - watchlistData.BOSChainAligned.BOS3Idx
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     watchlistData.BOSChainAligned.POIZone.Low,
				ZoneHigh:    watchlistData.BOSChainAligned.POIZone.High,
				ZoneType:    models.EntryZoneTypeBOSChainAligned,
				BrokenLevel: watchlistData.BOSChainAligned.ProtectedLevel,
				CandleCount: age,
			})
		}

		// Add Volume Rejection to the summary if detected
		if watchlistData.VolumeRejection != nil {
			// Calculate age (candles from end) for display
			vrAge := 0
			if watchlistData.VolumeRejection.TotalCandles > 0 && watchlistData.VolumeRejection.ConfirmationCandleIdx > 0 {
				vrAge = watchlistData.VolumeRejection.TotalCandles - 1 - watchlistData.VolumeRejection.ConfirmationCandleIdx
			}
			vrZoneLow := watchlistData.VolumeRejection.RejectionLow
			vrZoneHigh := watchlistData.VolumeRejection.RejectionHigh
			if pz := watchlistData.VolumeRejection.POIZone; pz != nil && pz.Low > 0 && pz.High > pz.Low {
				vrZoneLow, vrZoneHigh = pz.Low, pz.High
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     vrZoneLow,
				ZoneHigh:    vrZoneHigh,
				ZoneType:    models.EntryZoneTypeVolumeRejection,
				BrokenLevel: watchlistData.VolumeRejection.StopLoss,
				CandleCount: vrAge,
			})
		}

		// Add Volume Profile CHOCH to the summary if detected
		if watchlistData.VolumeProfile != nil && watchlistData.VolumeProfile.HasCHOCH {
			zoneLow := watchlistData.VolumeProfile.VAL
			zoneHigh := watchlistData.VolumeProfile.VAH
			if watchlistData.VolumeProfile.BrokenHVN != nil {
				zoneLow = watchlistData.VolumeProfile.BrokenHVN.Low
				zoneHigh = watchlistData.VolumeProfile.BrokenHVN.High
			}
			// Calculate age (candles from end) for display
			candleAge := 0
			if watchlistData.VolumeProfile.TotalCandles > 0 && watchlistData.VolumeProfile.BreakCandleIdx > 0 {
				candleAge = watchlistData.VolumeProfile.TotalCandles - 1 - watchlistData.VolumeProfile.BreakCandleIdx
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     zoneLow,
				ZoneHigh:    zoneHigh,
				ZoneType:    models.EntryZoneTypeVolumeProfile,
				BrokenLevel: watchlistData.VolumeProfile.BreakPrice,
				CandleCount: candleAge,
			})
		}
	}

	// Always clear old watchlist data first - even if no new zones found
	// This ensures stale entries are removed when zones disappear
	pattern := s.redis.BuildKey(models.RedisNSWatchlist, "*")
	deleted, err := s.redis.DeleteByPattern(ctx, pattern)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to clear old watchlist data")
	} else if deleted > 0 {
		s.logger.Debug().Int64("deleted", deleted).Msg("🗑️ Cleared old watchlist data")
	}

	// Bulk write all watchlist data to Redis in a single pipeline
	if len(bulkItems) > 0 {
		s.logger.Info().Int("items", len(bulkItems)).Msg("📤 Bulk publishing watchlist to Redis...")
		if err := s.redis.BulkSet(ctx, bulkItems); err != nil {
			s.logger.Error().Err(err).Msg("❌ Failed to bulk publish watchlist")
		} else {
			s.logger.Info().Int("items", len(bulkItems)).Msg("✅ Bulk published all watchlist data to Redis")
		}
	} else {
		s.logger.Info().Msg("📭 No watchlist entries to publish - all old entries cleared")
	}

	// Print tabular summary
	if len(publishedSymbols) > 0 {
		s.logger.Info().Msg("")
		s.logger.Info().Msg("┌──────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐")
		s.logger.Info().Msg("│                                    📋 WATCHLIST PUBLISHED TO REDIS                                              │")
		s.logger.Info().Msg("├──────────────┬────────────┬──────────────────────────┬────────────────────┬─────────────┬─────────┤")
		s.logger.Info().Msg("│ Symbol       │ Direction  │ Zone                     │ Type               │ Broken Lvl  │ Candles │")
		s.logger.Info().Msg("├──────────────┼────────────┼──────────────────────────┼────────────────────┼─────────────┼─────────┤")
		for _, info := range publishedSymbols {
			brokenLvl := "-"
			if info.BrokenLevel > 0 {
				brokenLvl = fmt.Sprintf("%.6f", info.BrokenLevel)
			}
			candleStr := "-"
			if info.CandleCount > 0 {
				candleStr = fmt.Sprintf("%d", info.CandleCount)
			}

			// Format zone
			zone := fmt.Sprintf("%10.6f - %-10.6f", info.ZoneLow, info.ZoneHigh)

			s.logger.Info().Msgf("│ %-12s │ %-10s │ %s │ %-18s │ %-11s │ %-7s │",
				info.Symbol, info.OrderType, zone, info.ZoneType, brokenLvl, candleStr)
		}
		s.logger.Info().Msg("└──────────────┴────────────┴──────────────────────────┴────────────────────┴─────────────┴─────────┘")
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

// analyzeAllSymbolsWithData analyzes all symbols concurrently with pre-fetched zone data and prices.
// This avoids double Redis reads and per-symbol ticker API calls.
// Returns both trade candidates AND a map of raw BOS results per symbol (for publishing even without trades).
func (s *Service) analyzeAllSymbolsWithData(ctx context.Context, symbolsData map[string]*models.LiquidationCacheDataFull, allPrices map[string]float64) ([]*models.WatchlistPotentialTrade, map[string]*models.CHOCHResult, map[string]*models.VolumeRejectionResult, map[string]*models.WatchlistVolumeProfileData, map[string]*models.WatchlistBOSChainAligned) {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan models.WatchlistAnalysisJob, len(symbolsData))
	resultsChan := make(chan models.WatchlistAnalysisResult, len(symbolsData))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				limitOrders, rawBOS, volumeRejection, volumeProfile, bosChainAligned := s.AnalyzeSymbolWithData(ctx, job.Symbol, job.ZoneData, job.MarketPrice)
				resultsChan <- models.WatchlistAnalysisResult{
					Symbol:          job.Symbol,
					LimitOrders:     limitOrders,
					RawBOSResult:    rawBOS,
					VolumeRejection: volumeRejection,
					VolumeProfile:   volumeProfile,
					BOSChainAligned: bosChainAligned,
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
		jobs <- models.WatchlistAnalysisJob{Symbol: symbol, ZoneData: zoneData, MarketPrice: price}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var allLimitOrders []*models.WatchlistPotentialTrade
	symbolBOSResults := make(map[string]*models.CHOCHResult)
	symbolVolumeRejections := make(map[string]*models.VolumeRejectionResult)
	symbolVolumeProfiles := make(map[string]*models.WatchlistVolumeProfileData)
	symbolBOSChainAligned := make(map[string]*models.WatchlistBOSChainAligned)
	for ar := range resultsChan {
		allLimitOrders = append(allLimitOrders, ar.LimitOrders...)
		if ar.RawBOSResult != nil {
			symbolBOSResults[ar.Symbol] = ar.RawBOSResult
		}
		if ar.VolumeRejection != nil {
			symbolVolumeRejections[ar.Symbol] = ar.VolumeRejection
		}
		if ar.VolumeProfile != nil {
			symbolVolumeProfiles[ar.Symbol] = ar.VolumeProfile
		}
		if ar.BOSChainAligned != nil && ar.BOSChainAligned.HasPattern {
			symbolBOSChainAligned[ar.Symbol] = ar.BOSChainAligned
		}
	}

	return allLimitOrders, symbolBOSResults, symbolVolumeRejections, symbolVolumeProfiles, symbolBOSChainAligned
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

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}
