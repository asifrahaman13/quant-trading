package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	continuous := flag.Bool("continuous", false, "Run continuous monitoring loop")
	symbol := flag.String("symbol", "", "Show direction data for a specific symbol")
	configPath := flag.String("config", "", "Path to service/shared config YAML (merged with configs/shared.yaml if present)")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "shared.yaml")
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

	log := logger.New(logger.Config{
		Name:    "monitor_services",
		Level:   cfg.Logging.Level,
		Console: true,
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
	redisRepo, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		fmt.Println("❌ Failed to connect redis:", err)
		os.Exit(1)
	}
	defer redisRepo.Close()

	ctx := context.Background()

	if *symbol != "" {
		dd, err := redisRepo.GetDirection(ctx, *symbol)
		if err != nil || dd == nil {
			fmt.Printf("❌ No direction data for %s\n", *symbol)
			os.Exit(0)
		}
		b, _ := json.MarshalIndent(dd, "", "  ")
		fmt.Println(string(b))
		return
	}

	if *continuous {
		for {
			printStatus(ctx, redisRepo)
			fmt.Println("⏰ Next update in 30s (Ctrl+C to exit)")
			fmt.Println("------------------------------------------------------------")
			time.Sleep(30 * time.Second)
		}
	}

	printStatus(ctx, redisRepo)
}

func printStatus(ctx context.Context, r *repository.RedisRepository) {
	fmt.Println("🎯 Smart Money Concept Services - Quick Status")
	fmt.Println("============================================================")

	dirs, _ := r.GetActiveDirectionSymbols(ctx)
	liqs, _ := r.GetActiveLiquidationSymbols(ctx)
	execs, _ := r.GetActiveExecutionSymbols(ctx)

	fmt.Printf("✅ Redis connected\n")
	fmt.Printf("📊 Direction keys: %d\n", len(dirs))
	fmt.Printf("📊 Liquidation keys: %d\n", len(liqs))
	fmt.Printf("📊 Execution keys: %d\n", len(execs))

	if len(execs) > 0 {
		sort.Strings(execs)
		fmt.Println()
		fmt.Println("💰 Recent executions (up to 3):")
		n := 3
		if len(execs) < n {
			n = len(execs)
		}
		for i := len(execs) - n; i < len(execs); i++ {
			sym := execs[i]
			ed, err := r.GetExecution(ctx, sym)
			if err != nil || ed == nil {
				continue
			}
			fmt.Printf("  %s: %s entry=%.6f ts=%s\n", sym, ed.Direction, ed.EntryPrice, ed.Timestamp)
		}
	}
}

