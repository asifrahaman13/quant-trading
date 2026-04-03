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
	"github.com/asifr/quant-trading/internal/core/orderflow"
	"github.com/asifr/quant-trading/internal/exchange"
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

	// Orderflow configuration
	OrderflowConfig *orderflow.Config

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// Zone source: "liquidation" (default) or "volumeprofile"
	ZoneSource string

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
	orderflowAnalyzer    *orderflow.Analyzer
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
		CHOCHTimeframe:                    strategyCfg.CHOCHTimeframe,
		CHOCHAnalysisCandles:              strategyCfg.CHOCHAnalysisCandles,
		CHOCHSwingLookback:                strategyCfg.CHOCHSwingLookback,
		CHOCHInternalRetracementPct:       strategyCfg.CHOCHInternalRetracementPct,
		CHOCHRequireLiquidationZoneTouch:  strategyCfg.CHOCHRequireLiquidationZoneTouch,
		CHOCHPOIZoneFibLevel:              strategyCfg.CHOCHPOIZoneFibLevel,
		CHOCHMaxAgeCandles:                strategyCfg.CHOCHMaxAgeCandles,
		FVGMaxAgeAfterCHOCHCandles:        strategyCfg.FVGMaxAgeAfterCHOCHCandles,
		FVGMaxAgeCandles:                  strategyCfg.FVGMaxAgeCandles,
		OrderBlockMaxAgeAfterCHOCHCandles: strategyCfg.OrderBlockMaxAgeAfterCHOCHCandles,
		OrderBlockMaxAgeCandles:           strategyCfg.OrderBlockMaxAgeCandles,
		CHOCHExhaustionEnabled:            strategyCfg.CHOCHExhaustionEnabled,
		CHOCHLiquiditySweepMinWickPct:     strategyCfg.CHOCHLiquiditySweepMinWickPct,
		OrderBlockEnabled:                 strategyCfg.OrderBlockEnabled,
		OrderBlockEntryLevelPct:           strategyCfg.OrderBlockEntryLevelPct,
		OrderBlockMinImpulsive:            strategyCfg.OrderBlockMinImpulsive,
		OrderBlockMaxLookback:             strategyCfg.OrderBlockMaxLookback,
		OrderBlockDisplacementMult:        strategyCfg.OrderBlockDisplacementMult,
		OrderBlockMaxOppositeInMove:       strategyCfg.OrderBlockMaxOppositeInMove,
		OrderBlockATRPeriod:               strategyCfg.OrderBlockATRPeriod,
		OrderBlockATRMultiplier:           strategyCfg.OrderBlockATRMultiplier,
		OrderBlockSwingLookback:           strategyCfg.FVGSwingLookback, // Reuse FVG swing lookback for BOS validation
		FVGEnabled:                        strategyCfg.FVGEnabled,
		FVGEntryLevelPct:                  strategyCfg.FVGEntryLevelPct,
		FVGMinGapATRPct:                   strategyCfg.FVGMinGapATRPct,
		FVGSwingLookback:                  strategyCfg.FVGSwingLookback,
		SLBufferPercent:                   strategyCfg.SLBufferPercent,
		MaxPriceMovementPct:               strategyCfg.MaxPriceMovementPct,
		LiquidityInvalidation: models.LiquidityInvalidationConfig{
			Enabled:                 strategyCfg.LiquidityInvalidationEnabled,
			CloseBeyondEnabled:      strategyCfg.LiquidityCloseBeyondEnabled,
			SwingRetracementEnabled: strategyCfg.LiquiditySwingRetracementEnabled,
			SwingRetracementPct:     strategyCfg.LiquiditySwingRetracementPct,
		},
		Patterns: models.PatternConfigs{
			StructureBreak: models.PatternConfigEntry{
				Enabled:         strategyCfg.Patterns.StructureBreak.Enabled,
				Name:            strategyCfg.Patterns.StructureBreak.Name,
				Priority:        strategyCfg.Patterns.StructureBreak.Priority,
				AggressiveEntry: strategyCfg.Patterns.StructureBreak.AggressiveEntry,
				MaxAgeCandles:   strategyCfg.Patterns.StructureBreak.MaxAgeCandles,
			},
			LiquiditySweep: models.PatternConfigEntry{
				Enabled:         strategyCfg.Patterns.LiquiditySweep.Enabled,
				Name:            strategyCfg.Patterns.LiquiditySweep.Name,
				Priority:        strategyCfg.Patterns.LiquiditySweep.Priority,
				AggressiveEntry: strategyCfg.Patterns.LiquiditySweep.AggressiveEntry,
				MaxAgeCandles:   strategyCfg.Patterns.LiquiditySweep.MaxAgeCandles,
			},
			VolumeRejection: models.VolumeRejectionPatternEntry{
				Enabled:                strategyCfg.Patterns.VolumeRejection.Enabled,
				Name:                   strategyCfg.Patterns.VolumeRejection.Name,
				Priority:               strategyCfg.Patterns.VolumeRejection.Priority,
				AggressiveEntry:        strategyCfg.Patterns.VolumeRejection.AggressiveEntry,
				MaxAgeCandles:          strategyCfg.Patterns.VolumeRejection.MaxAgeCandles,
				RejectionVolumeMult:    strategyCfg.Patterns.VolumeRejection.RejectionVolumeMult,
				RejectionMinWickPct:    strategyCfg.Patterns.VolumeRejection.RejectionMinWickPct,
				ConfirmationVolumeMult: strategyCfg.Patterns.VolumeRejection.ConfirmationVolumeMult,
				ConfirmationMinBodyPct: strategyCfg.Patterns.VolumeRejection.ConfirmationMinBodyPct,
				ConfirmationLookback:   strategyCfg.Patterns.VolumeRejection.ConfirmationLookback,
				VolumeAvgPeriod:        strategyCfg.Patterns.VolumeRejection.VolumeAvgPeriod,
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
		ZoneSource:              strategyCfg.ZoneSource,
		APIRateLimiting:         strategyCfg.APIRateLimiting,
		MaxWorkers:              strategyCfg.MaxWorkers,
	}

	// Initialize orderflow analyzer if enabled
	var orderflowAnalyzer *orderflow.Analyzer
	if strategyCfg.Orderflow.Enabled {
		ofCfg := orderflow.ConfigFromYAML(strategyCfg.Orderflow)
		execCfg.OrderflowConfig = &ofCfg

		// Create Binance orderflow provider and analyzer
		binanceProvider := exchange.NewBinanceOrderflowProvider()
		orderflowAnalyzer = orderflow.NewAnalyzerWithProvider(ofCfg, binanceProvider)

		log.Info().
			Str("confirmation_mode", ofCfg.ConfirmationMode).
			Int("lookback_candles", ofCfg.LookbackCandles).
			Float64("min_combined_score", ofCfg.MinCombinedScore).
			Bool("delta_exhaustion", ofCfg.DeltaExhaustion.Enabled).
			Bool("absorption", ofCfg.Absorption.Enabled).
			Bool("imbalance_flip", ofCfg.ImbalanceFlip.Enabled).
			Bool("volume_spike", ofCfg.VolumeSpikeNoProgress.Enabled).
			Bool("stacked_imbalance", ofCfg.StackedImbalanceFailure.Enabled).
			Msg("📊 Orderflow analysis enabled")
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
		Int("symbols", len(cfg.Market.Symbols)).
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
	// Lock TTL should be longer than the longest expected cycle (2 minutes should be safe)
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "watchlist", 2*time.Minute, log)

	return &Service{
		config:               execCfg,
		symbols:              cfg.Market.Symbols,
		redis:                redis,
		api:                  api,
		logger:               log,
		rateLimiter:          rateLimiter,
		positionLimitChecker: positionLimitChecker,
		analysisCycleLock:    analysisCycleLock,
		orderflowAnalyzer:    orderflowAnalyzer,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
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

// createOrderflowPattern creates a PatternResult from orderflow signals.
func (s *Service) createOrderflowPattern(
	signal *models.CombinedOrderflowSignal,
	marketPrice float64,
	zoneLow float64,
	zoneHigh float64,
) *models.PatternResult {
	if signal == nil || !signal.IsValid {
		return nil
	}

	// Determine direction
	var direction models.TradeDirection
	switch signal.Direction {
	case models.OrderflowDirectionLong:
		direction = models.DirectionLong
	case models.OrderflowDirectionShort:
		direction = models.DirectionShort
	default:
		return nil
	}

	// Entry at current market price (aggressive entry)
	entryPrice := marketPrice

	// Stop loss beyond the zone
	var slPrice float64
	slBuffer := (zoneHigh - zoneLow) * s.config.PatternConfig.SLBufferPercent
	if direction == models.DirectionLong {
		slPrice = zoneLow - slBuffer
	} else {
		slPrice = zoneHigh + slBuffer
	}

	// Build description from signals
	var signalNames []string
	for _, sig := range signal.Signals {
		signalNames = append(signalNames, string(sig.Algorithm))
	}

	return &models.PatternResult{
		PatternType:    models.PatternOrderflow,
		Direction:      direction,
		EntryPrice:     entryPrice,
		PatternSLPrice: slPrice,
		StructureLow:   zoneLow,
		StructureHigh:  zoneHigh,
		PatternCandle: &models.Candle{
			Timestamp: time.Now(),
			Open:      marketPrice,
			High:      marketPrice,
			Low:       marketPrice,
			Close:     marketPrice,
		},
		OrderflowSignals: signalNames,
		OrderflowScore:   signal.TotalScore,
	}
}

var orderflowAlgoNames = map[string]string{
	"delta_exhaustion":          "Delta Exhaustion",
	"absorption":                "Absorption",
	"imbalance_flip":            "Imbalance Flip",
	"volume_spike_no_progress":  "Vol Spike No Progress",
	"stacked_imbalance_failure": "Stacked Imbalance Fail",
	"zone_imbalance":            "Zone Imbalance",
}

func orderflowAlgorithmDisplay(signals []string) string {
	if len(signals) == 0 {
		return "Orderflow"
	}
	var names []string
	for _, s := range signals {
		if name, ok := orderflowAlgoNames[s]; ok {
			names = append(names, name)
		} else {
			names = append(names, s)
		}
	}
	return strings.Join(names, " + ")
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
	// Fetch zone data from Redis - support both liquidation and volume profile sources
	var zoneData *models.LiquidationCacheDataFull
	var err error

	if s.config.ZoneSource == "volumeprofile" {
		// Use Volume Profile zones
		vpData, vpErr := s.getVolumeProfile(ctx, symbol)
		if vpErr != nil || vpData == nil {
			s.logger.WithSymbol(symbol).Debug().Msg("No Volume Profile data in Redis (skipping)")
			return nil
		}
		// Get current price for zone conversion
		ticker, tickerErr := s.api.GetTicker(ctx, symbol)
		if tickerErr != nil || ticker == nil {
			s.logger.WithSymbol(symbol).Error().Err(tickerErr).Msg("Failed to get market price")
			return nil
		}
		zoneData = s.convertVPToLiquidationZones(vpData, ticker.GetLastPrice())
	} else {
		// Use traditional liquidation zones (default)
		zoneData, err = s.getLiquidationFull(ctx, symbol)
		if err != nil || zoneData == nil {
			s.logger.WithSymbol(symbol).Debug().Msg("No liquidation data in Redis (skipping)")
			return nil
		}
	}

	// Fetch ticker price (fallback for non-batch usage)
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil || ticker == nil {
		s.logger.WithSymbol(symbol).Error().Err(err).Msg("Failed to get market price")
		return nil
	}
	trades, _, _ := s.AnalyzeSymbolWithData(ctx, symbol, zoneData, ticker.GetLastPrice())
	return trades
}

// AnalyzeSymbolWithData analyzes a symbol with pre-fetched zone data and market price.
// This is the optimized version that avoids redundant Redis reads and API calls.
// Returns both trade candidates AND raw BOS result (for publishing even without trades).
func (s *Service) AnalyzeSymbolWithData(ctx context.Context, symbol string, zoneData *models.LiquidationCacheDataFull, marketPriceValue float64) ([]*models.WatchlistPotentialTrade, *models.CHOCHResult, *models.VolumeRejectionResult) {
	log := s.logger.WithSymbol(symbol)

	// Collect limit order trade candidates (FVG/OB)
	var limitOrderTrades []*models.WatchlistPotentialTrade

	if zoneData == nil {
		log.Debug().Msg("No liquidation data (skipping)")
		return nil, nil, nil
	}

	if marketPriceValue <= 0 {
		log.Debug().Msg("Invalid market price (skipping)")
		return nil, nil, nil
	}

	// Extract direction
	marketStructure := zoneData.GetDirection()

	zones := zoneData.LiquidationZones
	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones (skipping)")
		return nil, nil, nil
	}

	// Pre-fetch CHOCH candles once per symbol for BOS detection
	// This happens BEFORE any filtering so ALL symbols get BOS data published
	pcfg := s.config.PatternConfig
	chochCandlesToFetch := s.calculateCHOCHCandles(zones, zoneData.Timeframe, pcfg.CHOCHTimeframe, log)

	// Apply rate limiting before API call
	if s.rateLimiter != nil {
		if err := s.rateLimiter.Wait(ctx); err != nil {
			log.Debug().Err(err).Msg("Rate limiter wait failed")
		}
	}

	chochCandles, err := s.api.GetKlines(ctx, symbol, pcfg.CHOCHTimeframe, chochCandlesToFetch, true)
	if err != nil {
		log.Debug().
			Err(err).
			Str("choch_timeframe", pcfg.CHOCHTimeframe).
			Int("choch_candles", chochCandlesToFetch).
			Msg("CHOCH API call failed for symbol")
		return nil, nil, nil
	}

	// Reuse the same 5m candles for FVG/OB detection (same timeframe as CHOCH)
	candles := chochCandles

	// Ensure we have sufficient candles
	if len(candles) < 10 {
		log.Debug().
			Int("available", len(candles)).
			Msg("Insufficient candles")
		return nil, nil, nil
	}

	// Publish LFT BOS data for this symbol BEFORE any filtering
	// This ensures BOS/internal levels are available for ALL symbols with liquidation zones
	closedCandlesForBOS := chochCandles[:len(chochCandles)-1]
	bosPatternBias := marketStructure
	if marketStructure == models.DirectionRanged && len(zones) > 0 {
		switch zones[0].Type {
		case models.ZoneTypeSupport, models.ZoneTypeDemand:
			bosPatternBias = models.DirectionBullish
		case models.ZoneTypeResistance, models.ZoneTypeSupply:
			bosPatternBias = models.DirectionBearish
		}
	}
	bosDirection := marketStructure
	if marketStructure == models.DirectionRanged {
		bosDirection = bosPatternBias
	}

	// Detect BOS/CHOCH patterns using default detection
	// (HTF swing point integration was removed with direction service)
	rawBOSResult := core.DetectCHOCHRaw(closedCandlesForBOS, bosDirection, pcfg, symbol)

	// Now apply market direction filter for POI pattern detection
	skipMarket := (marketStructure == models.DirectionBullish && !s.config.TradeBullishMarkets) ||
		(marketStructure == models.DirectionBearish && !s.config.TradeBearishMarkets) ||
		(marketStructure == models.DirectionRanged && !s.config.TradeRangedMarkets)
	if skipMarket {
		log.Debug().Str("direction", marketStructure).Msg("Skipping market (disabled in config)")
		// Still return the raw BOS result for publishing
		return nil, &rawBOSResult, nil
	}

	// Check verification requirement
	if s.config.RequireVerifiedZones {
		if !zoneData.Locked {
			log.Debug().
				Bool("locked", zoneData.Locked).
				Msg("Skipping symbol: zones not verified (require_verified_zones=true)")
			// Still return the raw BOS result for publishing
			return nil, &rawBOSResult, nil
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

		// ============================================================================
		// VOLUME REJECTION DETECTION (within zone)
		// ============================================================================
		// Only detect if enabled and not already found in a previous zone
		if volumeRejectionResult == nil && vrCfg.Enabled && vrCfg.Name != "" && vrCfg.RejectionVolumeMult > 0 {
			vrDetectionCfg := core.VolumeRejectionConfig{
				RejectionVolumeMult:    vrCfg.RejectionVolumeMult,
				RejectionMinWickPct:    vrCfg.RejectionMinWickPct,
				ConfirmationVolumeMult: vrCfg.ConfirmationVolumeMult,
				ConfirmationMinBodyPct: vrCfg.ConfirmationMinBodyPct,
				ConfirmationLookback:   vrCfg.ConfirmationLookback,
				VolumeAvgPeriod:        vrCfg.VolumeAvgPeriod,
				MaxAgeCandles:          vrCfg.MaxAgeCandles,
			}
			vrResult := core.DetectVolumeRejectionInZone(candles, marketStructure, vrDetectionCfg, poiLow, poiHigh)
			if vrResult.Found {
				volumeRejectionResult = &vrResult
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Str("direction", vrResult.Direction).
					Int("rejection_idx", vrResult.RejectionCandleIdx).
					Int("confirmation_idx", vrResult.ConfirmationCandleIdx).
					Float64("rejection_volume", vrResult.RejectionVolume).
					Float64("avg_volume", vrResult.AverageVolume).
					Float64("rejection_wick_pct", vrResult.RejectionWickPct).
					Float64("confirmation_body_pct", vrResult.ConfirmationBodyPct).
					Msg("🔥 VOLUME REJECTION detected in zone")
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

		// ============================================================================
		// ORDERFLOW ANALYSIS (only when candle range touches liquidation zone)
		// ============================================================================
		var orderflowConfirmed bool
		var orderflowSignal *models.CombinedOrderflowSignal

		// Only fetch orderflow if:
		// 1. Orderflow analyzer is enabled
		// 2. Symbol is at a key VP level (AtKeyLevel flag)
		// 3. Candle touches the zone
		// This prevents hitting Binance rate limits by only checking actionable symbols
		if s.orderflowAnalyzer != nil && s.config.OrderflowConfig != nil && s.config.OrderflowConfig.Enabled && zoneData.AtKeyLevel {
			// Get the latest candle to check if it touches the zone
			latestCandle := candles[len(candles)-1]

			// Check if the candle's range overlaps with the zone
			// Candle touches zone if: candle.Low <= zone.High AND candle.High >= zone.Low
			candleTouchesZone := latestCandle.Low <= poiHigh && latestCandle.High >= poiLow

			if candleTouchesZone {
				log.Debug().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Float64("candle_low", latestCandle.Low).
					Float64("candle_high", latestCandle.High).
					Msg("📍 Candle touches zone - fetching orderflow data")

				// Determine expected direction based on zone type
				var expectedDirection models.OrderflowDirection
				switch patternBias {
				case models.DirectionBullish:
					expectedDirection = models.OrderflowDirectionLong
				case models.DirectionBearish:
					expectedDirection = models.OrderflowDirectionShort
				default:
					expectedDirection = models.OrderflowDirectionNone
				}

				// Apply rate limiting before fetching footprint candles
				if s.rateLimiter != nil {
					if err := s.rateLimiter.Wait(ctx); err != nil {
						log.Debug().Err(err).Msg("Rate limiter wait failed for orderflow")
					}
				}

				// Fetch footprint candles for orderflow analysis
				timeframeDuration := parseTimeframeToDuration(s.config.Timeframe)
				footprintCandles, err := s.orderflowAnalyzer.FetchFootprintCandles(
					ctx,
					symbol,
					timeframeDuration,
					s.config.OrderflowConfig.LookbackCandles,
					time.Now(),
				)

				if err != nil {
					log.Debug().Err(err).Msg("Failed to fetch footprint candles for orderflow")
				} else if len(footprintCandles) > 0 {
					// Calculate ATR from footprint candles
					atr := orderflow.CalculateATR(footprintCandles, 14)

					// Run orderflow analysis with expected direction and zone type
					orderflowSignal = s.orderflowAnalyzer.AnalyzeWithDirection(footprintCandles, atr, expectedDirection, zoneType)

					if orderflowSignal != nil && orderflowSignal.IsValid {
						orderflowConfirmed = true
						log.Info().
							Int("zone", zoneIdx+1).
							Str("zone_type", zoneType).
							Float64("zone_low", poiLow).
							Float64("zone_high", poiHigh).
							Str("direction", orderflowSignal.Direction.String()).
							Float64("score", orderflowSignal.TotalScore).
							Int("signals", len(orderflowSignal.Signals)).
							Str("confirmation", orderflowSignal.Confirmation).
							Msg("📊 ORDERFLOW CONFIRMATION detected")

						// Log individual signals
						for _, sig := range orderflowSignal.Signals {
							log.Debug().
								Str("algorithm", string(sig.Algorithm)).
								Str("direction", sig.Direction.String()).
								Str("description", sig.Description).
								Msg("  └─ Orderflow signal")
						}
					} else if orderflowSignal != nil {
						log.Debug().
							Int("zone", zoneIdx+1).
							Str("zone_type", zoneType).
							Str("confirmation", orderflowSignal.Confirmation).
							Msg("Orderflow analysis: no confirmation")
					}
				}
			}
		}

		// Pattern Detection: CHOCH (mandatory) and Order Block/FVG (entry tools)

		// CHOCH (Change of Character) - MANDATORY CONFIRMATION CHECK
		var chochConfirmed bool
		var chochPattern *models.PatternResult

		// First, get the raw CHOCH result to find the extreme swing point for FVG/OB timing
		closedCandles := chochCandles[:len(chochCandles)-1]
		// For ranged markets, use patternBias (derived from zone type) instead of marketStructure
		// because CHOCH detection only handles bullish/bearish, not ranged
		chochDirection := marketStructure
		if marketStructure == models.DirectionRanged {
			chochDirection = patternBias
		}

		// Use the pre-calculated rawBOSResult (with HTF swing starting point) for BOS-based OB/FVG detection
		// Only recalculate for CHOCH pattern detection which needs zone-specific validation
		zoneRawChochResult := rawBOSResult // Use the HTF-swing-based BOS result

		// Try to get CHOCH pattern (this includes BOTH structure break AND liquidity sweep algorithms)
		// For ranged markets, use chochDirection (derived from zone type) instead of marketStructure
		// Skip CHOCH detection if both structure_break and liquidity_sweep patterns are disabled
		structureBreakEnabled := pcfg.Patterns.StructureBreak.Enabled
		liquiditySweepEnabled := pcfg.Patterns.LiquiditySweep.Enabled
		if structureBreakEnabled || liquiditySweepEnabled {
			chochPattern = core.DetectCHOCHPattern(candles, patternBias, poiLow, poiHigh, chochDirection, chochCandles, pcfg)
		}

		if chochPattern != nil && chochPattern.CHOCHSwingPoint != nil {
			// Zone Respect Validation - check if CHOCH's extreme swing touches the liquidation zone
			// For bearish: the highest point (SwingPrice) must touch the zone (>= zoneLow)
			// For bullish: the lowest point (SwingPrice) must touch the zone (<= zoneHigh)
			if pcfg.CHOCHRequireLiquidationZoneTouch {
				extremeSwingPrice := chochPattern.CHOCHSwingPoint.SwingPrice
				extremeIdx := chochPattern.CHOCHSwingPoint.SwingIndex
				var touchesZone bool

				if patternBias == models.DirectionBearish {
					// Bearish: extreme swing (highest point) must touch resistance zone
					touchesZone = extremeSwingPrice >= poiLow
				} else {
					// Bullish: extreme swing (lowest point) must touch support zone
					touchesZone = extremeSwingPrice <= poiHigh
				}

				if !touchesZone {
					log.Info().
						Int("zone", zoneIdx+1).
						Str("zone_type", zoneType).
						Float64("zone_low", poiLow).
						Float64("zone_high", poiHigh).
						Float64("extreme_swing_price", extremeSwingPrice).
						Str("pattern_bias", patternBias).
						Msg("🚫 CHOCH extreme swing doesn't touch zone - trying next zone")
					continue
				}

				// Now check if the extreme swing candle closed beyond the zone
				// If so, the next candle must close back inside
				if extremeIdx >= 0 && extremeIdx < len(closedCandles)-1 {
					extremeCandle := closedCandles[extremeIdx]
					var closedBeyond bool

					if patternBias == models.DirectionBearish {
						// Bearish: check if closed above zone high
						closedBeyond = extremeCandle.Close > poiHigh
					} else {
						// Bullish: check if closed below zone low
						closedBeyond = extremeCandle.Close < poiLow
					}

					if closedBeyond {
						// Check if next candle recovered into zone
						nextCandle := closedCandles[extremeIdx+1]
						var recovered bool

						if patternBias == models.DirectionBearish {
							recovered = nextCandle.Close <= poiHigh && nextCandle.Close >= poiLow
						} else {
							recovered = nextCandle.Close >= poiLow && nextCandle.Close <= poiHigh
						}

						if !recovered {
							log.Info().
								Int("zone", zoneIdx+1).
								Str("zone_type", zoneType).
								Float64("zone_low", poiLow).
								Float64("zone_high", poiHigh).
								Float64("extreme_close", extremeCandle.Close).
								Float64("next_close", nextCandle.Close).
								Msg("🚫 CHOCH closed beyond zone and didn't recover - trying next zone")
							continue
						}
						log.Debug().
							Int("zone", zoneIdx+1).
							Msg("✅ CHOCH closed beyond zone but next candle recovered")
					}
				}

				log.Debug().
					Int("zone", zoneIdx+1).
					Float64("extreme_swing_price", extremeSwingPrice).
					Msg("✅ CHOCH extreme swing touches zone")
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

			// Price Movement Validation: Skip if price has moved too much after the CHOCH break
			// This prevents publishing stale watchlist data where price already moved significantly
			if pcfg.MaxPriceMovementPct > 0 {
				// Calculate the CHOCH range: from swing price to break price
				swingPrice := chochPattern.CHOCHSwingPoint.SwingPrice
				breakPrice := chochPattern.PatternCandle.Close
				chochRange := swingPrice - breakPrice
				if chochRange < 0 {
					chochRange = -chochRange
				}

				if chochRange > 0 {
					// Find max movement from break price through subsequent candles and current market price
					var maxMovement float64
					breakCandleIdx := -1

					// Find the break candle index
					for i, c := range closedCandles {
						if c.Timestamp.Equal(chochPattern.PatternCandle.Timestamp) {
							breakCandleIdx = i
							break
						}
					}

					if breakCandleIdx >= 0 {
						// Check all candles after the break
						for i := breakCandleIdx + 1; i < len(closedCandles); i++ {
							c := closedCandles[i]
							// For bearish CHOCH (short), check how much price moved DOWN from break
							// For bullish CHOCH (long), check how much price moved UP from break
							var movement float64
							if chochPattern.Direction == models.DirectionBearish {
								movement = breakPrice - c.Low // How far down from break
							} else {
								movement = c.High - breakPrice // How far up from break
							}
							if movement > maxMovement {
								maxMovement = movement
							}
						}

						// Also check current market price
						var currentMovement float64
						if chochPattern.Direction == models.DirectionBearish {
							currentMovement = breakPrice - marketPriceValue
						} else {
							currentMovement = marketPriceValue - breakPrice
						}
						if currentMovement > maxMovement {
							maxMovement = currentMovement
						}

						priceMovementPct := maxMovement / chochRange
						if priceMovementPct > pcfg.MaxPriceMovementPct {
							log.Info().
								Float64("swing_price", swingPrice).
								Float64("break_price", breakPrice).
								Float64("choch_range", chochRange).
								Float64("max_movement", maxMovement).
								Float64("movement_pct", priceMovementPct*100).
								Float64("max_allowed_pct", pcfg.MaxPriceMovementPct*100).
								Msg("⏭️ CHOCH skipped: price moved too much after break")
							chochConfirmed = false
							chochPattern = nil
						} else {
							log.Debug().
								Float64("swing_price", swingPrice).
								Float64("break_price", breakPrice).
								Float64("choch_range", chochRange).
								Float64("max_movement", maxMovement).
								Float64("movement_pct", priceMovementPct*100).
								Msg("✅ Price movement within acceptable range")
						}
					}
				}
			}
		}

		// Collect ALL patterns for this zone
		var fvgPatterns []*models.PatternResult
		var obPatterns []*models.PatternResult

		// BOS-based zone touch validation (required for OB/FVG detection without CHOCH)
		// The extreme point from the BOS chain must touch the liquidation zone
		// AND if it closes beyond the zone, the next candle must recover inside
		bosZoneTouchValid := false
		if len(zoneRawChochResult.BOSLevels) >= 2 && pcfg.CHOCHRequireLiquidationZoneTouch {
			// Get the latest BOS candle's extreme price
			lastBOS := zoneRawChochResult.BOSLevels[len(zoneRawChochResult.BOSLevels)-1]
			var extremePrice float64
			var touchesZone bool

			if patternBias == models.DirectionBearish {
				// Bearish: the highest point (BOS candle high) must touch resistance zone
				if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles) {
					extremePrice = closedCandles[lastBOS.Index].High
				} else {
					extremePrice = lastBOS.BOSPrice
				}
				touchesZone = extremePrice >= poiLow
			} else {
				// Bullish: the lowest point (BOS candle low) must touch support zone
				if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles) {
					extremePrice = closedCandles[lastBOS.Index].Low
				} else {
					extremePrice = lastBOS.BOSPrice
				}
				touchesZone = extremePrice <= poiHigh
			}

			if !touchesZone {
				log.Info().
					Int("zone", zoneIdx+1).
					Str("zone_type", zoneType).
					Float64("zone_low", poiLow).
					Float64("zone_high", poiHigh).
					Float64("extreme_price", extremePrice).
					Str("pattern_bias", patternBias).
					Msg("🚫 BOS extreme doesn't touch zone - OB/FVG skipped for this zone")
			} else {
				// Zone touch validated, now check close/recovery rule
				// If the BOS candle closed beyond the zone, the next candle must recover inside
				bosZoneTouchValid = true

				if lastBOS.Index >= 0 && lastBOS.Index < len(closedCandles)-1 {
					bosCandle := closedCandles[lastBOS.Index]
					var closedBeyond bool

					if patternBias == models.DirectionBearish {
						// Bearish: check if closed above zone high
						closedBeyond = bosCandle.Close > poiHigh
					} else {
						// Bullish: check if closed below zone low
						closedBeyond = bosCandle.Close < poiLow
					}

					if closedBeyond {
						// Check if next candle recovered into zone
						nextCandle := closedCandles[lastBOS.Index+1]
						var recovered bool

						if patternBias == models.DirectionBearish {
							// For bearish, recovery means close is back inside or below zone
							recovered = nextCandle.Close <= poiHigh
						} else {
							// For bullish, recovery means close is back inside or above zone
							recovered = nextCandle.Close >= poiLow
						}

						if !recovered {
							bosZoneTouchValid = false
							log.Info().
								Int("zone", zoneIdx+1).
								Str("zone_type", zoneType).
								Float64("zone_low", poiLow).
								Float64("zone_high", poiHigh).
								Float64("bos_close", bosCandle.Close).
								Float64("next_close", nextCandle.Close).
								Str("pattern_bias", patternBias).
								Msg("🚫 BOS closed beyond zone and didn't recover - OB/FVG skipped")
						} else {
							log.Debug().
								Int("zone", zoneIdx+1).
								Float64("bos_close", bosCandle.Close).
								Float64("next_close", nextCandle.Close).
								Msg("✅ BOS closed beyond zone but next candle recovered")
						}
					}
				}

				if bosZoneTouchValid {
					log.Debug().
						Int("zone", zoneIdx+1).
						Float64("extreme_price", extremePrice).
						Float64("zone_low", poiLow).
						Float64("zone_high", poiHigh).
						Str("pattern_bias", patternBias).
						Msg("✅ BOS extreme touches liquidation zone (with recovery check passed)")
				}
			}
		} else if len(zoneRawChochResult.BOSLevels) >= 2 {
			// Zone touch validation disabled, allow OB/FVG detection
			bosZoneTouchValid = true
		}

		// Order Blocks: Detect using BOS-based validation (NO CHOCH required)
		// OBs are valid if they fall within the price range between internal level and latest BOS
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

		// ORDERFLOW entries: When orderflow confirms reversal in liquidation zone
		if orderflowConfirmed && orderflowSignal != nil {
			// Create an orderflow-based pattern result
			orderflowPattern := s.createOrderflowPattern(
				orderflowSignal,
				marketPriceValue,
				poiLow,
				poiHigh,
			)
			if orderflowPattern != nil {
				potentialTrade := s.createPotentialTrade(
					symbol,
					orderflowPattern,
					zone,
					zoneIdx+1,
					marketStructure,
					marketPriceValue,
					zoneData.LiquidityTargets,
				)
				log.Info().
					Str("pattern", string(orderflowPattern.PatternType)).
					Float64("entry", orderflowPattern.EntryPrice).
					Float64("score", orderflowSignal.TotalScore).
					Int("signals", len(orderflowSignal.Signals)).
					Msg("📊 ORDERFLOW entry zone collected")
				limitOrderTrades = append(limitOrderTrades, potentialTrade)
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

		// Skip zone if no patterns found at all
		if len(allPatterns) == 0 && !chochConfirmed && !orderflowConfirmed {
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

	// Return collected trades, raw BOS result, and volume rejection
	log.Debug().
		Str("market_structure", marketStructure).
		Int("zones", len(zones)).
		Int("limit_order_candidates", len(limitOrderTrades)).
		Bool("volume_rejection", volumeRejectionResult != nil).
		Msg("Symbol analysis complete")
	return limitOrderTrades, &rawBOSResult, volumeRejectionResult
}

// getActiveSymbols gets symbols that have POI zones from Service B.
// Returns symbols along with their pre-fetched zone data to avoid double Redis reads.
func (s *Service) getActiveSymbolsWithData(ctx context.Context) map[string]*models.LiquidationCacheDataFull {
	var symbols []string
	var err error

	// Choose data source based on ZoneSource config
	if s.config.ZoneSource == "volumeprofile" {
		symbols, err = s.getActiveVolumeProfileSymbols(ctx)
	} else {
		symbols, err = s.getActiveLiquidationSymbols(ctx)
	}

	if err != nil {
		s.logger.Error().Err(err).Str("zone_source", s.config.ZoneSource).Msg("Failed to get active symbols")
		return nil
	}

	if len(symbols) == 0 {
		s.logger.Debug().Str("zone_source", s.config.ZoneSource).Msg("No active symbols found")
		return nil
	}

	// Fetch zone data in parallel
	type result struct {
		symbol   string
		zoneData *models.LiquidationCacheDataFull
		atKey    bool // Whether price is at a key VP level (for orderflow filtering)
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
				var zoneData *models.LiquidationCacheDataFull
				atKeyLevel := false

				if s.config.ZoneSource == "volumeprofile" {
					// Fetch Volume Profile and convert to liquidation format
					vpData, vpErr := s.getVolumeProfile(ctx, symbol)
					if vpErr == nil && vpData != nil {
						// Get current price for conversion
						ticker, tickerErr := s.api.GetTicker(ctx, symbol)
						if tickerErr == nil && ticker != nil {
							currentPrice := ticker.GetLastPrice()
							zoneData = s.convertVPToLiquidationZones(vpData, currentPrice)

							// Check if price is near a key VP level (VAH, VAL, POC, or HVN)
							// Only these symbols will have orderflow fetched
							atKeyLevel = s.isPriceAtKeyVPLevel(vpData, currentPrice)
						}
					}
				} else {
					// Use legacy liquidation data
					zoneData, _ = s.getLiquidationFull(ctx, symbol)
					atKeyLevel = true // Legacy mode: always check
				}

				if zoneData != nil && len(zoneData.LiquidationZones) > 0 {
					// Mark whether this symbol should have orderflow checked
					zoneData.AtKeyLevel = atKeyLevel
					resultsChan <- result{symbol: symbol, zoneData: zoneData, atKey: atKeyLevel}
				} else {
					resultsChan <- result{symbol: symbol, zoneData: nil, atKey: false}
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
	atKeyCount := 0
	for r := range resultsChan {
		if r.zoneData != nil {
			activeSymbols[r.symbol] = r.zoneData
			if r.atKey {
				atKeyCount++
			}
		}
	}

	s.logger.Info().
		Int("total_symbols", len(activeSymbols)).
		Int("at_key_levels", atKeyCount).
		Msg("🎯 Symbols filtered for orderflow")

	return activeSymbols
}

// isPriceAtKeyVPLevel checks if current price is within threshold of VAH, VAL, POC, or HVN.
// This determines whether orderflow should be fetched for this symbol.
func (s *Service) isPriceAtKeyVPLevel(vp *models.VolumeProfileCacheData, currentPrice float64) bool {
	if vp == nil || currentPrice <= 0 {
		return false
	}

	// Threshold: 0.3% of price (configurable)
	threshold := currentPrice * 0.003

	// Check VAH
	if vp.VAH > 0 && abs(currentPrice-vp.VAH) <= threshold {
		return true
	}

	// Check VAL
	if vp.VAL > 0 && abs(currentPrice-vp.VAL) <= threshold {
		return true
	}

	// Check POC
	if vp.POC > 0 && abs(currentPrice-vp.POC) <= threshold {
		return true
	}

	// Check HVNs
	for _, hvn := range vp.HVNs {
		// Check if price is within the HVN range or near its boundaries
		if currentPrice >= hvn.Low-threshold && currentPrice <= hvn.High+threshold {
			return true
		}
	}

	return false
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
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

	if len(activeSymbolsData) == 0 {
		cycleTime := time.Since(startTime)
		span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))
		s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
		s.logCycleComplete(cycleID, cycleTime, 0)
		return nil
	}

	// Analyze all symbols - collect limit order candidates AND raw BOS results (pass pre-fetched zone data AND prices)
	limitOrders, symbolBOSResults, symbolVolumeRejections := s.analyzeAllSymbolsWithData(ctx, activeSymbolsData, allPrices)

	s.logger.Info().
		Int("limit_order_candidates", len(limitOrders)).
		Int("symbols_with_bos_data", len(symbolBOSResults)).
		Int("symbols_with_volume_rejection", len(symbolVolumeRejections)).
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
		ttl = 4 * time.Hour // Default fallback
	}

	publishedCount := 0

	// Iterate over ALL symbols with BOS data (not just those with trades)
	// This ensures BOS/internal levels are published for visualization even without CHOCH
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

		// Collect all FVGs and Order Blocks from trades
		for _, trade := range trades {
			pattern := trade.Pattern
			if pattern == nil {
				continue
			}

			switch pattern.PatternType {
			case models.PatternFVG:
				fvgData := models.WatchlistFVGData{
					GapTop:       pattern.StructureHigh,
					GapBottom:    pattern.StructureLow,
					FVGCandleIdx: 0, // Not tracked in PatternResult
					FVGType:      string(pattern.Direction),
					EntryPrice:   pattern.EntryPrice,
					StopLoss:     pattern.PatternSLPrice,
					GapSize:      pattern.StructureHigh - pattern.StructureLow,
				}
				// Add timestamp from pattern candle for dynamic LTF candle calculation
				if pattern.PatternCandle != nil {
					fvgData.Timestamp = pattern.PatternCandle.Timestamp.Format(time.RFC3339)
				}
				watchlistData.FVGs = append(watchlistData.FVGs, fvgData)

			case models.PatternOrderBlock:
				obData := models.WatchlistOrderBlockData{
					High:       pattern.StructureHigh,
					Low:        pattern.StructureLow,
					CandleIdx:  0, // Not tracked in PatternResult
					OBType:     string(pattern.Direction),
					EntryPrice: pattern.EntryPrice,
					StopLoss:   pattern.PatternSLPrice,
				}
				if pattern.PatternCandle != nil {
					obData.Open = pattern.PatternCandle.Open
					obData.Close = pattern.PatternCandle.Close
					obData.Timestamp = pattern.PatternCandle.Timestamp.Format(time.RFC3339)
				}
				watchlistData.OrderBlocks = append(watchlistData.OrderBlocks, obData)

			case models.PatternOrderflow:
				algoDisplay := orderflowAlgorithmDisplay(pattern.OrderflowSignals)
				watchlistData.CHOCH = &models.WatchlistCHOCHData{
					HasCHOCH:        true,
					BreakPrice:      pattern.EntryPrice,
					SwingPrice:      pattern.PatternSLPrice,
					Timeframe:       s.config.PatternConfig.CHOCHTimeframe,
					PatternName:     algoDisplay,
					PatternPriority: 0,
					AggressiveEntry: true,
					MaxAgeCandles:   20,
					POIZone: &models.WatchlistPOIZoneData{
						High:           pattern.StructureHigh,
						Low:            pattern.StructureLow,
						StartTimestamp: pattern.PatternCandle.Timestamp.Format(time.RFC3339),
						EndTimestamp:   pattern.PatternCandle.Timestamp.Format(time.RFC3339),
						Algorithm:      algoDisplay,
					},
				}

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
							watchlistData.CHOCH.AggressiveEntry = patternCfg.AggressiveEntry
							watchlistData.CHOCH.MaxAgeCandles = patternCfg.MaxAgeCandles
						} else {
							// Default to structure_break
							patternCfg := s.config.PatternConfig.Patterns.StructureBreak
							watchlistData.CHOCH.PatternName = patternCfg.Name
							watchlistData.CHOCH.PatternPriority = patternCfg.Priority
							watchlistData.CHOCH.AggressiveEntry = patternCfg.AggressiveEntry
							watchlistData.CHOCH.MaxAgeCandles = patternCfg.MaxAgeCandles
						}
					}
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
				AggressiveEntry:        vrCfg.AggressiveEntry,
				MaxAgeCandles:          vrCfg.MaxAgeCandles,
				Timeframe:              s.config.PatternConfig.CHOCHTimeframe,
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
		for _, fvg := range watchlistData.FVGs {
			brokenLevel := 0.0
			candleCount := 0
			if watchlistData.CHOCH != nil {
				brokenLevel = watchlistData.CHOCH.SwingPrice
				candleCount = watchlistData.CHOCH.CandleCount
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     fvg.GapBottom,
				ZoneHigh:    fvg.GapTop,
				ZoneType:    models.EntryZoneTypeFVG,
				BrokenLevel: brokenLevel,
				CandleCount: candleCount,
			})
		}

		// Add ALL Order Blocks to the summary (one row per OB)
		for _, ob := range watchlistData.OrderBlocks {
			brokenLevel := 0.0
			candleCount := 0
			if watchlistData.CHOCH != nil {
				brokenLevel = watchlistData.CHOCH.SwingPrice
				candleCount = watchlistData.CHOCH.CandleCount
			}
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     ob.Low,
				ZoneHigh:    ob.High,
				ZoneType:    models.EntryZoneTypeOB,
				BrokenLevel: brokenLevel,
				CandleCount: candleCount,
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
				CandleCount: watchlistData.CHOCH.CandleCount,
			})
		}

		// Add Volume Rejection to the summary if detected
		if watchlistData.VolumeRejection != nil {
			publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
				Symbol:      symbol,
				OrderType:   watchlistData.Direction,
				ZoneLow:     watchlistData.VolumeRejection.RejectionLow,
				ZoneHigh:    watchlistData.VolumeRejection.RejectionHigh,
				ZoneType:    models.EntryZoneTypeVolumeRejection,
				BrokenLevel: watchlistData.VolumeRejection.StopLoss,
				CandleCount: watchlistData.VolumeRejection.ConfirmationCandleIdx - watchlistData.VolumeRejection.RejectionCandleIdx,
			})
		}
	}

	// Always clear old watchlist data first - even if no new zones found
	// This ensures stale entries are removed when zones disappear
	pattern := s.redis.BuildKey("watchlist", "*")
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

// analyzeAllSymbolsWithData analyzes all symbols concurrently with pre-fetched zone data and prices.
// This avoids double Redis reads and per-symbol ticker API calls.
// Returns both trade candidates AND a map of raw BOS results per symbol (for publishing even without trades).
func (s *Service) analyzeAllSymbolsWithData(ctx context.Context, symbolsData map[string]*models.LiquidationCacheDataFull, allPrices map[string]float64) ([]*models.WatchlistPotentialTrade, map[string]*models.CHOCHResult, map[string]*models.VolumeRejectionResult) {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan models.WatchlistAnalysisJob, len(symbolsData))
	resultsChan := make(chan models.WatchlistAnalysisResult, len(symbolsData))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				limitOrders, rawBOS, volumeRejection := s.AnalyzeSymbolWithData(ctx, job.Symbol, job.ZoneData, job.MarketPrice)
				resultsChan <- models.WatchlistAnalysisResult{
					Symbol:          job.Symbol,
					LimitOrders:     limitOrders,
					RawBOSResult:    rawBOS,
					VolumeRejection: volumeRejection,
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
	for ar := range resultsChan {
		allLimitOrders = append(allLimitOrders, ar.LimitOrders...)
		if ar.RawBOSResult != nil {
			symbolBOSResults[ar.Symbol] = ar.RawBOSResult
		}
		if ar.VolumeRejection != nil {
			symbolVolumeRejections[ar.Symbol] = ar.VolumeRejection
		}
	}

	return allLimitOrders, symbolBOSResults, symbolVolumeRejections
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

// getVolumeProfile retrieves Volume Profile data from Redis.
func (s *Service) getVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error) {
	key := s.redis.BuildKey("volumeprofile", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.VolumeProfileCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// convertVPToLiquidationZones converts Volume Profile data to liquidation zone format.
// This allows the existing watchlist logic to work with VP-based zones.
func (s *Service) convertVPToLiquidationZones(vp *models.VolumeProfileCacheData, currentPrice float64) *models.LiquidationCacheDataFull {
	if vp == nil {
		return nil
	}

	var zones []models.LiquidationZoneCacheData

	// Determine direction based on price position relative to Value Area
	direction := models.DirectionRanged
	if currentPrice > vp.VAH {
		direction = models.DirectionBullish // Price above VA = bullish
	} else if currentPrice < vp.VAL {
		direction = models.DirectionBearish // Price below VA = bearish
	}

	// VAH as resistance zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAH - vp.TickSize*2,
		High:      vp.VAH + vp.TickSize*2,
		RawLow:    vp.VAH - vp.TickSize*2,
		RawHigh:   vp.VAH + vp.TickSize*2,
		Type:      models.ZoneTypeResistance,
		Direction: models.DirectionBearish,
		Origin:    "VAH",
		LastPrice: currentPrice,
	})

	// VAL as support zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAL - vp.TickSize*2,
		High:      vp.VAL + vp.TickSize*2,
		RawLow:    vp.VAL - vp.TickSize*2,
		RawHigh:   vp.VAL + vp.TickSize*2,
		Type:      models.ZoneTypeSupport,
		Direction: models.DirectionBullish,
		Origin:    "VAL",
		LastPrice: currentPrice,
	})

	// POC as neutral zone (can act as both S/R)
	pocZoneType := models.ZoneTypeSupport
	pocDirection := models.DirectionBullish
	if currentPrice < vp.POC {
		pocZoneType = models.ZoneTypeResistance
		pocDirection = models.DirectionBearish
	}
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.POC - vp.TickSize,
		High:      vp.POC + vp.TickSize,
		RawLow:    vp.POC - vp.TickSize,
		RawHigh:   vp.POC + vp.TickSize,
		Type:      pocZoneType,
		Direction: pocDirection,
		Origin:    "POC",
		LastPrice: currentPrice,
	})

	// HVNs as S/R zones
	for _, hvn := range vp.HVNs {
		zoneType := models.ZoneTypeSupport
		zoneDir := models.DirectionBullish
		if hvn.Price > currentPrice {
			zoneType = models.ZoneTypeResistance
			zoneDir = models.DirectionBearish
		}
		zones = append(zones, models.LiquidationZoneCacheData{
			Low:       hvn.Low,
			High:      hvn.High,
			RawLow:    hvn.Low,
			RawHigh:   hvn.High,
			Type:      zoneType,
			Direction: zoneDir,
			Origin:    "HVN",
			LastPrice: currentPrice,
		})
	}

	return &models.LiquidationCacheDataFull{
		Symbol:           vp.Symbol,
		Direction:        direction,
		LiquidationZones: zones,
		Timestamp:        vp.Timestamp,
		Timeframe:        vp.Timeframe,
		CurrentPrice:     currentPrice,
	}
}

// getActiveVolumeProfileSymbols returns all symbols with active Volume Profile data.
func (s *Service) getActiveVolumeProfileSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("volumeprofile", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("volumeprofile") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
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

// parseTimeframeToDuration converts a timeframe string (e.g., "5m", "15m", "1h") to time.Duration.
func parseTimeframeToDuration(tf string) time.Duration {
	switch tf {
	case "1m":
		return time.Minute
	case "3m":
		return 3 * time.Minute
	case "5m":
		return 5 * time.Minute
	case "15m":
		return 15 * time.Minute
	case "30m":
		return 30 * time.Minute
	case "1h":
		return time.Hour
	case "2h":
		return 2 * time.Hour
	case "4h":
		return 4 * time.Hour
	case "1d":
		return 24 * time.Hour
	default:
		return 5 * time.Minute // Default to 5m
	}
}
