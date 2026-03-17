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

	// LTF settings
	LTFTimeframe string
	LTFCandles   int // Number of candles to fetch for confirmation

	// Confirmation methods
	EngulfingEnabled      bool
	EngulfingMinBodyRatio float64
	EngulfingMaxWickRatio float64

	// Classic Candlestick Patterns
	MorningStarEnabled        bool
	EveningStarEnabled        bool
	StarBodyRatio             float64
	TweezerTopEnabled         bool
	TweezerBottomEnabled      bool
	TweezerTolerancePct       float64
	ThreeWhiteSoldiersEnabled bool
	ThreeBlackCrowsEnabled    bool
	ThreeConsecutiveMinBody   float64
	ThreeConsecutiveMaxWick   float64

	// Strong Rejection - Single candle enters zone but closes strongly in favorable direction
	StrongRejectionEnabled      bool
	StrongRejectionMinBodyRatio float64

	// OTE Wick Rejection - Candle wick touches OTE zone but closes outside it
	OTEWickRejectionEnabled      bool
	OTEWickRejectionMinBodyRatio float64

	// Zone touch
	RequireZoneEntry         bool
	RequireConfirmation      bool
	DirectEntryWithoutChecks bool

	// Order execution
	OrderType            string
	TradeAmountUSDT      float64
	TradeAmountPercent   float64
	TradeCooldownEnabled bool
	TradeCooldownMinutes int
	MaxOpenPositions     int

	// SL/TP
	SLType                      string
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
	candlestickDetector  *core.CandlestickDetector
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
		Enabled:                      watcher.Enabled,
		ExecutionEnabled:             watcher.ExecutionEnabled,
		LTFTimeframe:                 watcher.LTFTimeframe,
		LTFCandles:                   watcher.LTFCandles,
		EngulfingEnabled:             watcher.EngulfingEnabled,
		EngulfingMinBodyRatio:        watcher.EngulfingMinBodyRatio,
		EngulfingMaxWickRatio:        watcher.EngulfingMaxWickRatio,
		MorningStarEnabled:           watcher.MorningStarEnabled,
		EveningStarEnabled:           watcher.EveningStarEnabled,
		StarBodyRatio:                watcher.StarBodyRatio,
		TweezerTopEnabled:            watcher.TweezerTopEnabled,
		TweezerBottomEnabled:         watcher.TweezerBottomEnabled,
		TweezerTolerancePct:          watcher.TweezerTolerancePct,
		ThreeWhiteSoldiersEnabled:    watcher.ThreeWhiteSoldiersEnabled,
		ThreeBlackCrowsEnabled:       watcher.ThreeBlackCrowsEnabled,
		ThreeConsecutiveMinBody:      watcher.ThreeConsecutiveMinBody,
		ThreeConsecutiveMaxWick:      watcher.ThreeConsecutiveMaxWick,
		StrongRejectionEnabled:       watcher.StrongRejectionEnabled,
		StrongRejectionMinBodyRatio:  watcher.StrongRejectionMinBodyRatio,
		OTEWickRejectionEnabled:      watcher.OTEWickRejectionEnabled,
		OTEWickRejectionMinBodyRatio: watcher.OTEWickRejectionMinBodyRatio,
		RequireZoneEntry:             watcher.RequireZoneEntry,
		RequireConfirmation:          watcher.RequireConfirmation,
		DirectEntryWithoutChecks:     watcher.DirectEntryWithoutChecks,
		OrderType:                    watcher.OrderType,
		TradeAmountUSDT:              watcher.TradeAmountUSDT,
		TradeAmountPercent:           watcher.TradeAmountPercent,
		TradeCooldownEnabled:         watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:         watcher.TradeCooldownMinutes,
		MaxOpenPositions:             watcher.MaxOpenPositions,
		SLType:                       watcher.SLType,
		SLBufferPercent:              watcher.SLBufferPercent,
		UseWatchlistTP:               watcher.UseWatchlistTP,
		DefaultTPRiskRewardMultiple:  watcher.DefaultTPRiskRewardMultiple,
		Leverage:                     cfg.RiskManagement.Leverage,
		MinRiskRewardRatio:           cfg.RiskManagement.MinRiskRewardRatio,
		MaxSLDistancePct:             cfg.RiskManagement.MaxSLDistancePct,
		MinSLDistancePct:             cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:             cfg.RiskManagement.MaxTPDistancePct,
		TradingFeePercent:            cfg.RiskManagement.TradingFeePercent,
		MaxWorkers:                   watcher.MaxWorkers,
	}

	// Set defaults
	if execCfg.LTFTimeframe == "" {
		execCfg.LTFTimeframe = "1m"
	}
	if execCfg.EngulfingMinBodyRatio == 0 {
		execCfg.EngulfingMinBodyRatio = 1.2
	}
	if execCfg.EngulfingMaxWickRatio == 0 {
		execCfg.EngulfingMaxWickRatio = 0.3 // Default 30% max wick
	}
	if execCfg.DefaultTPRiskRewardMultiple == 0 {
		execCfg.DefaultTPRiskRewardMultiple = 3.0
	}
	if execCfg.MaxWorkers == 0 {
		execCfg.MaxWorkers = 100 // Default worker pool size
	}

	// Create candlestick pattern detector
	candlestickDetector := core.NewCandlestickDetector(models.CandlestickConfig{
		EngulfingMinBodyRatio:   execCfg.EngulfingMinBodyRatio,
		EngulfingMaxWickRatio:   execCfg.EngulfingMaxWickRatio,
		StarBodyRatio:           execCfg.StarBodyRatio,
		ThreeConsecutiveMinBody: execCfg.ThreeConsecutiveMinBody,
		TweezerTolerancePct:     execCfg.TweezerTolerancePct,
		ThreeConsecutiveMaxWick: execCfg.ThreeConsecutiveMaxWick,
	})

	// Create position limit checker
	positionLimitChecker := common.NewPositionLimitChecker(api, execCfg.MaxOpenPositions, log)

	return &Service{
		config:               execCfg,
		exchangeName:         exchangeName,
		redis:                redis,
		api:                  api,
		logger:               log,
		candlestickDetector:  candlestickDetector,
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

// getLTFCandlesCount returns the number of LTF candles to fetch for confirmation.
// Only need the last few candles to check for confirmation patterns (engulfing, rejection, etc.)
func (s *Service) getLTFCandlesCount() int {
	if s.config.LTFCandles > 0 {
		return s.config.LTFCandles
	}
	return 5 // Default fallback
}

// processSymbol processes a single symbol from the watchlist.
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

	// Direct entry without any checks - enter immediately when symbol is in watchlist
	if s.config.DirectEntryWithoutChecks {
		log.Info().
			Str("direction", watchlistData.Direction).
			Msg("⚡ DIRECT ENTRY MODE - entering immediately without zone/confirmation checks")
		s.executeDirectEntry(ctx, symbol, watchlistData, log)
		return
	}

	// Fetch only last 5 LTF candles for confirmation pattern detection
	candlesToFetch := s.getLTFCandlesCount()

	// Fetch LTF candles for confirmation
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}

	if len(candles) < 3 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles")
		return
	}

	// Get real-time current price from ticker API
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Find entry zone that was touched/penetrated by any of the LTF candles
	// This checks if any candle in the lookback period touched the zone
	entryZone := s.findZoneTouchedByCandles(watchlistData, candles, log)
	if entryZone == nil {
		// Build zone ranges string for logging (show refined zones for FVGs)
		var zoneRanges []string
		for _, fvg := range watchlistData.FVGs {
			zoneRanges = append(zoneRanges, fmt.Sprintf("FVG:%.4f-%.4f(refined:%.4f-%.4f)", fvg.GapBottom, fvg.GapTop, fvg.RefinedBottom, fvg.RefinedTop))
		}
		for _, ob := range watchlistData.OrderBlocks {
			zoneRanges = append(zoneRanges, fmt.Sprintf("OB:%.4f-%.4f", ob.Low, ob.High))
		}
		if watchlistData.CHOCH != nil && watchlistData.CHOCH.POIZone != nil {
			poi := watchlistData.CHOCH.POIZone
			zoneRanges = append(zoneRanges, fmt.Sprintf("POI:%.4f-%.4f(%s)", poi.Low, poi.High, poi.Algorithm))
		}
		log.Debug().
			Float64("price", currentPrice).
			Int("fvg_count", len(watchlistData.FVGs)).
			Int("ob_count", len(watchlistData.OrderBlocks)).
			Bool("has_poi", watchlistData.CHOCH != nil && watchlistData.CHOCH.POIZone != nil).
			Strs("zones", zoneRanges).
			Msg("No candle touched any entry zone")
		return
	}

	// Check if the touch candle's range overlaps with the zone
	// The candle already touched the zone (verified by findZoneTouchedByCandles),
	// now verify the candle range is within/overlapping the zone
	touchCandle := candles[entryZone.TouchCandleIdx]
	candleInZone := touchCandle.High >= entryZone.Low && touchCandle.Low <= entryZone.High

	if !candleInZone {
		log.Debug().
			Float64("candle_high", touchCandle.High).
			Float64("candle_low", touchCandle.Low).
			Float64("zone_low", entryZone.Low).
			Float64("zone_high", entryZone.High).
			Str("zone_type", entryZone.Type).
			Msg("Candle range not within zone - skipping entry")
		return
	}

	log.Info().
		Float64("candle_high", touchCandle.High).
		Float64("candle_low", touchCandle.Low).
		Float64("candle_close", touchCandle.Close).
		Float64("zone_low", entryZone.Low).
		Float64("zone_high", entryZone.High).
		Str("zone_type", entryZone.Type).
		Str("direction", watchlistData.Direction).
		Msg("🎯 Candle within zone - proceeding with entry")

	var confirmation *models.ConfirmationResult

	if s.config.RequireConfirmation {
		// Check for confirmation patterns using the entry zone boundaries
		confirmation = s.checkConfirmation(candles, watchlistData.Direction, entryZone.Low, entryZone.High, symbol, log)
		if confirmation == nil {
			log.Debug().Msg("No confirmation pattern detected")
			return
		}

		log.Info().
			Str("confirmation_type", confirmation.Type).
			Int("candle_idx", confirmation.CandleIdx).
			Msg("✅ CONFIRMATION DETECTED")
	} else {
		// No confirmation required - but candle must be in our direction
		// For short: need a RED candle (close < open) that touched the zone
		// For long: need a GREEN candle (close > open) that touched the zone

		isBullishCandle := touchCandle.Close > touchCandle.Open
		isBearishCandle := touchCandle.Close < touchCandle.Open

		direction := watchlistData.Direction
		isLong := direction == models.DirectionBullish || direction == models.TradeSideLong
		isShort := direction == models.DirectionBearish || direction == models.TradeSideShort

		// Check candle color matches direction
		if isLong && !isBullishCandle {
			log.Debug().
				Float64("candle_open", touchCandle.Open).
				Float64("candle_close", touchCandle.Close).
				Str("direction", direction).
				Msg("Candle is not bullish (green) for long entry - skipping")
			return
		}
		if isShort && !isBearishCandle {
			log.Debug().
				Float64("candle_open", touchCandle.Open).
				Float64("candle_close", touchCandle.Close).
				Str("direction", direction).
				Msg("Candle is not bearish (red) for short entry - skipping")
			return
		}

		var stopLoss float64
		if isLong {
			stopLoss = entryZone.Low // For long, SL below zone
		} else {
			stopLoss = entryZone.High // For short, SL above zone
		}

		confirmation = &models.ConfirmationResult{
			Type:      "zone_touch",
			CandleIdx: entryZone.TouchCandleIdx,
			Candle:    &touchCandle,
			StopLoss:  stopLoss,
		}

		log.Info().
			Int("touch_candle_idx", entryZone.TouchCandleIdx).
			Float64("stop_loss", stopLoss).
			Float64("zone_low", entryZone.Low).
			Float64("zone_high", entryZone.High).
			Str("direction", watchlistData.Direction).
			Msg("✅ ZONE TOUCH ENTRY (no confirmation required)")
	}

	// Execute trade
	s.executeTrade(ctx, symbol, watchlistData, entryZone, currentPrice, confirmation, log)
}

// checkConfirmation checks for LTF confirmation patterns.
// Called after price has already been confirmed to be in/touched the zone.
// All patterns require zone touch and calculate SL from extreme of last 5 candles.
func (s *Service) checkConfirmation(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, symbol string, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 3 {
		log.Debug().Str("symbol", symbol).Int("candles", len(candles)).Msg("Insufficient candles for confirmation check")
		return nil
	}

	// Get the closed candles (exclude current forming candle)
	closedCandles := candles[:len(candles)-1]

	log.Debug().
		Str("symbol", symbol).
		Str("direction", direction).
		Float64("zone_low", zoneLow).
		Float64("zone_high", zoneHigh).
		Int("closed_candles", len(closedCandles)).
		Msg("Checking LTF confirmation patterns")

	// 1. Check for Engulfing pattern (first candle must touch zone)
	if s.config.EngulfingEnabled {
		engulfingResult := s.detectEngulfingWithZone(closedCandles, direction, zoneLow, zoneHigh, log)
		if engulfingResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "engulfing").Int("candle_idx", engulfingResult.CandleIdx).Float64("sl", engulfingResult.StopLoss).Msg("🔄 Engulfing pattern detected")
			return engulfingResult
		}
	}

	// 2. Check for Morning Star (bullish) - first candle must touch zone
	if s.config.MorningStarEnabled && (direction == models.TradeSideLong || direction == models.DirectionBullish) {
		morningStarResult := s.detectMorningStarWithZone(closedCandles, zoneLow, zoneHigh, log)
		if morningStarResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "morning_star").Int("candle_idx", morningStarResult.CandleIdx).Float64("sl", morningStarResult.StopLoss).Msg("🔄 Morning Star pattern detected")
			return morningStarResult
		}
	}

	// 3. Check for Evening Star (bearish) - first candle must touch zone
	if s.config.EveningStarEnabled && (direction == models.TradeSideShort || direction == models.DirectionBearish) {
		eveningStarResult := s.detectEveningStarWithZone(closedCandles, zoneLow, zoneHigh, log)
		if eveningStarResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "evening_star").Int("candle_idx", eveningStarResult.CandleIdx).Float64("sl", eveningStarResult.StopLoss).Msg("🔄 Evening Star pattern detected")
			return eveningStarResult
		}
	}

	// 4. Check for Tweezer Bottom (bullish) - wicks must reject from inside zone
	if s.config.TweezerBottomEnabled && (direction == models.TradeSideLong || direction == models.DirectionBullish) {
		tweezerBottomResult := s.detectTweezerBottomWithZone(closedCandles, zoneLow, zoneHigh, log)
		if tweezerBottomResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "tweezer_bottom").Int("candle_idx", tweezerBottomResult.CandleIdx).Float64("sl", tweezerBottomResult.StopLoss).Msg("🔄 Tweezer Bottom pattern detected")
			return tweezerBottomResult
		}
	}

	// 5. Check for Tweezer Top (bearish) - wicks must reject from inside zone
	if s.config.TweezerTopEnabled && (direction == models.TradeSideShort || direction == models.DirectionBearish) {
		tweezerTopResult := s.detectTweezerTopWithZone(closedCandles, zoneLow, zoneHigh, log)
		if tweezerTopResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "tweezer_top").Int("candle_idx", tweezerTopResult.CandleIdx).Float64("sl", tweezerTopResult.StopLoss).Msg("🔄 Tweezer Top pattern detected")
			return tweezerTopResult
		}
	}

	// 6. Check for Three White Soldiers (bullish) - first candle must originate from zone
	if s.config.ThreeWhiteSoldiersEnabled && (direction == models.TradeSideLong || direction == models.DirectionBullish) {
		threeWhiteSoldiersResult := s.detectThreeWhiteSoldiersWithZone(closedCandles, zoneLow, zoneHigh, log)
		if threeWhiteSoldiersResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "three_white_soldiers").Int("candle_idx", threeWhiteSoldiersResult.CandleIdx).Float64("sl", threeWhiteSoldiersResult.StopLoss).Msg("🔄 Three White Soldiers pattern detected")
			return threeWhiteSoldiersResult
		}
	}

	// 7. Check for Three Black Crows (bearish) - first candle must originate from zone
	if s.config.ThreeBlackCrowsEnabled && (direction == models.TradeSideShort || direction == models.DirectionBearish) {
		threeBlackCrowsResult := s.detectThreeBlackCrowsWithZone(closedCandles, zoneLow, zoneHigh, log)
		if threeBlackCrowsResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "three_black_crows").Int("candle_idx", threeBlackCrowsResult.CandleIdx).Float64("sl", threeBlackCrowsResult.StopLoss).Msg("🔄 Three Black Crows pattern detected")
			return threeBlackCrowsResult
		}
	}

	// 8. Check for Strong Rejection - single candle enters zone but closes strongly in favorable direction
	if s.config.StrongRejectionEnabled {
		strongRejectionResult := s.detectStrongRejectionWithZone(closedCandles, direction, zoneLow, zoneHigh, log)
		if strongRejectionResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "strong_rejection").Int("candle_idx", strongRejectionResult.CandleIdx).Float64("sl", strongRejectionResult.StopLoss).Msg("🔄 Strong Rejection pattern detected")
			return strongRejectionResult
		}
	}

	// 9. Check for OTE Wick Rejection - candle wick touches zone but closes outside it
	if s.config.OTEWickRejectionEnabled {
		oteWickResult := s.detectOTEWickRejection(closedCandles, direction, zoneLow, zoneHigh, log)
		if oteWickResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "ote_wick_rejection").Int("candle_idx", oteWickResult.CandleIdx).Float64("sl", oteWickResult.StopLoss).Msg("🔄 OTE Wick Rejection pattern detected")
			return oteWickResult
		}
	}

	return nil
}

// detectEngulfingWithZone detects engulfing pattern where the first candle (engulfed) must touch the zone.
// For bearish: first candle (green) must have range touching zone (high >= zone_low)
// For bullish: first candle (red) must have range touching zone (low <= zone_high)
func (s *Service) detectEngulfingWithZone(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 3 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 1; i-- {
		current := &candles[i]
		previous := &candles[i-1]

		// Check zone touch requirement for the first candle (previous)
		var firstCandleTouchesZone bool
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			// For bearish engulfing: first candle (green) must touch zone from below
			firstCandleTouchesZone = previous.High >= zoneLow && previous.Low <= zoneHigh
		} else {
			// For bullish engulfing: first candle (red) must touch zone from above
			firstCandleTouchesZone = previous.Low <= zoneHigh && previous.High >= zoneLow
		}

		if !firstCandleTouchesZone {
			continue
		}

		result := s.candlestickDetector.CheckEngulfingPair(current, previous, direction, i)
		if result != nil {
			// Calculate SL from extreme of all closed candles (not just up to pattern index)
			result.StopLoss = core.CalculateSLFromCandles(candles, len(candles)-1, direction, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("current_open", current.Open).
				Float64("current_close", current.Close).
				Float64("prev_open", previous.Open).
				Float64("prev_close", previous.Close).
				Float64("stop_loss", result.StopLoss).
				Msg("Engulfing pattern found with zone touch")
			return result
		}
	}

	log.Debug().Int("pairs_checked", len(candles)-1).Msg("No engulfing pattern found with zone touch")
	return nil
}

// detectMorningStarWithZone detects Morning Star pattern where first candle must touch zone.
// Morning Star: Large bearish -> Small body (doji) -> Large bullish (bullish reversal)
func (s *Service) detectMorningStarWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 4 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 2; i-- {
		first := &candles[i-2]
		star := &candles[i-1]
		third := &candles[i]

		// First candle must touch zone (low <= zone_high for bullish setup)
		if first.Low > zoneHigh || first.High < zoneLow {
			continue
		}

		if s.candlestickDetector.IsMorningStar(first, star, third) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideLong, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_low", first.Low).
				Float64("zone_high", zoneHigh).
				Float64("stop_loss", sl).
				Msg("Morning Star pattern found with zone touch")
			return &models.ConfirmationResult{
				Type:      "morning_star",
				CandleIdx: i,
				Candle:    third,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Morning Star pattern found with zone touch")
	return nil
}

// detectEveningStarWithZone detects Evening Star pattern where first candle must touch zone.
// Evening Star: Large bullish -> Small body (doji) -> Large bearish (bearish reversal)
func (s *Service) detectEveningStarWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 4 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 2; i-- {
		first := &candles[i-2]
		star := &candles[i-1]
		third := &candles[i]

		// First candle must touch zone (high >= zone_low for bearish setup)
		if first.High < zoneLow || first.Low > zoneHigh {
			continue
		}

		if s.candlestickDetector.IsEveningStar(first, star, third) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideShort, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_high", first.High).
				Float64("zone_low", zoneLow).
				Float64("stop_loss", sl).
				Msg("Evening Star pattern found with zone touch")
			return &models.ConfirmationResult{
				Type:      "evening_star",
				CandleIdx: i,
				Candle:    third,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Evening Star pattern found with zone touch")
	return nil
}

// detectTweezerBottomWithZone detects Tweezer Bottom where wicks reject from inside zone.
// Both candle lows must be inside the zone.
func (s *Service) detectTweezerBottomWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 3 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 1; i-- {
		first := &candles[i-1]
		second := &candles[i]

		// Both lows must be inside the zone (rejection from zone)
		firstLowInZone := first.Low >= zoneLow && first.Low <= zoneHigh
		secondLowInZone := second.Low >= zoneLow && second.Low <= zoneHigh

		if !firstLowInZone || !secondLowInZone {
			continue
		}

		if s.candlestickDetector.IsTweezerBottom(first, second) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideLong, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_low", first.Low).
				Float64("second_low", second.Low).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Float64("stop_loss", sl).
				Msg("Tweezer Bottom pattern found with zone rejection")
			return &models.ConfirmationResult{
				Type:      "tweezer_bottom",
				CandleIdx: i,
				Candle:    second,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Tweezer Bottom pattern found with zone rejection")
	return nil
}

// detectTweezerTopWithZone detects Tweezer Top where wicks reject from inside zone.
// Both candle highs must be inside the zone.
func (s *Service) detectTweezerTopWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 3 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 1; i-- {
		first := &candles[i-1]
		second := &candles[i]

		// Both highs must be inside the zone (rejection from zone)
		firstHighInZone := first.High >= zoneLow && first.High <= zoneHigh
		secondHighInZone := second.High >= zoneLow && second.High <= zoneHigh

		if !firstHighInZone || !secondHighInZone {
			continue
		}

		if s.candlestickDetector.IsTweezerTop(first, second) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideShort, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_high", first.High).
				Float64("second_high", second.High).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Float64("stop_loss", sl).
				Msg("Tweezer Top pattern found with zone rejection")
			return &models.ConfirmationResult{
				Type:      "tweezer_top",
				CandleIdx: i,
				Candle:    second,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Tweezer Top pattern found with zone rejection")
	return nil
}

// detectThreeWhiteSoldiersWithZone detects Three White Soldiers where first candle originates from zone.
func (s *Service) detectThreeWhiteSoldiersWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 4 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 2; i-- {
		first := &candles[i-2]
		second := &candles[i-1]
		third := &candles[i]

		// First candle must originate from zone (low touches zone)
		if first.Low > zoneHigh || first.High < zoneLow {
			continue
		}

		if s.candlestickDetector.IsThreeWhiteSoldiers(first, second, third) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideLong, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_low", first.Low).
				Float64("zone_high", zoneHigh).
				Float64("stop_loss", sl).
				Msg("Three White Soldiers pattern found with zone origin")
			return &models.ConfirmationResult{
				Type:      "three_white_soldiers",
				CandleIdx: i,
				Candle:    third,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Three White Soldiers pattern found with zone origin")
	return nil
}

// detectThreeBlackCrowsWithZone detects Three Black Crows where first candle originates from zone.
func (s *Service) detectThreeBlackCrowsWithZone(candles models.CandleSlice, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 4 {
		return nil
	}

	// Start from len-2 (last closed candle), skip len-1 (developing candle)
	for i := len(candles) - 2; i >= 2; i-- {
		first := &candles[i-2]
		second := &candles[i-1]
		third := &candles[i]

		// First candle must originate from zone (high touches zone)
		if first.High < zoneLow || first.Low > zoneHigh {
			continue
		}

		if s.candlestickDetector.IsThreeBlackCrows(first, second, third) {
			sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideShort, 5)
			log.Debug().
				Int("candle_idx", i).
				Float64("first_high", first.High).
				Float64("zone_low", zoneLow).
				Float64("stop_loss", sl).
				Msg("Three Black Crows pattern found with zone origin")
			return &models.ConfirmationResult{
				Type:      "three_black_crows",
				CandleIdx: i,
				Candle:    third,
				StopLoss:  sl,
			}
		}
	}

	log.Debug().Msg("No Three Black Crows pattern found with zone origin")
	return nil
}

// detectStrongRejectionWithZone detects a single candle that enters the zone but closes strongly
// in the favorable direction. The candle must have a body that is at least X% of the total range.
// For Long: Candle wick enters zone (low <= zone_high), closes bullish with strong body
// For Short: Candle wick enters zone (high >= zone_low), closes bearish with strong body
func (s *Service) detectStrongRejectionWithZone(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 2 {
		return nil
	}

	minBodyRatio := s.config.StrongRejectionMinBodyRatio
	if minBodyRatio <= 0 {
		minBodyRatio = 0.7 // Default 70%
	}

	// Check last few closed candles (skip developing candle at len-1)
	for i := len(candles) - 2; i >= 0 && i >= len(candles)-4; i-- {
		candle := &candles[i]

		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}

		body := candle.Close - candle.Open
		if body < 0 {
			body = -body
		}
		bodyRatio := body / candleRange

		isBullish := candle.Close > candle.Open
		isBearish := candle.Close < candle.Open

		if direction == models.TradeSideLong || direction == models.DirectionBullish {
			// For long: candle must enter zone from above (low touches/enters zone)
			// and close bullish with strong body
			candleEntersZone := candle.Low <= zoneHigh && candle.Low >= zoneLow

			if candleEntersZone && isBullish && bodyRatio >= minBodyRatio {
				sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideLong, 5)
				log.Debug().
					Int("candle_idx", i).
					Float64("candle_low", candle.Low).
					Float64("candle_close", candle.Close).
					Float64("zone_low", zoneLow).
					Float64("zone_high", zoneHigh).
					Float64("body_ratio", bodyRatio).
					Float64("stop_loss", sl).
					Msg("Strong Rejection (bullish) pattern found - candle entered zone and closed strongly up")
				return &models.ConfirmationResult{
					Type:      "strong_rejection",
					CandleIdx: i,
					Candle:    candle,
					StopLoss:  sl,
				}
			}
		} else {
			// For short: candle must enter zone from below (high touches/enters zone)
			// and close bearish with strong body
			candleEntersZone := candle.High >= zoneLow && candle.High <= zoneHigh

			if candleEntersZone && isBearish && bodyRatio >= minBodyRatio {
				sl := core.CalculateSLFromCandles(candles, len(candles)-1, models.TradeSideShort, 5)
				log.Debug().
					Int("candle_idx", i).
					Float64("candle_high", candle.High).
					Float64("candle_close", candle.Close).
					Float64("zone_low", zoneLow).
					Float64("zone_high", zoneHigh).
					Float64("body_ratio", bodyRatio).
					Float64("stop_loss", sl).
					Msg("Strong Rejection (bearish) pattern found - candle entered zone and closed strongly down")
				return &models.ConfirmationResult{
					Type:      "strong_rejection",
					CandleIdx: i,
					Candle:    candle,
					StopLoss:  sl,
				}
			}
		}
	}

	log.Debug().Msg("No Strong Rejection pattern found with zone entry")
	return nil
}

// detectOTEWickRejection detects a candle where the wick touches the OTE zone but closes outside it.
// This is a reversal entry pattern where:
// For Long: Candle wick (low) touches/penetrates zone, but close is ABOVE the zone
// For Short: Candle wick (high) touches/penetrates zone, but close is BELOW the zone
// Stop loss is placed beyond the rejection candle's extreme (high for short, low for long)
func (s *Service) detectOTEWickRejection(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 2 {
		return nil
	}

	minBodyRatio := s.config.OTEWickRejectionMinBodyRatio
	if minBodyRatio <= 0 {
		minBodyRatio = 0.5 // Default 50% body ratio
	}

	// Check last few closed candles (skip developing candle at len-1)
	for i := len(candles) - 2; i >= 0 && i >= len(candles)-4; i-- {
		candle := &candles[i]

		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}

		body := candle.Close - candle.Open
		if body < 0 {
			body = -body
		}
		bodyRatio := body / candleRange

		isBullish := candle.Close > candle.Open
		isBearish := candle.Close < candle.Open

		if direction == models.TradeSideLong || direction == models.DirectionBullish {
			// For long: wick (low) must touch/penetrate zone, close must be ABOVE zone
			wickTouchesZone := candle.Low <= zoneHigh
			closeOutsideZone := candle.Close > zoneHigh

			if wickTouchesZone && closeOutsideZone && isBullish && bodyRatio >= minBodyRatio {
				// Stop loss below the rejection candle's low
				sl := candle.Low
				log.Debug().
					Int("candle_idx", i).
					Float64("candle_low", candle.Low).
					Float64("candle_close", candle.Close).
					Float64("zone_low", zoneLow).
					Float64("zone_high", zoneHigh).
					Float64("body_ratio", bodyRatio).
					Float64("stop_loss", sl).
					Msg("OTE Wick Rejection (bullish) - wick touched zone, closed above")
				return &models.ConfirmationResult{
					Type:      "ote_wick_rejection",
					CandleIdx: i,
					Candle:    candle,
					StopLoss:  sl,
				}
			}
		} else {
			// For short: wick (high) must touch/penetrate zone, close must be BELOW zone
			wickTouchesZone := candle.High >= zoneLow
			closeOutsideZone := candle.Close < zoneLow

			if wickTouchesZone && closeOutsideZone && isBearish && bodyRatio >= minBodyRatio {
				// Stop loss above the rejection candle's high
				sl := candle.High
				log.Debug().
					Int("candle_idx", i).
					Float64("candle_high", candle.High).
					Float64("candle_close", candle.Close).
					Float64("zone_low", zoneLow).
					Float64("zone_high", zoneHigh).
					Float64("body_ratio", bodyRatio).
					Float64("stop_loss", sl).
					Msg("OTE Wick Rejection (bearish) - wick touched zone, closed below")
				return &models.ConfirmationResult{
					Type:      "ote_wick_rejection",
					CandleIdx: i,
					Candle:    candle,
					StopLoss:  sl,
				}
			}
		}
	}

	log.Debug().Msg("No OTE Wick Rejection pattern found")
	return nil
}

// findZoneTouchedByCandles checks if the LAST CLOSED candle touched any entry zone.
// Only checks the last closed candle (excluding the developing one).
// A candle "touches" a zone if its high/low range overlaps with the zone.
// For Short: candle high >= zone low (price rose into the zone)
// For Long: candle low <= zone high (price dropped into the zone)
func (s *Service) findZoneTouchedByCandles(watchlist *models.WatchlistCacheData, candles models.CandleSlice, log *logger.Logger) *models.EntryZone {
	direction := watchlist.Direction

	// Check all closed candles (exclude the last developing candle)
	if len(candles) < 2 {
		log.Debug().Msg("Insufficient candles for zone touch check")
		return nil
	}

	// Check all closed candles from most recent to oldest (excluding the developing candle at len-1)
	for candleIdx := len(candles) - 2; candleIdx >= 0; candleIdx-- {
		candle := candles[candleIdx]

		// Check Order Blocks first (higher priority)
		for _, ob := range watchlist.OrderBlocks {
			if s.didCandleTouchZone(&candle, ob.Low, ob.High, direction) {
				log.Debug().
					Int("candle_idx", candleIdx).
					Float64("candle_high", candle.High).
					Float64("candle_low", candle.Low).
					Float64("zone_low", ob.Low).
					Float64("zone_high", ob.High).
					Str("zone_type", "order_block").
					Msg("Candle touched Order Block zone")
				return &models.EntryZone{
					Type:           string(models.PatternOrderBlock),
					High:           ob.High,
					Low:            ob.Low,
					EntryPrice:     ob.EntryPrice,
					StopLoss:       ob.StopLoss,
					TouchCandleIdx: candleIdx,
				}
			}
		}

		// Check FVGs - always use refined zone
		for _, fvg := range watchlist.FVGs {
			if s.didCandleTouchZone(&candle, fvg.RefinedBottom, fvg.RefinedTop, direction) {
				log.Debug().
					Int("candle_idx", candleIdx).
					Float64("candle_high", candle.High).
					Float64("candle_low", candle.Low).
					Float64("zone_low", fvg.RefinedBottom).
					Float64("zone_high", fvg.RefinedTop).
					Float64("original_low", fvg.GapBottom).
					Float64("original_high", fvg.GapTop).
					Str("zone_type", "fvg").
					Msg("Candle touched FVG refined zone")
				return &models.EntryZone{
					Type:           string(models.PatternFVG),
					High:           fvg.RefinedTop,
					Low:            fvg.RefinedBottom,
					EntryPrice:     fvg.EntryPrice,
					StopLoss:       fvg.StopLoss,
					TouchCandleIdx: candleIdx,
				}
			}
		}

		// Check CHOCH POI Zone - entry at the CHOCH swing zone where structure break was detected
		// The HTF liquidation zone touch was already validated during CHOCH detection
		if watchlist.CHOCH != nil && watchlist.CHOCH.POIZone != nil {
			poi := watchlist.CHOCH.POIZone
			if s.didCandleTouchZone(&candle, poi.Low, poi.High, direction) {
				log.Debug().
					Int("candle_idx", candleIdx).
					Float64("candle_high", candle.High).
					Float64("candle_low", candle.Low).
					Float64("zone_low", poi.Low).
					Float64("zone_high", poi.High).
					Str("algorithm", poi.Algorithm).
					Str("zone_type", "choch_poi").
					Msg("Candle touched CHOCH POI zone")
				return &models.EntryZone{
					Type:           "choch_poi",
					High:           poi.High,
					Low:            poi.Low,
					EntryPrice:     (poi.High + poi.Low) / 2,   // Mid-point entry
					StopLoss:       watchlist.CHOCH.SwingPrice, // Use CHOCH swing as SL
					TouchCandleIdx: candleIdx,
				}
			}
		}
	}

	return nil
}

// didCandleTouchZone checks if a candle touched/penetrated the zone based on direction.
// For Short: candle must have reached into the zone from below (high >= zone_low)
// For Long: candle must have reached into the zone from above (low <= zone_high)
func (s *Service) didCandleTouchZone(candle *models.Candle, zoneLow, zoneHigh float64, direction string) bool {
	switch direction {
	case "long":
		// For long: candle low should touch or go below zone high (dipped into zone)
		return candle.Low <= zoneHigh
	case "short":
		// For short: candle high should touch or go above zone low (rose into zone)
		return candle.High >= zoneLow
	default:
		// Fallback: candle range overlaps with zone
		return candle.High >= zoneLow && candle.Low <= zoneHigh
	}
}

// executeTrade executes a market order based on confirmation.
func (s *Service) executeTrade(ctx context.Context, symbol string, watchlist *models.WatchlistCacheData, entryZone *models.EntryZone, currentPrice float64, confirmation *models.ConfirmationResult, log *logger.Logger) {
	direction := watchlist.Direction

	// ========================================
	// PRE-TRADE CHECKS: Existing positions/orders
	// ========================================

	// Check for existing open position
	hasPosition, err := s.hasOpenPosition(ctx, symbol)
	if err != nil {
		log.Warn().Err(err).Msg("⚠️ Failed to check open positions (continuing)")
	} else if hasPosition {
		log.Info().Msg("⏭️ Skipping trade: existing open position for symbol")
		return
	}

	// Check for existing pending orders
	hasPendingOrder, err := s.hasPendingOrder(ctx, symbol, direction)
	if err != nil {
		log.Warn().Err(err).Msg("⚠️ Failed to check pending orders (continuing)")
	} else if hasPendingOrder {
		log.Info().Msg("⏭️ Skipping trade: existing pending order for symbol")
		return
	}

	// ========================================
	// TRADE CALCULATION
	// ========================================

	// SL is calculated from extreme of last 5 LTF candles (set during pattern detection)
	// For short: highest high among last 5 candles + buffer
	// For long: lowest low among last 5 candles - buffer
	if confirmation.StopLoss == 0 {
		log.Error().Msg("❌ Trade rejected: No stop loss calculated from pattern detection")
		return
	}

	var sl float64
	slBuffer := s.config.SLBufferPercent
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		sl = confirmation.StopLoss * (1 + slBuffer)
	} else {
		sl = confirmation.StopLoss * (1 - slBuffer)
	}

	entry := currentPrice // Market order

	// Calculate TP
	var tp float64
	var tpSource string
	if s.config.UseWatchlistTP && watchlist.LiquidityTargets != nil {
		// Use liquidity targets from watchlist
		// Short trade targets liquidity BELOW (buy-side liquidity = stop losses of longs)
		// Long trade targets liquidity ABOVE (sell-side liquidity = stop losses of shorts)
		slDistance := math.Abs(entry - sl)
		minRR := s.config.MinRiskRewardRatio

		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			// For short: find nearest buy-side liquidity that meets min R:R
			log.Debug().Int("buy_side_targets", len(watchlist.LiquidityTargets.BuySideLiquidity)).Float64("entry", entry).Float64("min_rr", minRR).Msg("Checking buy-side liquidity for short TP")
			for _, target := range watchlist.LiquidityTargets.BuySideLiquidity {
				if target.Price >= entry {
					continue // Must be below entry for short TP
				}
				tpDistance := entry - target.Price
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					log.Debug().Float64("target_price", target.Price).Float64("rr", rr).Str("type", target.Type).Msg("Found valid liquidity target for TP")
					break // Take nearest valid target
				}
			}
		} else {
			// For long: find nearest sell-side liquidity that meets min R:R
			log.Debug().Int("sell_side_targets", len(watchlist.LiquidityTargets.SellSideLiquidity)).Float64("entry", entry).Float64("min_rr", minRR).Msg("Checking sell-side liquidity for long TP")
			for _, target := range watchlist.LiquidityTargets.SellSideLiquidity {
				if target.Price <= entry {
					continue // Must be above entry for long TP
				}
				tpDistance := target.Price - entry
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					log.Debug().Float64("target_price", target.Price).Float64("rr", rr).Str("type", target.Type).Msg("Found valid liquidity target for TP")
					break // Take nearest valid target
				}
			}
		}
	} else {
		if !s.config.UseWatchlistTP {
			log.Debug().Msg("UseWatchlistTP disabled, using fallback TP")
		} else {
			log.Debug().Msg("No liquidity targets available, using fallback TP")
		}
	}

	// Fallback TP calculation
	if tp == 0 {
		slDistance := math.Abs(entry - sl)
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			tp = entry - (slDistance * s.config.DefaultTPRiskRewardMultiple)
		} else {
			tp = entry + (slDistance * s.config.DefaultTPRiskRewardMultiple)
		}
		tpSource = fmt.Sprintf("fallback_%.0fx", s.config.DefaultTPRiskRewardMultiple)
	}

	// Calculate risk metrics
	slDistance := math.Abs(entry - sl)
	tpDistance := math.Abs(tp - entry)
	slDistancePct := (slDistance / entry) * 100
	tpDistancePct := (tpDistance / entry) * 100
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

	// Validate TP is on correct side of entry
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		if tp >= entry {
			log.Error().
				Float64("entry", entry).
				Float64("tp", tp).
				Msg("❌ Trade rejected: TP must be below entry for short")
			return
		}
		if sl <= entry {
			log.Error().
				Float64("entry", entry).
				Float64("sl", sl).
				Msg("❌ Trade rejected: SL must be above entry for short")
			return
		}
	} else {
		if tp <= entry {
			log.Error().
				Float64("entry", entry).
				Float64("tp", tp).
				Msg("❌ Trade rejected: TP must be above entry for long")
			return
		}
		if sl >= entry {
			log.Error().
				Float64("entry", entry).
				Float64("sl", sl).
				Msg("❌ Trade rejected: SL must be below entry for long")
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
		Str("direction", direction).
		Str("entry_zone", entryZone.Type).
		Str("confirmation", confirmation.Type).
		Float64("entry", entry).
		Float64("sl", sl).
		Float64("tp", tp).
		Str("tp_source", tpSource).
		Float64("sl_dist_pct", slDistancePct).
		Float64("tp_dist_pct", tpDistancePct).
		Float64("rr", riskReward).
		Float64("trade_amount_usdt", tradeAmountUSDT).
		Float64("quantity", quantity).
		Msg("📈 Executing MARKET order")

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

	// Place market order
	side := "buy"
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		side = "sell"
	}

	// For market orders, price is 0
	orderResp, err := s.api.PlaceOrder(ctx, symbol, 0, side, "market", quantity, sl, tp, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to place market order")
		return
	}

	log.Info().
		Str("order_id", orderResp.GetOrderID()).
		Str("status", orderResp.GetStatus()).
		Msg("✅ Market order placed")

	// Save trade to Redis for trailing SL calculations (keyed by pair, upsert)
	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()
	s.saveTradeToRedis(ctx, pair, symbol, orderID, direction, entry, sl, tp, slDistancePct, quantity, entryZone.Type, confirmation.Type, log)

	// Set trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		_ = s.setTradeCooldown(ctx, symbol, ttl)
	}
}

// executeDirectEntry executes a market order immediately without zone/confirmation checks.
// Uses the first available zone (POI > FVG > OB) for SL calculation.
func (s *Service) executeDirectEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	direction := watchlistData.Direction

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price for direct entry")
		return
	}
	entry := ticker.GetLastPrice()

	// Find the best zone for SL calculation (POI > FVG > OB)
	var zoneLow, zoneHigh float64
	var zoneType string

	if watchlistData.CHOCH != nil && watchlistData.CHOCH.POIZone != nil {
		poi := watchlistData.CHOCH.POIZone
		zoneLow = poi.Low
		zoneHigh = poi.High
		zoneType = "POI"
	} else if len(watchlistData.FVGs) > 0 {
		fvg := watchlistData.FVGs[0]
		if fvg.RefinedBottom > 0 && fvg.RefinedTop > 0 {
			zoneLow = fvg.RefinedBottom
			zoneHigh = fvg.RefinedTop
		} else {
			zoneLow = fvg.GapBottom
			zoneHigh = fvg.GapTop
		}
		zoneType = "FVG"
	} else if len(watchlistData.OrderBlocks) > 0 {
		ob := watchlistData.OrderBlocks[0]
		zoneLow = ob.Low
		zoneHigh = ob.High
		zoneType = "OB"
	} else {
		log.Warn().Msg("No zone found for SL calculation in direct entry mode")
		return
	}

	// Calculate SL based on direction
	var sl float64
	isLong := direction == models.DirectionBullish || direction == models.TradeSideLong
	if isLong {
		sl = zoneLow * (1 - s.config.SLBufferPercent)
	} else {
		sl = zoneHigh * (1 + s.config.SLBufferPercent)
	}

	// Calculate SL distance percentage
	slDistancePct := math.Abs(entry-sl) / entry * 100

	// Validate SL distance
	if slDistancePct > s.config.MaxSLDistancePct {
		log.Warn().
			Float64("sl_distance_pct", slDistancePct).
			Float64("max_sl_distance_pct", s.config.MaxSLDistancePct).
			Msg("SL distance exceeds maximum - skipping direct entry")
		return
	}
	if slDistancePct < s.config.MinSLDistancePct {
		log.Warn().
			Float64("sl_distance_pct", slDistancePct).
			Float64("min_sl_distance_pct", s.config.MinSLDistancePct).
			Msg("SL distance below minimum - skipping direct entry")
		return
	}

	// Calculate TP
	var tp float64
	tpSource := "default_rr"

	// Try to get TP from liquidity targets
	// SSL (Sell-Side Liquidity) = swing highs ABOVE price → TP for LONG
	// BSL (Buy-Side Liquidity) = swing lows BELOW price → TP for SHORT
	if s.config.UseWatchlistTP && watchlistData.LiquidityTargets != nil {
		direction := watchlistData.Direction
		isLong := direction == models.DirectionBullish || direction == models.TradeSideLong

		if isLong && len(watchlistData.LiquidityTargets.SellSideLiquidity) > 0 {
			// Long TP: target swing highs above (sell-side liquidity)
			tp = watchlistData.LiquidityTargets.SellSideLiquidity[0].Price
			tpSource = "watchlist_ssl"
		} else if !isLong && len(watchlistData.LiquidityTargets.BuySideLiquidity) > 0 {
			// Short TP: target swing lows below (buy-side liquidity)
			tp = watchlistData.LiquidityTargets.BuySideLiquidity[0].Price
			tpSource = "watchlist_bsl"
		}
	}

	// Fallback to default R:R if no watchlist TP
	if tp == 0 {
		slDistance := math.Abs(entry - sl)
		if isLong {
			tp = entry + (slDistance * s.config.DefaultTPRiskRewardMultiple)
		} else {
			tp = entry - (slDistance * s.config.DefaultTPRiskRewardMultiple)
		}
		tpSource = "default_rr"
	}

	// Calculate risk/reward
	slDistance := math.Abs(entry - sl)
	tpDistance := math.Abs(tp - entry)
	riskReward := tpDistance / slDistance

	if riskReward < s.config.MinRiskRewardRatio {
		log.Warn().
			Float64("risk_reward", riskReward).
			Float64("min_rr", s.config.MinRiskRewardRatio).
			Msg("Risk/reward below minimum - skipping direct entry")
		return
	}

	// Get trade amount
	tradeAmountUSDT, err := s.calculateTradeAmount(ctx, log)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get trade amount for direct entry")
		return
	}

	quantity := tradeAmountUSDT / entry

	log.Info().
		Str("direction", direction).
		Str("zone_type", zoneType).
		Float64("entry", entry).
		Float64("sl", sl).
		Float64("tp", tp).
		Str("tp_source", tpSource).
		Float64("sl_dist_pct", slDistancePct).
		Float64("rr", riskReward).
		Float64("trade_amount_usdt", tradeAmountUSDT).
		Float64("quantity", quantity).
		Msg("⚡ DIRECT ENTRY - Executing MARKET order")

	// Check if execution is enabled
	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", direction).
			Float64("entry", entry).
			Float64("sl", sl).
			Float64("tp", tp).
			Msg("🔄 DRY RUN: Would place direct entry market order")
		return
	}

	// Place market order
	side := "buy"
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		side = "sell"
	}

	orderResp, err := s.api.PlaceOrder(ctx, symbol, 0, side, "market", quantity, sl, tp, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to place direct entry market order")
		return
	}

	log.Info().
		Str("order_id", orderResp.GetOrderID()).
		Str("status", orderResp.GetStatus()).
		Msg("✅ Direct entry market order placed")

	// Save trade to Redis
	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()
	s.saveTradeToRedis(ctx, pair, symbol, orderID, direction, entry, sl, tp, slDistancePct, quantity, zoneType, "direct_entry", log)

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

// hasOpenPosition checks if there's an existing open position for the symbol.
func (s *Service) hasOpenPosition(ctx context.Context, symbol string) (bool, error) {
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		return false, err
	}

	// Convert symbol to pair format for comparison
	targetPair := s.api.ConvertSymbolToPair(symbol)

	for _, pos := range positions {
		pairVal, _ := pos["pair"].(string)
		if pairVal == "" {
			continue
		}

		// Check active position size
		activePos := 0.0
		switch v := pos["active_pos"].(type) {
		case float64:
			activePos = v
		case int:
			activePos = float64(v)
		case string:
			if f, e := strconv.ParseFloat(v, 64); e == nil {
				activePos = f
			}
		}

		// Normalize pair for comparison
		normalizedPair := strings.ReplaceAll(strings.ReplaceAll(pairVal, "B-", ""), "_", "")
		normalizedTarget := strings.ReplaceAll(strings.ReplaceAll(targetPair, "B-", ""), "_", "")

		if normalizedPair == normalizedTarget && activePos != 0.0 {
			s.logger.Debug().
				Str("symbol", symbol).
				Str("pair", pairVal).
				Float64("active_pos", activePos).
				Msg("Found existing open position")
			return true, nil
		}
	}

	return false, nil
}

// hasPendingOrder checks if there's an existing pending order for the symbol.
func (s *Service) hasPendingOrder(ctx context.Context, symbol, direction string) (bool, error) {
	// Determine which side to check
	var sides []string
	switch direction {
	case models.TradeSideLong, models.DirectionBullish:
		sides = []string{"buy"}
	case models.TradeSideShort, models.DirectionBearish:
		sides = []string{"sell"}
	default:
		sides = []string{"buy", "sell"}
	}

	targetPair := s.api.ConvertSymbolToPair(symbol)

	for _, side := range sides {
		orders, err := s.api.GetFuturesOrders(ctx, "open", side, 1, 50)
		if err != nil {
			return false, fmt.Errorf("failed to fetch open orders for side %s: %w", side, err)
		}

		for _, order := range orders {
			if order.GetPair() == targetPair {
				s.logger.Debug().
					Str("symbol", symbol).
					Str("order_id", order.GetID()).
					Str("pair", order.GetPair()).
					Str("side", order.GetSide()).
					Str("type", order.GetOrderType()).
					Msg("Found existing pending order")
				return true, nil
			}
		}
	}

	return false, nil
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
