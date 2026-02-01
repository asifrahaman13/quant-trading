// Command service_d runs the Order Manager Service.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/services/order_manager"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		// Default to configs/service_d.yaml if present.
		candidate := filepath.Join(cwd, "configs", "service_d.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}

	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		panic("Failed to load API credentials: " + err.Error())
	}

	log := logger.New(logger.Config{
		Name:        "service_d_order_manager",
		Level:       cfg.Logging.Level,
		LogFile:     "logs/service_d_order_manager.log",
		Console:     true,
		MaxBytes:    cfg.Logging.MaxBytes,
		BackupCount: cfg.Logging.BackupCount,
	})
	log.Info().Str("config", cfgPath).Msg("Configuration loaded")

	svc, err := order_manager.NewService(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create service")
	}
	defer svc.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigChan
		log.Info().Str("signal", sig.String()).Msg("Received shutdown signal")
		cancel()
	}()

	if err := svc.Run(ctx); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}

