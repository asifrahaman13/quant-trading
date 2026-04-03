// Package orderflow implements the Orderflow Service.
// It subscribes to symbols published by the Watchlist Service and monitors
// orderflow patterns via WebSocket, publishing trade signals to Redis.
package orderflow

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core/orderflow"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// ServiceConfig holds configuration for the orderflow service.
type ServiceConfig struct {
	// Redis key for symbols to watch (published by watchlist service)
	SymbolsKey string

	// How often to check for symbol updates (seconds)
	SymbolRefreshInterval int

	// WebSocket configuration
	WSEndpoint        string
	MaxSubscriptions  int
	SubscriptionTTL   time.Duration
	ReconnectDelay    time.Duration
	ReconnectMaxDelay time.Duration
	PingInterval      time.Duration
	CandleTimeframe   time.Duration
	SignalTTL         time.Duration
	CandleTTL         time.Duration

	// Orderflow pattern detection config
	OrderflowConfig orderflow.Config

	// Trade signal TTL
	TradeTTL time.Duration
}

// Service is the Orderflow Service.
// It monitors orderflow patterns for symbols at key VP levels and publishes trade signals.
type Service struct {
	config       ServiceConfig
	exchangeName string
	redis        *repository.RedisRepository
	redisClient  *redis.Client
	api          interfaces.ExchangeAPI
	logger       *logger.Logger
	wsService    *orderflow.WSService

	// Current symbols being monitored
	symbolsMu sync.RWMutex
	symbols   map[string]string // symbol -> vpLevelType
}

// NewService creates a new Orderflow Service.
func NewService(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Setup Redis
	keyPrefix := cfg.Redis.KeyPrefix
	if exchangeName != "" {
		keyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, exchangeName)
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

	redisRepo, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	// Build service config from YAML
	strategyCfg := cfg.Strategy.StrategyExecution
	ofCfg := strategyCfg.Orderflow
	wsCfg := ofCfg.WebSocket

	svcConfig := ServiceConfig{
		SymbolsKey:            "orderflow:symbols",
		SymbolRefreshInterval: 30, // Check for new symbols every 30s
		WSEndpoint:            wsCfg.Endpoint,
		MaxSubscriptions:      wsCfg.MaxSubscriptions,
		SubscriptionTTL:       time.Duration(wsCfg.SubscriptionTTL) * time.Second,
		ReconnectDelay:        time.Duration(wsCfg.ReconnectDelay) * time.Second,
		ReconnectMaxDelay:     time.Duration(wsCfg.ReconnectMaxDelay) * time.Second,
		PingInterval:          time.Duration(wsCfg.PingInterval) * time.Second,
		CandleTimeframe:       time.Duration(wsCfg.CandleTimeframe) * time.Second,
		SignalTTL:             time.Duration(wsCfg.SignalTTL) * time.Second,
		CandleTTL:             time.Duration(wsCfg.CandleTTL) * time.Second,
		OrderflowConfig:       orderflow.ConfigFromYAML(ofCfg),
		TradeTTL:              20 * time.Second,
	}

	// Apply defaults
	if svcConfig.WSEndpoint == "" {
		svcConfig.WSEndpoint = "wss://fstream.binance.com/stream"
	}
	if svcConfig.MaxSubscriptions <= 0 {
		svcConfig.MaxSubscriptions = 150
	}
	if svcConfig.SubscriptionTTL <= 0 {
		svcConfig.SubscriptionTTL = 10 * time.Minute
	}
	if svcConfig.ReconnectDelay <= 0 {
		svcConfig.ReconnectDelay = 5 * time.Second
	}
	if svcConfig.ReconnectMaxDelay <= 0 {
		svcConfig.ReconnectMaxDelay = 60 * time.Second
	}
	if svcConfig.PingInterval <= 0 {
		svcConfig.PingInterval = 30 * time.Second
	}
	if svcConfig.CandleTimeframe <= 0 {
		svcConfig.CandleTimeframe = time.Minute
	}
	if svcConfig.SignalTTL <= 0 {
		svcConfig.SignalTTL = 5 * time.Minute
	}
	if svcConfig.CandleTTL <= 0 {
		svcConfig.CandleTTL = 30 * time.Minute
	}

	// Create WebSocket service config
	wsServiceCfg := orderflow.WSServiceConfig{
		WSEndpoint:        svcConfig.WSEndpoint,
		MaxSubscriptions:  svcConfig.MaxSubscriptions,
		SubscriptionTTL:   svcConfig.SubscriptionTTL,
		ReconnectDelay:    svcConfig.ReconnectDelay,
		ReconnectMaxDelay: svcConfig.ReconnectMaxDelay,
		PingInterval:      svcConfig.PingInterval,
		CandleTimeframe:   svcConfig.CandleTimeframe,
		SignalTTL:         svcConfig.SignalTTL,
		CandleTTL:         svcConfig.CandleTTL,
		OrderflowConfig:   svcConfig.OrderflowConfig,
	}

	wsService := orderflow.NewWSService(wsServiceCfg, redisRepo.GetClient())

	log.Info().
		Str("endpoint", svcConfig.WSEndpoint).
		Int("max_subscriptions", svcConfig.MaxSubscriptions).
		Dur("candle_timeframe", svcConfig.CandleTimeframe).
		Msg("🔌 Orderflow Service initialized")

	return &Service{
		config:       svcConfig,
		exchangeName: exchangeName,
		redis:        redisRepo,
		redisClient:  redisRepo.GetClient(),
		api:          api,
		logger:       log,
		wsService:    wsService,
		symbols:      make(map[string]string),
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	if s.wsService != nil {
		s.wsService.Stop()
	}
	return s.redis.Close()
}

// Run runs the orderflow service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	s.logger.Info().Msg("🎯 Starting Orderflow Service")
	s.logger.Info().Msg("   Monitors orderflow patterns for symbols at key VP levels")
	s.logger.Info().Msg("   Publishes trade signals to Redis for execution")
	s.logger.Info().Msg("================================================================================")

	// Start WebSocket service
	if err := s.wsService.Start(ctx); err != nil {
		return fmt.Errorf("failed to start WebSocket service: %w", err)
	}

	// Start signal processor
	go s.processSignals(ctx)

	// Start symbol refresh loop
	refreshTicker := time.NewTicker(time.Duration(s.config.SymbolRefreshInterval) * time.Second)
	defer refreshTicker.Stop()

	// Initial symbol load
	s.refreshSymbols(ctx)

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("🛑 Orderflow Service stopped")
			return ctx.Err()
		case <-refreshTicker.C:
			s.refreshSymbols(ctx)
		}
	}
}

// refreshSymbols reads symbols from Redis and adds new subscriptions.
// Does NOT unsubscribe - only adds new symbols if not already subscribed.
func (s *Service) refreshSymbols(ctx context.Context) {
	key := s.redis.BuildKey(s.config.SymbolsKey)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		s.logger.Info().Str("key", key).Msg("⏳ Waiting for symbols from Watchlist Service...")
		return
	}
	if data == "" {
		s.logger.Info().Str("key", key).Msg("⏳ No symbols published yet by Watchlist Service")
		return
	}

	var newSymbols map[string]string
	if err := json.Unmarshal([]byte(data), &newSymbols); err != nil {
		s.logger.Warn().Err(err).Msg("Failed to parse symbols from Redis")
		return
	}

	if len(newSymbols) == 0 {
		s.logger.Info().Msg("📭 No symbols at key VP levels currently")
		return
	}

	// Get current subscriptions
	currentSubs := s.wsService.GetSubscriptions()

	// Find new symbols to subscribe (skip if already subscribed)
	toSubscribe := make(map[string]string)
	skippedCount := 0
	for symbol, vpLevel := range newSymbols {
		if _, exists := currentSubs[symbol]; exists {
			// Already subscribed - skip
			skippedCount++
		} else {
			toSubscribe[symbol] = vpLevel
		}
	}

	// Batch subscribe new symbols only
	if len(toSubscribe) > 0 {
		if err := s.wsService.SubscribeMultiple(toSubscribe); err != nil {
			s.logger.Warn().Err(err).Int("count", len(toSubscribe)).Msg("Failed to subscribe")
		}

		stats := s.wsService.Stats()
		s.logger.Info().
			Int("new_subscriptions", len(toSubscribe)).
			Int("already_subscribed", skippedCount).
			Int("total_subscribed", stats["subscriptions"].(int)).
			Bool("ws_connected", stats["connected"].(bool)).
			Msg("📡 Subscriptions updated")
	}
}

// processSignals processes orderflow signals and publishes trade signals.
func (s *Service) processSignals(ctx context.Context) {
	signalChan := s.wsService.GetSignalChannel()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-signalChan:
			if !ok {
				return
			}
			s.handleSignal(ctx, event)
		}
	}
}

// handleSignal processes a single orderflow signal.
func (s *Service) handleSignal(ctx context.Context, event *orderflow.OrderflowSignalEvent) {
	if event == nil || event.Signal == nil || !event.Signal.IsValid {
		return
	}

	log := s.logger.WithSymbol(event.Symbol)

	// Determine trade direction
	var tradeDirection models.TradeDirection
	switch event.Signal.Direction {
	case models.OrderflowDirectionLong:
		tradeDirection = models.DirectionLong
	case models.OrderflowDirectionShort:
		tradeDirection = models.DirectionShort
	default:
		return
	}

	// Collect signal names and descriptions
	var signalNames []string
	for _, sig := range event.Signal.Signals {
		signalNames = append(signalNames, string(sig.Algorithm))
	}

	log.Info().
		Str("direction", event.Signal.Direction.String()).
		Str("vp_level", event.VPLevelType).
		Float64("score", event.Signal.TotalScore).
		Strs("signals", signalNames).
		Msg("🎯 Orderflow signal detected!")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, event.Symbol)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to get ticker - cannot publish trade")
		return
	}
	if ticker == nil {
		log.Error().Msg("❌ Ticker is nil - cannot publish trade")
		return
	}

	currentPrice := ticker.GetLastPrice()
	log.Info().Float64("price", currentPrice).Msg("📊 Got ticker price")

	// Calculate stop loss from candle data
	stopLoss := s.calculateStopLoss(event.Symbol, tradeDirection, currentPrice)
	log.Info().
		Float64("entry", currentPrice).
		Float64("stop_loss", stopLoss).
		Str("direction", string(tradeDirection)).
		Msg("📊 Calculated stop loss")

	// Get current candle for detailed orderflow metrics
	candles := s.wsService.GetCandles(event.Symbol)
	var buyVolume, sellVolume, delta float64
	var imbalanceCount int
	var imbalanceRatio float64

	if len(candles) > 0 {
		currentCandle := candles[len(candles)-1]
		buyVolume = currentCandle.BuyVolume
		sellVolume = currentCandle.SellVolume
		delta = currentCandle.Delta

		// Count imbalances in the candle
		for _, level := range currentCandle.Levels {
			if level.BuyVol > 0 && level.SellVol > 0 {
				ratio := level.BuyVol / level.SellVol
				if ratio > 3.0 || ratio < 0.33 {
					imbalanceCount++
					imbalanceRatio += ratio
				}
			}
		}
		if imbalanceCount > 0 {
			imbalanceRatio /= float64(imbalanceCount)
		}
	}

	// Build trade signal with all required fields
	trade := &models.WatchlistCacheData{
		Symbol:          event.Symbol,
		Direction:       string(tradeDirection),
		MarketStructure: event.VPLevelType,
		Zone: models.WatchlistZoneData{
			Type: event.VPLevelType,
		},
		Orderflow: &models.WatchlistOrderflowData{
			Signals:        signalNames,
			Score:          event.Signal.TotalScore,
			Direction:      string(tradeDirection),
			EntryPrice:     currentPrice,
			StopLoss:       stopLoss,
			Timestamp:      time.Now().Format(time.RFC3339),
			BuyVolume:      buyVolume,
			SellVolume:     sellVolume,
			Delta:          delta,
			ImbalanceCount: imbalanceCount,
			ImbalanceRatio: imbalanceRatio,
			VPLevelType:    event.VPLevelType,
			Confirmation:   event.Signal.Confirmation,
		},
		Timestamp: time.Now().Format(time.RFC3339),
		ExpiresAt: time.Now().Add(s.config.TradeTTL).Format(time.RFC3339),
	}

	// Publish to Redis
	s.publishTrade(ctx, event.Symbol, trade, signalNames, event.Signal.TotalScore)
}

// publishTrade publishes a trade signal to Redis.
func (s *Service) publishTrade(ctx context.Context, symbol string, trade *models.WatchlistCacheData, signals []string, score float64) {
	key := s.redis.BuildKey("orderflow", "signals", symbol)
	jsonData, err := json.Marshal(trade)
	if err != nil {
		s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal trade")
		return
	}

	s.logger.Info().
		Str("key", key).
		Str("symbol", symbol).
		Str("direction", trade.Direction).
		Bool("has_orderflow", trade.Orderflow != nil).
		Float64("entry_price", trade.Orderflow.EntryPrice).
		Float64("stop_loss", trade.Orderflow.StopLoss).
		Msg("📤 Publishing trade to Redis")

	if err := s.redis.Set(ctx, key, string(jsonData), s.config.TradeTTL); err != nil {
		s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to publish trade")
		return
	}

	// Publish to channel for real-time consumers
	pubKey := s.redis.BuildKey("orderflow", "signals:update")
	if err := s.redis.Publish(ctx, pubKey, string(jsonData)); err != nil {
		s.logger.Debug().Err(err).Msg("Failed to publish to channel")
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("direction", trade.Direction).
		Strs("signals", signals).
		Float64("score", score).
		Msg("✅ Trade signal published to Redis")
}

// calculateStopLoss calculates stop loss based on recent candle data.
// For LONG: SL below the recent swing low (lowest low of last N candles)
// For SHORT: SL above the recent swing high (highest high of last N candles)
func (s *Service) calculateStopLoss(symbol string, direction models.TradeDirection, currentPrice float64) float64 {
	candles := s.wsService.GetCandles(symbol)
	if len(candles) == 0 {
		// Fallback: use 0.5% from entry as default SL
		if direction == models.DirectionLong {
			return currentPrice * 0.995
		}
		return currentPrice * 1.005
	}

	// Use last 3 candles for swing high/low calculation
	lookback := 3
	if len(candles) < lookback {
		lookback = len(candles)
	}
	recentCandles := candles[len(candles)-lookback:]

	if direction == models.DirectionLong {
		// Find lowest low for long SL
		lowestLow := recentCandles[0].Low
		for _, c := range recentCandles {
			if c.Low < lowestLow {
				lowestLow = c.Low
			}
		}
		// Add small buffer below the low (0.1%)
		return lowestLow * 0.999
	}

	// Find highest high for short SL
	highestHigh := recentCandles[0].High
	for _, c := range recentCandles {
		if c.High > highestHigh {
			highestHigh = c.High
		}
	}
	// Add small buffer above the high (0.1%)
	return highestHigh * 1.001
}
