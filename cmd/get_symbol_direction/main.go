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
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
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

	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(3)
	}

	log := logger.New(logger.Config{
		Name:    "get_symbol_direction",
		Level:   cfg.Logging.Level,
		Console: true,
	})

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
				fmt.Printf("✅ Direction from Redis: %s (ts=%s)\n", strings.ToUpper(dd.Direction), dd.Timestamp)
				exitForDirection(dd.Direction)
			}
		}
	}

	// Analyze from scratch using the same core logic as Service A.
	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true,
	)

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
	for _, c := range cfg.Redis.DirectionDetectionCascade {
		if len(c) < 2 {
			continue
		}
		candlesRequired := c[0]
		lookback := c[1]
		if len(candles) < candlesRequired {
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
		if ms.TiebreakerInconclusive {
			continue
		}
		finalDir = ms.Direction
		if finalDir == "bullish" || finalDir == "bearish" {
			break
		}
	}

	// Print minimal output (and some debug-friendly context)
	meta, _ := json.Marshal(map[string]any{
		"symbol":    sym,
		"timeframe": cfg.Redis.AnalysisTimeframe,
		"direction": finalDir,
	})
	fmt.Println(string(meta))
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

