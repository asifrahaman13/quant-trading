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

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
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
	LTFCHOCHEnabled       bool
	LTFCHOCHSwingLookback int

	EngulfingEnabled      bool
	EngulfingMinBodyRatio float64

	RejectionWickEnabled   bool
	RejectionWickRatio     float64
	RejectionWickMinATRPct float64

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
		LTFCHOCHEnabled:             watcher.LTFCHOCHEnabled,
		LTFCHOCHSwingLookback:       watcher.LTFCHOCHSwingLookback,
		EngulfingEnabled:            watcher.EngulfingEnabled,
		EngulfingMinBodyRatio:       watcher.EngulfingMinBodyRatio,
		RejectionWickEnabled:        watcher.RejectionWickEnabled,
		RejectionWickRatio:          watcher.RejectionWickRatio,
		RejectionWickMinATRPct:      watcher.RejectionWickMinATRPct,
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
	}

	// Set defaults
	if execCfg.LTFTimeframe == "" {
		execCfg.LTFTimeframe = "1m"
	}
	if execCfg.LTFCandles == 0 {
		execCfg.LTFCandles = 100
	}
	if execCfg.LTFCHOCHSwingLookback == 0 {
		execCfg.LTFCHOCHSwingLookback = 5
	}
	if execCfg.EngulfingMinBodyRatio == 0 {
		execCfg.EngulfingMinBodyRatio = 1.2
	}
	if execCfg.RejectionWickRatio == 0 {
		execCfg.RejectionWickRatio = 2.0
	}
	if execCfg.DefaultTPRiskRewardMultiple == 0 {
		execCfg.DefaultTPRiskRewardMultiple = 3.0
	}
	if execCfg.WatchlistTTLSeconds == 0 {
		execCfg.WatchlistTTLSeconds = 14400 // 4 hours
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
	s.logger.Info().Msg("🔍 Execution cycle starting...")

	// Get all symbols on watchlist
	watchlistSymbols, err := s.getWatchlistSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get watchlist symbols")
		return
	}

	if len(watchlistSymbols) == 0 {
		s.logger.Info().Msg("No symbols on watchlist")
		return
	}

	s.logger.Info().Int("symbols", len(watchlistSymbols)).Msg("Processing watchlist symbols")

	// Process each symbol
	var wg sync.WaitGroup
	for _, symbol := range watchlistSymbols {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()
			s.processSymbol(ctx, sym)
		}(symbol)
	}
	wg.Wait()

	s.logger.Info().Msg("✅ Execution cycle complete")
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

	// 1. Check for Zone Rejection pattern (candle touches zone, next candle closes in trade direction)
	zoneRejectionResult := s.detectZoneRejection(closedCandles, direction, zoneLow, zoneHigh, log)
	if zoneRejectionResult != nil {
		log.Info().Str("symbol", symbol).Str("type", "zone_rejection").Int("candle_idx", zoneRejectionResult.CandleIdx).Msg("🔄 Zone rejection pattern detected")
		return zoneRejectionResult
	}

	// 2. Check for Engulfing pattern in ALL candle pairs
	if s.config.EngulfingEnabled {
		engulfingResult := s.detectEngulfingInCandles(closedCandles, direction, log)
		if engulfingResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "engulfing").Int("candle_idx", engulfingResult.CandleIdx).Msg("🔄 Engulfing pattern detected")
			return engulfingResult
		}
	}

	// 3. Check for Rejection Wick in ALL candles
	if s.config.RejectionWickEnabled {
		rejectionResult := s.detectRejectionWickInCandles(closedCandles, direction, zoneLow, zoneHigh, log)
		if rejectionResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "rejection_wick").Int("candle_idx", rejectionResult.CandleIdx).Msg("🔄 Rejection wick detected")
			return rejectionResult
		}
	}

	return nil
}

// detectZoneRejection detects when a candle touches the zone and the next candle closes in the trade direction.
// For short: candle touches zone (high >= zone_low), next candle closes below zone_low
// For long: candle touches zone (low <= zone_high), next candle closes above zone_high
func (s *Service) detectZoneRejection(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 2 {
		return nil
	}

	// Scan from most recent to oldest
	for i := len(candles) - 1; i >= 1; i-- {
		current := &candles[i]
		previous := &candles[i-1]

		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			// For short: previous candle touched zone (high >= zone_low), current closes below zone_low
			prevTouchedZone := previous.High >= zoneLow
			currentClosedBelow := current.Close < zoneLow

			if prevTouchedZone && currentClosedBelow {
				log.Debug().
					Int("candle_idx", i).
					Float64("prev_high", previous.High).
					Float64("zone_low", zoneLow).
					Float64("curr_close", current.Close).
					Msg("Zone rejection found (short)")
				return &models.ConfirmationResult{
					Type:      "zone_rejection",
					CandleIdx: i,
					Candle:    current,
				}
			}
		} else {
			// For long: previous candle touched zone (low <= zone_high), current closes above zone_high
			prevTouchedZone := previous.Low <= zoneHigh
			currentClosedAbove := current.Close > zoneHigh

			if prevTouchedZone && currentClosedAbove {
				log.Debug().
					Int("candle_idx", i).
					Float64("prev_low", previous.Low).
					Float64("zone_high", zoneHigh).
					Float64("curr_close", current.Close).
					Msg("Zone rejection found (long)")
				return &models.ConfirmationResult{
					Type:      "zone_rejection",
					CandleIdx: i,
					Candle:    current,
				}
			}
		}
	}

	log.Debug().Int("pairs_checked", len(candles)-1).Msg("No zone rejection pattern found")
	return nil
}

// detectEngulfingInCandles scans all candle pairs to find an engulfing pattern.
func (s *Service) detectEngulfingInCandles(candles models.CandleSlice, direction string, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 2 {
		return nil
	}

	// Scan from most recent to oldest (we want the most recent pattern)
	for i := len(candles) - 1; i >= 1; i-- {
		current := &candles[i]
		previous := &candles[i-1]

		result := s.checkEngulfingPair(current, previous, direction, i)
		if result != nil {
			log.Debug().
				Int("candle_idx", i).
				Float64("current_open", current.Open).
				Float64("current_close", current.Close).
				Float64("prev_open", previous.Open).
				Float64("prev_close", previous.Close).
				Msg("Engulfing pattern found")
			return result
		}
	}

	log.Debug().Int("pairs_checked", len(candles)-1).Msg("No engulfing pattern found in any candle pair")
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

// detectRejectionWickInCandles scans all candles to find a rejection wick pattern.
// The candle must be at the extreme swing point (highest high for short, lowest low for long),
// the wick must tap into the zone, and the close must stay outside (rejection).
func (s *Service) detectRejectionWickInCandles(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, log *logger.Logger) *models.ConfirmationResult {
	if len(candles) < 1 {
		return nil
	}

	// Find the extreme swing candle index
	var extremeIdx int
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For short: find the candle with the highest high (swing high)
		highestHigh := candles[0].High
		extremeIdx = 0
		for i := 1; i < len(candles); i++ {
			if candles[i].High > highestHigh {
				highestHigh = candles[i].High
				extremeIdx = i
			}
		}
	} else {
		// For long: find the candle with the lowest low (swing low)
		lowestLow := candles[0].Low
		extremeIdx = 0
		for i := 1; i < len(candles); i++ {
			if candles[i].Low < lowestLow {
				lowestLow = candles[i].Low
				extremeIdx = i
			}
		}
	}

	// Only check the extreme swing candle for rejection wick pattern
	candle := &candles[extremeIdx]
	result := s.checkRejectionWick(candle, direction, candles, extremeIdx, zoneLow, zoneHigh)
	if result != nil {
		log.Debug().
			Int("candle_idx", extremeIdx).
			Float64("high", candle.High).
			Float64("low", candle.Low).
			Float64("open", candle.Open).
			Float64("close", candle.Close).
			Float64("zone_low", zoneLow).
			Float64("zone_high", zoneHigh).
			Str("direction", direction).
			Msg("Rejection wick pattern found at extreme swing - wick tapped zone, close rejected")
		return result
	}

	log.Debug().
		Int("extreme_idx", extremeIdx).
		Float64("extreme_high", candle.High).
		Float64("extreme_low", candle.Low).
		Str("direction", direction).
		Msg("No rejection wick pattern at extreme swing candle")
	return nil
}

// checkRejectionWick checks if a single candle has a rejection wick pattern.
// The wick must tap into the zone but the close must stay outside (showing rejection).
// For Short: upper wick crosses into zone (high >= zoneLow), but close < zoneLow
// For Long: lower wick crosses into zone (low <= zoneHigh), but close > zoneHigh
func (s *Service) checkRejectionWick(candle *models.Candle, direction string, candles models.CandleSlice, candleIdx int, zoneLow, zoneHigh float64) *models.ConfirmationResult {
	body := math.Abs(candle.Close - candle.Open)
	if body == 0 {
		body = 0.0001
	}

	var wick float64
	var wickTappedZone, closeRejectedZone bool

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For short: upper wick must tap into zone, close must be below zone
		wick = candle.High - math.Max(candle.Open, candle.Close)
		wickTappedZone = candle.High >= zoneLow    // Wick crossed into zone
		closeRejectedZone = candle.Close < zoneLow // Close stayed below zone (rejection)
	} else {
		// For long: lower wick must tap into zone, close must be above zone
		wick = math.Min(candle.Open, candle.Close) - candle.Low
		wickTappedZone = candle.Low <= zoneHigh     // Wick crossed into zone
		closeRejectedZone = candle.Close > zoneHigh // Close stayed above zone (rejection)
	}

	// Must have wick tapping zone AND close rejecting (staying outside)
	if !wickTappedZone || !closeRejectedZone {
		return nil
	}

	// Check wick ratio (wick must be >= X times body)
	wickRatio := wick / body
	if wickRatio < s.config.RejectionWickRatio {
		return nil
	}

	// Check minimum wick size as % of ATR
	atr := s.calculateATR(candles)
	if atr > 0 {
		wickATRPct := wick / atr
		if wickATRPct < s.config.RejectionWickMinATRPct {
			return nil
		}
	}

	return &models.ConfirmationResult{
		Type:      "rejection_wick",
		CandleIdx: candleIdx,
		Candle:    candle,
	}
}

// calculateATR calculates the Average True Range for the candles.
func (s *Service) calculateATR(candles models.CandleSlice) float64 {
	if len(candles) < 14 {
		return 0
	}
	atrValues := core.CalculateATR(candles, 14)
	if len(atrValues) > 0 {
		return atrValues[len(atrValues)-1]
	}
	return 0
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

	// SL is based on the CONFIRMATION CANDLE (tight SL)
	// For short: SL just above the confirmation candle's high
	// For long: SL just below the confirmation candle's low
	if confirmation.Candle == nil {
		log.Error().Msg("❌ Trade rejected: No confirmation candle for SL calculation")
		return
	}

	var sl float64
	slBuffer := s.config.SLBufferPercent
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		sl = confirmation.Candle.High * (1 + slBuffer)
	} else {
		sl = confirmation.Candle.Low * (1 - slBuffer)
	}

	entry := currentPrice // Market order

	// Calculate TP
	var tp float64
	if s.config.UseWatchlistTP && watchlist.LiquidityTargets != nil {
		// Use liquidity targets from watchlist
		// Short trade targets liquidity BELOW (buy-side liquidity = stop losses of longs)
		// Long trade targets liquidity ABOVE (sell-side liquidity = stop losses of shorts)
		slDistance := math.Abs(entry - sl)
		minRR := s.config.MinRiskRewardRatio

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
					break // Take nearest valid target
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
					break // Take nearest valid target
				}
			}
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
