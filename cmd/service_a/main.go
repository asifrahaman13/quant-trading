// Command service_a runs the Direction Determination Service.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/services/direction"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	once := flag.Bool("once", false, "Run one analysis cycle and exit (for API calls)")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		// Default to configs/service_a.yaml near executable or CWD
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_a.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			// Try current directory
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "service_a.yaml")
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
		Name:        "service_a_direction",
		Level:       cfg.Logging.Level,
		LogFile:     "logs/service_a_direction.log",
		Console:     true,
		MaxBytes:    cfg.Logging.MaxBytes,
		BackupCount: cfg.Logging.BackupCount,
	})

	log.Info().Str("config", cfgPath).Msg("Configuration loaded")

	// Create service
	svc, err := direction.NewService(cfg, creds, log)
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
	if *once {
		// Run single analysis cycle for API calls
		log.Info().Msg("🎯 Running single direction analysis cycle")
		if err := svc.RunAnalysisCycle(ctx); err != nil {
			log.Fatal().Err(err).Msg("Analysis cycle failed")
		}
		log.Info().Msg("✅ Single analysis cycle completed")
	} else {
		// Run continuously (default behavior)
		if err := svc.Run(ctx, 0); err != nil {
			if err == context.Canceled {
				log.Info().Msg("Service shut down gracefully")
			} else {
				log.Fatal().Err(err).Msg("Service failed")
			}
		}
	}
}
