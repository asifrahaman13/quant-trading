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
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// ExecutionConfig holds configuration for the execution service.
type ExecutionConfig struct {
	Enabled          bool
	ExecutionEnabled bool

	// LTF settings
	LTFTimeframe string
	LTFCandles   int

	// Confirmation methods
	EngulfingEnabled      bool
	EngulfingMinBodyRatio float64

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

	// Zone touch
	ZoneTouchBufferPct float64
	RequireZoneEntry   bool

	// Order execution
	OrderType            string
	TradeAmountUSDT      float64
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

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

	// Watchlist TTL
	WatchlistTTLSeconds int

	// Worker pool configuration
	MaxWorkers int
}

// Service implements the execution service.
type Service struct {
	config       ExecutionConfig
	exchangeName string
	redis        *repository.RedisRepository
	api          interfaces.ExchangeAPI
	logger       *logger.Logger
	mu           sync.Mutex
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
		EngulfingEnabled:            watcher.EngulfingEnabled,
		EngulfingMinBodyRatio:       watcher.EngulfingMinBodyRatio,
		MorningStarEnabled:          watcher.MorningStarEnabled,
		EveningStarEnabled:          watcher.EveningStarEnabled,
		StarBodyRatio:               watcher.StarBodyRatio,
		TweezerTopEnabled:           watcher.TweezerTopEnabled,
		TweezerBottomEnabled:        watcher.TweezerBottomEnabled,
		TweezerTolerancePct:         watcher.TweezerTolerancePct,
		ThreeWhiteSoldiersEnabled:   watcher.ThreeWhiteSoldiersEnabled,
		ThreeBlackCrowsEnabled:      watcher.ThreeBlackCrowsEnabled,
		ThreeConsecutiveMinBody:     watcher.ThreeConsecutiveMinBody,
		ZoneTouchBufferPct:          watcher.ZoneTouchBufferPct,
		RequireZoneEntry:            watcher.RequireZoneEntry,
		OrderType:                   watcher.OrderType,
		TradeAmountUSDT:             watcher.TradeAmountUSDT,
		TradeCooldownEnabled:        watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:        watcher.TradeCooldownMinutes,
		SLType:                      watcher.SLType,
		SLBufferPercent:             watcher.SLBufferPercent,
		UseWatchlistTP:              watcher.UseWatchlistTP,
		DefaultTPRiskRewardMultiple: watcher.DefaultTPRiskRewardMultiple,
		Leverage:                    cfg.RiskManagement.Leverage,
		MinRiskRewardRatio:          cfg.RiskManagement.MinRiskRewardRatio,
		MaxSLDistancePct:            cfg.RiskManagement.MaxSLDistancePct,
		MinSLDistancePct:            cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:            cfg.RiskManagement.MaxTPDistancePct,
		TradingFeePercent:           cfg.RiskManagement.TradingFeePercent,
		WatchlistTTLSeconds:         cfg.Redis.WatchlistTTLSeconds,
		MaxWorkers:                  watcher.MaxWorkers,
	}

	// Set defaults
	if execCfg.LTFTimeframe == "" {
		execCfg.LTFTimeframe = "1m"
	}
	if execCfg.LTFCandles == 0 {
		execCfg.LTFCandles = 100
	}
	if execCfg.EngulfingMinBodyRatio == 0 {
		execCfg.EngulfingMinBodyRatio = 1.2
	}
	if execCfg.DefaultTPRiskRewardMultiple == 0 {
		execCfg.DefaultTPRiskRewardMultiple = 3.0
	}
	if execCfg.WatchlistTTLSeconds == 0 {
		execCfg.WatchlistTTLSeconds = 14400 // 4 hours
	}
	if execCfg.MaxWorkers == 0 {
		execCfg.MaxWorkers = 100 // Default worker pool size
	}

	return &Service{
		config:       execCfg,
		exchangeName: exchangeName,
		redis:        redis,
		api:          api,
		logger:       log,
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

// processSymbol processes a single symbol from the watchlist.
func (s *Service) processSymbol(ctx context.Context, symbol string) {
	log := s.logger.WithSymbol(symbol)

	// Get watchlist data
	watchlistData, err := s.getWatchlist(ctx, symbol)
	if err != nil || watchlistData == nil {
		log.Debug().Msg("No watchlist data found")
		return
	}

	// Check if watchlist entry is expired
	if watchlistData.ExpiresAt != "" {
		expiresAt, err := time.Parse(time.RFC3339, watchlistData.ExpiresAt)
		if err == nil && time.Now().After(expiresAt) {
			log.Info().Msg("Watchlist entry expired, removing")
			_ = s.removeWatchlist(ctx, symbol)
			return
		}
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

	// Fetch LTF candles first - we need them to check zone touch and confirmation
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, s.config.LTFCandles)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}

	if len(candles) < 3 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles")
		return
	}

	// Get current price from the latest candle
	currentPrice := candles[len(candles)-1].Close

	// Find entry zone that was touched/penetrated by any of the LTF candles
	// This checks if any candle in the lookback period touched the zone
	entryZone := s.findZoneTouchedByCandles(watchlistData, candles, log)
	if entryZone == nil {
		// Build zone ranges string for logging
		var zoneRanges []string
		for _, fvg := range watchlistData.FVGs {
			zoneRanges = append(zoneRanges, fmt.Sprintf("FVG:%.4f-%.4f", fvg.GapBottom, fvg.GapTop))
		}
		for _, ob := range watchlistData.OrderBlocks {
			zoneRanges = append(zoneRanges, fmt.Sprintf("OB:%.4f-%.4f", ob.Low, ob.High))
		}
		log.Debug().
			Float64("price", currentPrice).
			Int("fvg_count", len(watchlistData.FVGs)).
			Int("ob_count", len(watchlistData.OrderBlocks)).
			Strs("zones", zoneRanges).
			Msg("No candle touched any entry zone")
		return
	}

	log.Info().
		Float64("price", currentPrice).
		Float64("zone_low", entryZone.Low).
		Float64("zone_high", entryZone.High).
		Str("zone_type", entryZone.Type).
		Str("direction", watchlistData.Direction).
		Int("touch_candle_idx", entryZone.TouchCandleIdx).
		Msg("🎯 Zone touched by candle, checking for confirmation")

	// Check for confirmation patterns using the entry zone boundaries
	confirmation := s.checkConfirmation(candles, watchlistData.Direction, entryZone.Low, entryZone.High, symbol, log)
	if confirmation == nil {
		log.Debug().Msg("No confirmation pattern detected")
		return
	}

	log.Info().
		Str("confirmation_type", confirmation.Type).
		Int("candle_idx", confirmation.CandleIdx).
		Msg("✅ CONFIRMATION DETECTED")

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

	return nil
}

// detectEngulfingWithZone detects engulfing pattern where the first candle (engulfed) must touch the zone.
// For bearish: first candle (green) must have range touching zone (high >= zone_low)
// For bullish: first candle (red) must have range touching zone (low <= zone_high)
func (s *Service) detectEngulfingWithZone(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 2 {
		return nil
	}

	// Scan from most recent to oldest (we want the most recent pattern)
	for i := len(candles) - 1; i >= 1; i-- {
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

		result := s.checkEngulfingPair(current, previous, direction, i)
		if result != nil {
			result.StopLoss = s.calculateSLFromCandles(candles, i, direction)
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
	if len(candles) < 3 {
		return nil
	}

	for i := len(candles) - 1; i >= 2; i-- {
		first := &candles[i-2]
		star := &candles[i-1]
		third := &candles[i]

		// First candle must touch zone (low <= zone_high for bullish setup)
		if first.Low > zoneHigh || first.High < zoneLow {
			continue
		}

		if s.isMorningStar(first, star, third) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideLong)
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
	if len(candles) < 3 {
		return nil
	}

	for i := len(candles) - 1; i >= 2; i-- {
		first := &candles[i-2]
		star := &candles[i-1]
		third := &candles[i]

		// First candle must touch zone (high >= zone_low for bearish setup)
		if first.High < zoneLow || first.Low > zoneHigh {
			continue
		}

		if s.isEveningStar(first, star, third) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideShort)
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
	if len(candles) < 2 {
		return nil
	}

	for i := len(candles) - 1; i >= 1; i-- {
		first := &candles[i-1]
		second := &candles[i]

		// Both lows must be inside the zone (rejection from zone)
		firstLowInZone := first.Low >= zoneLow && first.Low <= zoneHigh
		secondLowInZone := second.Low >= zoneLow && second.Low <= zoneHigh

		if !firstLowInZone || !secondLowInZone {
			continue
		}

		if s.isTweezerBottom(first, second) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideLong)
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
	if len(candles) < 2 {
		return nil
	}

	for i := len(candles) - 1; i >= 1; i-- {
		first := &candles[i-1]
		second := &candles[i]

		// Both highs must be inside the zone (rejection from zone)
		firstHighInZone := first.High >= zoneLow && first.High <= zoneHigh
		secondHighInZone := second.High >= zoneLow && second.High <= zoneHigh

		if !firstHighInZone || !secondHighInZone {
			continue
		}

		if s.isTweezerTop(first, second) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideShort)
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
	if len(candles) < 3 {
		return nil
	}

	for i := len(candles) - 1; i >= 2; i-- {
		first := &candles[i-2]
		second := &candles[i-1]
		third := &candles[i]

		// First candle must originate from zone (low touches zone)
		if first.Low > zoneHigh || first.High < zoneLow {
			continue
		}

		if s.isThreeWhiteSoldiers(first, second, third) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideLong)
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
	if len(candles) < 3 {
		return nil
	}

	for i := len(candles) - 1; i >= 2; i-- {
		first := &candles[i-2]
		second := &candles[i-1]
		third := &candles[i]

		// First candle must originate from zone (high touches zone)
		if first.High < zoneLow || first.Low > zoneHigh {
			continue
		}

		if s.isThreeBlackCrows(first, second, third) {
			sl := s.calculateSLFromCandles(candles, i, models.TradeSideShort)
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

// checkEngulfingPair checks if a single candle pair forms an engulfing pattern.
func (s *Service) checkEngulfingPair(current, previous *models.Candle, direction string, candleIdx int) *models.ConfirmationResult {
	currentBody := math.Abs(current.Close - current.Open)
	previousBody := math.Abs(previous.Close - previous.Open)

	if previousBody == 0 {
		return nil
	}

	bodyRatio := currentBody / previousBody
	if bodyRatio < s.config.EngulfingMinBodyRatio {
		return nil
	}

	// For short: bearish engulfing (current is red, engulfs previous green)
	// For long: bullish engulfing (current is green, engulfs previous red)
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		isCurrentRed := current.Close < current.Open
		isPrevGreen := previous.Close > previous.Open
		engulfsBody := current.Open >= previous.Close && current.Close <= previous.Open

		if isCurrentRed && isPrevGreen && engulfsBody {
			return &models.ConfirmationResult{
				Type:      "engulfing",
				CandleIdx: candleIdx,
				Candle:    current,
			}
		}
	} else {
		isCurrentGreen := current.Close > current.Open
		isPrevRed := previous.Close < previous.Open
		engulfsBody := current.Open <= previous.Close && current.Close >= previous.Open

		if isCurrentGreen && isPrevRed && engulfsBody {
			return &models.ConfirmationResult{
				Type:      "engulfing",
				CandleIdx: candleIdx,
				Candle:    current,
			}
		}
	}

	return nil
}

// calculateSLFromCandles calculates stop loss from extreme of last 5 candles.
// For short: highest high among last 5 candles
// For long: lowest low among last 5 candles
func (s *Service) calculateSLFromCandles(candles models.CandleSlice, patternEndIdx int, direction string) float64 {
	// Get up to 5 candles ending at patternEndIdx
	startIdx := patternEndIdx - 4
	if startIdx < 0 {
		startIdx = 0
	}

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For short: find highest high
		highestHigh := candles[startIdx].High
		for i := startIdx + 1; i <= patternEndIdx && i < len(candles); i++ {
			if candles[i].High > highestHigh {
				highestHigh = candles[i].High
			}
		}
		return highestHigh
	}

	// For long: find lowest low
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i <= patternEndIdx && i < len(candles); i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
		}
	}
	return lowestLow
}

// isMorningStar checks if three candles form a Morning Star pattern.
// Pattern: Large bearish -> Small body (doji/spinning top) -> Large bullish
func (s *Service) isMorningStar(first, star, third *models.Candle) bool {
	// First candle must be bearish with significant body
	firstBody := first.Open - first.Close
	firstRange := first.High - first.Low
	if firstBody <= 0 || firstRange == 0 {
		return false
	}
	if firstBody/firstRange < s.config.ThreeConsecutiveMinBody {
		return false
	}

	// Star candle must have small body
	starBody := math.Abs(star.Close - star.Open)
	starRange := star.High - star.Low
	if starRange == 0 {
		starRange = 0.0001
	}
	if starBody/starRange > s.config.StarBodyRatio {
		return false
	}

	// Third candle must be bullish with significant body
	thirdBody := third.Close - third.Open
	thirdRange := third.High - third.Low
	if thirdBody <= 0 || thirdRange == 0 {
		return false
	}
	if thirdBody/thirdRange < s.config.ThreeConsecutiveMinBody {
		return false
	}

	// Third candle should close above midpoint of first candle
	firstMidpoint := (first.Open + first.Close) / 2
	if third.Close < firstMidpoint {
		return false
	}

	// Star should be below first candle's close
	starMidpoint := (star.Open + star.Close) / 2
	if starMidpoint > first.Close {
		return false
	}

	return true
}

// isEveningStar checks if three candles form an Evening Star pattern.
// Pattern: Large bullish -> Small body (doji/spinning top) -> Large bearish
func (s *Service) isEveningStar(first, star, third *models.Candle) bool {
	// First candle must be bullish with significant body
	firstBody := first.Close - first.Open
	firstRange := first.High - first.Low
	if firstBody <= 0 || firstRange == 0 {
		return false
	}
	if firstBody/firstRange < s.config.ThreeConsecutiveMinBody {
		return false
	}

	// Star candle must have small body
	starBody := math.Abs(star.Close - star.Open)
	starRange := star.High - star.Low
	if starRange == 0 {
		starRange = 0.0001
	}
	if starBody/starRange > s.config.StarBodyRatio {
		return false
	}

	// Third candle must be bearish with significant body
	thirdBody := third.Open - third.Close
	thirdRange := third.High - third.Low
	if thirdBody <= 0 || thirdRange == 0 {
		return false
	}
	if thirdBody/thirdRange < s.config.ThreeConsecutiveMinBody {
		return false
	}

	// Third candle should close below midpoint of first candle
	firstMidpoint := (first.Open + first.Close) / 2
	if third.Close > firstMidpoint {
		return false
	}

	// Star should be above first candle's close
	starMidpoint := (star.Open + star.Close) / 2
	if starMidpoint < first.Close {
		return false
	}

	return true
}

// isTweezerBottom checks if two candles form a Tweezer Bottom pattern.
// Pattern: First bearish, second bullish, matching lows
func (s *Service) isTweezerBottom(first, second *models.Candle) bool {
	// First candle should be bearish
	if first.Close >= first.Open {
		return false
	}

	// Second candle should be bullish
	if second.Close <= second.Open {
		return false
	}

	// Lows should match within tolerance
	avgLow := (first.Low + second.Low) / 2
	tolerance := avgLow * s.config.TweezerTolerancePct / 100
	if math.Abs(first.Low-second.Low) > tolerance {
		return false
	}

	return true
}

// isTweezerTop checks if two candles form a Tweezer Top pattern.
// Pattern: First bullish, second bearish, matching highs
func (s *Service) isTweezerTop(first, second *models.Candle) bool {
	// First candle should be bullish
	if first.Close <= first.Open {
		return false
	}

	// Second candle should be bearish
	if second.Close >= second.Open {
		return false
	}

	// Highs should match within tolerance
	avgHigh := (first.High + second.High) / 2
	tolerance := avgHigh * s.config.TweezerTolerancePct / 100
	if math.Abs(first.High-second.High) > tolerance {
		return false
	}

	return true
}

// isThreeWhiteSoldiers checks if three candles form Three White Soldiers pattern.
// Pattern: Three consecutive bullish candles, each closing higher
func (s *Service) isThreeWhiteSoldiers(first, second, third *models.Candle) bool {
	// All three must be bullish
	if first.Close <= first.Open || second.Close <= second.Open || third.Close <= third.Open {
		return false
	}

	// Each must close higher than the previous
	if second.Close <= first.Close || third.Close <= second.Close {
		return false
	}

	// Each must open within the body of the previous candle
	if second.Open < first.Open || second.Open > first.Close {
		return false
	}
	if third.Open < second.Open || third.Open > second.Close {
		return false
	}

	// Check body size requirements
	candles := []*models.Candle{first, second, third}
	for _, c := range candles {
		body := c.Close - c.Open
		candleRange := c.High - c.Low
		if candleRange == 0 {
			return false
		}
		if body/candleRange < s.config.ThreeConsecutiveMinBody {
			return false
		}
	}

	return true
}

// isThreeBlackCrows checks if three candles form Three Black Crows pattern.
// Pattern: Three consecutive bearish candles, each closing lower
func (s *Service) isThreeBlackCrows(first, second, third *models.Candle) bool {
	// All three must be bearish
	if first.Close >= first.Open || second.Close >= second.Open || third.Close >= third.Open {
		return false
	}

	// Each must close lower than the previous
	if second.Close >= first.Close || third.Close >= second.Close {
		return false
	}

	// Each must open within the body of the previous candle
	if second.Open > first.Open || second.Open < first.Close {
		return false
	}
	if third.Open > second.Open || third.Open < second.Close {
		return false
	}

	// Check body size requirements
	candles := []*models.Candle{first, second, third}
	for _, c := range candles {
		body := c.Open - c.Close
		candleRange := c.High - c.Low
		if candleRange == 0 {
			return false
		}
		if body/candleRange < s.config.ThreeConsecutiveMinBody {
			return false
		}
	}

	return true
}

// findZoneTouchedByCandles finds an entry zone that was touched/penetrated by any of the LTF candles.
// A candle "touches" a zone if its high/low range overlaps with the zone.
// For Short: candle high >= zone low (price rose into the zone)
// For Long: candle low <= zone high (price dropped into the zone)
func (s *Service) findZoneTouchedByCandles(watchlist *models.WatchlistCacheData, candles models.CandleSlice, log *logger.Logger) *models.EntryZone {
	direction := watchlist.Direction

	// Check Order Blocks first (higher priority)
	for _, ob := range watchlist.OrderBlocks {
		for i, candle := range candles {
			if s.didCandleTouchZone(&candle, ob.Low, ob.High, direction) {
				log.Debug().
					Int("candle_idx", i).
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
					TouchCandleIdx: i,
				}
			}
		}
	}

	// Check FVGs
	for _, fvg := range watchlist.FVGs {
		for i, candle := range candles {
			if s.didCandleTouchZone(&candle, fvg.GapBottom, fvg.GapTop, direction) {
				log.Debug().
					Int("candle_idx", i).
					Float64("candle_high", candle.High).
					Float64("candle_low", candle.Low).
					Float64("zone_low", fvg.GapBottom).
					Float64("zone_high", fvg.GapTop).
					Str("zone_type", "fvg").
					Msg("Candle touched FVG zone")
				return &models.EntryZone{
					Type:           string(models.PatternFVG),
					High:           fvg.GapTop,
					Low:            fvg.GapBottom,
					EntryPrice:     fvg.EntryPrice,
					StopLoss:       fvg.StopLoss,
					TouchCandleIdx: i,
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

	// SL is calculated from extreme of last 5 candles (set during pattern detection)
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

	// Calculate quantity
	quantity := s.config.TradeAmountUSDT / entry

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

	// Set trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		_ = s.setTradeCooldown(ctx, symbol, ttl)
	}

	// Remove from watchlist after successful trade
	_ = s.removeWatchlist(ctx, symbol)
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

func (s *Service) removeWatchlist(ctx context.Context, symbol string) error {
	key := s.redis.BuildKey("watchlist", symbol)
	return s.redis.Delete(ctx, key)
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
