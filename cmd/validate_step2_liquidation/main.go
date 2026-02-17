package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/liquidation"
	"github.com/asifr/quant-trading/pkg/logger"
)

func main() {
	var symbols multiFlag
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	quiet := flag.Bool("quiet", false, "Disable verbose output")
	exchangeName := flag.String("exchange", "coindcx", "Exchange to use (default: coindcx)")
	flag.Var(&symbols, "symbol", "Symbol to validate (repeatable)")
	flag.Var(&symbols, "s", "Alias for --symbol")
	flag.Parse()

	if len(symbols) == 0 {
		fmt.Println("❌ Provide at least one --symbol")
		os.Exit(1)
	}

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "service_liquidation.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("❌ Failed to load config:", err)
		os.Exit(1)
	}

	// Load credentials for the specified exchange
	creds, err := config.LoadMultiExchangeCredentials(*envPath, []string{*exchangeName})
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(1)
	}

	log := logger.New(logger.Config{
		Name:    "validate_step2_liquidation",
		Level:   cfg.Logging.Level,
		Console: true,
	})

	// Create exchange registry and get the specified exchange
	registry, err := exchange.CreateExchangeRegistry(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create exchange registry")
	}

	ex, ok := registry.Get(*exchangeName)
	if !ok {
		log.Fatal().Str("exchange", *exchangeName).Msg("Exchange not found in registry")
	}

	verbose := !*quiet
	var redisRepo *repository.RedisRepository
	var api interfaces.MarketDataProvider
	if verbose {
		// For verbose printing we directly read direction from Redis and compute BOS/FVG details.
		// Use a silent logger here to avoid duplicate "Redis connected/closed" noise.
		auxLog := logger.New(logger.Config{
			Name:    "validate_step2_liquidation_aux",
			Level:   cfg.Logging.Level,
			Console: false,
		})

		redisCfg := repository.RedisConfig{
			Host:      cfg.Redis.Host,
			Port:      cfg.Redis.Port,
			DB:        cfg.Redis.DB,
			KeyPrefix: cfg.Redis.KeyPrefix,
		}
		if cfg.Redis.Password != nil {
			redisCfg.Password = *cfg.Redis.Password
		}
		rr, err := repository.NewRedisRepository(redisCfg, auxLog)
		if err != nil {
			fmt.Println("❌ Failed to connect redis:", err)
			os.Exit(1)
		}
		defer rr.Close()
		redisRepo = rr

		api = ex.API
	}

	svc, err := liquidation.NewServiceForExchange(cfg, ex.API, symbols, ex.Name, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create Service B")
	}
	defer svc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	for _, s := range symbols {
		sym := strings.ToUpper(strings.TrimSpace(s))
		fmt.Println("============================================================")
		fmt.Printf("🔍 Validating liquidation zones for %s on %s\n", sym, *exchangeName)
		fmt.Println("============================================================")

		if verbose && redisRepo != nil && api != nil {
			printVerboseLiquidationContext(ctx, cfg, redisRepo, api, sym)
			fmt.Println("------------------------------------------------------------")
		}

		res := svc.AnalyzeSymbol(ctx, sym)
		if !res.Success {
			fmt.Println("❌ Failed")
			continue
		}
		fmt.Println("✅ Direction:", strings.ToUpper(res.Direction))
		fmt.Println("✅ Zones:", len(res.Zones))
		if verbose {
			for i, z := range res.Zones {
				fmt.Printf("  Zone #%d: %s [%.8f, %.8f] size=%.4f%% last_price=%.8f\n",
					i+1, strings.ToUpper(z.ZoneType), z.Low, z.High, z.SizePercent, z.LastPrice,
				)
				if z.OriginCandle != nil {
					fmt.Printf("    Origin candle: ts=%s O=%.8f H=%.8f L=%.8f C=%.8f V=%.8f\n",
						z.OriginCandle.Timestamp, z.OriginCandle.Open, z.OriginCandle.High, z.OriginCandle.Low, z.OriginCandle.Close, z.OriginCandle.Volume,
					)
				}
			}
		}
	}
}

func printVerboseLiquidationContext(
	ctx context.Context,
	cfg *config.Config,
	redisRepo *repository.RedisRepository,
	api interfaces.MarketDataProvider,
	symbol string,
) {
	dd, err := redisRepo.GetDirection(ctx, symbol)
	if err != nil || dd == nil {
		fmt.Println("❌ No direction data in Redis for", symbol, "(run Service A first)")
		return
	}

	fmt.Println("📡 Direction data (from Redis / Service A):")
	fmt.Printf("  Direction: %s\n", strings.ToUpper(dd.Direction))
	fmt.Printf("  Timeframe: %s\n", dd.Timeframe)
	fmt.Printf("  Candles analyzed: %d\n", dd.CandlesAnalyzed)
	fmt.Printf("  Timestamp: %s\n", dd.Timestamp)

	fmt.Println()
	fmt.Printf("🎯 Filtered swing highs: %d\n", len(dd.FilteredHighs))
	for i, h := range dd.FilteredHighs {
		fmt.Printf("  High #%d: idx=%d price=%.8f\n", i+1, h.Index, h.Price)
	}
	fmt.Println()
	fmt.Printf("🎯 Filtered swing lows: %d\n", len(dd.FilteredLows))
	for i, l := range dd.FilteredLows {
		fmt.Printf("  Low  #%d: idx=%d price=%.8f\n", i+1, l.Index, l.Price)
	}

	// Fetch candles (match Service B behavior: uses analysis_timeframe and maxCandles derived from cascade[0][0])
	maxCandles := 120
	if len(cfg.Redis.DirectionDetectionCascade) > 0 && len(cfg.Redis.DirectionDetectionCascade[0]) > 0 {
		maxCandles = cfg.Redis.DirectionDetectionCascade[0][0]
	}
	candles, err := api.GetKlines(ctx, symbol, cfg.Redis.AnalysisTimeframe, maxCandles)
	if err != nil || len(candles) < 6 {
		fmt.Println("❌ Failed to fetch candles:", err)
		return
	}
	closed := candles[:len(candles)-1]

	// Convert swings
	swingHighs := make([]core.SwingPoint, len(dd.FilteredHighs))
	for i, h := range dd.FilteredHighs {
		swingHighs[i] = core.SwingPoint{Index: h.Index, Price: h.Price}
	}
	swingLows := make([]core.SwingPoint, len(dd.FilteredLows))
	for i, l := range dd.FilteredLows {
		swingLows[i] = core.SwingPoint{Index: l.Index, Price: l.Price}
	}

	fmt.Println()
	fmt.Printf("📊 Candles: total=%d closed_used=%d timeframe=%s\n", len(candles), len(closed), cfg.Redis.AnalysisTimeframe)

	// BOS
	if dd.Direction == "bullish" {
		fmt.Println()
		fmt.Println("🔍 BOS scan (bullish): candle CLOSE > swing high AND bullish candle")
		bos := core.FindBullishBOSZones(closed, swingHighs)
		fmt.Printf("  BOS zones found: %d\n", len(bos))
		for i, z := range bos {
			fmt.Printf("  BOS #%d: swing_idx=%d swing=%.8f bos_candle_idx=%d bos_close=%.8f poi=[%.8f,%.8f]\n",
				i+1, z.SwingIdx, z.SwingPrice, z.BOSCandleIdx, z.BOSPrice, z.POICandle.Low, z.POICandle.High,
			)
		}
	} else if dd.Direction == "bearish" {
		fmt.Println()
		fmt.Println("🔍 BOS scan (bearish): candle CLOSE < swing low AND bearish candle")
		bos := core.FindBearishBOSZones(closed, swingLows)
		fmt.Printf("  BOS zones found: %d\n", len(bos))
		for i, z := range bos {
			fmt.Printf("  BOS #%d: swing_idx=%d swing=%.8f bos_candle_idx=%d bos_close=%.8f poi=[%.8f,%.8f]\n",
				i+1, z.SwingIdx, z.SwingPrice, z.BOSCandleIdx, z.BOSPrice, z.POICandle.Low, z.POICandle.High,
			)
		}
	} else {
		fmt.Println()
		fmt.Println("🔍 Ranged market: using swing-based POI zones (no BOS scan)")
		poi := core.CreatePOIZonesFromSwings(
			closed,
			swingHighs,
			swingLows,
			cfg.Redis.RangedMaxResistanceZones,
			cfg.Redis.RangedMaxSupportZones,
			"ranged",
		)
		fmt.Printf("  POI zones from swings: %d\n", len(poi))
		for i, pz := range poi {
			fmt.Printf("  POI #%d: %s idx=%d range=[%.8f,%.8f]\n", i+1, strings.ToUpper(pz.ZoneType), pz.SwingIdx, pz.ZoneLow, pz.ZoneHigh)
		}
	}

	// FVG (if enabled in config)
	fmt.Println()
	if cfg.Strategy.SmartMoneyExecution.FVGZonesEnabled {
		fvgCfg := core.FVGConfig{
			ATRMultiplier: cfg.Strategy.SmartMoneyExecution.FVGATRMultiplier,
			ATRPeriod:     cfg.Strategy.SmartMoneyExecution.FVGATRPeriod,
		}
		fvg := core.FindFairValueGaps(closed, dd.Direction, fvgCfg)
		relevant := core.FilterFVGByDirection(fvg, dd.Direction)
		fmt.Printf("🔍 FVG zones enabled: total=%d relevant=%d (atr_mult=%.4f atr_period=%d)\n",
			len(fvg), len(relevant), fvgCfg.ATRMultiplier, fvgCfg.ATRPeriod,
		)
		for i, z := range relevant {
			fmt.Printf("  FVG #%d: type=%s idx=%d gap=[%.8f,%.8f] size=%.8f\n",
				i+1, strings.ToUpper(z.FVGType), z.FVGCandleIdx, z.GapBottom, z.GapTop, z.GapSize,
			)
		}
	} else {
		fmt.Println("🔍 FVG zones: disabled (strategy.smart_money_execution.fvg_zones_enabled=false)")
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}
