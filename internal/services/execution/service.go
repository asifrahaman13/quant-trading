// Package execution implements the Execution Service.
// It monitors symbols from the watchlist and places market orders on LTF confirmation.
package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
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
)

// ExecutionConfig holds configuration for the execution service.
type ExecutionConfig struct {
	Enabled          bool
	ExecutionEnabled bool

	// Timeframe settings
	HTFTimeframe           string // Higher timeframe for liquidation zones (e.g., "4h")
	WatchlistTimeframe     string // Watchlist/POI timeframe (e.g., "5m")
	LTFTimeframe           string // Entry/execution timeframe (e.g., "1m")
	LTFCandles             int    // Number of candles to fetch for CHOCH detection
	WatcherIntervalSeconds int    // Watcher interval in seconds (for TTL calculation)

	// CHOCH detection settings
	CHOCHSwingLookback          int     // Swing lookback for BOS validation
	CHOCHInternalRetracementPct float64 // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHMaxAgeCandles          int     // Max age of CHOCH to be valid
	CHOCHPOIZoneFibLevel        float64 // POI Zone Fibonacci level (0.382 = 38.2%)

	// Order execution
	OrderType            string
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

	// SL/TP
	SLBufferPercent float64
	UseWatchlistTP  bool

	// Volume Profile based SL (required for all entries)
	VPSLEnabled   bool    // Enable VP-based SL
	VPSLNumLevels int     // Number of price levels for VP calculation
	VPSLBufferPct float64 // Buffer beyond HVN boundary

	// Risk management
	Leverage           int
	MaxRiskPerTradePct float64 // Max risk per trade as % of account equity (e.g., 1.0 = 1%)
	MaxPositionPct     float64 // Max position size as % of equity (e.g., 0.95 = 95%)
	MinRiskRewardRatio float64
	MinSLDistancePct   float64
	MaxTPDistancePct   float64 // DEPRECATED: use MaxTPMultiplier
	MaxTPMultiplier    float64 // Max TP as multiple of SL distance (e.g., 3.3 = 3.3x SL)
	MaxTPRawPct        float64 // Max TP as raw percentage (e.g., 3.3 = 3.3%)
	TradingFeePercent  float64

	// Worker pool configuration
	MaxWorkers int
}

// Service implements the execution service.
type Service struct {
	config               ExecutionConfig
	exchangeName         string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI
	logger               *logger.Logger
	positionLimitChecker *common.PositionLimitChecker
	notificationService  interfaces.NotificationService
}

// NewServiceForExchange creates a new watcher service for a specific exchange.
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

	// Build execution config from strategy.watcher (using same config section)
	watcher := cfg.Strategy.Watcher
	execCfg := ExecutionConfig{
		Enabled:                     watcher.Enabled,
		ExecutionEnabled:            watcher.ExecutionEnabled,
		HTFTimeframe:                cfg.Redis.AnalysisTimeframe,                   // From direction service config
		WatchlistTimeframe:          cfg.Strategy.StrategyExecution.CHOCHTimeframe, // From watchlist service config
		LTFTimeframe:                watcher.LTFTimeframe,
		LTFCandles:                  watcher.LTFCandles,
		WatcherIntervalSeconds:      cfg.Redis.WatcherIntervalSeconds,
		CHOCHSwingLookback:          watcher.CHOCHSwingLookback,
		CHOCHInternalRetracementPct: watcher.CHOCHInternalRetracementPct,
		CHOCHMaxAgeCandles:          watcher.CHOCHMaxAgeCandles,
		CHOCHPOIZoneFibLevel:        watcher.CHOCHPOIZoneFibLevel,
		OrderType:                   watcher.OrderType,
		TradeCooldownEnabled:        watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:        watcher.TradeCooldownMinutes,
		SLBufferPercent:             watcher.SLBufferPercent,
		UseWatchlistTP:              watcher.UseWatchlistTP,
		// Volume Profile SL settings (required for all entries)
		VPSLEnabled:   watcher.VPSLEnabled,
		VPSLNumLevels: watcher.VPSLNumLevels,
		VPSLBufferPct: watcher.VPSLBufferPct,
		// Risk management
		Leverage:           cfg.RiskManagement.Leverage,
		MaxRiskPerTradePct: cfg.RiskManagement.MaxRiskPerTradePct,
		MaxPositionPct:     cfg.RiskManagement.MaxPositionPct,
		MinRiskRewardRatio: cfg.RiskManagement.MinRiskRewardRatio,
		MinSLDistancePct:   cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:   cfg.RiskManagement.MaxTPDistancePct,
		MaxTPMultiplier:    cfg.RiskManagement.MaxTPMultiplier,
		MaxTPRawPct:        cfg.RiskManagement.MaxTPRawPct,
		TradingFeePercent:  cfg.RiskManagement.TradingFeePercent,
		MaxWorkers:         watcher.MaxWorkers,
	}

	// Apply VP SL defaults if not set
	if execCfg.VPSLNumLevels <= 0 {
		execCfg.VPSLNumLevels = 500
	}
	if execCfg.VPSLBufferPct <= 0 {
		execCfg.VPSLBufferPct = 0.002 // 0.2% beyond HVN boundary
	}

	// Apply max TP defaults if not set
	if execCfg.MaxTPMultiplier <= 0 {
		execCfg.MaxTPMultiplier = 5.5 // Default: 5.5x SL distance
	}
	if execCfg.MaxTPRawPct <= 0 {
		execCfg.MaxTPRawPct = 5.5 // Default: 5.5%
	}

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	return &Service{
		config:               execCfg,
		exchangeName:         exchangeName,
		redis:                redis,
		api:                  api,
		logger:               log,
		positionLimitChecker: positionLimitChecker,
	}, nil
}

// SetNotificationService sets the notification service for trade alerts.
func (s *Service) SetNotificationService(ns interfaces.NotificationService) {
	s.notificationService = ns
}

// getLTFCandlesCount returns the number of LTF candles to fetch for CHOCH detection.
func (s *Service) getLTFCandlesCount() int {
	return s.config.LTFCandles
}

// parseTimeframeDuration converts a timeframe string (e.g., "5m", "1h") to a time.Duration.
func (s *Service) parseTimeframeDuration(tf string) time.Duration {
	if len(tf) < 2 {
		return 0
	}

	unit := tf[len(tf)-1]
	valueStr := tf[:len(tf)-1]
	value := 1
	if v, err := strconv.Atoi(valueStr); err == nil {
		value = v
	}

	switch unit {
	case 'm':
		return time.Duration(value) * time.Minute
	case 'h':
		return time.Duration(value) * time.Hour
	case 'd':
		return time.Duration(value) * 24 * time.Hour
	default:
		return 0
	}
}

// processDirectWatchlistEntry enters a trade directly based on watchlist CHOCH data
// without waiting for LTF confirmation. Validates that the CHOCH is recent enough.
func (s *Service) processDirectWatchlistEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	chochData := watchlistData.CHOCH
	htfDirection := watchlistData.Direction

	// Parse the CHOCH break timestamp (EndTimestamp = when the CHOCH break happened)
	breakTimestamp, err := time.Parse(time.RFC3339, chochData.POIZone.EndTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", chochData.POIZone.EndTimestamp).Msg("Failed to parse CHOCH break timestamp")
		return
	}

	// Calculate how many HTF candles ago the CHOCH happened
	// Use the timeframe from watchlist data (more reliable than config)
	watchlistTimeframe := watchlistData.Timeframe
	if watchlistTimeframe == "" {
		watchlistTimeframe = s.config.WatchlistTimeframe
	}
	htfTimeframeDuration := s.parseTimeframeDuration(watchlistTimeframe)
	if htfTimeframeDuration == 0 {
		log.Error().Str("timeframe", watchlistTimeframe).Msg("Invalid watchlist timeframe")
		return
	}

	timeSinceBreak := time.Since(breakTimestamp)
	candlesAgo := int(timeSinceBreak / htfTimeframeDuration)

	// Check if CHOCH is too old - use max_age_candles from pattern config
	maxAge := chochData.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = 5 // Default to 5 candles if not configured
	}
	if candlesAgo > maxAge {
		log.Debug().
			Int("candles_ago", candlesAgo).
			Int("max_age", maxAge).
			Time("break_time", breakTimestamp).
			Str("pattern", chochData.PatternName).
			Msg("⏭️ Watchlist CHOCH too old, skipping direct entry")
		return
	}

	log.Info().
		Int("candles_ago", candlesAgo).
		Int("max_age", maxAge).
		Time("break_time", breakTimestamp).
		Str("direction", htfDirection).
		Str("pattern", chochData.PatternName).
		Msg("🎯 Direct entry on watchlist CHOCH")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss from watchlist data
	var tradeSide string
	var stopLoss float64

	// Use watchlist's swing price as SL (the level that was broken for CHOCH)
	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
		stopLoss = chochData.SwingPrice // SL below the swing low that was broken
	} else {
		tradeSide = models.TradeSideShort
		stopLoss = chochData.SwingPrice // SL above the swing high that was broken
	}

	// Create confirmation result for trade execution
	confirmation := &models.ConfirmationResult{
		Type:     models.ConfirmationTypeWatchlistDirect,
		StopLoss: stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("swing_price", chochData.SwingPrice).
		Msg("✅ DIRECT WATCHLIST ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// processPriceReachedWatchlistEntry waits until the current price reaches the watchlist POI zone,
// then enters immediately (market order) without LTF confirmation.
func (s *Service) processPriceReachedWatchlistEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	if watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		return
	}

	chochData := watchlistData.CHOCH
	htfDirection := watchlistData.Direction
	poi := chochData.POIZone

	// Parse the CHOCH break timestamp (EndTimestamp = when the CHOCH break happened)
	breakTimestamp, err := time.Parse(time.RFC3339, poi.EndTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", poi.EndTimestamp).Msg("Failed to parse CHOCH break timestamp")
		return
	}

	// Calculate how many HTF candles ago the CHOCH happened
	watchlistTimeframe := watchlistData.Timeframe
	if watchlistTimeframe == "" {
		watchlistTimeframe = s.config.WatchlistTimeframe
	}
	htfTimeframeDuration := s.parseTimeframeDuration(watchlistTimeframe)
	if htfTimeframeDuration == 0 {
		log.Error().Str("timeframe", watchlistTimeframe).Msg("Invalid watchlist timeframe")
		return
	}

	timeSinceBreak := time.Since(breakTimestamp)
	candlesAgo := int(timeSinceBreak / htfTimeframeDuration)

	// Check if CHOCH is too old - use max_age_candles from pattern config
	maxAge := chochData.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = 5
	}
	if candlesAgo > maxAge {
		log.Debug().
			Int("candles_ago", candlesAgo).
			Int("max_age", maxAge).
			Time("break_time", breakTimestamp).
			Str("pattern", chochData.PatternName).
			Msg("⏭️ Watchlist CHOCH too old, skipping price_reached entry")
		return
	}

	// Get current price and gate on POI zone
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	inPOI := currentPrice >= poi.Low && currentPrice <= poi.High
	if !inPOI {
		log.Debug().
			Float64("current_price", currentPrice).
			Float64("poi_low", poi.Low).
			Float64("poi_high", poi.High).
			Msg("price_reached: price not in POI zone yet")
		return
	}

	log.Info().
		Int("candles_ago", candlesAgo).
		Int("max_age", maxAge).
		Float64("current_price", currentPrice).
		Float64("poi_low", poi.Low).
		Float64("poi_high", poi.High).
		Str("direction", htfDirection).
		Str("pattern", chochData.PatternName).
		Msg("🎯 price_reached: price entered POI zone, executing trade")

	// Determine trade direction and stop loss seed from watchlist data
	tradeSide := models.TradeSideShort
	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
	}
	stopLoss := chochData.SwingPrice

	confirmation := &models.ConfirmationResult{
		Type:     models.ConfirmationTypeWatchlistDirect,
		StopLoss: stopLoss,
	}

	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// processVolumeRejectionEntry handles immediate entry based on volume rejection pattern.
// This is the highest priority entry type - enters immediately when detected.
func (s *Service) processVolumeRejectionEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	vrData := watchlistData.VolumeRejection
	htfDirection := watchlistData.Direction

	// Validate the pattern age
	confirmationTime := time.Unix(vrData.ConfirmationCandleTime, 0)
	timeframeDuration := s.parseTimeframeDuration(vrData.Timeframe)
	if timeframeDuration == 0 {
		log.Error().Str("timeframe", vrData.Timeframe).Msg("Invalid volume rejection timeframe")
		return
	}

	timeSinceConfirmation := time.Since(confirmationTime)
	candlesAgo := int(timeSinceConfirmation / timeframeDuration)

	// Check if pattern is too old
	maxAge := vrData.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = 5 // Default to 5 candles
	}
	if candlesAgo > maxAge {
		log.Debug().
			Int("candles_ago", candlesAgo).
			Int("max_age", maxAge).
			Time("confirmation_time", confirmationTime).
			Str("pattern", vrData.PatternName).
			Msg("⏭️ Volume rejection too old, skipping")
		return
	}

	log.Info().
		Int("candles_ago", candlesAgo).
		Int("max_age", maxAge).
		Time("confirmation_time", confirmationTime).
		Str("direction", vrData.Direction).
		Str("pattern", vrData.PatternName).
		Float64("rejection_volume", vrData.RejectionVolume).
		Float64("avg_volume", vrData.AverageVolume).
		Msg("🔥 Volume Rejection entry")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss from volume rejection data
	var tradeSide string
	stopLoss := vrData.StopLoss

	if vrData.Direction == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
	} else {
		tradeSide = models.TradeSideShort
	}

	// Create confirmation result for trade execution
	confirmation := &models.ConfirmationResult{
		Type:     models.ConfirmationTypeVolumeRejection,
		StopLoss: stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("rejection_wick_pct", vrData.RejectionWickPct).
		Float64("confirmation_body_pct", vrData.ConfirmationBodyPct).
		Msg("✅ VOLUME REJECTION ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// detectLTFCHOCHFromTimestamp detects CHOCH on LTF candles starting from a specific timestamp.
// This is used to start CHOCH detection from the watchlist POI start candle (the extreme swing = B1).
// From that candle, it finds the extreme (lowest for bearish, highest for bullish) as B1.
// Tries Structure Break algorithm first, then Liquidity Sweep if no CHOCH found.
func (s *Service) detectLTFCHOCHFromTimestamp(candles models.CandleSlice, htfDirection string, startTimestamp int64, symbol string, log *logger.Logger) models.CHOCHResult {
	// Find the candle index at or after the start timestamp
	startIdx := 0
	for i, c := range candles {
		if c.Timestamp.Unix() >= startTimestamp {
			startIdx = i
			break
		}
	}

	// Slice candles from the start timestamp
	slicedCandles := candles[startIdx:]
	if len(slicedCandles) < 5 {
		log.Debug().
			Int("sliced_candles", len(slicedCandles)).
			Int64("start_timestamp", startTimestamp).
			Msg("Insufficient candles for CHOCH detection after start timestamp")
		return models.CHOCHResult{}
	}

	log.Debug().
		Int("sliced_candles", len(slicedCandles)).
		Int("start_idx", startIdx).
		Int64("start_timestamp", startTimestamp).
		Msg("Sliced candles from watchlist POI start (B1 location)")

	// Build pattern config for CHOCH detection
	cfg := models.PatternConfig{
		CHOCHAnalysisCandles:        len(slicedCandles),
		CHOCHSwingLookback:          s.config.CHOCHSwingLookback,
		CHOCHInternalRetracementPct: s.config.CHOCHInternalRetracementPct,
		CHOCHMaxAgeCandles:          s.config.CHOCHMaxAgeCandles,
		CHOCHPOIZoneFibLevel:        s.config.CHOCHPOIZoneFibLevel,
		DebugLog: func(msg string, fields map[string]any) {
			log.Debug().Fields(fields).Msg(msg)
		},
	}

	// For CHOCH detection direction:
	// - HTF bullish (long) → we look for bullish CHOCH (price breaking above internal high after bearish structure)
	// - HTF bearish (short) → we look for bearish CHOCH (price breaking below internal low after bullish structure)
	chochDirection := htfDirection
	switch htfDirection {
	case models.TradeSideLong:
		chochDirection = models.DirectionBullish
	case models.TradeSideShort:
		chochDirection = models.DirectionBearish
	}

	// Pass the first sliced candle's timestamp to ensure CHOCH detection starts from the beginning
	// of the sliced candles (i.e., from the watchlist CHOCH break candle)
	firstCandleTimestamp := slicedCandles[0].Timestamp.Unix()

	// Try Liquidity Sweep algorithm first (higher priority - more specific pattern)
	result := core.DetectLiquiditySweepCHOCH(slicedCandles, chochDirection, cfg, symbol, firstCandleTimestamp)

	// If Liquidity Sweep didn't find CHOCH, try Structure Break algorithm
	if !result.HasCHOCH {
		log.Debug().Msg("Liquidity Sweep: no CHOCH found, trying Structure Break")
		result = core.DetectCHOCH(slicedCandles, chochDirection, cfg, symbol, firstCandleTimestamp)
		if result.HasCHOCH {
			log.Debug().
				Str("algorithm", "structure_break").
				Float64("break_price", result.BreakPrice).
				Msg("Structure Break CHOCH detected")
		} else {
			// Log why CHOCH wasn't found
			log.Debug().
				Int("bos_count", len(result.BOSLevels)).
				Int("internal_count", len(result.InternalLevels)).
				Float64("internal_level", result.InternalLevel).
				Int("candles_len", len(slicedCandles)).
				Msg("Structure Break: no CHOCH found")
		}
	} else {
		log.Info().
			Str("algorithm", "liquidity_sweep").
			Float64("break_price", result.BreakPrice).
			Int("sweep_candle_idx", result.SweepCandleIdx).
			Msg("🔄 Liquidity Sweep CHOCH detected")
	}

	return result
}

// saveLTFCHOCHToRedis saves the LTF CHOCH detection result to Redis for frontend display.
func (s *Service) saveLTFCHOCHToRedis(ctx context.Context, symbol, htfDirection string, result models.CHOCHResult, candles models.CandleSlice, log *logger.Logger) {
	// Convert BOS levels
	bosLevels := make([]models.BOSLevelData, 0, len(result.BOSLevels))
	for _, bos := range result.BOSLevels {
		bosLevels = append(bosLevels, models.BOSLevelData(bos))
	}

	// Determine CHOCH direction
	chochDirection := htfDirection
	switch htfDirection {
	case models.TradeSideLong:
		chochDirection = models.DirectionBullish
	case models.TradeSideShort:
		chochDirection = models.DirectionBearish
	}

	// Get break candle time
	var breakCandleTime int64
	if result.HasCHOCH && result.BreakCandleIdx >= 0 && result.BreakCandleIdx < len(candles) {
		breakCandleTime = candles[result.BreakCandleIdx].Timestamp.Unix()
	}

	// Get sweep candle time (for liquidity sweep)
	var sweepCandleTime int64
	if result.SweepCandleIdx >= 0 && result.SweepCandleIdx < len(candles) {
		sweepCandleTime = candles[result.SweepCandleIdx].Timestamp.Unix()
	}

	// Get internal level time (for liquidity sweep confirmation level)
	var internalLevelTime int64
	if result.InternalLevelIdx >= 0 && result.InternalLevelIdx < len(candles) {
		internalLevelTime = candles[result.InternalLevelIdx].Timestamp.Unix()
	}

	cacheData := models.LTFCHOCHCacheData{
		Symbol:          symbol,
		HTFDirection:    htfDirection,
		CHOCHDirection:  chochDirection,
		HasCHOCH:        result.HasCHOCH,
		Algorithm:       string(result.Algorithm),
		BreakPrice:      result.BreakPrice,
		BreakCandleIdx:  result.BreakCandleIdx,
		BreakCandleTime: breakCandleTime,
		ProtectedSwing:  result.ProtectedSwing,
		NewStructure:    result.NewStructure,
		BOSLevels:       bosLevels,
		InternalLevels:  result.InternalLevels,
		InternalLevel:   result.InternalLevel,
		Timeframe:       s.config.LTFTimeframe,
		CandlesAnalyzed: len(candles),
		Timestamp:       time.Now().Format(time.RFC3339),
		// Liquidity Sweep specific fields
		SweepCandleIdx:    result.SweepCandleIdx,
		SweepCandleTime:   sweepCandleTime,
		SweepHigh:         result.SweepHigh,
		SweepLow:          result.SweepLow,
		InternalLevelTime: internalLevelTime,
	}

	key := s.redis.BuildKey(models.RedisNSExecution, symbol)
	data, err := json.Marshal(cacheData)
	if err != nil {
		log.Error().Err(err).Msg("Failed to marshal execution CHOCH data")
		return
	}

	if err := s.redis.Set(ctx, key, string(data), 24*time.Hour); err != nil {
		log.Error().Err(err).Msg("Failed to save execution CHOCH data to Redis")
		return
	}

	log.Debug().
		Bool("has_choch", result.HasCHOCH).
		Int("bos_count", len(bosLevels)).
		Int("internal_count", len(result.InternalLevels)).
		Msg("💾 Execution data saved to Redis")
}

// executeCHOCHTrade executes a trade based on LTF CHOCH confirmation.
func (s *Service) executeCHOCHTrade(ctx context.Context, symbol string, watchlist *models.WatchlistCacheData, entry float64, confirmation *models.ConfirmationResult, direction string, log *logger.Logger) {
	// Calculate VP-based SL (required, no fallback)
	if !s.config.VPSLEnabled {
		log.Info().Msg("❌ Trade rejected: VP SL is required but disabled")
		return
	}

	// Get BOS high/low and timestamp from watchlist for VP range
	bosHigh, bosLow, bosTimestamp := s.getBOSRangeFromWatchlist(watchlist)

	// Determine entry zone for HVN matching based on pattern type
	entryZoneHigh, entryZoneLow := s.getEntryZoneForVPSL(watchlist, confirmation, direction)

	vpInput := VPSLInput{
		Symbol:        symbol,
		Direction:     direction,
		EntryPrice:    entry,
		EntryZoneHigh: entryZoneHigh,
		EntryZoneLow:  entryZoneLow,
		PatternType:   confirmation.Type,
		BOSHigh:       bosHigh,
		BOSLow:        bosLow,
		BOSTimestamp:  bosTimestamp,
	}

	vpResult := s.calculateVolumeProfileSL(ctx, vpInput, log)
	if !vpResult.Valid {
		log.Info().Str("reason", vpResult.Message).Msg("❌ Trade rejected: No valid VP-based SL found")
		return
	}

	sl := vpResult.SL
	vpData := vpResult.VPData

	log.Info().
		Float64("vp_sl", sl).
		Str("sl_source", vpData.SLSource).
		Msg("📊 Using VP-based SL")

	slDistance, _, _, _, _ := computeRiskMetrics(entry, sl, entry) // tp placeholder to compute slDistance only
	tp, tpSource := s.selectTakeProfit(entry, slDistance, direction, watchlist)
	if tp == 0 {
		log.Info().Msg("❌ Trade rejected: No liquidity target found for TP")
		return
	}

	slDistance, tpDistance, slDistancePct, tpDistancePct, riskReward := computeRiskMetrics(entry, sl, tp)

	if err := s.validateRiskConstraints(slDistancePct, riskReward); err != nil {
		log.Info().Err(err).Msg("❌ Trade rejected: risk constraints")
		return
	}
	if err := s.validateTPAndSLPositions(entry, sl, tp, direction); err != nil {
		log.Error().Err(err).Msg("❌ Trade rejected: invalid TP/SL positions")
		return
	}

	quantity, err := s.calculatePositionSize(ctx, entry, slDistance, log)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to calculate position size")
		return
	}

	plan := tradePlan{
		Symbol:        symbol,
		Direction:     direction,
		Side:          s.directionToOrderSide(direction),
		Entry:         entry,
		StopLoss:      sl,
		TakeProfit:    tp,
		Quantity:      quantity,
		SLDistance:    slDistance,
		SLDistancePct: slDistancePct,
		TPDistance:    tpDistance,
		TPDistancePct: tpDistancePct,
		RiskReward:    riskReward,
		TpSource:      tpSource,
		EntryZoneType: models.EntryZoneTypeLTFCHOCH,
	}

	log.Info().
		Str("side", direction).
		Float64("entry", entry).
		Float64("sl", sl).
		Float64("tp", tp).
		Str("tp_source", tpSource).
		Float64("sl_distance_pct", slDistancePct).
		Float64("risk_reward", riskReward).
		Float64("quantity", quantity).
		Msg("🚀 EXECUTING LTF CHOCH TRADE")

	// Save VP data to Redis for frontend display
	// This VP is calculated from the watchlist BOS (HTF) to current candle
	if vpData != nil {
		s.saveExecutionVPToRedis(ctx, symbol, vpData, log)
	}

	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", direction).
			Float64("entry", entry).
			Float64("sl", sl).
			Float64("tp", tp).
			Msg("🔄 DRY RUN: Would place market order")
		return
	}

	orderID, err := s.placeOrder(ctx, symbol, plan)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to place order")
		return
	}

	pair := s.api.ConvertSymbolToPair(symbol)
	log.Info().
		Str("order_id", orderID).
		Str("pair", pair).
		Str("side", direction).
		Float64("quantity", quantity).
		Msg("✅ ORDER PLACED SUCCESSFULLY")

	s.saveTradeToRedis(ctx, pair, symbol, orderID, direction, entry, sl, tp, slDistancePct, quantity, plan.EntryZoneType, confirmation.Type, log)
	s.sendTradeNotification(symbol, direction, entry, sl, tp, slDistancePct, tpDistancePct, riskReward, quantity, watchlist, confirmation, log)

	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		_ = s.setTradeCooldown(ctx, symbol, ttl)
	}
}

// getBOSRangeFromWatchlist extracts BOS high/low and timestamp from watchlist data for VP calculation.
func (s *Service) getBOSRangeFromWatchlist(watchlist *models.WatchlistCacheData) (bosHigh, bosLow float64, bosTimestamp int64) {
	if watchlist == nil {
		return 0, 0, 0
	}

	// Try to get from CHOCH BOS levels
	if watchlist.CHOCH != nil && len(watchlist.CHOCH.BOSLevels) > 0 {
		// Get the last BOS level
		lastBOS := watchlist.CHOCH.BOSLevels[len(watchlist.CHOCH.BOSLevels)-1]
		bosHigh = lastBOS.Price
		bosLow = lastBOS.Price
		bosTimestamp = lastBOS.Timestamp

		// Find the range from all BOS levels
		for _, bos := range watchlist.CHOCH.BOSLevels {
			if bos.Price > bosHigh {
				bosHigh = bos.Price
			}
			if bos.Price < bosLow {
				bosLow = bos.Price
			}
		}
		return bosHigh, bosLow, bosTimestamp
	}

	// Fallback to zone boundaries
	if watchlist.Zone.High > 0 && watchlist.Zone.Low > 0 {
		return watchlist.Zone.High, watchlist.Zone.Low, 0
	}

	return 0, 0, 0
}

// getEntryZoneForVPSL determines the entry zone price to match against HVNs.
func (s *Service) getEntryZoneForVPSL(watchlist *models.WatchlistCacheData, confirmation *models.ConfirmationResult, direction string) (entryZoneHigh, entryZoneLow float64) {
	isLong := direction == models.TradeSideLong || direction == models.DirectionBullish

	// Based on confirmation type, determine the zone to match
	switch confirmation.Type {
	case models.ConfirmationTypeWatchlistFVG:
		// FVG: match the gap boundaries
		if len(watchlist.FVGs) > 0 {
			fvg := watchlist.FVGs[0]
			return fvg.GapTop, fvg.GapBottom
		}

	case models.ConfirmationTypeWatchlistOB:
		// Order Block: match the OB boundaries
		if len(watchlist.OrderBlocks) > 0 {
			ob := watchlist.OrderBlocks[0]
			return ob.High, ob.Low
		}

	case models.ConfirmationTypeLTFCHOCH:
		// LTF CHOCH: match the protected swing (current SL location)
		if confirmation.StopLoss > 0 {
			// For shorts, SL is above entry (swing high)
			// For longs, SL is below entry (swing low)
			if isLong {
				return confirmation.StopLoss, confirmation.StopLoss
			}
			return confirmation.StopLoss, confirmation.StopLoss
		}

	case models.ConfirmationTypeVolumeRejection:
		// Volume Rejection: match the rejection candle
		if watchlist.VolumeRejection != nil {
			return watchlist.VolumeRejection.RejectionHigh, watchlist.VolumeRejection.RejectionLow
		}
	}

	// Fallback to zone boundaries
	if watchlist != nil {
		return watchlist.Zone.High, watchlist.Zone.Low
	}

	return 0, 0
}

// saveExecutionVPToRedis saves the execution Volume Profile data to Redis for frontend display.
func (s *Service) saveExecutionVPToRedis(ctx context.Context, symbol string, vpData *models.ExecutionVolumeProfileData, log *logger.Logger) {
	key := s.redis.BuildKey(models.RedisNSExecutionVP, symbol)
	data, err := json.Marshal(vpData)
	if err != nil {
		log.Error().Err(err).Msg("Failed to marshal execution VP data")
		return
	}

	// TTL = 2× watcher interval (same as watchlist TTL logic)
	ttl := 2 * time.Duration(s.config.WatcherIntervalSeconds) * time.Second
	if ttl <= 0 {
		ttl = 6 * time.Minute // Default fallback
	}

	if err := s.redis.Set(ctx, key, string(data), ttl); err != nil {
		log.Error().Err(err).Msg("Failed to save execution VP data to Redis")
		return
	}

	log.Debug().
		Str("symbol", symbol).
		Float64("poc", vpData.POC).
		Int("hvns", len(vpData.HVNs)).
		Str("sl_source", vpData.SLSource).
		Msg("💾 Execution VP data saved to Redis")
}

// Redis helper functions

func (s *Service) getWatchlistSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey(models.RedisNSWatchlist, "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey(models.RedisNSWatchlist) + ":"
	var symbols []string
	for _, key := range keys {
		symbol := strings.TrimPrefix(key, prefix)
		if symbol != "" {
			symbols = append(symbols, symbol)
		}
	}
	return symbols, nil
}

func (s *Service) getWatchlist(ctx context.Context, symbol string) (*models.WatchlistCacheData, error) {
	key := s.redis.BuildKey(models.RedisNSWatchlist, symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.WatchlistCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Service) isTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	key := s.redis.BuildKey(models.RedisNSWatcherCooldown, symbol)
	return s.redis.Exists(ctx, key)
}

func (s *Service) setTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	key := s.redis.BuildKey(models.RedisNSWatcherCooldown, symbol)
	return s.redis.Set(ctx, key, time.Now().UTC().Format(time.RFC3339), ttl)
}

// saveTradeToRedis saves trade data to Redis for trailing SL calculations.
// Keyed by pair - upserts (replaces) existing data for the same pair.
// No TTL - data persists until replaced by a new trade on the same pair.
func (s *Service) saveTradeToRedis(ctx context.Context, pair, symbol, orderID, direction string, entry, sl, tp, slDistancePct, quantity float64, entryZoneType, confirmationType string, log *logger.Logger) {
	trade := models.Trade{
		Pair:                  pair,
		Symbol:                symbol,
		Exchange:              s.exchangeName,
		OrderID:               orderID,
		Side:                  direction,
		Direction:             direction,
		Entry:                 entry,
		Quantity:              quantity,
		OriginalSL:            sl,
		OriginalTP:            tp,
		OriginalSLDistancePct: slDistancePct,
		EntryZoneType:         entryZoneType,
		ConfirmationType:      confirmationType,
		CreatedAt:             time.Now().UTC(),
	}

	data, err := json.Marshal(trade)
	if err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to marshal trade data")
		return
	}

	// Store with no TTL (0 = no expiration)
	key := s.redis.BuildKey(models.RedisNSTrade, pair)
	if err := s.redis.Set(ctx, key, string(data), 0); err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to save trade to Redis")
		return
	}

	log.Info().
		Str("pair", pair).
		Str("order_id", orderID).
		Float64("entry", entry).
		Float64("original_sl", sl).
		Float64("sl_distance_pct", slDistancePct).
		Msg("💾 Trade saved to Redis")
}

// sendTradeNotification sends a trade notification via Telegram.
func (s *Service) sendTradeNotification(symbol, direction string, entry, sl, tp, slDistancePct, tpDistancePct, riskReward, quantity float64, watchlist *models.WatchlistCacheData, confirmation *models.ConfirmationResult, log *logger.Logger) {
	if s.notificationService == nil {
		log.Debug().Str("symbol", symbol).Msg("Notification service is nil, skipping notification")
		return
	}
	if !s.notificationService.IsEnabled() {
		log.Debug().Str("symbol", symbol).Msg("Notification service is disabled, skipping notification")
		return
	}

	// Calculate amounts
	amountUSDT := quantity * entry
	riskAmountUSDT := quantity * (entry * slDistancePct / 100)
	potentialProfit := quantity * (entry * tpDistancePct / 100)

	// Build notification
	notification := models.TradeNotification{
		Symbol:             symbol,
		Exchange:           s.exchangeName,
		Timestamp:          time.Now().UTC(),
		Side:               direction,
		OrderType:          s.config.OrderType,
		EntryPrice:         entry,
		StopLoss:           sl,
		TakeProfit:         tp,
		CurrentPrice:       entry,
		Quantity:           quantity,
		AmountUSDT:         amountUSDT,
		Leverage:           s.config.Leverage,
		SLDistancePct:      slDistancePct,
		TPDistancePct:      tpDistancePct,
		RiskRewardRatio:    riskReward,
		RiskAmountUSDT:     riskAmountUSDT,
		PotentialProfit:    potentialProfit,
		PatternType:        models.TradeNotificationPatternCHOCH,
		HTFTimeframe:       s.config.HTFTimeframe,       // 4h for liquidation
		WatchlistTimeframe: s.config.WatchlistTimeframe, // 5m for POI zones
		LTFTimeframe:       s.config.LTFTimeframe,       // 1m for entry
	}

	// Add market structure from watchlist
	if watchlist.Direction != "" {
		notification.MarketStructure = watchlist.Direction
	}

	// Add algorithm info from confirmation
	if confirmation != nil {
		notification.Algorithm = confirmation.Type
	}

	// Add POI zone info if available (from watchlist Zone)
	if watchlist.Zone.Low > 0 || watchlist.Zone.High > 0 {
		notification.POIZoneLow = watchlist.Zone.Low
		notification.POIZoneHigh = watchlist.Zone.High
	}

	// Add liquidity target if available
	if watchlist.LiquidityTargets != nil {
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			if len(watchlist.LiquidityTargets.BuySideLiquidity) > 0 {
				notification.LiquidityTarget = watchlist.LiquidityTargets.BuySideLiquidity[0].Price
				notification.LiquidityTargetType = watchlist.LiquidityTargets.BuySideLiquidity[0].Type
			}
		} else {
			if len(watchlist.LiquidityTargets.SellSideLiquidity) > 0 {
				notification.LiquidityTarget = watchlist.LiquidityTargets.SellSideLiquidity[0].Price
				notification.LiquidityTargetType = watchlist.LiquidityTargets.SellSideLiquidity[0].Type
			}
		}
	}

	// Send notification in background to not block execution
	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		if err := s.notificationService.NotifyTradeExecution(notifyCtx, notification); err != nil {
			log.Warn().Err(err).Str("symbol", symbol).Msg("⚠️ Failed to send trade notification")
		}
	}()
}

// Run executes the watcher service in a loop with the specified interval.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if !s.config.Enabled {
		s.logger.Debug().Msg("Watcher service disabled")
		return nil
	}

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("🚀 Execution service started (running in loop)")

	// Run immediately on start
	s.runCycle(ctx)

	// Then run on each tick
	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Execution service shutting down...")
			return ctx.Err()
		case <-ticker.C:
			s.runCycle(ctx)
		}
	}
}

// runCycle executes one cycle of the watcher service.
func (s *Service) runCycle(ctx context.Context) {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the execution cycle
	tracer := otel.Tracer("execution-service")
	ctx, span := tracer.Start(ctx, "execution.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	s.logger.Info().Msg("🔍 Execution cycle starting...")

	// Check max open positions limit early to avoid unnecessary processing
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return
	}

	// Log account balance/equity snapshot once per cycle (helps verify exchange integration).
	if details, err := s.api.GetCrossMarginDetails(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("Failed to fetch account balance (cross margin details)")
	} else if details != nil {
		s.logger.Info().
			Float64("total_account_equity", details.TotalAccountEquity).
			Float64("available_margin", details.AvailableBalanceCross).
			Msg("💰 Account balance")
	}

	// Get all symbols on watchlist
	watchlistSymbols, err := s.getWatchlistSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get watchlist symbols")
		span.RecordError(err)
		return
	}

	if len(watchlistSymbols) == 0 {
		s.logger.Info().Msg("No symbols on watchlist")
		span.SetAttributes(attribute.Int("symbols.count", 0))
		return
	}

	span.SetAttributes(attribute.Int("symbols.count", len(watchlistSymbols)))
	s.logger.Info().Int("symbols", len(watchlistSymbols)).Msg("Processing watchlist symbols")

	// Fetch open positions once per cycle (shared across workers).
	// This avoids N× API calls and matches how CoinDCX behaves.
	openPairs := map[string]struct{}{}
	if positions, err := s.api.GetOpenPositions(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("⚠️ Failed to fetch open positions for cycle; will not skip symbols by position")
	} else {
		for _, pos := range positions {
			if pos.Pair != "" && pos.ActivePos != 0 {
				openPairs[pos.Pair] = struct{}{}
			}
		}
		// Log open positions to help debug duplicate order issues
		if len(openPairs) > 0 {
			pairs := make([]string, 0, len(openPairs))
			for pair := range openPairs {
				pairs = append(pairs, pair)
			}
			s.logger.Info().
				Int("count", len(openPairs)).
				Strs("pairs", pairs).
				Msg("📋 Open positions found - will skip these symbols")
		}
	}

	// Process symbols using worker pool for controlled concurrency
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(watchlistSymbols))
	var wg sync.WaitGroup

	// Start workers
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sym := range jobs {
				s.processSymbol(ctx, sym, openPairs)
			}
		}()
	}

	// Send jobs
	for _, symbol := range watchlistSymbols {
		jobs <- symbol
	}
	close(jobs)

	// Wait for all workers to finish
	wg.Wait()

	cycleTime := time.Since(startTime)
	span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))

	s.logger.Info().Msg("✅ Execution cycle complete")
	s.logCycleComplete(cycleID, cycleTime, len(watchlistSymbols))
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

// Close closes the service resources.
func (s *Service) Close() error {
	return s.redis.Close()
}
