// Command service_c runs the Execution Service.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/services/execution"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	interval := flag.Int("interval", 60, "Analysis interval in seconds")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_c.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "service_c.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(cwd)
			}
		}
	}

	// Load configuration
	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}

	// Load API credentials
	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		panic("Failed to load API credentials: " + err.Error())
	}

	// Setup logger
	log := logger.New(logger.Config{
		Name:        "service_c_execution",
		Level:       cfg.Logging.Level,
		LogFile:     "logs/service_c_execution.log",
		Console:     true,
		MaxBytes:    cfg.Logging.MaxBytes,
		BackupCount: cfg.Logging.BackupCount,
	})

	log.Info().Str("config", cfgPath).Msg("Configuration loaded")

	// Create service
	svc, err := execution.NewService(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create service")
	}
	defer svc.Close()

	// Setup context with cancellation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigChan
		log.Info().Str("signal", sig.String()).Msg("Received shutdown signal")
		cancel()
	}()

	// Run service
	if err := svc.Run(ctx, *interval); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}
