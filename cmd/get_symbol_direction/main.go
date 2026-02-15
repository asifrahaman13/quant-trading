package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	symbol := flag.String("symbol", "", "Symbol (e.g. BTCUSDT)")
	timeframe := flag.String("timeframe", "", "Timeframe for analysis (default from config.redis.analysis_timeframe)")
	useRedis := flag.Bool("use-redis", true, "Read direction from Redis first (Service A output)")
	noRedis := flag.Bool("no-redis", false, "Do not use Redis; analyze from scratch")
	printJSON := flag.Bool("json", true, "Print full direction payload as pretty JSON (when available)")
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	exchangeName := flag.String("exchange", "coindcx", "Exchange to use (default: coindcx)")
	flag.Parse()

	if *symbol == "" {
		fmt.Println("❌ --symbol is required")
		os.Exit(3)
	}
	sym := strings.ToUpper(strings.TrimSpace(*symbol))

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "service_a.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("❌ Failed to load config:", err)
		os.Exit(3)
	}
	if *timeframe != "" {
		cfg.Redis.AnalysisTimeframe = *timeframe
	}

	// Load credentials for the specified exchange
	creds, err := config.LoadMultiExchangeCredentials(*envPath, []string{*exchangeName})
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(3)
	}

	log := logger.New(logger.Config{
		Name:    "get_symbol_direction",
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	useRedisFinal := *useRedis && !*noRedis
	if useRedisFinal {
		redisCfg := repository.RedisConfig{
			Host:      cfg.Redis.Host,
			Port:      cfg.Redis.Port,
			DB:        cfg.Redis.DB,
			KeyPrefix: cfg.Redis.KeyPrefix,
		}
		if cfg.Redis.Password != nil {
			redisCfg.Password = *cfg.Redis.Password
		}
		redisRepo, err := repository.NewRedisRepository(redisCfg, log)
		if err == nil {
			defer redisRepo.Close()
			dd, err := redisRepo.GetDirection(ctx, sym)
			if err == nil && dd != nil {
				fmt.Println("✅ Direction from Redis")
				printDirectionDetails(sym, dd, *printJSON)
				exitForDirection(dd.Direction)
			}
		}
	}

	// Analyze from scratch using the same core logic as Service A.
	api := ex.API

	// Fetch max candles from cascade
	maxCandles := 120
	if len(cfg.Redis.DirectionDetectionCascade) > 0 {
		for _, c := range cfg.Redis.DirectionDetectionCascade {
			if len(c) > 0 && c[0] > maxCandles {
				maxCandles = c[0]
			}
		}
	}

	candles, err := api.GetKlines(ctx, sym, cfg.Redis.AnalysisTimeframe, maxCandles)
	if err != nil || len(candles) < 10 {
		fmt.Println("❌ Failed to fetch candles / insufficient candles:", err)
		os.Exit(3)
	}

	finalDir := "ranged"
	var chosen core.MarketStructureResult
	var chosenWindow int
	var chosenLookback int

	fmt.Printf("🔍 CASCADE ANALYSIS (Total candles available: %d)\n", len(candles))

	for cascadeIdx, c := range cfg.Redis.DirectionDetectionCascade {
		if len(c) < 2 {
			fmt.Printf("❌ CASCADE #%d: Invalid config %v\n", cascadeIdx+1, c)
			continue
		}
		candlesRequired := c[0]
		lookback := c[1]

		fmt.Printf("🎯 CASCADE #%d [%d, %d]: ", cascadeIdx+1, candlesRequired, lookback)

		if len(candles) < candlesRequired {
			fmt.Printf("❌ INSUFFICIENT CANDLES (need %d, have %d)\n", candlesRequired, len(candles))
			continue
		}

		sub := candles.Tail(candlesRequired)
		ms := core.AnalyzeMarketStructure(sub, core.MarketStructureConfig{
			Lookback:                    lookback,
			SubsequenceThresholdPct:     cfg.Redis.SubsequenceThresholdPct,
			MinSwingsRequired:           cfg.Redis.MinSwingsRequired,
			TiebreakerDeltaThresholdPct: cfg.Redis.TiebreakerDeltaThresholdPct,
			FilterManipulation:          cfg.Redis.ManipulationFilterEnabled,
			ManipulationWickThreshold:   cfg.Redis.ManipulationWickThreshold,
			ManipulationATRMultiplier:   cfg.Redis.ManipulationATRMultiplier,
		})

		fmt.Printf("%s (highs=%d, lows=%d, reason='%s')",
			strings.ToUpper(ms.Direction), len(ms.SwingHighs), len(ms.SwingLows), ms.Reason)

		// Show swing points for each cascade
		if len(ms.SwingHighs) > 0 {
			fmt.Printf("\n    📈 Highs: ")
			for i, sh := range ms.SwingHighs {
				if i > 0 {
					fmt.Printf(" → ")
				}
				fmt.Printf("%.4f", sh.Price)
			}
		}
		if len(ms.SwingLows) > 0 {
			fmt.Printf("\n    📉 Lows:  ")
			for i, sl := range ms.SwingLows {
				if i > 0 {
					fmt.Printf(" → ")
				}
				fmt.Printf("%.4f", sl.Price)
			}
		}

		if ms.TiebreakerInconclusive {
			fmt.Printf("\n    ❌ TIEBREAKER INCONCLUSIVE, trying next\n")
			continue
		}

		fmt.Printf("\n    ✅ ACCEPTED\n")

		finalDir = ms.Direction
		chosen = ms
		chosenWindow = candlesRequired
		chosenLookback = lookback
		if finalDir == "bullish" || finalDir == "bearish" {
			fmt.Printf("🎉 FOUND TRENDING DIRECTION: %s - STOPPING CASCADE\n", strings.ToUpper(finalDir))
			break
		}
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Print detailed output for from-scratch analysis.
	fmt.Println("🧠 Direction computed from scratch (not Redis)")
	fmt.Printf("- symbol: %s\n", sym)
	fmt.Printf("- timeframe: %s\n", cfg.Redis.AnalysisTimeframe)
	fmt.Printf("- direction: %s\n", strings.ToUpper(finalDir))
	if chosenWindow > 0 {
		fmt.Printf("- cascade_window: %d candles (lookback=%d)\n", chosenWindow, chosenLookback)
	}
	fmt.Printf("- swings: highs=%d lows=%d\n", len(chosen.SwingHighs), len(chosen.SwingLows))
	if len(chosen.SwingHighs) > 0 {
		fmt.Println("  swing_highs:")
		for _, sh := range chosen.SwingHighs {
			fmt.Printf("    - idx=%d price=%v\n", sh.Index, sh.Price)
		}
	}
	if len(chosen.SwingLows) > 0 {
		fmt.Println("  swing_lows:")
		for _, sl := range chosen.SwingLows {
			fmt.Printf("    - idx=%d price=%v\n", sl.Index, sl.Price)
		}
	}
	if chosen.Reason != "" {
		fmt.Printf("- reason: %s\n", chosen.Reason)
	}
	if *printJSON {
		payload, _ := json.MarshalIndent(map[string]any{
			"symbol":        sym,
			"timeframe":     cfg.Redis.AnalysisTimeframe,
			"direction":     finalDir,
			"candles_total": len(candles),
			"swing_highs":   chosen.SwingHighs,
			"swing_lows":    chosen.SwingLows,
		}, "", "  ")
		fmt.Println(string(payload))
	}
	exitForDirection(finalDir)
}

func exitForDirection(direction string) {
	switch strings.ToLower(direction) {
	case "bullish":
		os.Exit(0)
	case "bearish":
		os.Exit(1)
	case "ranged":
		os.Exit(2)
	default:
		os.Exit(3)
	}
}

func printDirectionDetails(symbol string, dd *repository.DirectionData, printJSON bool) {
	fmt.Printf("- symbol: %s\n", symbol)
	fmt.Printf("- direction: %s\n", strings.ToUpper(dd.Direction))
	if dd.Timeframe != "" {
		fmt.Printf("- timeframe: %s\n", dd.Timeframe)
	}
	if dd.Timestamp != "" {
		fmt.Printf("- timestamp: %s\n", dd.Timestamp)
	}
	if dd.CandlesAnalyzed > 0 {
		fmt.Printf("- candles_analyzed: %d\n", dd.CandlesAnalyzed)
	}
	fmt.Printf("- filtered_highs: %d\n", len(dd.FilteredHighs))
	for _, h := range dd.FilteredHighs {
		fmt.Printf("  - idx=%d price=%v\n", h.Index, h.Price)
	}
	fmt.Printf("- filtered_lows: %d\n", len(dd.FilteredLows))
	for _, l := range dd.FilteredLows {
		fmt.Printf("  - idx=%d price=%v\n", l.Index, l.Price)
	}
	if dd.LastCandle != nil {
		fmt.Println("- last_candle:")
		fmt.Printf("  - timestamp: %s\n", dd.LastCandle.Timestamp)
		fmt.Printf("  - open: %v\n", dd.LastCandle.Open)
		fmt.Printf("  - high: %v\n", dd.LastCandle.High)
		fmt.Printf("  - low: %v\n", dd.LastCandle.Low)
		fmt.Printf("  - close: %v\n", dd.LastCandle.Close)
		fmt.Printf("  - volume: %v\n", dd.LastCandle.Volume)
	}

	if printJSON {
		raw, _ := json.MarshalIndent(dd, "", "  ")
		fmt.Println("— raw payload —")
		fmt.Println(string(raw))
	}
}
