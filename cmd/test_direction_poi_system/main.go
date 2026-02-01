package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	var symbols multiFlag
	count := flag.Int("count", 0, "Max symbols to test")
	quick := flag.Bool("quick", false, "Quick test (3 symbols)")
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Var(&symbols, "symbols", "Symbols to test (repeatable)")
	flag.Parse()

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
		os.Exit(1)
	}

	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(1)
	}

	log := logger.New(logger.Config{
		Name:    "test_direction_poi_system",
		Level:   cfg.Logging.Level,
		Console: true,
	})
	api := exchange.NewCoinDCXAPI(creds.APIKey, creds.APISecret, cfg.Exchange.BaseURL, log, true)

	toTest := []string(symbols)
	if len(toTest) == 0 {
		toTest = []string{"BTCUSDT", "ETHUSDT", "ADAUSDT", "DOTUSDT", "SOLUSDT"}
	}
	if *quick {
		*count = 3
	}
	if *count > 0 && len(toTest) > *count {
		toTest = toTest[:*count]
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fmt.Printf("🚀 Testing Direction system on %d symbols\n", len(toTest))
	fmt.Println("============================================================")

	bullish := 0
	bearish := 0
	ranged := 0
	errors := 0

	for _, s := range toTest {
		sym := strings.ToUpper(strings.TrimSpace(s))
		fmt.Println("------------------------------------------------------------")
		fmt.Println("🧪", sym)

		candles, err := api.GetKlines(ctx, sym, cfg.Redis.AnalysisTimeframe, 120)
		if err != nil || len(candles) < 50 {
			fmt.Println("❌ error fetching candles:", err)
			errors++
			continue
		}

		ms := core.AnalyzeMarketStructure(candles, core.MarketStructureConfig{
			Lookback:                    3,
			SubsequenceThresholdPct:     cfg.Redis.SubsequenceThresholdPct,
			MinSwingsRequired:           cfg.Redis.MinSwingsRequired,
			TiebreakerDeltaThresholdPct: cfg.Redis.TiebreakerDeltaThresholdPct,
			FilterManipulation:          cfg.Redis.ManipulationFilterEnabled,
			ManipulationWickThreshold:   cfg.Redis.ManipulationWickThreshold,
			ManipulationATRMultiplier:   cfg.Redis.ManipulationATRMultiplier,
		})

		fmt.Println("Direction:", strings.ToUpper(ms.Direction))
		switch ms.Direction {
		case "bullish":
			bullish++
		case "bearish":
			bearish++
		default:
			ranged++
		}
	}

	fmt.Println("============================================================")
	fmt.Println("📊 SUMMARY")
	fmt.Printf("Bullish: %d\n", bullish)
	fmt.Printf("Bearish: %d\n", bearish)
	fmt.Printf("Ranged: %d\n", ranged)
	fmt.Printf("Errors: %d\n", errors)
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

