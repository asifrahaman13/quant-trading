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

	// Get current market price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get ticker")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Find entry zone (FVG or OB) that price is currently in
	// This checks the actual entry zones published by watchlist, not the HTF liquidation zone
	entryZone := s.findBestEntryZone(watchlistData, currentPrice)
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
			Msg("Price not in any entry zone")
		return
	}

	log.Info().
		Float64("price", currentPrice).
		Float64("zone_low", entryZone.Low).
		Float64("zone_high", entryZone.High).
		Str("zone_type", entryZone.Type).
		Str("direction", watchlistData.Direction).
		Msg("🎯 Price in entry zone, checking for confirmation")

	// Fetch LTF candles for confirmation
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, s.config.LTFCandles)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}

	if len(candles) < 10 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles")
		return
	}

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

// ConfirmationResult holds the result of a confirmation check.
type ConfirmationResult struct {
	Type      string // "ltf_choch", "engulfing", "rejection_wick"
	CandleIdx int
	Candle    *models.Candle
}

// checkConfirmation checks for LTF confirmation patterns.
// Called after price has already been confirmed to be in/touched the zone.
func (s *Service) checkConfirmation(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64, symbol string, log *logger.Logger) *ConfirmationResult {
	if len(candles) < 3 {
		log.Debug().Str("symbol", symbol).Int("candles", len(candles)).Msg("Insufficient candles for confirmation check")
		return nil
	}

	// Get the last few closed candles (exclude current forming candle)
	closedCandles := candles[:len(candles)-1]
	lastCandle := &closedCandles[len(closedCandles)-1]
	prevCandle := &closedCandles[len(closedCandles)-2]

	log.Debug().
		Str("symbol", symbol).
		Str("direction", direction).
		Float64("zone_low", zoneLow).
		Float64("zone_high", zoneHigh).
		Msg("Checking LTF confirmation patterns")

	// 1. Check for LTF CHOCH
	if s.config.LTFCHOCHEnabled {
		chochResult := s.detectLTFCHOCH(closedCandles, direction)
		if chochResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "ltf_choch").Int("candle_idx", chochResult.CandleIdx).Msg("🔄 LTF CHOCH detected")
			return chochResult
		}
	}

	// 2. Check for Engulfing pattern
	if s.config.EngulfingEnabled {
		engulfingResult := s.detectEngulfing(lastCandle, prevCandle, direction)
		if engulfingResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "engulfing").Msg("🔄 Engulfing pattern detected")
			return engulfingResult
		}
	}

	// 3. Check for Rejection Wick
	if s.config.RejectionWickEnabled {
		rejectionResult := s.detectRejectionWick(lastCandle, direction, closedCandles)
		if rejectionResult != nil {
			log.Info().Str("symbol", symbol).Str("type", "rejection_wick").Msg("🔄 Rejection wick detected")
			return rejectionResult
		}
	}

	return nil
}

// detectLTFCHOCH detects a Change of Character on the LTF.
func (s *Service) detectLTFCHOCH(candles models.CandleSlice, direction string) *ConfirmationResult {
	if len(candles) < 20 {
		return nil
	}

	lookback := s.config.LTFCHOCHSwingLookback

	// For short direction, we want to see a bearish CHOCH (break of swing low)
	// For long direction, we want to see a bullish CHOCH (break of swing high)
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// Look for break of recent swing low (bearish confirmation)
		for i := len(candles) - 1; i >= lookback*2; i-- {
			if core.IsSwingLow(candles, i-lookback, lookback) {
				swingLow := candles[i-lookback].Low
				// Check if any subsequent candle broke below this swing low
				for j := i - lookback + 1; j < len(candles); j++ {
					if candles[j].Close < swingLow {
						return &ConfirmationResult{
							Type:      "ltf_choch",
							CandleIdx: j,
							Candle:    &candles[j],
						}
					}
				}
			}
		}
	} else {
		// Look for break of recent swing high (bullish confirmation)
		for i := len(candles) - 1; i >= lookback*2; i-- {
			if core.IsSwingHigh(candles, i-lookback, lookback) {
				swingHigh := candles[i-lookback].High
				// Check if any subsequent candle broke above this swing high
				for j := i - lookback + 1; j < len(candles); j++ {
					if candles[j].Close > swingHigh {
						return &ConfirmationResult{
							Type:      "ltf_choch",
							CandleIdx: j,
							Candle:    &candles[j],
						}
					}
				}
			}
		}
	}

	return nil
}

// detectEngulfing detects an engulfing candle pattern.
func (s *Service) detectEngulfing(current, previous *models.Candle, direction string) *ConfirmationResult {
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
		// Bearish engulfing: current close < current open (red), previous close > previous open (green)
		// Current body engulfs previous body
		if current.Close < current.Open && previous.Close > previous.Open {
			if current.Open >= previous.Close && current.Close <= previous.Open {
				return &ConfirmationResult{
					Type:   "engulfing",
					Candle: current,
				}
			}
		}
	} else {
		// Bullish engulfing: current close > current open (green), previous close < previous open (red)
		if current.Close > current.Open && previous.Close < previous.Open {
			if current.Open <= previous.Close && current.Close >= previous.Open {
				return &ConfirmationResult{
					Type:   "engulfing",
					Candle: current,
				}
			}
		}
	}

	return nil
}

// detectRejectionWick detects a rejection wick pattern.
func (s *Service) detectRejectionWick(candle *models.Candle, direction string, candles models.CandleSlice) *ConfirmationResult {
	body := math.Abs(candle.Close - candle.Open)
	if body == 0 {
		body = 0.0001 // Avoid division by zero
	}

	var wick float64
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For short: look for upper wick (rejection of higher prices)
		wick = candle.High - math.Max(candle.Open, candle.Close)
	} else {
		// For long: look for lower wick (rejection of lower prices)
		wick = math.Min(candle.Open, candle.Close) - candle.Low
	}

	wickRatio := wick / body
	if wickRatio < s.config.RejectionWickRatio {
		return nil
	}

	// Optional: Check wick size against ATR
	if s.config.RejectionWickMinATRPct > 0 && len(candles) >= 14 {
		atrValues := core.CalculateATR(candles, 14)
		if len(atrValues) > 0 {
			atr := atrValues[len(atrValues)-1]
			minWickSize := atr * (s.config.RejectionWickMinATRPct / 100)
			if wick < minWickSize {
				return nil
			}
		}
	}

	return &ConfirmationResult{
		Type:   "rejection_wick",
		Candle: candle,
	}
}

// EntryZone represents a valid entry zone (FVG or OB).
type EntryZone struct {
	Type       string // "fvg" or "order_block"
	High       float64
	Low        float64
	EntryPrice float64
	StopLoss   float64
}

// findBestEntryZone finds the best entry zone based on direction and price position.
// For Long: price should be at or below zone high (buying at discount)
// For Short: price should be at or above zone low (selling at premium)
// Returns the first zone with a valid SL (SL below entry for long, above entry for short)
func (s *Service) findBestEntryZone(watchlist *models.WatchlistCacheData, currentPrice float64) *EntryZone {
	direction := watchlist.Direction

	// Collect all matching zones, then find one with valid SL
	var matchingZones []*EntryZone

	// Check FVGs first (higher priority)
	for _, fvg := range watchlist.FVGs {
		if s.isPriceInZoneForDirection(currentPrice, fvg.GapBottom, fvg.GapTop, direction) {
			matchingZones = append(matchingZones, &EntryZone{
				Type:       "fvg",
				High:       fvg.GapTop,
				Low:        fvg.GapBottom,
				EntryPrice: fvg.EntryPrice,
				StopLoss:   fvg.StopLoss,
			})
		}
	}

	// Check Order Blocks
	for _, ob := range watchlist.OrderBlocks {
		if s.isPriceInZoneForDirection(currentPrice, ob.Low, ob.High, direction) {
			matchingZones = append(matchingZones, &EntryZone{
				Type:       "order_block",
				High:       ob.High,
				Low:        ob.Low,
				EntryPrice: ob.EntryPrice,
				StopLoss:   ob.StopLoss,
			})
		}
	}

	// Find the first zone with valid SL
	for _, zone := range matchingZones {
		if s.isValidSLForDirection(currentPrice, zone.StopLoss, direction) {
			return zone
		}
	}

	// No zone with valid SL found
	return nil
}

// isValidSLForDirection checks if SL is on the correct side of entry price.
// Long: SL must be below current price
// Short: SL must be above current price
func (s *Service) isValidSLForDirection(currentPrice, stopLoss float64, direction string) bool {
	switch direction {
	case "long":
		return stopLoss < currentPrice
	case "short":
		return stopLoss > currentPrice
	default:
		return false
	}
}

// isPriceInZoneForDirection checks if price has reached the zone based on trade direction.
// Long: price <= zone_high (price has dropped into or below the zone - buying at discount)
// Short: price >= zone_low (price has risen into or above the zone - selling at premium)
func (s *Service) isPriceInZoneForDirection(currentPrice, zoneLow, zoneHigh float64, direction string) bool {
	switch direction {
	case "long":
		// For long: price should be at or below zone high (entered from above or inside)
		return currentPrice <= zoneHigh
	case "short":
		// For short: price should be at or above zone low (entered from below or inside)
		return currentPrice >= zoneLow
	default:
		// Fallback: require price to be inside zone
		return currentPrice >= zoneLow && currentPrice <= zoneHigh
	}
}

// executeTrade executes a market order based on confirmation.
func (s *Service) executeTrade(ctx context.Context, symbol string, watchlist *models.WatchlistCacheData, entryZone *EntryZone, currentPrice float64, confirmation *ConfirmationResult, log *logger.Logger) {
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

	sl := entryZone.StopLoss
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
