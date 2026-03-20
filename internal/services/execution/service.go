// Package execution implements the Execution Service.
// It monitors symbols from the watchlist and places market orders on LTF confirmation.
package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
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

	// LTF settings for CHOCH detection
	LTFTimeframe string
	LTFCandles   int // Number of candles to fetch for CHOCH detection

	// CHOCH detection settings
	CHOCHSwingLookback int // Swing lookback for BOS validation
	CHOCHMaxAgeCandles int // Max age of CHOCH to be valid

	// Order execution
	OrderType            string
	TradeAmountUSDT      float64
	TradeAmountPercent   float64
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

	// SL/TP
	SLBufferPercent             float64
	UseWatchlistTP              bool
	DefaultTPRiskRewardMultiple float64

	// Risk management
	Leverage           int
	MinRiskRewardRatio float64
	MaxSLDistancePct   float64
	MinSLDistancePct   float64
	MaxTPDistancePct   float64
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
		LTFTimeframe:                watcher.LTFTimeframe,
		LTFCandles:                  watcher.LTFCandles,
		CHOCHSwingLookback:          watcher.CHOCHSwingLookback,
		CHOCHMaxAgeCandles:          watcher.CHOCHMaxAgeCandles,
		OrderType:                   watcher.OrderType,
		TradeAmountUSDT:             watcher.TradeAmountUSDT,
		TradeAmountPercent:          watcher.TradeAmountPercent,
		TradeCooldownEnabled:        watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:        watcher.TradeCooldownMinutes,
		SLBufferPercent:             watcher.SLBufferPercent,
		UseWatchlistTP:              watcher.UseWatchlistTP,
		DefaultTPRiskRewardMultiple: watcher.DefaultTPRiskRewardMultiple,
		Leverage:                    cfg.RiskManagement.Leverage,
		MinRiskRewardRatio:          cfg.RiskManagement.MinRiskRewardRatio,
		MaxSLDistancePct:            cfg.RiskManagement.MaxSLDistancePct,
		MinSLDistancePct:            cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:            cfg.RiskManagement.MaxTPDistancePct,
		TradingFeePercent:           cfg.RiskManagement.TradingFeePercent,
		MaxWorkers:                  watcher.MaxWorkers,
	}

	// Set defaults
	if execCfg.LTFTimeframe == "" {
		execCfg.LTFTimeframe = "5m"
	}
	if execCfg.LTFCandles == 0 {
		execCfg.LTFCandles = 100
	}
	if execCfg.CHOCHSwingLookback == 0 {
		execCfg.CHOCHSwingLookback = 3
	}
	if execCfg.CHOCHMaxAgeCandles == 0 {
		execCfg.CHOCHMaxAgeCandles = 50
	}
	if execCfg.DefaultTPRiskRewardMultiple == 0 {
		execCfg.DefaultTPRiskRewardMultiple = 3.0
	}
	if execCfg.MaxWorkers == 0 {
		execCfg.MaxWorkers = 100 // Default worker pool size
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

// Run executes the watcher service in a loop with the specified interval.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if !s.config.Enabled {
		s.logger.Debug().Msg("Watcher service disabled")
		return nil
	}

	if intervalSeconds <= 0 {
		intervalSeconds = 60 // Default to 1 minute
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
				s.processSymbol(ctx, sym)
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

// calculateTradeAmount determines the USDT amount to trade.
// If trade_amount_usdt > 0, uses fixed amount. Otherwise uses percentage of available balance.
func (s *Service) calculateTradeAmount(ctx context.Context, log *logger.Logger) (float64, error) {
	// If fixed USDT amount is set, use it directly
	if s.config.TradeAmountUSDT > 0 {
		log.Info().
			Float64("trade_amount_usdt", s.config.TradeAmountUSDT).
			Msg("💰 Using fixed trade amount")
		return s.config.TradeAmountUSDT, nil
	}

	// Otherwise use percentage of available balance
	if s.config.TradeAmountPercent <= 0 {
		return 0, fmt.Errorf("trade_amount_percent must be > 0 when trade_amount_usdt is not set")
	}

	availableBalance, err := s.api.GetAvailableBalance(ctx)
	if err != nil {
		return 0, fmt.Errorf("get available balance: %w", err)
	}

	tradeAmount := availableBalance * (s.config.TradeAmountPercent / 100.0)

	log.Info().
		Float64("available_balance", availableBalance).
		Float64("trade_percent", s.config.TradeAmountPercent).
		Float64("trade_amount", tradeAmount).
		Msg("💰 Calculated trade amount from balance percentage")

	return tradeAmount, nil
}

// getLTFCandlesCount returns the number of LTF candles to fetch for CHOCH detection.
func (s *Service) getLTFCandlesCount() int {
	if s.config.LTFCandles > 0 {
		return s.config.LTFCandles
	}
	return 100 // Default for CHOCH detection
}

// parseTimeframeDuration converts a timeframe string (e.g., "5m", "1h") to a time.Duration.
func (s *Service) parseTimeframeDuration(tf string) time.Duration {
	if len(tf) < 2 {
		return 5 * time.Minute // Default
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
		return 5 * time.Minute
	}
}

// processSymbol processes a single symbol from the watchlist.
// Entry logic: Wait for CHOCH on LTF in the direction of HTF, then enter.
func (s *Service) processSymbol(ctx context.Context, symbol string) {
	log := s.logger.WithSymbol(symbol)

	// Get watchlist data
	watchlistData, err := s.getWatchlist(ctx, symbol)
	if err != nil || watchlistData == nil {
		log.Debug().Msg("No watchlist data found")
		return
	}

	// Check trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		active, err := s.isTradeCooldownActive(ctx, symbol)
		if err != nil {
			log.Warn().Err(err).Msg("Failed to check trade cooldown")
		} else if active {
			log.Debug().Msg("Trade cooldown active, skipping")
			return
		}
	}

	// Get the CHOCH break candle timestamp from watchlist
	// This is the candle that led to the CHOCH in the watchlist service
	if watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		log.Debug().Msg("No CHOCH data in watchlist, skipping")
		return
	}

	// Parse the POI zone START timestamp - this is where the extreme swing (B1) is located
	// StartTimestamp = the swing/extreme candle (B1), EndTimestamp = the break candle
	poiStartTimestamp, err := time.Parse(time.RFC3339, watchlistData.CHOCH.POIZone.StartTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", watchlistData.CHOCH.POIZone.StartTimestamp).Msg("Failed to parse POI start timestamp")
		return
	}

	// Calculate how many candles we need to fetch to cover from POI start to now
	// Parse timeframe to get candle duration
	timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
	timeSinceStart := time.Since(poiStartTimestamp)
	candlesNeeded := int(timeSinceStart/timeframeDuration) + 10 // Add buffer

	// Use the larger of configured candles or calculated candles needed
	candlesToFetch := s.getLTFCandlesCount()
	if candlesNeeded > candlesToFetch {
		candlesToFetch = candlesNeeded
	}
	// Cap at reasonable maximum
	if candlesToFetch > 1000 {
		candlesToFetch = 1000
	}

	log.Debug().
		Time("poi_start_time", poiStartTimestamp).
		Int64("poi_start_timestamp", poiStartTimestamp.Unix()).
		Int("candles_to_fetch", candlesToFetch).
		Msg("Starting execution CHOCH detection from watchlist POI start (B1 location)")

	// Fetch LTF candles for CHOCH detection
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}

	if len(candles) < 10 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles for CHOCH detection")
		return
	}

	// Determine HTF direction from watchlist
	htfDirection := watchlistData.Direction

	// Detect CHOCH on LTF starting from the watchlist POI start candle
	// The POI start is the extreme swing - that candle becomes B1
	chochResult := s.detectLTFCHOCHFromTimestamp(candles, htfDirection, poiStartTimestamp.Unix(), symbol, log)

	// Save execution data to Redis for frontend display (always save, even if no CHOCH)
	s.saveLTFCHOCHToRedis(ctx, symbol, htfDirection, chochResult, candles, log)

	if !chochResult.HasCHOCH {
		log.Debug().
			Str("htf_direction", htfDirection).
			Str("ltf_timeframe", s.config.LTFTimeframe).
			Msg("No LTF CHOCH detected in HTF direction")
		return
	}

	// Validate: Last BOS candle must have its range overlap with the watchlist POI zone
	// This ensures we're entering in the correct area
	if len(chochResult.BOSLevels) > 0 {
		lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]
		poiZone := watchlistData.CHOCH.POIZone

		// Get the last BOS candle to check its full range (high/low)
		// lastBOS.Index is relative to the sliced candles, we need to find it in our candles array
		var lastBOSCandle *models.Candle
		for i := range candles {
			if candles[i].Timestamp.Unix() == lastBOS.Timestamp {
				lastBOSCandle = &candles[i]
				break
			}
		}

		if lastBOSCandle != nil {
			// Check if the candle's range overlaps with POI zone
			// Overlap exists if: candle.Low <= poiZone.High AND candle.High >= poiZone.Low
			candleOverlapsPOI := lastBOSCandle.Low <= poiZone.High && lastBOSCandle.High >= poiZone.Low

			if !candleOverlapsPOI {
				log.Debug().
					Float64("candle_high", lastBOSCandle.High).
					Float64("candle_low", lastBOSCandle.Low).
					Float64("poi_low", poiZone.Low).
					Float64("poi_high", poiZone.High).
					Msg("Last BOS candle range not within POI zone, skipping entry")
				return
			}

			log.Debug().
				Float64("candle_high", lastBOSCandle.High).
				Float64("candle_low", lastBOSCandle.Low).
				Float64("poi_low", poiZone.Low).
				Float64("poi_high", poiZone.High).
				Msg("✅ Last BOS candle range overlaps POI zone")
		}
	}

	log.Info().
		Str("htf_direction", htfDirection).
		Str("new_structure", chochResult.NewStructure).
		Float64("break_price", chochResult.BreakPrice).
		Int("break_candle_idx", chochResult.BreakCandleIdx).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("🔄 LTF CHOCH detected in HTF direction!")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss
	var tradeSide string
	var stopLoss float64

	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
		// For long, SL below the protected swing (the low that was broken for CHOCH)
		stopLoss = chochResult.ProtectedSwing
	} else {
		tradeSide = models.TradeSideShort
		// For short, SL above the protected swing (the high that was broken for CHOCH)
		stopLoss = chochResult.ProtectedSwing
	}

	// Create confirmation result for trade execution
	breakCandle := &candles[chochResult.BreakCandleIdx]
	confirmation := &models.ConfirmationResult{
		Type:      "ltf_choch",
		CandleIdx: chochResult.BreakCandleIdx,
		Candle:    breakCandle,
		StopLoss:  stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("✅ LTF CHOCH ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// detectLTFCHOCHFromTimestamp detects CHOCH on LTF candles starting from a specific timestamp.
// This is used to start CHOCH detection from the watchlist POI start candle (the extreme swing = B1).
// From that candle, it finds the extreme (lowest for bearish, highest for bullish) as B1.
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
	swingLookback := s.config.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 3
	}
	maxAge := s.config.CHOCHMaxAgeCandles
	if maxAge <= 0 {
		maxAge = 50
	}
	cfg := models.PatternConfig{
		CHOCHAnalysisCandles: len(slicedCandles),
		CHOCHSwingLookback:   swingLookback,
		CHOCHMaxAgeCandles:   maxAge,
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
	return core.DetectCHOCHRawWithHTFSwing(slicedCandles, chochDirection, cfg, symbol, 0, firstCandleTimestamp)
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

	cacheData := models.LTFCHOCHCacheData{
		Symbol:          symbol,
		HTFDirection:    htfDirection,
		CHOCHDirection:  chochDirection,
		HasCHOCH:        result.HasCHOCH,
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
	}

	key := s.redis.BuildKey("execution", symbol)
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
	// Apply SL buffer
	sl := confirmation.StopLoss
	if s.config.SLBufferPercent > 0 {
		buffer := sl * s.config.SLBufferPercent
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			sl = sl + buffer // For short, SL is above entry, add buffer
		} else {
			sl = sl - buffer // For long, SL is below entry, subtract buffer
		}
	}

	// Calculate TP from watchlist liquidity targets
	var tp float64
	var tpSource string
	minRR := s.config.MinRiskRewardRatio
	slDistance := math.Abs(entry - sl)

	// Try to get TP from watchlist liquidity targets
	if s.config.UseWatchlistTP && watchlist.LiquidityTargets != nil {
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			// For short: find nearest buy-side liquidity that meets min R:R
			for _, target := range watchlist.LiquidityTargets.BuySideLiquidity {
				if target.Price >= entry {
					continue // Must be below entry for short TP
				}
				tpDistance := entry - target.Price
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					break
				}
			}
		} else {
			// For long: find nearest sell-side liquidity that meets min R:R
			for _, target := range watchlist.LiquidityTargets.SellSideLiquidity {
				if target.Price <= entry {
					continue // Must be above entry for long TP
				}
				tpDistance := target.Price - entry
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					break
				}
			}
		}
	}

	// Fallback TP calculation
	if tp == 0 {
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			tp = entry - (slDistance * s.config.DefaultTPRiskRewardMultiple)
		} else {
			tp = entry + (slDistance * s.config.DefaultTPRiskRewardMultiple)
		}
		tpSource = fmt.Sprintf("fallback_%.0fx", s.config.DefaultTPRiskRewardMultiple)
	}

	// Calculate risk metrics
	tpDistance := math.Abs(tp - entry)
	slDistancePct := (slDistance / entry) * 100
	riskReward := tpDistance / slDistance

	// Validate trade
	if slDistancePct > s.config.MaxSLDistancePct {
		log.Info().
			Float64("sl_dist_pct", slDistancePct).
			Float64("max_sl_dist_pct", s.config.MaxSLDistancePct).
			Msg("❌ Trade rejected: SL too far")
		return
	}

	if slDistancePct < s.config.MinSLDistancePct {
		log.Info().
			Float64("sl_dist_pct", slDistancePct).
			Float64("min_sl_dist_pct", s.config.MinSLDistancePct).
			Msg("❌ Trade rejected: SL too tight")
		return
	}

	if riskReward < s.config.MinRiskRewardRatio {
		log.Info().
			Float64("rr", riskReward).
			Float64("min_rr", s.config.MinRiskRewardRatio).
			Msg("❌ Trade rejected: R:R too low")
		return
	}

	// Validate TP/SL positions
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		if tp >= entry {
			log.Error().Float64("entry", entry).Float64("tp", tp).Msg("❌ Trade rejected: TP must be below entry for short")
			return
		}
		if sl <= entry {
			log.Error().Float64("entry", entry).Float64("sl", sl).Msg("❌ Trade rejected: SL must be above entry for short")
			return
		}
	} else {
		if tp <= entry {
			log.Error().Float64("entry", entry).Float64("tp", tp).Msg("❌ Trade rejected: TP must be above entry for long")
			return
		}
		if sl >= entry {
			log.Error().Float64("entry", entry).Float64("sl", sl).Msg("❌ Trade rejected: SL must be below entry for long")
			return
		}
	}

	// Calculate trade amount
	tradeAmountUSDT, err := s.calculateTradeAmount(ctx, log)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to calculate trade amount")
		return
	}

	// Calculate quantity
	quantity := tradeAmountUSDT / entry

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

	// Check if execution is enabled
	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", direction).
			Float64("entry", entry).
			Float64("sl", sl).
			Float64("tp", tp).
			Msg("🔄 DRY RUN: Would place market order")
		return
	}

	// Convert direction to side for API
	side := "buy"
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		side = "sell"
	}

	// Execute order (pass symbol, not pair - PlaceOrder converts internally)
	// For market orders, price is 0
	price := 0.0
	if s.config.OrderType != "market" {
		price = entry
	}
	orderResp, err := s.api.PlaceOrder(ctx, symbol, price, side, s.config.OrderType, quantity, sl, tp, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to place order")
		return
	}

	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()
	log.Info().
		Str("order_id", orderID).
		Str("pair", pair).
		Str("side", direction).
		Float64("quantity", quantity).
		Msg("✅ ORDER PLACED SUCCESSFULLY")

	// Save trade to Redis
	s.saveTradeToRedis(ctx, pair, symbol, orderID, direction, entry, sl, tp, slDistancePct, quantity, "ltf_choch", confirmation.Type, log)

	// Set trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		_ = s.setTradeCooldown(ctx, symbol, ttl)
	}
}

// Redis helper functions

func (s *Service) getWatchlistSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("watchlist", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("watchlist") + ":"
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
	key := s.redis.BuildKey("watchlist", symbol)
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
	key := s.redis.BuildKey("watcher_cooldown", symbol)
	return s.redis.Exists(ctx, key)
}

func (s *Service) setTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	key := s.redis.BuildKey("watcher_cooldown", symbol)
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
	key := s.redis.BuildKey("trade", pair)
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
