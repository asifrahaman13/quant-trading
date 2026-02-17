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

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/direction"
	"github.com/asifr/quant-trading/pkg/logger"
)

func main() {
	var symbols multiFlag
	timeframe := flag.String("timeframe", "", "Override timeframe (default from config.redis.analysis_timeframe)")
	testRedis := flag.Bool("test-redis", false, "Publish + read-back via Redis (Service A behavior)")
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
		candidate := filepath.Join(cwd, "configs", "service_direction.yaml")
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
	if *timeframe != "" {
		cfg.Redis.AnalysisTimeframe = *timeframe
	}

	// Load credentials for the specified exchange
	creds, err := config.LoadMultiExchangeCredentials(*envPath, []string{*exchangeName})
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(1)
	}

	log := logger.New(logger.Config{
		Name:    "validate_step1_direction",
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

	svc, err := direction.NewServiceForExchange(cfg, ex.API, symbols, ex.Name, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create Service A")
	}
	defer svc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	verbose := !*quiet

	// Optional redis read-back for verbose printing (use silent logger to avoid duplicates).
	var redisRepo *repository.RedisRepository
	if verbose {
		auxLog := logger.New(logger.Config{
			Name:    "validate_step1_direction_aux",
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
		if err == nil {
			redisRepo = rr
			defer rr.Close()
		}
	}

	for _, s := range symbols {
		sym := strings.ToUpper(strings.TrimSpace(s))
		fmt.Println("============================================================")
		fmt.Printf("🔍 Validating direction for %s on %s\n", sym, *exchangeName)
		fmt.Println("============================================================")

		if verbose {
			fmt.Println("Config:")
			fmt.Printf("  timeframe=%s\n", cfg.Redis.AnalysisTimeframe)
			fmt.Printf("  cascade=%v\n", cfg.Redis.DirectionDetectionCascade)
			fmt.Printf("  min_swings_required=%d\n", cfg.Redis.MinSwingsRequired)
			fmt.Printf("  subsequence_threshold_pct=%.2f\n", cfg.Redis.SubsequenceThresholdPct)
			fmt.Printf("  tiebreaker_delta_threshold_pct=%.2f\n", cfg.Redis.TiebreakerDeltaThresholdPct)
			fmt.Println("------------------------------------------------------------")
		}

		_, dirResult, err := svc.AnalyzeSymbol(ctx, sym)
		if err != nil {
			fmt.Println("❌ Error:", err)
			continue
		}
		fmt.Println("✅ Service direction:", strings.ToUpper(dirResult))

		if *testRedis {
			// AnalyzeSymbol already publishes; we treat success as "redis tested".
			fmt.Println("✅ Redis publish attempted (Service A behavior)")
		}

		if verbose && redisRepo != nil {
			dd, err := redisRepo.GetDirection(ctx, sym)
			if err == nil && dd != nil {
				fmt.Println()
				fmt.Println("📡 Direction payload stored in Redis:")
				b, _ := json.MarshalIndent(dd, "", "  ")
				fmt.Println(string(b))
			}
		}
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}
